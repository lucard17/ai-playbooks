"use strict";
// Unit tests of webapp/main.js: the pure helpers and the views. Run by jstest.sh in Docker (node --test).
const test = require("node:test");
const assert = require("node:assert");
const lib = require("../webapp/main.js");

// A createElement that keeps the tree as data, so a test can look at every prop and every child.
const h = (type, props, ...children) => ({type, props: props || {}, children: children.flat(Infinity).filter((c) => c !== null && c !== undefined && c !== false)});
const walk = (node, f) => { f(node); if (node && typeof node === "object") (node.children || []).forEach((c) => walk(c, f)); };
const texts = (node) => { const out = []; walk(node, (n) => { if (typeof n === "string") out.push(n); }); return out; };
const propNames = (node) => { const out = []; walk(node, (n) => { if (n && typeof n === "object") out.push(...Object.keys(n.props || {})); }); return out; };

const PAYLOAD = '<script>alert(1)</script><img src=x onerror=alert(2)>';

test("themeOf mixes the Mattermost variables with ai-plan's names", () => {
    const light = lib.themeOf((n) => ({"--center-channel-bg": "#ffffff", "--center-channel-color": "#3f4350", "--button-bg": "#1c58d9"}[n] || ""));
    assert.strictEqual(light.dark, false);
    assert.deepStrictEqual(Object.keys(light.vars).sort(), ["--accent", "--bg", "--hi", "--line", "--muted", "--panel", "--text", "--warn", "--warn-text"]);
    assert.strictEqual(light.vars["--bg"], "#ffffff");
    assert.strictEqual(light.vars["--hi"], "#1c58d9");
    const dark = lib.themeOf((n) => ({"--center-channel-bg": "rgb(20, 23, 28)", "--center-channel-color": "rgb(227,231,238)"}[n] || ""));
    assert.strictEqual(dark.dark, true);
    assert.strictEqual(dark.vars["--hi"], "#e3e7ee");   // on a dark page the highlight is the text colour
});

test("themeOf falls back to light defaults when the variables are missing or odd", () => {
    const t = lib.themeOf(() => "not a colour");
    assert.strictEqual(t.dark, false);
    assert.strictEqual(t.vars["--bg"], "#ffffff");
});

test("the personal preference switches to the plugin's own dark theme", () => {
    const mm = lib.themeOf(() => "");
    assert.strictEqual(lib.pickTheme("mattermost", mm), mm);
    assert.strictEqual(lib.pickTheme("", mm), mm);
    assert.strictEqual(lib.pickTheme("playbooks", mm), lib.OWN_DARK);
    assert.strictEqual(lib.OWN_DARK.dark, true);
});

test("nameOf reads a valid playbook name from the page address and nothing else", () => {
    assert.strictEqual(lib.nameOf("/plug/ai-playbooks/delivery"), "delivery");
    assert.strictEqual(lib.nameOf("/aipb/delivery"), "delivery");
    assert.strictEqual(lib.nameOf("/aipb"), "");
    assert.strictEqual(lib.nameOf("/team/plug/ai-playbooks/delivery/"), "delivery");
    for (const bad of ["/plug/ai-playbooks/", "/plug/ai-playbooks/Bad_Name", "/plug/ai-playbooks/..%2Fx", "/plug/ai-playbooks/%E0%A4%A",
        "/plug/ai-playbooks/a/b", "/plug/other/delivery", "/plug/ai-playbooks/<script>"]) {
        assert.strictEqual(lib.nameOf(bad), "", bad);
    }
});

test("stepRows takes only strings and numbers from the plan the plugin parsed", () => {
    const rows = lib.stepRows({title: "t", goal: "g", steps: [
        {num: 1, who: "builder", what: "do it", after: [2, "x"], done: "CI green", if_not: {kind: "fix", n: 2, text: "then ask"}},
        {num: "preflight", who: {evil: 1}, what: ["a", "b"]}, null, "junk"]});
    assert.strictEqual(rows.steps.length, 2);
    assert.strictEqual(rows.steps[0].after, "2, x");
    assert.strictEqual(rows.steps[0].ifNot, "fix 2 then ask");
    assert.strictEqual(typeof rows.steps[1].who, "string");
    for (const bad of ["", "not json", [], null, undefined, {steps: 5}, {title: "no steps"}]) assert.strictEqual(lib.stepRows(bad), null, String(bad));
});

test("a draft frame is shown on the playbook page and on the run page", () => {
    const frame = {author: "builder", performers: ["builder", "ai-most"],
        allow: {scan: ["bin/dedic-ssh", "19511041", "hostname", "-a"], probe: ["bin/dedic-ssh", "19511041", "hostname", "-s"]},
        order: ["scan", "probe"], once: ["probe"], require: ["the host answers", "the disk is not full"],
        must: ["host answers 200"], attempts: 5};
    assert.strictEqual(lib.frameRows(null), null);
    assert.strictEqual(lib.frameRows("junk"), null);
    assert.strictEqual(lib.frameRows({author: {x: 1}}), null);
    assert.strictEqual(lib.FrameView(h, null), null);
    const rows = lib.stepRows({title: "draft probe", goal: "check", mode: "draft", frame,
        steps: [{num: "0100-check", who: "builder", what: "Check"}]}, {});
    assert.ok(rows && rows.frame);
    assert.strictEqual(rows.frame.allow, "probe: bin/dedic-ssh 19511041 hostname -s; scan: bin/dedic-ssh 19511041 hostname -a");
    assert.deepStrictEqual(rows.frame.require, ["the host answers", "the disk is not full"]);
    const page = texts(lib.StepsView(h, rows, [])).join("|");
    for (const want of ["Frame (Mode: draft)", "Author:", "builder", "Performers:", "builder, ai-most", "Allowed:",
        "probe: bin/dedic-ssh 19511041 hostname -s", "Order:", "scan, probe", "One-time:", "probe", "Require:",
        "the host answers", "the disk is not full", "Must:", "host answers 200", "Attempts:", "5"]) {
        assert.ok(page.includes(want), want + " in " + page);
    }
    const rpage = texts(lib.RunPageView(h, Object.assign({}, DETAIL, {frame}), {account: (id) => id, openPlaybook() {}})).join("|");
    for (const want of ["Frame (Mode: draft)", "Author:", "builder", "Allowed:", "probe: bin/dedic-ssh 19511041 hostname -s",
        "Require:", "the disk is not full"]) {
        assert.ok(rpage.includes(want), want + " in " + rpage);
    }
    assert.ok(!texts(lib.StepsView(h, lib.stepRows({steps: []}, []), [])).join("|").includes("Frame (Mode: draft)"));
    assert.ok(!texts(lib.RunPageView(h, DETAIL, {account: (id) => id, openPlaybook() {}})).join("|").includes("Frame (Mode: draft)"));
    // a frame of server text is shown as children, never as markup or props
    const evilTree = lib.FrameView(h, {author: PAYLOAD, performers: [PAYLOAD, 3], allow: {[PAYLOAD]: [PAYLOAD, null]},
        require: [PAYLOAD], must: [PAYLOAD], attempts: PAYLOAD}, "Frame (Mode: draft)");
    walk(evilTree, (n) => {
        if (n && typeof n === "object") {
            assert.ok(!/script|img/.test(n.type), "element type " + n.type);
            for (const [k, v] of Object.entries(n.props)) if (typeof v === "string") assert.ok(!v.includes(PAYLOAD), "prop " + k);
        }
    });
    assert.ok(texts(evilTree).some((t) => t.includes(PAYLOAD)));
});

test("fileView: text in full, binary and large as size and sha", () => {
    const enc = (s) => new TextEncoder().encode(s);
    assert.deepStrictEqual(lib.fileView(enc("echo ok\n"), "ab").text, "echo ok\n");
    assert.strictEqual(lib.fileView(new Uint8Array([104, 0, 105]), "ab").kind, "binary");
    assert.strictEqual(lib.fileView(new Uint8Array([0xff, 0xfe, 0x41]), "ab").kind, "binary");
    const big = lib.fileView(new Uint8Array(lib.TEXT_LIMIT + 1).fill(97), "cd");
    assert.deepStrictEqual([big.kind, big.size, big.sha], ["big", lib.TEXT_LIMIT + 1, "cd"]);
    assert.strictEqual(lib.fileView(new Uint8Array(lib.TEXT_LIMIT).fill(97), "cd").kind, "text");
});

test("humanSize and when", () => {
    assert.strictEqual(lib.humanSize(5), "5 B");
    assert.strictEqual(lib.humanSize(500), "500 B");
    assert.strictEqual(lib.humanSize(2048), "2.0 KiB");
    assert.strictEqual(lib.humanSize(3 * 1048576), "3.0 MiB");
    assert.strictEqual(lib.when(0), "");
    assert.strictEqual(lib.when(86400, "UTC"), "1970-01-02 00:00");
});

test("the views put server text in as children, never as markup", () => {
    const rows = lib.stepRows({steps: [{num: PAYLOAD, who: PAYLOAD, what: PAYLOAD, done: PAYLOAD, if_not: {kind: PAYLOAD}}]});
    const diff = {from: 1, to: 2, text: {changed: true, diff: [{op: "+", text: PAYLOAD}]},
        files: [{path: PAYLOAD, status: "changed", diff: [{op: "-", text: PAYLOAD}, {op: " ", text: PAYLOAD}]}, {path: "same", status: "same"}]};
    const tree = h("div", {}, lib.StepsView(h, rows, [PAYLOAD]), lib.DiffView(h, diff),
        lib.VersionsView(h, [{n: 1, files: 1, shared_by: PAYLOAD, shared_at: 1}], 1, () => {}),
        lib.FileBody(h, {kind: "text", text: PAYLOAD}), lib.FileBody(h, {kind: "binary", size: 3, sha: PAYLOAD}));
    const all = texts(tree).join("\n");
    assert.ok(all.includes(PAYLOAD), "the payload is shown as text");
    // no element built from server text: every payload occurrence is inside a string child
    walk(tree, (n) => { if (n && typeof n === "object") assert.ok(!/script|img/.test(n.type), "element type " + n.type); });
    const props = propNames(tree);
    assert.ok(!props.includes("dangerouslySetInnerHTML"));
    assert.ok(!props.includes("href") && !props.includes("src"), "no link or source comes from server text");
    walk(tree, (n) => { if (n && typeof n === "object") for (const [k, v] of Object.entries(n.props)) if (typeof v === "string") assert.ok(!v.includes(PAYLOAD), "prop " + k); });
});

test("the diff view marks the added and the removed lines and skips unchanged files", () => {
    const tree = lib.DiffView(h, {from: 1, to: 2, text: {changed: false}, files: [
        {path: "a.sh", status: "changed", diff: [{op: " ", text: "keep"}, {op: "-", text: "old"}, {op: "+", text: "new"}]},
        {path: "same.sh", status: "same"}, {path: "big", status: "changed", too_large: true}, {path: "bin", status: "changed", binary: true}]});
    const all = texts(tree);
    assert.ok(all.includes("- old") && all.includes("+ new") && all.includes("  keep"));
    assert.ok(!all.some((t) => t.includes("same.sh")));
    assert.ok(all.some((t) => t.includes("too large")) && all.some((t) => t.includes("binary content changed")));
    assert.strictEqual(lib.DiffView(h, null), null);
});

test("empty and failure states say something", () => {
    assert.ok(texts(lib.StepsView(h, {steps: []}, [])).some((t) => t.includes("no steps")));
    assert.ok(texts(lib.StepsView(h, null, [])).some((t) => t.includes("could not be read")));
    // a plan the plugin cannot read says why, in the plugin's own words, and still shows nothing the publisher claimed
    const refused = texts(lib.StepsView(h, null, ["no Goal: line"]));
    assert.ok(refused.some((t) => t.includes("could not be read")) && refused.includes("no Goal: line"));
    assert.ok(texts(lib.FileBody(h, null)).includes("loading…"));
});

test("the module registers nothing and holds no token when loaded outside Mattermost", () => {
    const src = require("node:fs").readFileSync(require("node:path").join(__dirname, "../webapp/main.js"), "utf8");
    for (const bad of ["innerHTML", "dangerouslySetInnerHTML", "Authorization", "localStorage", "eval(", "document.write"]) assert.ok(!src.includes(bad), bad);
});

test("inside Mattermost the plugin registers the centre routes, the app-bar and channel-header doors, no product page and the dark-theme preference", () => {
    const path = require.resolve("../webapp/main.js");
    delete require.cache[path];
    let got = null;
    const ticks = [], listeners = [], pushed = [];
    globalThis.window = {React: {createElement: h, useState: (v) => [v, (f) => ticks.push(f)], useEffect: (fn) => { fn(); }},
        addEventListener: () => {}, removeEventListener: () => {},
        WebappUtils: {browserHistory: {listen: (fn) => { listeners.push(fn); return () => {}; }, push: (url) => pushed.push(url)}},
        registerPlugin: (id, plugin) => { got = {id, plugin}; }};
    const W = globalThis.window;
    try { require(path); } finally { delete globalThis.window; delete require.cache[path]; }
    assert.strictEqual(got.id, "ai-playbooks");
    const seen = {routes: [], rhs: 0, header: 0, products: 0, settings: null, subscribed: 0};
    const registry = {
        registerCustomRoute: (route, component) => { assert.strictEqual(typeof component, "function"); seen.routes.push(route); seen.page = component; },
        registerRightHandSidebarComponent: () => { seen.rhs++; return {toggleRHSPlugin: {}}; },
        registerChannelHeaderButtonAction: (icon, action, text, tooltip) => { seen.header++; seen.icon = icon; seen.headerAction = action; seen.headerText = text; seen.headerTooltip = tooltip; },
        registerAppBarComponent: (spec) => { seen.appBar = spec; },
        registerProduct: () => { seen.products++; },
        registerUserSettings: (s) => { seen.settings = s; },
    };
    got.plugin.initialize(registry, {subscribe: () => { seen.subscribed++; }, dispatch: () => {}, getState: () => ({})});
    assert.deepStrictEqual(seen.routes, ["/run/:id", "/permission/:id", "/grant/:id", "/:name", "/"]);   // the page lives at /plug/ai-playbooks/<name>, a run at /plug/ai-playbooks/run/<id>, a standing agreement at /plug/ai-playbooks/permission/<id>, a grant at /plug/ai-playbooks/grant/<id>
    assert.strictEqual(seen.products, 0);   // no product page and no line of the product switcher
    // the right-hand rail icon (Mattermost's app bar) and the channel-header button are both doors to the centre page
    assert.ok(seen.appBar && typeof seen.appBar.iconUrl === "string" && seen.appBar.iconUrl.startsWith("data:image/"), "an app-bar icon");
    assert.strictEqual(seen.appBar.tooltipText, "Playbooks");
    assert.strictEqual(typeof seen.appBar.action, "function");
    // the page is keyed by the playbook name: another name is another component, so a version picked on one is not carried over
    globalThis.location = {pathname: "/plug/ai-playbooks/alpha"};
    globalThis.window = W;   // the page reads window at render time
    try {
        seen.appBar.action();
        seen.headerAction();
        assert.deepStrictEqual(pushed, ["/plug/ai-playbooks/", "/plug/ai-playbooks/"]);
        const first = seen.page();
        assert.strictEqual(listeners.length, 1);   // a move inside the page re-renders it
        listeners[0]();
        assert.strictEqual(ticks.length, 1);
        globalThis.location = {pathname: "/plug/ai-playbooks/beta"};
        const second = seen.page();
        globalThis.location = {pathname: "/plug/ai-playbooks/Bad_Name"};
        const third = seen.page();
        assert.strictEqual(first.type, second.type);
        assert.deepStrictEqual([first.props.key, second.props.key, third.props.key], ["alpha", "beta", "none"]);
        assert.strictEqual(first.props.name, "alpha");
        // a run address is a run page, keyed by the run id; the playbook of that name never opens on it
        globalThis.location = {pathname: "/plug/ai-playbooks/run/0123456789abcdef"};
        const run = seen.page();
        assert.deepStrictEqual([run.props.key, run.props.id], ["run:0123456789abcdef", "0123456789abcdef"]);
        assert.notStrictEqual(run.type, first.type);
        globalThis.location = {pathname: "/aipb/run/0123456789abcdef"};
        assert.strictEqual(seen.page().props.id, "0123456789abcdef");
        globalThis.location = {pathname: "/aipb/run/Bad"};   // not a run id, not a playbook name either: the page says so
        assert.strictEqual(seen.page().props.key, "none");
    } finally { delete globalThis.location; delete globalThis.window; }
    assert.strictEqual(seen.rhs, 0);      // no side panel: the thread of a plan keeps the right-hand side
    assert.strictEqual(seen.header, 1);   // a header button that goes to the page in the centre, not a panel
    assert.strictEqual(seen.subscribed, 1);
    const radio = seen.settings.sections[0].settings[0];
    assert.strictEqual(radio.name, "theme");
    assert.deepStrictEqual(radio.options.map((o) => o.value), ["mattermost", "playbooks"]);
    // the glyphs must exist in the compass-icons font of Mattermost 12.1.0 (checked against the server's CSS); a missing one renders 0x0
    const GLYPHS = ["icon-playlist-check", "icon-book-outline", "icon-book", "icon-file-text-outline", "icon-check-circle-outline"];
    const shown = seen.icon.type().props.className.split(" ").filter((c) => c !== "icon");
    assert.deepStrictEqual(shown.filter((c) => !GLYPHS.includes(c)), []);
    assert.ok(shown.length === 1);
    assert.ok(GLYPHS.includes(seen.settings.icon));
    assert.ok(seen.headerText.length > 0 && seen.headerTooltip.length > 0);
});

test("the README comes first and is not listed again among the files", () => {
    const files = [{key: "concept", path: "c.md"}, {key: "readme", path: "README.md"}, {key: "file:a", path: "a"}];
    const r = lib.splitReadme(files);
    assert.strictEqual(r.readme.path, "README.md");
    assert.deepStrictEqual(r.others.map((f) => f.key), ["concept", "file:a"]);
    assert.strictEqual(lib.splitReadme([{key: "concept"}]).readme, null);
    assert.deepStrictEqual(lib.splitReadme(undefined), {readme: null, others: []});
});

test("a copy above the limit is known from its size alone", () => {
    assert.strictEqual(lib.tooBig({size: lib.TEXT_LIMIT + 1}), true);
    assert.strictEqual(lib.tooBig({size: lib.TEXT_LIMIT}), false);
    assert.strictEqual(lib.tooBig({}), false);
});

test("a change of the executable bit alone is shown", () => {
    const tree = lib.DiffView(h, {from: 1, to: 2, text: {changed: false}, files: [
        {path: "run.sh", status: "changed", exec_to: true}, {path: "stay.sh", status: "changed", exec_from: true, exec_to: true}]});
    const all = texts(tree);
    assert.ok(all.includes("executable bit: no to yes"));
    assert.strictEqual(all.filter((t) => t.startsWith("executable bit")).length, 1);
});

test("the read helper sends the session and the marker header, and no Authorization", async () => {
    const calls = [];
    const fake = (url, init) => { calls.push([url, init]); return Promise.resolve({ok: true, status: 200, json: () => Promise.resolve({x: 1}), arrayBuffer: () => Promise.resolve(new Uint8Array([1, 2]).buffer)}); };
    const get = lib.makeGet(fake, "/plugins/ai-playbooks/api/v1");
    assert.deepStrictEqual(await get("/playbooks"), {x: 1});
    assert.deepStrictEqual(Array.from(await get("/f", "bytes")), [1, 2]);
    for (const [url, init] of calls) {
        assert.ok(url.startsWith("/plugins/ai-playbooks/api/v1/"));
        assert.strictEqual(init.credentials, "same-origin");
        assert.deepStrictEqual(Object.keys(init.headers), ["X-Requested-With"]);
        assert.ok(!("method" in init) && !("body" in init));
    }
    const bad = lib.makeGet(() => Promise.resolve({ok: false, status: 403, json: () => Promise.resolve({error: "nope"})}), "");
    await assert.rejects(bad("/x"), /nope/);
    const noBody = lib.makeGet(() => Promise.resolve({ok: false, status: 502, json: () => Promise.reject(new Error("x"))}), "");
    await assert.rejects(noBody("/x"), /HTTP 502/);
});

test("the source gives no server text to href, src, style or an HTML sink", () => {
    const src = require("node:fs").readFileSync(require("node:path").join(__dirname, "../webapp/main.js"), "utf8");
    const code = src.replace(/^\s*\/\/.*$/gm, "");
    // an address goes into an anchor in two places only: Link (made of a page path the plugin builds) and the chat links (permalink of a 26-character id)
    const hrefs = code.match(/\bhref\s*:(?!\s*(?:hrefOf|o\.href|link\.href)\b).*/g);
    assert.ok(hrefs && hrefs.length === 1 && hrefs[0].startsWith("href: str(href), style: "), String(hrefs));
    for (const sink of [/\bsrc\s*:/, /setAttribute/, /outerHTML/, /insertAdjacentHTML/, /\.innerText\s*=/, /\.src\s*=/, /\.href\s*=/]) {
        assert.ok(!sink.test(code), "forbidden: " + sink);
    }
    // every style value is a shared constant, a merge of constants with the theme, or a literal of constants
    const body = code;
    let at = 0, count = 0;
    while ((at = body.indexOf("style:", at)) !== -1) {
        let i = at + 6, depth = 0, end = i;
        for (; end < body.length; end++) {
            const c = body[end];
            if (c === "{" || c === "(" || c === "[") depth++;
            else if (c === "}" || c === ")" || c === "]") { if (depth === 0) break; depth--; }
            else if (c === "," && depth === 0) break;
        }
        const value = body.slice(i, end).replace(/"[^"]*"/g, '""');   // what is outside the quoted constants
        assert.ok(!/[`]|\$\{/.test(value), "template in style: " + value);
        assert.ok(!/\+\s*[A-Za-z_(]|[A-Za-z_)]\s*\+/.test(value), "concatenation in style: " + value);
        count++;
        at = end;
    }
    assert.ok(count > 10, "the scan found the style props: " + count);
});

test("the page sizes itself to the centre of the channel area and turns its table into lines when that column is narrow", () => {
    assert.strictEqual(lib.S.page.gridArea, "center");   // the centre column of Mattermost's main grid, beside an open thread panel
    assert.strictEqual(lib.S.page.width, "100%");
    assert.strictEqual(String(lib.S.page.minWidth), "0");
    assert.strictEqual(lib.S.page.containerType, "inline-size");
    assert.ok(lib.CSS.includes("@container (max-width:760px)"));   // the thread panel shrinks the centre at a wide window too
    assert.ok(!/\d+px/.test(String(lib.S.page.width)));          // no fixed width of its own
});

test("a person who is not in the store yet is fetched once and shown by name afterwards", async () => {
    const profiles = {u1: {username: "alice"}};
    const asked = [];
    let changes = 0;
    const acc = lib.makeAccounts((id) => profiles[id], (id) => { asked.push(id); return Promise.resolve(id === "u2" ? {username: "builder"} : Promise.reject(new Error("HTTP 404"))); }, () => { changes++; });
    assert.strictEqual(acc("u1"), "alice");
    assert.deepStrictEqual(asked, []);                 // known: no request
    assert.strictEqual(acc("u2"), "u2");               // unknown: the id for now, and a request
    assert.strictEqual(acc("u2"), "u2");
    assert.deepStrictEqual(asked, ["u2"]);             // once, not on every draw
    await new Promise((r) => setTimeout(r, 0));
    assert.strictEqual(acc("u2"), "builder");
    assert.strictEqual(changes, 1);                    // the page is asked to draw again
    assert.strictEqual(acc("u3"), "u3");
    await new Promise((r) => setTimeout(r, 0));
    assert.strictEqual(acc("u3"), "u3");               // a failed lookup keeps the id and does not retry
    assert.strictEqual(acc(""), "");                   // no id: nothing to look up
    assert.deepStrictEqual(asked, ["u2", "u3"]);
});

test("the agreement view says who agreed, to what, and has no button that decides", () => {
    const agreed = lib.AgreementView(h, {agreed: true, latest: 2, digest: "a".repeat(64), approvers: ["alice"], edge_set: true,
        agreement: {version: 2, digest: "a".repeat(64), agreed_by_name: "alice", agreed_at: 86400}, line: "agree playbook x version 2 digest " + "a".repeat(64)});
    const all = texts(agreed).join("\n");
    assert.ok(all.includes("Agreed to version 2 by alice") && all.includes("1970-01-02"), all);
    const open = lib.AgreementView(h, {agreed: false, latest: 1, digest: "b".repeat(64), approvers: ["alice", "bob"], edge_set: true,
        line: "agree playbook x version 1 digest " + "b".repeat(64)});
    const t = texts(open).join("\n");
    assert.ok(t.includes("Not agreed") && t.includes("press") && t.includes("alice, bob"), t);
    assert.ok(t.includes("agree playbook x version 1 digest"), "the card's command block is shown, so a person can compare it");
    for (const tree of [agreed, open]) {
        walk(tree, (n) => { if (n && typeof n === "object") assert.ok(!["button", "form", "input", "a"].includes(n.type), "element " + n.type); });
        assert.ok(!propNames(tree).includes("onClick") && !propNames(tree).includes("href"));
    }
    assert.ok(t.includes("token") && t.includes("server admin"), "the limits are stated on the page");
});

test("the agreement view explains an ended agreement and an unset edge account", () => {
    const t = texts(lib.AgreementView(h, {agreed: false, latest: 3, digest: "c".repeat(64), approvers: [], edge_set: false, line: "l",
        ended: {version: 2, ended_why: "version 3 was shared", agreed_by_name: "alice"}, carried: ["1"], changed: ["2", "3"]})).join("\n");
    assert.ok(t.includes("agreement of version 2 ended") && t.includes("version 3 was shared"), t);
    assert.ok(t.includes("Unchanged steps: 1") && t.includes("Changed or new steps: 2, 3"), t);
    assert.ok(t.includes("EdgeAccount") && t.includes("no person's act is taken"), t);
    assert.ok(texts(lib.AgreementView(h, null)).includes("loading…"));
    const bad = texts(lib.AgreementView(h, {agreed: false, approvers: [PAYLOAD], line: PAYLOAD, edge_set: true})).join("\n");
    assert.ok(bad.includes(PAYLOAD), "server text shows as text");
});

// ── runs (stage 3a) ─────────────────────────────────────────────────────────────────────────────────────────

test("runIdOf reads a valid run id from the page address and nothing else", () => {
    assert.strictEqual(lib.runIdOf("/plug/ai-playbooks/run/0123abcd-ef01"), "0123abcd-ef01");
    assert.strictEqual(lib.runIdOf("/aipb/run/0123456789abcdef/"), "0123456789abcdef");
    assert.strictEqual(lib.runIdOf("/team/plug/ai-playbooks/run/0123456789abcdef"), "0123456789abcdef");
    for (const bad of ["/aipb/run/", "/aipb/run/short", "/aipb/run/UPPERCASE1234", "/aipb/run/-0123456789", "/aipb/run/../etc/passwd", "/aipb/run/a/b",
        "/aipb/run/%E0%A4%A", "/plug/other/run/0123456789abcdef", "/run/0123456789abcdef", "/aipb/0123456789abcdef", "/aipb", "", undefined, "/aipb/run/" + "a".repeat(65),
        "/plug/ai-playbooks/run/0123456789abcdef/../x", "/plug/other/run/0123456789abcdef"]) {
        assert.strictEqual(lib.runIdOf(bad), "", String(bad));
    }
    // a run address is not a playbook address, and a playbook named run still is one
    assert.strictEqual(lib.nameOf("/aipb/run/0123456789abcdef"), "");
    assert.strictEqual(lib.nameOf("/aipb/run"), "run");
});

const RUN = {id: "0123456789abcdef", playbook: "delivery", version: 2, state: "running", status: "running", started_by: "u1", started_at: 1796000000, last_at: 1796000100,
    current_step: "2", current_what: "ship it", current_who: "bob", current_by: "", waiting_since: 1796000050};

test("runRow says the state, the step in hand, who has it and since when", () => {
    const r = lib.runRow(RUN);
    assert.deepStrictEqual([r.state, r.bad, r.step, r.who, r.version], ["running", false, "step 2: ship it", "waits for bob", "2"]);
    assert.strictEqual(r.since, lib.when(1796000050));
    assert.strictEqual(lib.runRow(Object.assign({}, RUN, {current_by: "alice-session"})).who, "held by alice-session");
    assert.strictEqual(lib.runRow(Object.assign({}, RUN, {state: "failed"})).bad, true);
    assert.strictEqual(lib.runRow(Object.assign({}, RUN, {state: "stopped"})).bad, true);
    assert.strictEqual(lib.runRow(Object.assign({}, RUN, {state: "done"})).bad, false);
    const none = lib.runRow({id: "x", state: "done"});
    assert.deepStrictEqual([none.step, none.who, none.since], ["", "", ""]);
    // a state the page does not know is shown as unknown, never as the server's own word
    assert.strictEqual(lib.runRow({state: "<b>x</b>"}).state, "unknown");
});

const TL = [
    {seq: 0, at: 1796000000, ev: "run-requested", by: "alice", plugin: true, label: "requested by alice (button)"},
    {seq: 1, at: 1796000010, ev: "go-pressed", by: "carol", plugin: true, label: "go pressed by carol"},
    {seq: 2, at: 1796000020, ev: "start", step: "1", by: "a", plugin: false, label: "step 1 started by a", sent_by: "u1"},
    {seq: 3, at: 1796000030, ev: "fail", step: "2", by: "b", as: "ops", plugin: false, label: "step 2 failed by b", text: "red"},
    {seq: 4, at: 1796000040, ev: "pinged", step: "2", by: "carol", plugin: true, label: "pinged by carol (2)"}];

test("the timeline is the server's, newest first, with the words, the proof and who sent it", () => {
    const t = lib.timeline(TL);
    assert.deepStrictEqual(t.map((e) => e.seq), [4, 3, 2, 1, 0]);
    assert.deepStrictEqual(t.map((e) => e.plugin), [true, false, false, true, true]);
    assert.deepStrictEqual([t[0].label, t[1].text, t[1].as, t[2].sent, t[3].sent], ["pinged by carol (2)", "red", "ops", "u1", ""]);
    assert.strictEqual(t[0].when, lib.when(1796000040));
    assert.deepStrictEqual(lib.timeline(null), []);
    assert.deepStrictEqual(lib.timeline([null, "x", 3]), []);
    // an entry that names no label is shown by its event's word; a time the server did not give is shown as nothing
    assert.strictEqual(lib.timeline([{seq: 1, ev: "a-newer-word"}])[0].label, "a-newer-word");
    assert.strictEqual(lib.timeline([{seq: 1, ev: "done"}])[0].when, "");
    assert.strictEqual(lib.timeline(TL).length, 5);
    assert.deepStrictEqual(TL.map((e) => e.seq), [0, 1, 2, 3, 4], "the list the server sent is not reordered in place");
    // a mark of a step of a loop body names its pass
    const looped = lib.timeline([{seq: 1, ev: "done", step: "0200-move", label: "step 0200-move done by a", iter: 2}]);
    assert.strictEqual(looped[0].label, "step 0200-move done by a (iteration 2)");
    assert.strictEqual(looped[0].iter, 2);
});

test("how long ago is said in the biggest unit that fits, and nothing for a time that is not one", () => {
    const now = 1796100000;
    assert.strictEqual(lib.ago(now - 20, now), "less than a minute");
    assert.strictEqual(lib.ago(now - 60, now), "1 min");
    assert.strictEqual(lib.ago(now - 59 * 60, now), "59 min");
    assert.strictEqual(lib.ago(now - 3600, now), "1 h");
    assert.strictEqual(lib.ago(now - 47 * 3600, now), "47 h");
    assert.strictEqual(lib.ago(now - 48 * 3600, now), "2 d");
    assert.strictEqual(lib.ago(0, now), "");
    assert.strictEqual(lib.ago("<b>", now), "");
    assert.strictEqual(lib.ago(now + 5, now), "", "a time in the future is no time since");
});

test("the list of runs is a table with a row for each run: its status, its title with chips, who started it, the strip of its steps, and no button that decides", () => {
    const opened = [];
    const second = Object.assign({}, RUN, {id: "fedcba9876543210", playbook: "other", state: "running", current_by: "alice-session", current_who: ""});
    const o = {now: 1796000700, account: (id) => "name-of-" + id, withPlaybook: true, open: (id) => opened.push(["run", id]), openPlaybook: (n) => opened.push(["pb", n])};
    const view = lib.RunsView(h, [RUN, second], o);
    assert.strictEqual(view.type, "table");
    const heads = []; walk(view, (n) => { if (n && n.type === "th") heads.push(texts(n).join("")); });
    assert.deepStrictEqual(heads, ["Status", "Run", "Started by", "Steps", "Actions"]);
    const all = texts(view).join("|");
    for (const want of ["#012345: delivery", "#fedcba: other", "waiting on bob", "running", "v2", "waits for bob", "held by alice-session", "name-of-u1", "Step: 2"]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    const rows = []; walk(view, (n) => { if (n && n.type === "tbody") rows.push(n); });
    assert.strictEqual(rows.length, 2, "one body for each run");
    // the run's own link is the title; there is no other control than the two titles
    const buttons = [];
    walk(view, (n) => { if (n && n.type === "button") buttons.push(n); });
    assert.deepStrictEqual(buttons.map((b) => texts(b).join("")), ["#012345: delivery", "#fedcba: other"]);
    buttons.forEach((b) => b.props.onClick());
    assert.deepStrictEqual(opened, [["run", "0123456789abcdef"], ["run", "fedcba9876543210"]]);
    assert.ok(!all.includes("0123456789abcdef"), "the raw id is not drawn in the list");
    assert.ok(texts(lib.RunsView(h, [], {})).join("").includes("No run has been mirrored"));
    assert.ok(texts(lib.RunsView(h, null, {})).join("").includes("No run has been mirrored"));
});
const DETAIL = Object.assign({}, RUN, {state: "failed", steps: [
    {num: "1", what: "build", who: "alice", mark: "done", by: "alice-session", at: 1796000010, why: "built ok"},
    {num: "2", what: "ship it", who: "bob", mark: "stop", by: "bob-session", at: 1796000020, why: "failed → recovery x: red", round: 1}],
    timeline: [{seq: 0, ev: "start", step: "1", by: "alice-session", at: 1796000000, sent_by: "u7", label: "step 1 started by alice-session"},
        {seq: 1, ev: "done", step: "1", by: "alice-session", at: 1796000400, text: "tests are green", label: "step 1 done by alice-session"},
        {seq: 2, ev: "a-newer-word", step: "1", by: "x", at: 1796000500, label: "a-newer-word"}]});

test("a run page shows the pipeline of its steps, the log of the step in view, and the timeline folded", () => {
    const back = [];
    const view = lib.RunPageView(h, DETAIL, {account: (id) => "name-of-" + id, nav: (rel) => back.push(rel), href: (rel) => "/plug/ai-playbooks/" + rel});
    const all = texts(view).join("|");
    for (const want of ["delivery", " · run 012345 ", "name-of-u1", "version 2", "failed", "Pipeline", "build", "ship it", "stopped", "done", "marked by bob-session", lib.when(1796000020),
        "failed → recovery x: red", "fix rounds 1", "All events (3), newest first", "start", "Journal of this step",
        "sent by name-of-u7", "a-newer-word", "tests are green", lib.when(1796000400)]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    // the boxes of the pipeline are real links that put the step in the address
    const boxes = []; walk(view, (n) => { if (n && n.type === "a" && n.props.className && n.props.className.includes("aipb-job")) boxes.push(n); });
    assert.deepStrictEqual(boxes.map((b) => b.props.href), ["/plug/ai-playbooks/run/0123456789abcdef?step=1", "/plug/ai-playbooks/run/0123456789abcdef?step=2"]);
    const links = [];
    walk(view, (n) => { if (n && n.type === "button" && !("aria-pressed" in n.props)) links.push(n); });   // the chips of the timeline filter are no control that acts
    assert.strictEqual(links.length, 0);   // no control at all: the way around is made of links
    const crumb = []; walk(view, (n) => { if (n && n.type === "a" && texts(n).join("") === "delivery") crumb.push(n); });
    assert.ok(crumb.length >= 1);
    crumb[0].props.onClick({button: 0, preventDefault() {}});
    assert.deepStrictEqual(back, ["delivery"]);
    const events = all.indexOf("All events");
    assert.ok(all.indexOf("start", events) > all.indexOf("done", events), "newest first");
    assert.ok(all.includes("a mirror of the journal"));
});

test("a run with no agreement on the server says that its marks count for nothing; one with no steps says why", () => {
    const o = {account: (id) => id, openPlaybook() {}};
    assert.ok(texts(lib.RunPageView(h, Object.assign({}, DETAIL, {status: "draft"}), o)).join("|").includes("no mark below counts"));
    assert.ok(texts(lib.RunPageView(h, Object.assign({}, DETAIL, {status: "changed"}), o)).join("|").includes("changed after it was agreed"));
    assert.strictEqual(texts(lib.RunPageView(h, DETAIL, o)).join("|").includes("no mark below counts"), false);
    assert.ok(texts(lib.RunPageView(h, Object.assign({}, DETAIL, {steps: [], timeline: []}), o)).join("|").includes("could not be read"));
    assert.ok(!texts(lib.RunPageView(h, Object.assign({}, DETAIL, {steps: [], timeline: []}), o)).join("|").includes("Journal of this step"), "no step, no log");
    assert.ok(texts(lib.RunPageView(h, Object.assign({}, DETAIL, {steps: null, timeline: null}), o)).join("|").includes("No event yet"));
});

test("a run page puts every server text in as a child and builds no markup and no handler from it", () => {
    const evil = Object.assign({}, DETAIL, {playbook: PAYLOAD, id: PAYLOAD, state: PAYLOAD, current_what: PAYLOAD, current_who: PAYLOAD, started_by: PAYLOAD,
        steps: [{num: PAYLOAD, what: PAYLOAD, who: PAYLOAD, mark: PAYLOAD, by: PAYLOAD, why: PAYLOAD}],
        timeline: [{seq: 1, ev: PAYLOAD, step: PAYLOAD, by: PAYLOAD, as: PAYLOAD, text: PAYLOAD, label: PAYLOAD, at: PAYLOAD, plugin: true}]});
    for (const view of [lib.RunPageView(h, evil, {account: (id) => id, openPlaybook() {}}),
        lib.RunsView(h, [evil], {withPlaybook: true, open() {}, openPlaybook() {}})]) {
        const names = propNames(view);
        assert.ok(!names.includes("dangerouslySetInnerHTML"));
        assert.ok(names.every((n) => ["style", "key", "className", "tabIndex", "onClick", "onToggle", "title", "aria-hidden", "aria-label", "aria-current", "aria-pressed", "disabled", "id", "role", "href", "target", "rel", "scope", "open"].includes(n)), names.join());
        assert.ok(texts(view).some((t) => t.includes(PAYLOAD)));   // shown as text
    }
});

// ── slice 2: Start only asks ────────────────────────────────────────────────────────────────────────────────────────────────

test("the values a person types are NAME=value lines, and a line that is not one is named", () => {
    assert.deepStrictEqual(lib.parseValuesText("HOST=host-a\n# a note\n\n  TAG = v2 \r\nEMPTY="), {values: {HOST: "host-a", TAG: "v2", EMPTY: ""}, error: ""});
    assert.deepStrictEqual(lib.parseValuesText(""), {values: {}, error: ""});
    assert.deepStrictEqual(lib.parseValuesText("A=b=c").values, {A: "b=c"});
    for (const bad of ["host=a", "NOEQUALS", "=x", "A B=c", "1A=b"]) assert.ok(lib.parseValuesText(bad).error.includes("is not NAME=value"), bad);
    assert.strictEqual(lib.parseValuesText("A=1\nA=2").error, "A is given twice");
});

test("the post helper sends the session, the marker header, the CSRF token and a JSON body, and no Authorization", async () => {
    const calls = [];
    const fake = (url, init) => { calls.push([url, init]); return Promise.resolve({ok: true, status: 201, json: () => Promise.resolve({run: "r1"})}); };
    const post = lib.makePost(fake, "/plugins/ai-playbooks/api/v1", () => "tok");
    assert.deepStrictEqual(await post("/playbooks/x/runs", {values: {A: "1"}}), {run: "r1"});
    const [url, init] = calls[0];
    assert.strictEqual(url, "/plugins/ai-playbooks/api/v1/playbooks/x/runs");
    assert.strictEqual(init.method, "POST");
    assert.strictEqual(init.credentials, "same-origin");
    assert.deepStrictEqual(Object.keys(init.headers).sort(), ["Content-Type", "X-CSRF-Token", "X-Requested-With"]);
    assert.strictEqual(init.headers["X-CSRF-Token"], "tok");
    assert.deepStrictEqual(JSON.parse(init.body), {values: {A: "1"}});
    const refused = lib.makePost(() => Promise.resolve({ok: false, status: 409, json: () => Promise.resolve({error: "out of bounds: HOST=host-c"})}), "", () => "");
    await assert.rejects(refused("/x", {}), /out of bounds: HOST=host-c/);
    const noBody = lib.makePost(() => Promise.resolve({ok: false, status: 502, json: () => Promise.reject(new Error("x"))}), "", () => "");
    await assert.rejects(noBody("/x", {}), /HTTP 502/);
});

test("the Start box asks and decides nothing: one button, the values only for a concept with a block, the answer with the way to the run", () => {
    const calls = [];
    const o = {onText: (t) => calls.push(["text", t]), onThread: (t) => calls.push(["thread", t]), onStart: () => calls.push(["start"]), open: (id) => calls.push(["open", id])};
    const plain = lib.StartView(h, {hasBlock: false, text: "", thread: "post-id", busy: false}, o);
    const buttons = [];
    walk(plain, (n) => { if (n && n.type === "button") buttons.push(n); });
    assert.strictEqual(buttons.length, 1);
    assert.deepStrictEqual(texts(buttons[0]), ["Start"]);
    buttons[0].props.onClick();
    assert.deepStrictEqual(calls, [["start"]]);
    let area = false, field = null;
    walk(plain, (n) => { if (n && n.type === "textarea") area = true; if (n && n.type === "input") field = n; });
    assert.strictEqual(area, false, "no values form for a plan with no autorun block: Start runs the agreed run as it is");
    assert.ok(field, "the thread field is there for every run");
    assert.strictEqual(field.props.value, "post-id");
    field.props.onChange({target: {value: "abcdefghijklmnopqrstuvwxyz"}});
    assert.deepStrictEqual(calls[calls.length - 1], ["thread", "abcdefghijklmnopqrstuvwxyz"]);
    assert.ok(texts(plain).join("|").includes("Start only asks"));
    assert.ok(texts(plain).join("|").includes("Nothing starts from this page"));
    assert.ok(texts(plain).join("|").includes("Thread"));
    // a concept with a block: the values go in a textarea, which the server checks against the bounds again
    const withBlock = lib.StartView(h, {hasBlock: true, text: "HOST=host-a", thread: "", busy: true, error: "out of bounds: HOST=host-c is not in (host-a, host-b)",
        result: {run: "run-0123456789ab", message: "waiting for go; the first actor is told at go"}}, o);
    let ta = null, start = null, link = null;
    walk(withBlock, (n) => { if (n && n.type === "textarea") ta = n; if (n && n.type === "button" && n.props.onClick !== o.onStart) link = n; if (n && n.type === "button" && n.props.onClick === o.onStart) start = n; });
    assert.strictEqual(ta.props.value, "HOST=host-a");
    ta.props.onChange({target: {value: "HOST=host-b"}});
    assert.strictEqual(start.props.disabled, true);
    assert.deepStrictEqual(texts(start), ["asking…"]);
    const all = texts(withBlock).join("|");
    assert.ok(all.includes("out of bounds: HOST=host-c") && all.includes("waiting for go; the first actor is told at go"));
    link.props.onClick();
    assert.deepStrictEqual(calls.slice(-2), [["text", "HOST=host-b"], ["open", "run-0123456789ab"]]);
    // the server's words go in as children, never as markup or a handler
    const evil = lib.StartView(h, {hasBlock: true, text: PAYLOAD, thread: PAYLOAD, error: PAYLOAD, result: {run: PAYLOAD, message: PAYLOAD}}, o);
    assert.ok(propNames(evil).every((n) => ["style", "key", "onClick", "onChange", "disabled", "value", "rows", "type", "placeholder", "aria-label"].includes(n)), propNames(evil).join());
    assert.ok(texts(evil).some((t) => t.includes(PAYLOAD)));
});

test("threadIdOf takes a post id or the link to the post and nothing else", () => {
    const id = "abcdefghijklmnopqrstuvwxyz";
    assert.strictEqual(lib.threadIdOf(id), id);
    assert.strictEqual(lib.threadIdOf("starter1"), "starter1");
    assert.strictEqual(lib.threadIdOf("  " + id + "\n"), id);
    assert.strictEqual(lib.threadIdOf("https://chat.example.test/deploy/pl/" + id), id);
    assert.strictEqual(lib.threadIdOf("https://chat.example.test/deploy/pl/" + id + "?focus=true#note"), id);
    assert.strictEqual(lib.threadIdOf("https://chat.example.test/_redirect/pl/" + id), id);
    assert.strictEqual(lib.threadIdOf("/deploy/pl/" + id + "/"), id);
    for (const bad of ["", "   ", "not a post id", "https://chat.example.test/deploy/channels/window", "https://chat.example.test/deploy/pl/",
        "https://chat.example.test/deploy/pl/" + "a".repeat(65), "abc\x01def"]) {
        assert.strictEqual(lib.threadIdOf(bad), "", String(bad));
    }
});

test("the run form sends the values and the thread, and sends nothing without a thread", () => {
    const id = "abcdefghijklmnopqrstuvwxyz";
    assert.deepStrictEqual(lib.runRequestBody("HOST=host-a", id), {body: {values: {HOST: "host-a"}, thread: id}, error: ""});
    assert.deepStrictEqual(lib.runRequestBody("HOST=host-a\nTAG=v2", "https://chat.example.test/deploy/pl/" + id + "?focus=true").body,
        {values: {HOST: "host-a", TAG: "v2"}, thread: id});
    for (const bad of ["", "   ", "https://chat.example.test/deploy/channels/window"]) {
        const r = lib.runRequestBody("HOST=host-a", bad);
        assert.strictEqual(r.body, null, String(bad));
        assert.ok(r.error.includes("needs a thread"), r.error);
    }
    const badValues = lib.runRequestBody("host=a", id);
    assert.strictEqual(badValues.body, null);
    assert.ok(badValues.error.includes("is not NAME=value"));
});

test("a run that waits is drawn with its state, and a queued one with its place for the lock", () => {
    const queued = Object.assign({}, RUN, {state: "queued", lock: "prod", queue_position: 2, queue_length: 3, authority: "plugin"});
    assert.strictEqual(lib.runRow(queued).state, "queued");
    assert.strictEqual(lib.runRow(queued).queue, "position 2 of 3 for prod");
    assert.strictEqual(lib.runRow(Object.assign({}, RUN, {state: "requested"})).state, "requested");
    assert.strictEqual(lib.runRow(Object.assign({}, RUN, {state: "declined"})).state, "declined");
    assert.strictEqual(lib.runRow(RUN).queue, "");
    const list = texts(lib.RunsView(h, [queued], {withPlaybook: false, open() {}, openPlaybook() {}})).join("|");
    assert.ok(list.includes("position 2 of 3 for prod") && list.includes("queued"));
    const page = texts(lib.RunPageView(h, Object.assign({}, DETAIL, queued, {steps: [], timeline: []}), {account: (id) => id, openPlaybook() {}})).join("|");
    assert.ok(page.includes("position 2 of 3 for prod"));
    assert.ok(page.includes("kept by the plugin") && !page.includes("a mirror of the journal"), "a plugin run is not a mirror");
});

test("a run that stands is drawn in the warning colour with its own word, and its stood time is said", () => {
    const stood = Object.assign({}, RUN, {state: "stood", authority: "plugin", stood_at: 1796000600, stood_total: 300});
    assert.strictEqual(lib.runRow(stood).state, "stood");
    assert.strictEqual(lib.runRow(stood).bad, true);
    const row = lib.runRow(stood);
    assert.strictEqual(row.stood, "stands since " + lib.when(1796000600));
    assert.strictEqual(lib.runRow(RUN).stood, "");
    const list = texts(lib.RunsView(h, [stood], {withPlaybook: false, open() {}, openPlaybook() {}})).join("|");
    assert.ok(list.includes("stood: needs a decision") && list.includes("stands since "), list);
    const page = texts(lib.RunPageView(h, Object.assign({}, DETAIL, stood, {steps: [], timeline: []}), {account: (id) => id, openPlaybook() {}})).join("|");
    assert.ok(page.includes("stands since ") && page.includes("a card in the thread"), page);
});

test("the clocks that stalled are said on the page, and clocks that run are not", () => {
    assert.strictEqual(lib.ClocksView(h, null), null);
    assert.strictEqual(lib.ClocksView(h, {stalled: false, last_tick: 1796000000}), null);
    const never = texts(lib.ClocksView(h, {stalled: true, last_tick: 0})).join("");
    assert.ok(never.includes("clocks stalled") && never.includes("never ticked"), never);
    const old = texts(lib.ClocksView(h, {stalled: true, last_tick: 1796000000})).join("");
    assert.ok(old.includes("clocks stalled") && old.includes("last tick " + lib.when(1796000000)), old);
    assert.ok(old.includes("reminders"), "it says what stops: " + old);
    const hostile = texts(lib.ClocksView(h, {stalled: true, last_tick: "<img src=x>"})).join("");
    assert.ok(!hostile.includes("<img"), hostile);
});

test("the clocks are a quiet health line: ok with the age of the tick, a warning when it is late", () => {
    const t0 = 1796000000;
    assert.strictEqual(lib.ClocksLine(h, null, t0), null);
    assert.strictEqual(lib.ClocksLine(h, {stalled: true, last_tick: 0}, t0), null);
    const ok = lib.ClocksLine(h, {stalled: false, last_tick: t0, tick_seconds: 10}, t0 + 5);
    assert.strictEqual(texts(ok).join(""), "clocks ok, ticked 5 s ago");
    assert.strictEqual(ok.props.style, lib.S.faint, "quiet, not the warning colour");
    assert.strictEqual(ok.props.title, "last tick " + lib.when(t0), "the exact time is on hover");
    assert.strictEqual(texts(lib.ClocksLine(h, {stalled: false, last_tick: t0, tick_seconds: 10}, t0 + 30)).join(""), "clocks ok, ticked 30 s ago");
    // beyond three ticks it is a warning, even when the server has not called it stalled yet
    const late = lib.ClocksLine(h, {stalled: false, last_tick: t0, tick_seconds: 10}, t0 + 31);
    assert.strictEqual(late.props.style, lib.S.warn);
    assert.ok(texts(late).join("").includes("clocks late: last tick 31 s ago"), texts(late).join(""));
    assert.strictEqual(lib.ClocksLine(h, {stalled: true, last_tick: t0}, t0 + 1).props.style, lib.S.warn);
    assert.ok(texts(lib.ClocksLine(h, {stalled: false, last_tick: t0 + 3 * 3600}, t0 + 3 * 3600 + 400)).join("").includes("6 min ago"));
    assert.ok(!texts(lib.ClocksLine(h, {stalled: false, last_tick: "<b>x</b>"}, t0) || "").join("").includes("<b>"));
});

test("a pasted link opens the page at once: a playbook and a run, cold, on a site with a path of its own, with or without the closing slash", () => {
    const path = require.resolve("../webapp/main.js");
    delete require.cache[path];
    let got = null;
    // a page loaded from the address, not reached by a click: no history object of the app yet, nothing has navigated
    globalThis.window = {React: {createElement: h, useState: (v) => [v, () => {}], useEffect: (fn) => { fn(); }},
        addEventListener: () => {}, removeEventListener: () => {}, registerPlugin: (id, plugin) => { got = {id, plugin}; }};
    try { require(path); } finally { delete require.cache[path]; }
    let page = null;
    got.plugin.initialize({registerCustomRoute: (route, c) => { page = c; }, registerChannelHeaderButtonAction: () => {}}, {subscribe: () => {}});
    const open = (pathname) => { globalThis.location = {pathname}; const el = page(); return [el.props.key, el.props.name || el.props.id]; };
    try {
        for (const prefix of ["", "/chat", "/a/b"]) {
            assert.deepStrictEqual(open(prefix + "/plug/ai-playbooks/roll"), ["roll", "roll"], prefix);
            assert.deepStrictEqual(open(prefix + "/plug/ai-playbooks/roll/"), ["roll", "roll"], prefix);
            assert.deepStrictEqual(open(prefix + "/plug/ai-playbooks/run/run-0123456789ab"), ["run:run-0123456789ab", "run-0123456789ab"], prefix);
            assert.deepStrictEqual(open(prefix + "/plug/ai-playbooks/run/run-0123456789ab/"), ["run:run-0123456789ab", "run-0123456789ab"], prefix);
        }
        assert.strictEqual(open("/plug/ai-playbooks/a%20b")[0], "none");   // a name the builders escape is not a name the plugin holds
        assert.strictEqual(open("/plug/ai-playbooks/run/run%2F1")[0], "none");
    } finally { delete globalThis.location; delete globalThis.window; }
});

// ── slice 4: what waits for whom ────────────────────────────────────────────────────────────────────────────────────────────

const NOW = 1796000000 + 3 * 3600;
const WAITS = [
    Object.assign({}, RUN, {id: "run-aaaaaaaaaaaa", state: "requested", expects: "go", expects_since: 1796000000, current_step: ""}),
    Object.assign({}, RUN, {id: "run-bbbbbbbbbbbb", playbook: "other", state: "running", expects: "step", expects_step: "0100-pre", expects_since: NOW - 120, current_what: "Roll staging"}),
    Object.assign({}, RUN, {id: "run-cccccccccccc", state: "stood", expects: "card", expects_since: NOW - 7200, stood_at: NOW - 7200})];

test("the list that waits for you says what is expected and for how long, and has no button that decides", () => {
    const opened = [];
    const view = lib.WaitsView(h, WAITS, {now: NOW, open: (id) => opened.push(["run", id]), openPlaybook: (n) => opened.push(["pb", n])});
    const all = texts(view).join("|");
    for (const want of ["press the go", "decide what to do with the run that stands", "take step 0100-pre: Roll staging", "waiting 3 h ago", "waiting 2 h ago", "waiting 2 min ago", "other", "You: ", "waiting on bob", "stood: needs a decision"]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    const titles = [];
    walk(view, (n) => { if (n && n.type === "span" && n.props.title) titles.push(n.props.title); });
    assert.ok(titles.includes(lib.when(1796000000)), "the exact time is on hover: " + titles.join());
    const buttons = [];
    walk(view, (n) => { if (n && n.type === "button") buttons.push(n); });
    assert.strictEqual(buttons.length, 6, "a link to the playbook and one to the run, for each row: no Go, Agree or Done here");
    assert.ok(buttons.every((b) => Object.keys(b.props).every((k) => ["style", "onClick"].includes(k))));
    buttons.forEach((b) => b.props.onClick());
    assert.deepStrictEqual(opened.filter((x) => x[0] === "run").map((x) => x[1]), ["run-aaaaaaaaaaaa", "run-bbbbbbbbbbbb", "run-cccccccccccc"]);
    const empty = texts(lib.WaitsView(h, [], {now: NOW})).join("");
    assert.ok(empty.includes("Nothing waits for you") && empty.includes("you are the actor or an approver"), "one calm line that says what would appear: " + empty);
    assert.ok(texts(lib.WaitsView(h, null, {now: NOW})).join("").includes("Nothing waits for you"));
    // an expectation the page does not know is said as unknown, never as the server's own word
    assert.ok(texts(lib.WaitsView(h, [Object.assign({}, WAITS[0], {expects: PAYLOAD})], {now: NOW})).join("|").includes("something is expected of you"));
    const evil = lib.WaitsView(h, [Object.assign({}, WAITS[1], {playbook: PAYLOAD, id: PAYLOAD, expects_step: PAYLOAD, current_what: PAYLOAD, expects_since: PAYLOAD})], {now: NOW, open() {}, openPlaybook() {}});
    assert.ok(propNames(evil).every((n) => ["style", "key", "onClick", "title", "aria-hidden"].includes(n)), propNames(evil).join());
});

test("the runs are grouped by playbook only when the address asks for it, nothing is folded away, and a group's heading is the playbook's link", () => {
    const runs = [Object.assign({}, RUN, {id: "run-aaaaaaaaaaaa", playbook: "delivery", state: "stood", started_at: NOW - 600, last_at: NOW - 600}),
        Object.assign({}, RUN, {id: "run-bbbbbbbbbbbb", playbook: "other", state: "queued", lock: "prod", queue_position: 2, queue_length: 3, started_at: NOW - 7200, last_at: NOW - 7200}),
        Object.assign({}, RUN, {id: "run-cccccccccccc", playbook: "delivery", state: "done", started_at: NOW - 3 * 86400, last_at: NOW - 3 * 86400}),
        Object.assign({}, RUN, {id: "run-dddddddddddd", playbook: "sorted", category: "ops/rollout", state: "running", started_at: NOW - 30, last_at: NOW - 30})];
    const pbs = [];
    const view = lib.GroupedRunsView(h, runs, {now: NOW, open() {}, openPlaybook: (n) => pbs.push(n)});
    const all = texts(view).join("|");
    assert.deepStrictEqual(lib.runGroups(runs).map((g) => [g.name, g.runs.map((r) => r.id)]),
        [["delivery", ["run-aaaaaaaaaaaa", "run-cccccccccccc"]], ["other", ["run-bbbbbbbbbbbb"]], ["sorted", ["run-dddddddddddd"]]]);
    for (const want of ["delivery", "other", "sorted", "stood: needs a decision", "position 2 of 3 for prod", "done", "10 min ago", "2 h ago", "3 d ago", "just now", "2 on this page"]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    let folds = 0; walk(view, (n) => { if (n && n.type === "details") folds++; });
    assert.strictEqual(folds, 0, "a finished run is not folded away");
    assert.ok(all.includes("#cccccc: delivery"));
    const heads = [];
    walk(view, (n) => { if (n && n.type === "button" && n.props.style === lib.S.link && ["delivery", "other", "sorted"].includes(texts(n).join(""))) heads.push(n); });
    heads.forEach((b) => b.props.onClick());
    assert.deepStrictEqual(pbs, ["delivery", "other", "sorted"]);
    assert.ok(texts(lib.GroupedRunsView(h, [], {now: NOW})).join("").includes("No run has been mirrored"));
    assert.deepStrictEqual(lib.runGroups(null), []);
});
test("the page of a run draws the one new button, Ping, only for who may press it, and it asks and decides nothing", () => {
    const base = Object.assign({}, DETAIL, {authority: "plugin", state: "running", current_step: "2", may_ping: true});
    const calls = [];
    const o = (extra) => Object.assign({account: (id) => id, openPlaybook() {}, onPing: (step) => calls.push(step), ping: {}}, extra);
    const buttons = (view) => { const out = []; walk(view, (n) => { if (n && n.type === "button" && !("aria-pressed" in n.props)) out.push(n); }); return out; };
    const view = lib.RunPageView(h, base, o());
    const ping = buttons(view).filter((b) => texts(b).join("") === "Ping");
    assert.strictEqual(ping.length, 1);
    assert.strictEqual(buttons(view).length, 1, "Ping: nothing else");
    ping[0].props.onClick();
    assert.deepStrictEqual(calls, ["2"]);
    assert.ok(texts(view).join("|").includes("one mention of who waits"));
    // nobody may ping: no button; and not before the plugin gives the answer
    assert.strictEqual(buttons(lib.RunPageView(h, Object.assign({}, base, {may_ping: false}), o())).length, 0);
    assert.strictEqual(buttons(lib.RunPageView(h, Object.assign({}, base, {may_ping: "yes"}), o())).length, 0, "only a true is a yes");
    assert.strictEqual(buttons(lib.RunPageView(h, base, o({onPing: null}))).length, 0);
    // while it asks the button waits; the answer and the refusal are said
    const busy = buttons(lib.RunPageView(h, base, o({ping: {busy: true}}))).find((b) => texts(b).join("") === "pinging…");
    assert.strictEqual(busy.props.disabled, true);
    assert.ok(texts(lib.RunPageView(h, base, o({ping: {result: "thread"}}))).join("|").includes("Pinged: the mention is in the thread of the run."));
    const refused = lib.RunPageView(h, base, o({ping: {error: "you pinged step 2 of this run 1 minute ago: wait 9 minutes"}}));
    assert.ok(texts(refused).join("|").includes("wait 9 minutes"));
    // the server's words are children
    const evil = lib.RunPageView(h, base, o({ping: {error: PAYLOAD}}));
    assert.ok(propNames(evil).every((n) => ["style", "key", "className", "tabIndex", "onClick", "onToggle", "open", "disabled", "title", "aria-hidden", "aria-label", "aria-current", "aria-pressed", "disabled", "id", "role", "href", "target", "rel", "scope"].includes(n)), propNames(evil).join());
    assert.ok(texts(evil).some((t) => t.includes(PAYLOAD)));
    // a plugin run's page says what its one button does
    assert.ok(texts(view).join("|").includes("Ping only asks"));
});

test("an event of the plugin's own is told from a mark on the page of a run", () => {
    const view = lib.RunPageView(h, Object.assign({}, DETAIL, {timeline: TL}), {account: (id) => id, openPlaybook() {}});
    const all = texts(view).join("|");
    assert.strictEqual((all.match(/plugin/g) || []).length >= 3, true);
    const tags = [];
    walk(view, (n) => { if (n && n.type === "span" && n.children.join("") === "plugin") tags.push(n); });
    assert.strictEqual(tags.length, 3, "the three events of the plugin carry the word, the two marks do not");
    assert.ok(all.indexOf("pinged by carol") < all.indexOf("go pressed by carol") && all.indexOf("go pressed by carol") < all.indexOf("requested by alice"), "newest first");
});

test("a playbook named like a property of an object is a group of its own", () => {
    for (const name of ["constructor", "toString", "valueOf", "__proto__", "hasOwnProperty"]) {
        const g = lib.runGroups([{id: "a", playbook: "deploy"}, {id: "b", playbook: name}, {id: "c", playbook: name}]);
        assert.deepStrictEqual(g.map((x) => [x.name, x.runs.map((r) => r.id)]), [["deploy", ["a"]], [name, ["b", "c"]]], name);
    }
    assert.ok(texts(lib.GroupedRunsView(h, [{id: "run-aaaaaaaaaaaa", playbook: "constructor"}], {now: 1, open() {}, openPlaybook() {}})).join("|").includes("constructor"));
});

// ── playbooks from git: the groups of the list and the status of the import ────────────────────────────────────────────

test("categoryGroups puts each playbook in the group of its folder and the shared ones in the group with no name, first", () => {
    const g = lib.categoryGroups([
        {name: "b", category: "ops/rollout"}, {name: "a", category: "ops/rollout"}, {name: "shared"}, {name: "c", category: "deep/x"}, null, "junk"]);
    assert.deepStrictEqual(g.map((x) => [x.category, x.items.map((p) => p.name)]), [["", ["shared"]], ["deep/x", ["c"]], ["ops/rollout", ["b", "a"]]]);
    assert.deepStrictEqual(lib.categoryGroups(undefined), []);
    assert.deepStrictEqual(lib.categoryGroups({}), []);
});

const SRC = {configured: true, kind: "github", repo: "acme/tools", ref: "main", root: "ops", token_set: true, hook_secret_set: true, can_reimport: false};

test("SourceView says nothing while no source is set, and says why while the setting is wrong", () => {
    assert.strictEqual(lib.SourceView(h, undefined, {}), null);
    assert.strictEqual(lib.SourceView(h, {configured: false}, {}), null);
    const bad = lib.SourceView(h, {configured: false, config_error: "the plugin setting SourceRepo is not a repository path"}, {});
    assert.ok(texts(bad).join(" ").includes("SourceRepo"));
});

test("SourceView tells the state of the import: imported, failed with its reason and the next look, held, and what was not taken", () => {
    const ok = texts(lib.SourceView(h, Object.assign({}, SRC, {status: "ok", last_sha: "0123456789abcdef0123", ok_at: 1800000000}), {})).join(" ");
    assert.ok(ok.includes("github acme/tools @ main") && ok.includes("folder ops") && ok.includes("Commit 0123456789ab imported"));
    const failed = lib.SourceView(h, Object.assign({}, SRC, {status: "failed", error: "the repository answered 401 (head of main): Bad credentials", at: 1800000000, fails: 3, next_at: 1800003600}), {});
    const ft = texts(failed).join(" ");
    assert.ok(ft.includes("failed") && ft.includes("3 times in a row") && ft.includes("401") && ft.includes("stored copies") && ft.includes("next look"), ft);
    const held = texts(lib.SourceView(h, Object.assign({}, SRC, {status: "held", error: "history rewound: the ref is at abc"}), {})).join(" ");
    assert.ok(held.includes("history rewound"));
    const rest = texts(lib.SourceView(h, Object.assign({}, SRC, {status: "ok", problems: ["ops/a: not a plan"], gone: ["old-one", "older"]}), {})).join(" ");
    assert.ok(rest.includes("Not taken: ops/a: not a plan") && rest.includes("old-one, older") && rest.includes("no new runs"));
    assert.ok(texts(lib.SourceView(h, SRC, {})).join(" ").includes("Nothing has been imported yet"));
});

test("SourceView offers the re-import to an administrator, of a held import only, and shows no secret", () => {
    const held = Object.assign({}, SRC, {status: "held", error: "history rewound", can_reimport: true});
    let clicked = 0;
    const buttons = [];
    walk(lib.SourceView(h, held, {onReimport: () => clicked++}), (n) => { if (n && n.type === "button") buttons.push(n); });
    assert.strictEqual(buttons.length, 1);
    buttons[0].props.onClick();
    assert.strictEqual(clicked, 1);
    for (const s of [Object.assign({}, held, {can_reimport: false}), Object.assign({}, held, {status: "ok"})]) {
        const none = [];
        walk(lib.SourceView(h, s, {onReimport: () => {}}), (n) => { if (n && n.type === "button") none.push(n); });
        assert.strictEqual(none.length, 0);
    }
    const all = JSON.stringify(lib.SourceView(h, Object.assign({}, held, {token: "tok-SECRET"}), {}));
    assert.ok(!all.includes("tok-SECRET"), "only the fields the view reads are shown");
});

test("SourceView shows what the server says as text, never as markup", () => {
    const v = lib.SourceView(h, Object.assign({}, SRC, {status: "failed", error: PAYLOAD, problems: [PAYLOAD], gone: [PAYLOAD], at: 1, next_at: 2}), {});
    assert.ok(!propNames(v).includes("dangerouslySetInnerHTML"));
    assert.ok(texts(v).join(" ").includes(PAYLOAD));
});

// ── the ui pass: words, local time, badges, the address as state, pages, search ───────────────────────────────────

test("localTime is the viewer's clock, not UTC, and says nothing for a time that is not one", () => {
    const t = 1796000000;   // 2026-11-30 00:53 UTC
    assert.strictEqual(lib.localTime(t, "UTC"), "2026-11-30 00:53");
    assert.strictEqual(lib.localTime(t, "Europe/Moscow"), "2026-11-30 03:53");
    assert.strictEqual(lib.localTime(t, "America/New_York"), "2026-11-29 19:53");
    assert.strictEqual(lib.localTime(0, "UTC"), "");
    assert.strictEqual(lib.localTime("<b>", "UTC"), "");
    assert.ok(!lib.localTime(t, "UTC").includes("UTC"), "no zone word: it is the viewer's own time");
});

test("agoWords is a phrase for a line of text, the exact time stays on hover", () => {
    const now = 1796100000;
    assert.strictEqual(lib.agoWords(now - 34 * 60, now), "34 min ago");
    assert.strictEqual(lib.agoWords(now - 20, now), "just now");
    assert.strictEqual(lib.agoWords(now - 20, now, true), "20 s ago");
    assert.strictEqual(lib.agoWords(now - 3 * 3600, now), "3 h ago");
    assert.strictEqual(lib.agoWords(now - 3 * 86400, now), "3 d ago");
    assert.strictEqual(lib.agoWords(0, now), "");
    assert.strictEqual(lib.agoWords(now + 60, now), "");
    const span = lib.Time(h, now - 34 * 60, now, "waiting ");
    assert.deepStrictEqual([texts(span).join(""), span.props.title], ["waiting 34 min ago", lib.when(now - 34 * 60)]);
    assert.strictEqual(texts(lib.Time(h, now - 60, undefined)).join(""), lib.when(now - 60), "no clock given: the exact time");
    assert.strictEqual(lib.Time(h, 0, now), null);
});

test("stepLabel says the step's id once and the meaning after it", () => {
    assert.deepStrictEqual(lib.stepLabel("0100-first", "0100-first: open the page"), {id: "0100-first", text: "open the page"});
    assert.deepStrictEqual(lib.stepLabel("0100-first", "open the page"), {id: "0100-first", text: "open the page"});
    assert.deepStrictEqual(lib.stepLabel("2", "2 — ship it"), {id: "2", text: "ship it"});
    assert.deepStrictEqual(lib.stepLabel("2", "ship it"), {id: "2", text: "ship it"});
    assert.deepStrictEqual(lib.stepLabel("3", "3"), {id: "3", text: ""});
    assert.deepStrictEqual(lib.stepLabel("", "x"), {id: "", text: "x"});
    assert.deepStrictEqual(lib.stepLabel(undefined, null), {id: "", text: ""});
    // a step id that is only the start of another word is not cut
    assert.strictEqual(lib.stepLabel("1", "10 hosts").text, "10 hosts");
    const row = lib.runRow({id: "run-4589978166e80297", playbook: "p", state: "running", current_step: "0100-first", current_what: "0100-first: open the page", current_who: "ai-playbooks"});
    assert.strictEqual(row.step, "step 0100-first: open the page", "the id is not said twice");
    assert.strictEqual(row.short, "458997");
    assert.strictEqual(lib.shortId("run-demo-0046"), "demo-0046", "a readable id stays whole, so two runs differ");
    assert.strictEqual(lib.shortId("0123456789abcdef"), "012345");
});

test("a status badge has its own tone, its glyph and always the word", () => {
    const b = (r) => lib.badgeOf(r);
    assert.deepStrictEqual(b({state: "running", current_by: "alice-session"}), {word: "running", tone: "info", glyph: "▶"});
    assert.deepStrictEqual(b({state: "running", current_who: "bob"}), {word: "waiting on bob", tone: "wait", glyph: "⏳"});
    assert.deepStrictEqual(b({state: "requested"}), {word: "waiting for go", tone: "wait", glyph: "⏳"});
    assert.deepStrictEqual(b({state: "done"}), {word: "done", tone: "ok", glyph: "✓"});
    assert.deepStrictEqual(b({state: "failed"}), {word: "failed", tone: "bad", glyph: "✕"});
    assert.deepStrictEqual(b({state: "stopped"}), {word: "stopped", tone: "bad", glyph: "■"});
    assert.strictEqual(b({state: "stood"}).tone, "bad");
    assert.strictEqual(b({state: "queued"}).tone, "wait");
    assert.strictEqual(b({state: "declined"}).tone, "neutral");
    assert.strictEqual(b({state: PAYLOAD}).word, "unknown");
    // drawn: the word is a text child in the theme's own text colour, over a tinted background; the tones differ
    const view = lib.Badge(h, b({state: "failed"}));
    assert.ok(texts(view).join("").includes("failed"));
    assert.strictEqual(lib.S.badge("bad").color, "var(--text)");
    assert.ok(lib.S.badge("bad").background.includes("var(--bg)"));
    assert.strictEqual(new Set(["ok", "info", "wait", "bad", "neutral"].map((t) => lib.S.badge(t).border)).size, 5);
});

test("a card says who must act, what they must do and since when, with the exact time on hover", () => {
    const now = 1796003600;
    const wait = lib.runRow({id: "run-aaaaaaaaaa", playbook: "p", state: "running", current_step: "0100-first", current_what: "0100-first: open the page", current_who: "ai-playbooks", waiting_since: now - 34 * 60}, now);
    assert.deepStrictEqual([wait.actor, wait.todo], [{kind: "role", text: "ai-playbooks"}, "open the page"]);
    const go = lib.runRow({id: "run-aaaaaaaaaa", playbook: "p", state: "requested"}, now);
    assert.deepStrictEqual([go.actor, go.todo], [{kind: "person", text: "an approver"}, "press the go on the card of this run"]);
    const stood = lib.runRow({id: "run-aaaaaaaaaa", playbook: "p", state: "stood"}, now);
    assert.deepStrictEqual([stood.actor.kind, stood.todo], ["person", "decide what to do with the run that stands"]);
    const held = lib.runRow({id: "run-aaaaaaaaaa", playbook: "p", state: "running", current_step: "2", current_what: "ship", current_by: "alice-session"}, now);
    assert.deepStrictEqual([held.actor, held.todo], [{kind: "session", text: "alice-session"}, "is on it: ship"]);
    const card = lib.RunRowView(h, {id: "run-aaaaaaaaaa", playbook: "p", state: "running", current_step: "0100-first", current_what: "0100-first: open the page", current_who: "ai-playbooks", waiting_since: now - 34 * 60, started_at: now - 3600, version: 1},
        {now, open() {}, openPlaybook() {}, withPlaybook: true});
    const all = texts(card).join("|");
    for (const want of ["ai-playbooks", " — ", "open the page", "waiting 34 min ago", "1 h ago", "01:00:00", "waiting on ai-playbooks", "waits for ai-playbooks"]) assert.ok(all.includes(want), want + " in " + all);
    assert.ok(!all.includes("0100-first: open"), "the step id is not said again in the words after it: " + all);
    const titles = [];
    walk(card, (n) => { if (n && n.props && n.props.title) titles.push(n.props.title); });
    assert.ok(titles.includes(lib.when(now - 34 * 60)) && titles.includes("last activity " + lib.when(now - 3600)) && titles.includes("duration 01:00:00"), titles.join());
    // a finished run says no one must act, and shows no current step; its row is the quiet one
    const fin = lib.RunRowView(h, {id: "run-aaaaaaaaaa", playbook: "p", state: "done", current_who: "bob", current_step: "2"}, {now, open() {}, openPlaybook() {}});
    assert.ok(!texts(fin).join("|").includes("bob") && !texts(fin).join("|").includes("Step: "));
    assert.strictEqual(fin.props.className, "aipb-quiet");
    assert.strictEqual(card.props.className, undefined);
});

test("the address is the state: the filter, the search, the sort and the page are read from it and written back", () => {
    assert.deepStrictEqual(lib.listState(""), {status: "all", playbook: "", page: 1, q: "", sort: "name", cat: "", all: false, archived: false, by: "", awaited: "", since: "", until: "", rsort: "", order: "", group: ""});
    assert.deepStrictEqual(lib.listState("?status=waits&playbook=db-vacuum&page=3&q=roll%20out&sort=runs&cat=db&all=1"),
        {status: "waits", playbook: "db-vacuum", page: 3, q: "roll out", sort: "runs", cat: "db", all: true, archived: false, by: "", awaited: "", since: "", until: "", rsort: "", order: "", group: ""});
    // what is not valid falls back to the default
    assert.deepStrictEqual(lib.listState("?status=x&playbook=Bad_Name&page=-2&sort=zzz&all=yes"), {status: "all", playbook: "", page: 1, q: "", sort: "name", cat: "", all: false, archived: false, by: "", awaited: "", since: "", until: "", rsort: "", order: "", group: ""});
    assert.strictEqual(lib.listState("?page=abc").page, 1);
    // writing: a default is left out, a change of a filter goes back to page 1, a page change keeps the filter, unknown keys stay
    assert.strictEqual(lib.queryString("", {}), "");
    assert.strictEqual(lib.queryString("", {status: "active"}), "?status=active");
    assert.strictEqual(lib.queryString("?status=active&page=3", {status: "all"}), "");
    assert.strictEqual(lib.queryString("?status=active&page=3", {playbook: "db-vacuum"}), "?status=active&playbook=db-vacuum", "a filter of the runs goes back to their first page");
    assert.strictEqual(lib.queryString("?status=active&page=3", {page: 4}), "?status=active&page=4");
    assert.strictEqual(lib.queryString("?q=a", {q: ""}), "");
    assert.strictEqual(lib.queryString("?q=a%20b", {sort: "runs"}), "?q=a%20b&sort=runs");
    // the playbooks list and the runs list do not reset each other's page
    assert.strictEqual(lib.queryString("?status=active&page=3", {q: "back"}), "?status=active&page=3&q=back");
    assert.strictEqual(lib.queryString("?page=3&sort=runs", {sort: "name", cat: "db"}), "?page=3&cat=db");
    assert.strictEqual(lib.queryString("", {all: "1"}), "?all=1");
    assert.strictEqual(lib.queryString("?all=1", {all: ""}), "");
    assert.strictEqual(lib.queryString("?v=2&page=2", {from: 1}), "?page=2&v=2&from=1");
    assert.strictEqual(lib.queryString("?utm=1", {page: 2}), "?page=2&utm=1");
    assert.deepStrictEqual(lib.queryOf("?a=1&a=2&b=%C3%A9"), {a: "1", b: "é"});
    assert.deepStrictEqual(lib.queryOf(undefined), {});
});

test("pages: the page asked for is held between the first and the last", () => {
    assert.deepStrictEqual(lib.pageOf(63, 1, 20), {page: 1, pages: 4, offset: 0, size: 20, total: 63, from: 1, to: 20});
    assert.deepStrictEqual(lib.pageOf(63, 4, 20), {page: 4, pages: 4, offset: 60, size: 20, total: 63, from: 61, to: 63});
    assert.strictEqual(lib.pageOf(63, 99, 20).page, 4);
    assert.strictEqual(lib.pageOf(63, 0, 20).page, 1);
    assert.deepStrictEqual(lib.pageOf(0, 1, 20), {page: 1, pages: 1, offset: 0, size: 20, total: 0, from: 0, to: 0});
    assert.strictEqual(lib.pageOf(20, 2, 20).pages, 1);
    assert.strictEqual(lib.pageOf(21, 2, 20).pages, 2);
    const st = (o) => Object.assign({status: "all", playbook: "", page: 1}, o);
    assert.strictEqual(lib.runsPath("/runs", st({}), 20), "/runs?limit=20&offset=0&sort=start&order=desc&counts=1");
    assert.strictEqual(lib.runsPath("/runs", st({page: 3, status: "finished", playbook: "db-vacuum"}), 20), "/runs?limit=20&offset=40&status=finished&playbook=db-vacuum&sort=start&order=desc&counts=1");
    assert.strictEqual(lib.runsPath("/playbooks/x/runs", st({status: "active", playbook: "y"}), 20), "/playbooks/x/runs?limit=20&offset=0&status=active&sort=start&order=desc&counts=1", "a playbook's own page filters by itself");
    assert.strictEqual(lib.runsPath("/runs", st({status: "mine"}), 20), "/runs?waits=me");
    const rows = Array.from({length: 45}, (_, i) => ({id: "run-" + i, playbook: i % 3 === 0 ? "a" : "b"}));
    const w = lib.waitsPage(rows, st({page: 2}), 20);
    assert.deepStrictEqual([w.total, w.rows.length, w.rows[0].id], [45, 20, "run-20"]);
    assert.deepStrictEqual([lib.waitsPage(rows, st({playbook: "a"}), 20).total, lib.waitsPage(null, st({}), 20).total], [15, 0]);
});

const PBS = [
    {name: "db-vacuum", title: "Vacuum the database", goal: "Reclaim space on the main host", version: 2, shared_by: "u1", shared_at: 1796000000, runs: 4},
    {name: "db-backup", title: "Nightly backup", goal: "Keep a restorable copy", version: 1, shared_by: "u1", shared_at: 1796500000, runs: 9},
    {name: "backend-rollout", title: "Roll the backend", goal: "Ship a tag to prod", version: 3, shared_by: "u2", shared_at: 1795000000, runs: 0},
    {name: "backend-rollback", title: "Roll back", goal: "Undo a bad ship", version: 1, shared_by: "u2", shared_at: 1795500000, runs: 1},
    {name: "solo-thing", title: "Alone", goal: "x", version: 1, shared_by: "u2", shared_at: 1790000000, runs: 2},
    {name: "plain", title: "Plain", goal: "y", version: 1, shared_by: "u2", shared_at: 1790000001, runs: 0},
    {name: "from-git", title: "G", goal: "z", category: "ops/rollout", version: 1, source: "git", source_sha: "abc", shared_by: "", shared_at: 1790000002, runs: 0}];

test("a playbook's category is its folder, else a name prefix shared by at least two, else none", () => {
    const counts = new Map([["db", 2], ["backend", 2], ["solo", 1]]);
    assert.deepStrictEqual(PBS.map((p) => lib.categoryOf(p, counts)), ["db", "db", "backend", "backend", "", "", "ops/rollout"]);
    assert.deepStrictEqual(lib.categoryGroups(PBS).map((g) => [g.category, g.items.map((p) => p.name)]),
        [["", ["solo-thing", "plain"]], ["backend", ["backend-rollout", "backend-rollback"]], ["db", ["db-vacuum", "db-backup"]], ["ops/rollout", ["from-git"]]]);
    assert.deepStrictEqual(lib.categoryGroups(null), []);
});

test("search looks in the name, the title and the goal in any case; the category narrows it", () => {
    const names = (l) => l.map((p) => p.name);
    assert.deepStrictEqual(names(lib.filterPlaybooks(PBS, "VACUUM")), ["db-vacuum"]);
    assert.deepStrictEqual(names(lib.filterPlaybooks(PBS, "restorable")), ["db-backup"], "the goal");
    assert.deepStrictEqual(names(lib.filterPlaybooks(PBS, "roll the")), ["backend-rollout"], "the title");
    assert.deepStrictEqual(names(lib.filterPlaybooks(PBS, "  roll ")), ["backend-rollout", "backend-rollback"], "spaces are trimmed");
    assert.strictEqual(lib.filterPlaybooks(PBS, "").length, 7);
    assert.strictEqual(lib.filterPlaybooks(PBS, "no such thing").length, 0);
    assert.deepStrictEqual(names(lib.filterPlaybooks(PBS, "", "db")), ["db-vacuum", "db-backup"]);
    assert.deepStrictEqual(names(lib.filterPlaybooks(PBS, "backup", "db")), ["db-backup"]);
    assert.deepStrictEqual(names(lib.filterPlaybooks(PBS, "backup", "backend")), []);
    assert.deepStrictEqual(lib.filterPlaybooks(null, "x"), []);
    assert.deepStrictEqual(names(lib.filterPlaybooks([{name: "a"}, null, "x"], "a")), ["a"]);
});

test("sort: by name, by the last change (newest first) or by the number of runs (most first)", () => {
    const names = (l) => l.map((p) => p.name);
    assert.deepStrictEqual(names(lib.sortPlaybooks(PBS, "name")), ["backend-rollback", "backend-rollout", "db-backup", "db-vacuum", "from-git", "plain", "solo-thing"]);
    assert.deepStrictEqual(names(lib.sortPlaybooks(PBS, "changed")).slice(0, 3), ["db-backup", "db-vacuum", "backend-rollback"]);
    assert.deepStrictEqual(names(lib.sortPlaybooks(PBS, "runs")), ["db-backup", "db-vacuum", "solo-thing", "backend-rollback", "backend-rollout", "from-git", "plain"]);
    assert.strictEqual(PBS[0].name, "db-vacuum", "the list is not reordered in place");
});

test("the playbooks panel searches as one types, sorts, groups, and says when nothing matches", () => {
    const calls = [];
    const o = {account: (id) => "name-of-" + id, now: 1796600000, openPlaybook() {}, go: (c, replace) => calls.push([c, !!replace])};
    const st = (x) => Object.assign({q: "", sort: "name", cat: ""}, x);
    const view = lib.PlaybooksPanel(h, PBS, st({}), o);
    const all = texts(view).join("|");
    for (const want of ["7 playbooks", "backend/", "db/", "ops/rollout/", "Other", "Vacuum the database", "Reclaim space on the main host", "4 runs", "1 run", "name-of-u1", "from git, commit abc", "changed "]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    const input = [], chips = [];
    walk(view, (n) => { if (n && n.type === "input") input.push(n); if (n && n.type === "button" && n.props["aria-pressed"] !== undefined) chips.push(n); });
    assert.strictEqual(input.length, 1);
    input[0].props.onChange({target: {value: "vac"}});
    assert.deepStrictEqual(calls[0], [{q: "vac"}, true], "typing replaces the entry, it does not add one");
    assert.deepStrictEqual(chips.map((c) => [texts(c).join(""), c.props["aria-pressed"]]), [["Name", true], ["Recently changed", false], ["Most runs", false], ["Archived", false]]);
    chips[2].props.onClick();
    assert.deepStrictEqual(calls[1], [{sort: "runs"}, false]);
    // a search that finds some: the count says so, groups are cut
    const some = texts(lib.PlaybooksPanel(h, PBS, st({q: "back"}), o)).join("|");
    assert.ok(some.includes("3 of 7 playbooks") && !some.includes("from-git"), some);
    // no match: one calm line with the way out
    const none = lib.PlaybooksPanel(h, PBS, st({q: "zzz"}), o);
    assert.ok(texts(none).join("|").includes("No playbook matches “zzz”"));
    const clear = []; walk(none, (n) => { if (n && n.type === "button" && texts(n).join("") === "Clear the search") clear.push(n); });
    clear[0].props.onClick();
    assert.deepStrictEqual(calls[2], [{q: "", cat: ""}, false]);
    assert.ok(texts(lib.PlaybooksPanel(h, [], st({}), o)).join("|").includes("No playbook yet"));
    // a name or goal of the server is text
    const evil = lib.PlaybooksPanel(h, [{name: PAYLOAD, title: PAYLOAD, goal: PAYLOAD, version: PAYLOAD, shared_by: PAYLOAD, shared_at: PAYLOAD}], st({}), o);
    assert.ok(propNames(evil).every((n) => ["style", "key", "onClick", "title", "type", "value", "placeholder", "aria-label", "aria-pressed", "onChange", "open", "role"].includes(n)), propNames(evil).join());
});

const RUNS60 = Array.from({length: 20}, (_, i) => Object.assign({}, RUN, {id: "run-page" + String(i).padStart(4, "0"), playbook: i % 2 ? "other" : "delivery", state: i < 15 ? "running" : "done"}));

test("the runs panel has the tabs with their counts, the one filter bar, the group switch and a pager, all through the address, and no button that decides", () => {
    const calls = [];
    const o = {now: NOW, open() {}, openPlaybook() {}, go: (c) => calls.push(c), counts: {all: 63, active: 40, waits: 5, mine: 2, finished: 23, stale: 7}, tabHref: (c) => "/plug/ai-playbooks/runs" + lib.queryString("?status=active", c)};
    const st = (x) => Object.assign({}, lib.listState(""), x);
    const view = lib.RunsPanel(h, st({status: "active", page: 2}), {rows: RUNS60, total: 63}, o);
    const all = texts(view).join("|");
    for (const want of ["page 2 of 4", "runs 21–40 of 63", "← Previous", "Next →"]) assert.ok(all.includes(want), want + " in " + all);
    // the tabs are links with the count of each; the chosen one is marked by aria-current
    const tabs = []; walk(view, (n) => { if (n && n.type === "nav" && n.props["aria-label"] === "which runs") walk(n, (a) => { if (a.type === "a") tabs.push(a); }); });
    assert.deepStrictEqual(tabs.map((a) => [texts(a).join(""), a.props["aria-current"], a.props.href]), [["Waiting for me2", undefined, "/plug/ai-playbooks/runs?status=mine"], ["All63", undefined, "/plug/ai-playbooks/runs"],
        ["Active40", "page", "/plug/ai-playbooks/runs?status=active"], ["Waiting for anyone5", undefined, "/plug/ai-playbooks/runs?status=waits"], ["Finished23", undefined, "/plug/ai-playbooks/runs?status=finished"],
        ["Stale7", undefined, "/plug/ai-playbooks/runs?status=stale"]]);
    tabs[4].props.onClick({button: 0, preventDefault() {}});
    assert.deepStrictEqual(calls[0], {status: "finished"});
    // a tab with no count known says no number
    const nocount = []; walk(lib.RunsPanel(h, st({}), {rows: [], total: 0}, Object.assign({}, o, {counts: {}})), (n) => { if (n && n.type === "a") nocount.push(texts(n).join("")); });
    assert.ok(nocount.includes("All") && nocount.includes("Finished"));
    // the group switch is one button beside the filter; the default is none
    const chips = [];
    walk(view, (n) => { if (n && n.type === "button" && n.props["aria-pressed"] !== undefined) chips.push(n); });
    assert.deepStrictEqual(chips.map((c) => [texts(c).join(""), c.props["aria-pressed"]]), [["Group by playbook", false]]);
    chips[0].props.onClick();
    assert.deepStrictEqual(calls[1], {group: "playbook"});
    // the playbook filter is typed in the one bar
    const form = []; walk(view, (n) => { if (n && n.type === "form") form.push(n); });
    assert.strictEqual(form.length, 1);
    const errors = [];
    form[0].props.onSubmit({preventDefault() {}, target: {elements: {filter: {value: "playbook=other"}}}});
    assert.deepStrictEqual(calls[2], {playbook: "other"});
    const pager = []; walk(view, (n) => { if (n && n.type === "button" && ["← Previous", "Next →"].includes(texts(n).join(""))) pager.push(n); });
    pager[0].props.onClick(); pager[1].props.onClick();
    assert.deepStrictEqual(calls.slice(3), [{page: 1}, {page: 3}]);
    // on the first page the Newer button is off, on the last the Older one; one page has no pager at all
    const first = []; walk(lib.RunsPanel(h, st({page: 1}), {rows: RUNS60, total: 63}, o), (n) => { if (n && n.type === "button" && texts(n).join("") === "← Previous") first.push(n); });
    assert.strictEqual(first[0].props.disabled, true);
    const lastOlder = []; walk(lib.RunsPanel(h, st({page: 4}), {rows: RUNS60, total: 63}, o), (n) => { if (n && n.type === "button" && texts(n).join("") === "Next →") lastOlder.push(n); });
    assert.strictEqual(lastOlder[0].props.disabled, true);
    assert.ok(!texts(lib.RunsPanel(h, st({page: 1}), {rows: RUNS60.slice(0, 5), total: 5}, o)).join("|").includes("Next →"));
    // no decision button: nothing here but the chips, the filter, the pager and the titles of the runs
    const bad = []; walk(view, (n) => { if (n && n.type === "button" && !(n.props["aria-pressed"] !== undefined) && !["← Previous", "Next →", "Filter"].includes(texts(n).join("")) && !/^#/.test(texts(n).join(""))) bad.push(texts(n).join("")); });
    assert.deepStrictEqual(bad, []);
    // a playbook's own page has no group switch and no playbook filter
    const ownView = lib.RunsPanel(h, st({}), {rows: RUNS60, total: 20}, Object.assign({}, o, {fixedPlaybook: "delivery"}));
    const own = []; walk(ownView, (n) => { if (n && n.type === "button" && n.props["aria-pressed"] !== undefined) own.push(n); });
    assert.strictEqual(own.length, 0);
    assert.ok(propNames(ownView).includes("placeholder"));
    let placeholder = ""; walk(ownView, (n) => { if (n && n.type === "input") placeholder = n.props.placeholder; });
    assert.ok(!placeholder.includes("playbook=") && placeholder.includes("by=login"), placeholder);
    // empty states: a filter that finds nothing, and no run at all
    assert.ok(texts(lib.RunsPanel(h, st({status: "finished"}), {rows: [], total: 0}, o)).join("|").includes("No run matches this filter"));
    assert.ok(texts(lib.RunsPanel(h, st({}), {rows: [], total: 0}, o)).join("|").includes("No run has been mirrored"));
    assert.ok(texts(lib.RunsPanel(h, st({status: "mine"}), {rows: [], total: 0}, o)).join("|").includes("Nothing waits for you here"));
});
test("makeGet in page mode returns the rows and the total the server counted", async () => {
    const fetchFn = (url, init) => Promise.resolve({ok: true, headers: {get: (k) => (k === "X-Total-Count" ? "63" : null)}, json: () => Promise.resolve([{id: "a"}])});
    const got = await lib.makeGet(fetchFn, "")("/x", "page");
    assert.deepStrictEqual(got, {rows: [{id: "a"}], total: 63});
    const header = (v) => lib.makeGet((u) => Promise.resolve({ok: true, headers: {get: (k) => (k === "X-Run-Counts" ? v : null)}, json: () => Promise.resolve([])}), "")("/x", "page");
    assert.deepStrictEqual((await header('{"all":9,"active":4,"waiting":2,"stale":3,"finished":5}')).counts, {all: 9, active: 4, waiting: 2, stale: 3, finished: 5});
    for (const bad of ['{"all":9}', "nope", "[]", '{"all":-1,"active":1,"waiting":1,"stale":1,"finished":1}', '{"all":"9","active":1,"waiting":1,"stale":1,"finished":1}', '{"all":9,"active":4,"waiting":2,"finished":5}', "null"]) assert.strictEqual((await header(bad)).counts, undefined, bad);
    const plain = await lib.makeGet((u) => Promise.resolve({ok: true, headers: {get: () => null}, json: () => Promise.resolve([1, 2])}), "")("/x", "page");
    assert.deepStrictEqual(plain, {rows: [1, 2], total: 2}, "without the header the length of the rows");
});

test("the colours the page takes from the theme read at AA contrast, in a light and a dark theme", () => {
    for (const get of [(n) => ({"--center-channel-bg": "#ffffff", "--center-channel-color": "#3f4350", "--button-bg": "#1c58d9", "--away-indicator": "#ffbc1f"}[n] || ""),
        (n) => ({"--center-channel-bg": "#1f2329", "--center-channel-color": "#dfe0e4", "--button-bg": "#1c58d9", "--away-indicator": "#ffbc1f"}[n] || "")]) {
        const t = lib.themeOf(get), bg = t.vars["--bg"].slice(1), panel = t.vars["--panel"].slice(1);
        for (const k of ["--text", "--muted", "--warn-text", "--accent"]) {
            for (const under of [bg, panel]) assert.ok(lib.contrast(t.vars[k].slice(1), under) >= 4.5, `${k} ${t.vars[k]} on ${under}: ${lib.contrast(t.vars[k].slice(1), under).toFixed(2)}`);
        }
    }
    assert.ok(lib.contrast("000000", "ffffff") > 20.9 && lib.contrast("ffffff", "ffffff") === 1);
    assert.strictEqual(lib.readable("#777777", ["ffffff"], "000000") !== "#777777", true, "a colour that does not read is moved towards the text colour");
    assert.strictEqual(lib.readable("#222222", ["ffffff"], "000000"), "#222222", "one that reads is left");
});

test("a held step says since when it runs, a waiting one since when it waits; a step's mark has its time in words", () => {
    const now = 1796003600;
    const base = {id: "run-aaaaaaaaaa", playbook: "p", version: 1, state: "running", current_step: "2", current_what: "ship", waiting_since: now - 20 * 60};
    const held = texts(lib.RunRowView(h, Object.assign({}, base, {current_by: "alice-session"}), {now, open() {}, openPlaybook() {}})).join("|");
    assert.ok(held.includes("held by alice-session") && !held.includes("waiting 20 min ago"), held);
    const wait = texts(lib.RunRowView(h, Object.assign({}, base, {current_who: "bob"}), {now, open() {}, openPlaybook() {}})).join("|");
    assert.ok(wait.includes("waiting 20 min ago") && !wait.includes("since 20"), wait);
    const page = texts(lib.RunPageView(h, Object.assign({}, DETAIL, {steps: [{num: "1", what: "build", who: "alice", mark: "done", by: "a", at: now - 3 * 3600, why: "ok"}]}),
        {account: (id) => id, openPlaybook() {}, now})).join("|");
    assert.ok(page.includes("3 h ago"), page);
    const pageHeld = texts(lib.RunPageView(h, Object.assign({}, DETAIL, base, {steps: [{num: "2", what: "ship", who: "bob", mark: "run", by: "alice-session", at: now - 20 * 60}], timeline: [], current_by: "alice-session"}), {account: (id) => id, openPlaybook() {}, now})).join("|");
    assert.ok(pageHeld.includes("working 20 min ago"), pageHeld);
});

// ── review of the ui pass ─────────────────────────────────────────────────────────────────────────────────────────

test("a time too large for a date is a dash, not an error", () => {
    assert.doesNotThrow(() => lib.localTime(1e20, "UTC"));
    assert.strictEqual(lib.localTime(1e20, "UTC"), "—");
    assert.strictEqual(lib.localTime(8.64e12 + 1, "UTC"), "—");
    assert.strictEqual(texts(lib.Time(h, 1e20, 1796000000)).join(""), "—");
    assert.doesNotThrow(() => lib.timeline([{seq: 1, ev: "x", at: 1e20}]));
});

test("on a playbook's own page the playbook is that page's, in every tab, the waiting one too", () => {
    const st = {status: "waiting", playbook: "other", page: 1};
    assert.deepStrictEqual(lib.scopeState(st, "delivery"), {status: "waiting", playbook: "delivery", page: 1}, "the page's playbook wins over ?playbook");
    assert.strictEqual(lib.scopeState(st, "").playbook, "other", "the front page keeps the address's filter");
    assert.strictEqual(st.playbook, "other", "the state is not changed in place");
    const rows = [{id: "run-1", playbook: "delivery"}, {id: "run-2", playbook: "other"}, {id: "run-3", playbook: "delivery"}];
    assert.deepStrictEqual(lib.waitsPage(rows, lib.scopeState(st, "delivery"), 20).rows.map((r) => r.id), ["run-1", "run-3"]);
    assert.strictEqual(lib.runsPath("/playbooks/delivery/runs", lib.scopeState({status: "active", playbook: "other", page: 2}, "delivery"), 20), "/playbooks/delivery/runs?limit=20&offset=20&status=active&sort=start&order=desc&counts=1");
});

test("a page past the last goes to the last, and the line and the rows agree", () => {
    assert.strictEqual(lib.needsClamp(63, 99, 20), 4);
    assert.strictEqual(lib.needsClamp(63, 4, 20), 0);
    assert.strictEqual(lib.needsClamp(63, 1, 20), 0);
    assert.strictEqual(lib.needsClamp(0, 99, 20), 0, "nothing to show is not a page problem");
    assert.strictEqual(lib.needsClamp(20, 2, 20), 1);
    // the line names the last page when the address asks for 99
    const view = lib.RunsPanel(h, {status: "all", playbook: "", page: 99}, {rows: RUNS60.slice(0, 3), total: 63}, {now: NOW, open() {}, openPlaybook() {}, go() {}});
    const all = texts(view).join("|");
    assert.ok(all.includes("page 4 of 4") && all.includes("runs 61–63 of 63"), all);
    assert.ok(!all.includes("No run"), "the rows of the last page, not the empty state");
    // waiting for me: the page is clamped on the client too
    const rows = Array.from({length: 45}, (_, i) => ({id: "run-" + i, playbook: "a"}));
    assert.deepStrictEqual(lib.waitsPage(rows, {playbook: "", page: 99}, 20).rows.map((r) => r.id), rows.slice(40).map((r) => r.id));
});

test("the top of the runs is two rows with no heading: the tabs, then the filter with the group switch; the count is on the tab", () => {
    const o = {now: NOW, open() {}, openPlaybook() {}, go() {}, heading: "Runs", counts: {all: 69}};
    const view = lib.RunsPanel(h, {status: "all", playbook: "", page: 1}, {rows: RUNS60.slice(0, 2), total: 69}, o);
    const hs = []; walk(view, (n) => { if (n && (n.type === "h3" || n.type === "h2" || n.type === "h1")) hs.push(texts(n).join("")); });
    assert.deepStrictEqual(hs, [], "no heading over the table, whatever the caller passes");
    assert.ok(!texts(view).join("|").includes("Runs · 69"));
    assert.deepStrictEqual(view.children.slice(0, 2).map((c) => [c.type, c.props["aria-label"] || (c.children[0] && c.children[0].props && c.children[0].props["aria-label"])]), [["nav", "which runs"], ["div", "filter the runs"]]);
    assert.ok(texts(view.children[0]).join("|").includes("All|69"), "the count of all runs is on the All tab");
});

const MANY = Array.from({length: 17}, (_, i) => ({name: "pb-" + String(i).padStart(2, "0"), title: "Title " + i, goal: "g", version: 1, shared_by: "u", shared_at: 1790000000 + i, runs: i}));

test("the playbook list shows its first eight rows and the rest on demand; a search or a category shows all matches", () => {
    const st = (x) => Object.assign({q: "", sort: "name", cat: "", all: false}, x);
    assert.deepStrictEqual([lib.visiblePlaybooks(MANY, st({})).rows.length, lib.visiblePlaybooks(MANY, st({})).hidden], [8, 9]);
    assert.deepStrictEqual([lib.visiblePlaybooks(MANY, st({all: true})).rows.length, lib.visiblePlaybooks(MANY, st({all: true})).hidden], [17, 0]);
    assert.strictEqual(lib.visiblePlaybooks(MANY, st({q: "pb"})).rows.length, 17, "a search shows all it finds");
    assert.strictEqual(lib.visiblePlaybooks(MANY, st({cat: "pb"})).rows.length, 17, "a category too");
    assert.strictEqual(lib.visiblePlaybooks(MANY.slice(0, 8), st({})).hidden, 0);
    assert.strictEqual(lib.visiblePlaybooks(MANY.slice(0, 9), st({})).hidden, 1);
    assert.strictEqual(lib.visiblePlaybooks(MANY, st({q: "  "})).hidden, 9, "an empty search is no search");
    const calls = [];
    const o = {account: (id) => id, now: 1796600000, openPlaybook() {}, go: (c) => calls.push(c)};
    const view = lib.PlaybooksPanel(h, MANY, st({}), o);
    const cards = []; walk(view, (n) => { if (n && n.type === "button" && /^pb-\d\d$/.test(texts(n).join(""))) cards.push(n); });
    assert.strictEqual(cards.length, 8);
    const more = []; walk(view, (n) => { if (n && n.type === "button" && texts(n).join("") === "Show all 17 playbooks") more.push(n); });
    assert.strictEqual(more.length, 1);
    more[0].props.onClick();
    assert.deepStrictEqual(calls, [{all: "1"}]);
    const open = lib.PlaybooksPanel(h, MANY, st({all: true}), o);
    const cards2 = []; walk(open, (n) => { if (n && n.type === "button" && /^pb-\d\d$/.test(texts(n).join(""))) cards2.push(n); });
    assert.strictEqual(cards2.length, 17);
    assert.ok(texts(open).join("|").includes("Show the first 8"));
    assert.ok(!texts(lib.PlaybooksPanel(h, MANY.slice(0, 5), st({}), o)).join("|").includes("Show all"));
});

test("a playbook's title is shown only when it says something the name does not", () => {
    const o = {account: (id) => id, now: 1796600000, openPlaybook() {}};
    const t = (p) => texts(lib.PlaybookCard(h, Object.assign({name: "x", version: 1, shared_by: "u", shared_at: 1790000000}, p), o)).join("|");
    assert.ok(!t({name: "incident-review", title: "incident review"}).includes("incident review"), "the same words, with a dash or a space");
    assert.ok(!t({name: "incident-review", title: "Incident Review"}).includes("Incident Review"));
    assert.ok(!t({name: "incident-review", title: "incident_review"}).includes("incident_review"));
    assert.ok(t({name: "backend-rollout", title: "Roll the back-end release"}).includes("Roll the back-end release"));
});

test("separators sit between items only, so no line starts or ends with a dot", () => {
    assert.deepStrictEqual(lib.joinDot(["a", null, "", "b", false, undefined, "c"]), ["a", " · ", "b", " · ", "c"]);
    assert.deepStrictEqual(lib.joinDot([null]), []);
    assert.deepStrictEqual(lib.joinDot(null), []);
    // the run page: the first and the last text of every line are not separators
    const view = lib.RunPageView(h, Object.assign({}, DETAIL, {timeline: TL}), {account: (id) => id, openPlaybook() {}, now: 1796003600});
    const lines = [];
    walk(view, (n) => { if (n && n.type === "div") { const t = texts(n); if (t.length) lines.push(t); } });
    for (const t of lines) {
        const flat = t.join("").trim();
        assert.ok(!flat.startsWith("·") && !flat.endsWith("·"), JSON.stringify(t));
    }
    // a timeline entry is one line, the word and its tags together
    const entries = [];
    walk(view, (n) => { if (n && n.type === "div" && n.props.style === lib.S.card && texts(n).join("").includes("pinged by carol")) entries.push(n); });
    assert.strictEqual(entries[0].children[0].type, "div", "the head of an entry is one line");
    assert.ok(texts(entries[0].children[0]).join("").startsWith("ago") === false);
});

test("the pager says Previous and Next, because the list is not by time alone", () => {
    const o = {now: NOW, open() {}, openPlaybook() {}, go() {}};
    const labels = []; walk(lib.RunsPanel(h, {status: "all", playbook: "", page: 2}, {rows: RUNS60, total: 63}, o), (n) => { if (n && n.type === "button" && /Previous|Next|Newer|Older/.test(texts(n).join(""))) labels.push(texts(n).join("")); });
    assert.deepStrictEqual(labels, ["← Previous", "Next →"]);
});

test("the buttons that act carry the theme's own button style, so they read on a dark page, and a step that is off has no stray dot", () => {
    const ping = []; walk(lib.RunPageView(h, Object.assign({}, DETAIL, {may_ping: true}), {account: (id) => id, openPlaybook() {}, onPing() {}}), (n) => { if (n && n.type === "button" && texts(n).join("") === "Ping") ping.push(n); });
    assert.strictEqual(ping[0].props.style, lib.S.chipStart);
    const start = []; walk(lib.StartView(h, {hasBlock: false, text: "", busy: false}, {onText() {}, onStart() {}, open() {}}), (n) => { if (n && n.type === "button" && texts(n).join("") === "Start") start.push(n); });
    assert.strictEqual(start[0].props.style, lib.S.chip);
});

test("the steps of a playbook say the step's id once", () => {
    const rows = lib.stepRows({steps: [{num: "0100-first", what: "0100-first: open the page", who: "bob"}]});
    const all = texts(lib.StepsView(h, rows, [])).join("|");
    assert.ok(all.includes("Step 0100-first") && all.includes("open the page"));
    assert.strictEqual((all.match(/0100-first/g) || []).length, 1, all);
});

test("a page number far too large is held to a sane one, so the server is never asked for an offset it refuses", () => {
    assert.strictEqual(lib.listState("?page=1000000000000000000000").page, 1000000);
    assert.strictEqual(lib.listState("?page=1000000").page, 1000000);
    assert.strictEqual(lib.listState("?page=1000001").page, 1000000);
    assert.strictEqual(lib.listState("?page=1e18").page, 1, "only the digits count");
    assert.strictEqual(lib.listState("?page=7").page, 7);
    assert.ok(Number(/offset=(\d+)/.exec(lib.runsPath("/runs", lib.listState("?page=99999999999999999999"), 20))[1]) < 2e7);
    assert.strictEqual(lib.needsClamp(63, lib.listState("?page=99999999999999999999").page, 20), 4);
});

test("the state of another path is loading, not the answer of the path before (waiting for me -> all)", () => {
    const waits = {path: "/runs?waits=me", data: [{id: "run-1"}]};
    assert.deepStrictEqual(lib.settled(waits, "/runs?waits=me"), waits);
    assert.deepStrictEqual(lib.settled(waits, "/runs?limit=20&offset=0"), {loading: true, path: "/runs?limit=20&offset=0"});
    assert.strictEqual(lib.settled(undefined, "/x").loading, true);
});

// ── the page of a run: its way around, its values, its refresh ────────────────────────────────────────────────
const POST1 = "a".repeat(26), POST2 = "b".repeat(26);
const anchors = (view) => { const out = []; walk(view, (n) => { if (n && n.type === "a") out.push(n); }); return out; };
const btns = (view) => { const out = []; walk(view, (n) => { if (n && n.type === "button") out.push(n); }); return out; };
const acting = (view) => btns(view).filter((b) => !("aria-pressed" in b.props));

test("a link is a real anchor that a plain click turns into a move and other clicks leave to the browser", () => {
    const moved = [];
    const a = lib.Link(h, "/plug/ai-playbooks/runs", "Runs", () => moved.push(1));
    assert.strictEqual(a.type, "a");
    assert.strictEqual(a.props.href, "/plug/ai-playbooks/runs");
    let stopped = 0;
    a.props.onClick({button: 0, preventDefault() { stopped++; }});
    assert.deepStrictEqual([moved.length, stopped], [1, 1]);
    for (const e of [{button: 0, ctrlKey: true}, {button: 0, metaKey: true}, {button: 0, shiftKey: true}, {button: 1}, {button: 0, defaultPrevented: true}]) {
        a.props.onClick(Object.assign({preventDefault() { stopped++; }}, e));
    }
    assert.deepStrictEqual([moved.length, stopped], [1, 1], "a click with a key or a middle button is the browser's");
    assert.strictEqual(lib.plainClick(null), false);
});

test("permalink names a post of the chat by its id only, under the site's own prefix", () => {
    assert.strictEqual(lib.permalink("", POST1), "/_redirect/pl/" + POST1);
    assert.strictEqual(lib.permalink("/chat/", POST1), "/chat/_redirect/pl/" + POST1);
    for (const bad of ["", undefined, null, "short", POST1 + "x", "A".repeat(26), "a/../" + "a".repeat(21), "javascript:alert(1)"]) assert.strictEqual(lib.permalink("", bad), "", String(bad));
});

test("valueRows sorts the values and never shows the value of a secret, whatever the server sent", () => {
    assert.deepStrictEqual(lib.valueRows({ZED: "1", API_TOKEN: "hunter2", Alpha_key: "x", PASSWORD: "p", HOST: "h"}).map((r) => [r.name, r.value]),
        [["API_TOKEN", "(secret)"], ["Alpha_key", "(secret)"], ["HOST", "h"], ["PASSWORD", "(secret)"], ["ZED", "1"]]);
    for (const bad of [null, undefined, [], "x", 5]) assert.deepStrictEqual(lib.valueRows(bad), []);
    assert.deepStrictEqual(lib.valueRows({N: 5, M: null}).map((r) => r.value), ["", "5"]);
});

test("keepData holds the last answer while the page reloads and when a reload fails, and nothing before the first answer", () => {
    const last = {id: "x"};
    assert.deepStrictEqual(lib.keepData({loading: true, path: "/p"}, last), {data: last, path: "/p"});
    assert.deepStrictEqual(lib.keepData({error: "boom", path: "/p"}, last), {data: last, path: "/p"});
    const first = {loading: true, path: "/p"};
    assert.strictEqual(lib.keepData(first, null), first);
    const fresh = {data: {id: "y"}, path: "/p"};
    assert.strictEqual(lib.keepData(fresh, last), fresh);
});

test("the front page counts the runs of every tab with one request", () => {
    assert.strictEqual(lib.COUNTS_PATH, "/runs?limit=1&counts=1", "one request that carries the counts of all four tabs in its header");
    const res = {data: {rows: [], total: 54, counts: {all: 54, active: 37, waiting: 11, finished: 17}}};
    assert.strictEqual(lib.countOf(res, "active"), 37);
    assert.strictEqual(lib.countOf(res, "finished"), 17);
    assert.strictEqual(lib.countOf({data: {rows: [], total: 54}}, "active"), "…", "an answer without counts says nothing");
    assert.strictEqual(lib.countOf({loading: true}, "finished"), "…");
});

test("the run page asks what waits for the viewer again only when the run has moved", () => {
    const run = {last_at: 1000, state: "running", current_step: "0100-pre"};
    let seen = {stamp: "", n: 0};
    seen = lib.waitsAfter(seen, undefined);
    assert.deepStrictEqual(seen, {stamp: "", n: 0}, "no answer yet, no request");
    seen = lib.waitsAfter(seen, run);
    assert.strictEqual(seen.n, 0, "the first look is the request the page already made");
    for (let i = 0; i < 5; i++) seen = lib.waitsAfter(seen, Object.assign({}, run));   // the 20 s refresh brings the same run
    assert.strictEqual(seen.n, 0, "the same last_at, the same state and step: no new request");
    seen = lib.waitsAfter(seen, Object.assign({}, run, {last_at: 1010}));
    assert.strictEqual(seen.n, 1, "a new line");
    seen = lib.waitsAfter(seen, Object.assign({}, run, {last_at: 1010, state: "stood"}));
    assert.strictEqual(seen.n, 2, "a new state");
    seen = lib.waitsAfter(seen, Object.assign({}, run, {last_at: 1010, state: "stood", current_step: "0200-post"}));
    assert.strictEqual(seen.n, 3, "a new step");
});

test("the run page asks again when a line was added or when the viewer presses Refresh", () => {
    const run = {last_at: 1000, state: "running", current_step: "0100-pre", events: [{seq: 0}, {seq: 1}]};
    let seen = lib.waitsAfter({stamp: "", n: 0}, run);
    seen = lib.waitsAfter(seen, Object.assign({}, run, {events: [{seq: 0}, {seq: 1}, {seq: 2}]}));
    assert.strictEqual(seen.n, 1, "a new line, though last_at and the state are the same");
    seen = lib.waitsAfter(seen, Object.assign({}, run, {events: 5}));
    assert.strictEqual(seen.n, 2, "the count of lines is read as a number too");
    const forced = lib.waitsForced(seen);
    assert.strictEqual(forced.n, 3, "Refresh always asks");
    assert.strictEqual(forced.stamp, seen.stamp, "and the look at the run is not counted twice");
    assert.strictEqual(lib.waitsAfter(forced, Object.assign({}, run, {events: 5})).n, 3);
});

test("the page refreshes by itself only while the run goes on and the tab is shown", () => {
    assert.strictEqual(lib.shouldPoll("running", true), true);
    assert.strictEqual(lib.shouldPoll("requested", true), true);
    assert.strictEqual(lib.shouldPoll("running", false), false, "a hidden tab pauses");
    for (const s of ["done", "stopped", "failed", "declined", "lapsed", "cancelled"]) assert.strictEqual(lib.shouldPoll(s, true), false, s);
    assert.strictEqual(lib.proofLabel("done"), "proof");
    assert.strictEqual(lib.proofLabel("stop"), "reason");
});

test("a run's page has a way around made of links, the links of its chat cards, its values, digest and neighbours, and no deciding button", () => {
    const d = Object.assign({}, DETAIL, {state: "running", thread: POST1, go_card: POST2, digest: "fedcba98765432100123456789abcdef", values: {HOST: "h1", API_TOKEN: "hunter2"},
        prev_run: "run-before-1", next_run: "run-after-01"});
    const moved = [], copied = [], refreshed = [];
    const o = {account: (id) => id, nav: (rel) => moved.push(rel), href: (rel) => "/plug/ai-playbooks/" + rel, root: "/chat", copy: (t) => copied.push(t), onRefresh: () => refreshed.push(1), refreshedAt: 1796000100};
    const view = lib.RunPageView(h, d, o);
    const all = texts(view).join("|");
    const byText = (t) => anchors(view).filter((n) => texts(n).join("") === t);
    for (const t of ["delivery", "the playbook"]) assert.ok(byText(t).length >= 1, t);
    assert.strictEqual(byText("Playbooks").length + byText("Runs").length, 0, "the tabs above give these two");
    byText("delivery")[0].props.onClick({button: 0, preventDefault() {}});
    byText("the playbook")[0].props.onClick({button: 0, preventDefault() {}});
    assert.deepStrictEqual(moved, ["delivery", "delivery"]);
    const thread = byText("Open the thread of this run in chat")[0], card = byText("Open its go card in chat")[0];
    assert.strictEqual(thread.props.href, "/chat/_redirect/pl/" + POST1);
    assert.strictEqual(card.props.href, "/chat/_redirect/pl/" + POST2);
    assert.ok(thread.props.rel.includes("noopener"));
    assert.ok(all.includes("fedcba987654") && !all.includes("fedcba9876543"), "the digest is shortened");
    assert.ok(all.includes("API_TOKEN") && all.includes("(secret)") && !all.includes("hunter2") && all.includes("h1"));
    assert.strictEqual(byText("← the run before this one")[0].props.href, "/plug/ai-playbooks/run/run-before-1");
    byText("the run after this one →")[0].props.onClick({button: 0, preventDefault() {}});
    assert.strictEqual(moved[moved.length - 1], "run/run-after-01");
    const buttons = acting(view);
    assert.deepStrictEqual(buttons.map((b) => texts(b).join("")).sort(), ["Copy", "Copy", "↻ Refresh"], "copy (the digest, the proof) and refresh only: no button that agrees, goes or stops");
    buttons.forEach((b) => b.props.onClick());
    assert.deepStrictEqual([copied, refreshed.length], [["fedcba98765432100123456789abcdef", "failed → recovery x: red"], 1]);
    assert.ok(all.includes("refreshes every 20 s") && all.includes("updated "));
    // a finished run says it does not refresh; a run with no chat ids shows no chat link and no values table
    const fin = texts(lib.RunPageView(h, Object.assign({}, DETAIL, {state: "done"}), o)).join("|");
    assert.ok(fin.includes("finished; the page does not refresh"));
    const bare = lib.RunPageView(h, Object.assign({}, DETAIL, {thread: "", go_card: "bad id", values: undefined, prev_run: "", next_run: ""}), o);
    assert.ok(!texts(bare).join("|").includes("in chat") && !texts(bare).join("|").includes("Values") && !texts(bare).join("|").includes("the run before"));
});

test("the way around a run's page does not repeat the tabs: the playbook and this run only", () => {
    const view = lib.RunCrumbs(h, {playbook: "", short: "abc"}, {href: (r) => "/x/" + r, nav() {}});
    assert.deepStrictEqual(anchors(view).map((n) => texts(n).join("")), []);
    assert.ok(texts(view).join("").includes("run abc"));
    const full = lib.RunCrumbs(h, {playbook: "delivery", short: "abc"}, {href: (r) => "/x/" + r, nav() {}});
    assert.deepStrictEqual(anchors(full).map((n) => [texts(n).join(""), n.props.href]), [["delivery", "/x/delivery"]]);
    assert.strictEqual(texts(full).join(""), "delivery › run abc");
});

test("every page has the tabs once: the frame draws them, nothing below repeats them", () => {
    const theme = lib.themeOf(() => "");
    const o = {href: (r) => "/plug/ai-playbooks/" + r, nav() {}};
    const link = (view, label) => anchors(view).filter((n) => texts(n).join("") === label).length;
    const run = lib.RunPageView(h, Object.assign({}, DETAIL, {state: "running", may_ping: true, thread: POST1, go_card: POST2, prev_run: "run-before-1", next_run: "run-after-01"}), Object.assign({account: (id) => id, root: "/chat", onPing() {}}, o));
    for (const [active, body] of [["runs", run], ["runs", lib.RunsPanel(h, lib.listState(""), {rows: RUNS60.slice(0, 3), total: 3}, Object.assign({now: NOW, open() {}, openPlaybook() {}, go() {}}, o))],
        ["playbooks", lib.StartView(h, {hasBlock: false, text: "", busy: false}, {onText() {}, onStart() {}, open() {}})]]) {
        const page = lib.PageFrame(h, theme, active, body, o);
        assert.strictEqual(link(page, "Playbooks"), 1, active + ": Playbooks once");
        assert.strictEqual(link(page, "Runs"), 1, active + ": Runs once");
        const navs = []; walk(page, (n) => { if (n && n.type === "nav") navs.push(n.props["aria-label"]); });
        assert.strictEqual(navs.filter((x) => x === "sections").length, 1, "one bar of tabs: " + navs.join());
    }
    // the stylesheet is drawn once, with the frame, as a text child
    const page = lib.PageFrame(h, theme, "runs", run, o);
    const sheets = []; walk(page, (n) => { if (n && n.type === "style") sheets.push(n); });
    assert.strictEqual(sheets.length, 1);
    assert.strictEqual(sheets[0].children[0], lib.CSS);
    assert.strictEqual(page.props.className, "aipb");
});

test("the address names its view: the front page, the Runs tab, one run or one playbook", () => {
    for (const base of ["/plug/ai-playbooks", "/aipb", "/team/plug/ai-playbooks"]) {   // /aipb stays readable while an old link is replaced
        assert.deepStrictEqual(lib.viewOf(base), {view: "playbooks", id: "", name: ""}, base);
        assert.deepStrictEqual(lib.viewOf(base + "/"), {view: "playbooks", id: "", name: ""}, base);
        assert.strictEqual(lib.viewOf(base + "/runs").view, "runs");
        assert.strictEqual(lib.viewOf(base + "/runs/").view, "runs");
        assert.deepStrictEqual(lib.viewOf(base + "/delivery"), {view: "playbook", id: "", name: "delivery"});
        assert.deepStrictEqual(lib.viewOf(base + "/run/run-abcdef12"), {view: "run", id: "run-abcdef12", name: ""});
    }
    assert.deepStrictEqual(lib.viewOf("/aipb/Bad_Name"), {view: "playbook", id: "", name: ""});
    assert.strictEqual(lib.viewOf("/aipb/runs/extra").view, "playbook");
});

test("every link is built on the centre base and an old /aipb address is mapped there with its query and hash", () => {
    assert.strictEqual(lib.centreHref("", ""), "/plug/ai-playbooks/");
    assert.strictEqual(lib.centreHref("", "run/0123456789abcdef?step=1"), "/plug/ai-playbooks/run/0123456789abcdef?step=1");
    assert.strictEqual(lib.centreHref("/chat", "runs"), "/chat/plug/ai-playbooks/runs");
    assert.strictEqual(lib.centreHref("/chat/", ""), "/chat/plug/ai-playbooks/");
    assert.strictEqual(lib.oldAddress("/aipb", "", "", ""), "/plug/ai-playbooks/");
    assert.strictEqual(lib.oldAddress("/aipb/", "?archived=1", "", ""), "/plug/ai-playbooks/?archived=1");
    assert.strictEqual(lib.oldAddress("/aipb/runs", "?status=active&page=2", "", ""), "/plug/ai-playbooks/runs?status=active&page=2");
    assert.strictEqual(lib.oldAddress("/aipb/run/run-abcdef12", "?step=2", "#log", ""), "/plug/ai-playbooks/run/run-abcdef12?step=2#log");
    assert.strictEqual(lib.oldAddress("/chat/aipb/run/run-abcdef12", "", "", "/chat"), "/plug/ai-playbooks/run/run-abcdef12");
    for (const bad of ["", "/plug/ai-playbooks/", "/aipbx", "/aipb-other/run/x", "/x/aipb/run/x", "/team/plug/ai-playbooks/run/x"]) {
        assert.strictEqual(lib.oldAddress(bad, "", "", ""), "", bad);
    }
});

test("opening an old /aipb address inside Mattermost replaces it with the centre address, query and hash kept", () => {
    const path = require.resolve("../webapp/main.js");
    delete require.cache[path];
    let got = null;
    const replaced = [];
    globalThis.location = {pathname: "/aipb/run/0123456789abcdef", search: "?step=2", hash: "#log"};
    globalThis.window = {React: {createElement: h, useState: (v) => [v, () => {}], useEffect: (fn) => { fn(); }},
        addEventListener: () => {}, removeEventListener: () => {},
        WebappUtils: {browserHistory: {replace: (url) => replaced.push(url), listen: () => () => {}}},
        registerPlugin: (id, plugin) => { got = {id, plugin}; }};
    try {
        require(path);
        got.plugin.initialize({registerCustomRoute: () => {}, registerChannelHeaderButtonAction: () => {}, registerAppBarComponent: () => {}}, {subscribe: () => {}});
        assert.deepStrictEqual(replaced, ["/plug/ai-playbooks/run/0123456789abcdef?step=2#log"]);
        assert.strictEqual(globalThis.location.pathname, "/aipb/run/0123456789abcdef");   // a pure helper: the caller's history does the move
    } finally { delete globalThis.location; delete globalThis.window; delete require.cache[path]; }
});

test("the tab bar is on every page, marks the chosen tab by more than colour, and its tabs are links", () => {
    const moved = [];
    const o = {href: (rel) => "/plug/ai-playbooks/" + rel, nav: (rel) => moved.push(rel)};
    for (const [active, other] of [["playbooks", "Runs"], ["runs", "Playbooks"]]) {
        const bar = lib.TabBar(h, active, o);
        assert.strictEqual(bar.type, "nav");
        const tabs = anchors(bar);
        assert.deepStrictEqual(tabs.map((n) => texts(n).join("")), ["Playbooks", "Runs"]);
        const on = tabs.filter((n) => n.props["aria-current"] === "page");
        assert.strictEqual(on.length, 1);
        assert.strictEqual(texts(on[0]).join("").toLowerCase(), active);
        assert.strictEqual(on[0].props.style, lib.S.tabOn);
        const off = tabs.find((n) => texts(n).join("") === other);
        assert.strictEqual(off.props.style, lib.S.tab);
        assert.strictEqual(off.props["aria-current"], undefined);
    }
    const tabs = anchors(lib.TabBar(h, "playbooks", o));
    assert.deepStrictEqual(tabs.map((n) => n.props.href), ["/plug/ai-playbooks/", "/plug/ai-playbooks/runs"]);
    tabs.forEach((n) => n.props.onClick({button: 0, preventDefault() {}}));
    assert.deepStrictEqual(moved, ["", "runs"]);
    assert.strictEqual(lib.S.tabOn.fontWeight, 700);
    assert.ok(lib.S.tabOn.borderBottom.includes("3px solid var(--accent)"));
});

test("endingOf reads the last deciding line of a run that ended, and nothing for a run that goes on", () => {
    const tl = (ev, extra) => Object.assign({seq: 1, ev, at: 1796000500, label: ev, step: "", by: "", text: ""}, extra);
    const base = Object.assign({}, DETAIL, {state: "failed"});
    const e = lib.endingOf(Object.assign({}, base, {timeline: [tl("start", {seq: 0, step: "2"}), tl("fail", {seq: 1, step: "2", by: "bob-session", text: "healthcheck 502"}), tl("stop", {seq: 2, step: "2", by: "ann", text: "stopped by hand"})]}));
    assert.strictEqual(e.ev, "stop", "the newest deciding line wins");
    assert.strictEqual(e.headline, "stopped at step 2");
    assert.strictEqual(e.by, "ann");
    assert.strictEqual(e.text, "stopped by hand");
    assert.strictEqual(lib.endingOf(Object.assign({}, base, {timeline: [tl("fail", {step: "3", text: "x"})]})).headline, "failed at step 3");
    assert.strictEqual(lib.endingOf(Object.assign({}, base, {state: "lapsed", timeline: [tl("go-lapsed")]})).headline, "nobody pressed the go in time");
    assert.strictEqual(lib.endingOf(Object.assign({}, base, {state: "declined", timeline: [tl("go-declined", {by: "ann"})]})).headline, "the go was declined");
    assert.strictEqual(lib.endingOf(Object.assign({}, base, {state: "declined", timeline: [tl("go-stale")]})).headline, "a newer version of the playbook is in force");
    assert.strictEqual(lib.endingOf(Object.assign({}, base, {state: "stood", timeline: [tl("stood", {step: "1"})]})).headline, "the run stands: it needs a decision");
    assert.strictEqual(lib.endingOf(Object.assign({}, base, {timeline: [tl("late-refused"), tl("start")]})), null, "a line that only gives context is no headline");
    assert.strictEqual(lib.endingOf(Object.assign({}, base, {state: "running", timeline: [tl("fail", {step: "1"})]})), null);
    assert.strictEqual(lib.endingOf(Object.assign({}, base, {state: "done", timeline: [tl("fail", {step: "1"})]})), null);
    assert.strictEqual(lib.endingOf(null), null);
    // the box is on the page, with the words and the reason, and none for a run that goes on
    const o = {account: (id) => id, now: 1796000600, root: ""};
    const page = texts(lib.RunPageView(h, Object.assign({}, base, {timeline: [tl("fail", {step: "2", by: "bob-session", text: "healthcheck 502"})]}), o)).join("|");
    assert.ok(page.includes("Why this run ended") && page.includes("failed at step 2") && page.includes("healthcheck 502") && page.includes("the last deciding line of the timeline"));
    assert.ok(!texts(lib.RunPageView(h, Object.assign({}, base, {state: "running", timeline: []}), o)).join("|").includes("Why this run ended"));
});

test("cardLink goes to the card that waits for a person, else to the thread, and only by a post id", () => {
    const base = {thread: POST1, go_card: POST2, stand_card: "c".repeat(26), state: "running"};
    assert.deepStrictEqual(lib.cardLink(Object.assign({}, base, {state: "requested"}), "/chat"), {href: "/chat/_redirect/pl/" + POST2, kind: "card", label: "Go to the card"});
    assert.strictEqual(lib.cardLink(Object.assign({}, base, {state: "stood"}), "").href, "/_redirect/pl/" + "c".repeat(26));
    assert.strictEqual(lib.cardLink(Object.assign({}, base, {expects: "go"}), "").href, "/_redirect/pl/" + POST2);
    assert.strictEqual(lib.cardLink(Object.assign({}, base, {expects: "card"}), "").href, "/_redirect/pl/" + "c".repeat(26));
    assert.deepStrictEqual(lib.cardLink(base, ""), {href: "/_redirect/pl/" + POST1, kind: "thread", label: "Open the thread"});
    assert.strictEqual(lib.cardLink(Object.assign({}, base, {state: "requested", go_card: "not a post id"}), "").kind, "thread", "no card id: the thread");
    assert.strictEqual(lib.cardLink({state: "requested", go_card: POST2}, "").kind, "card");
    assert.strictEqual(lib.cardLink({state: "running"}, ""), null);
    assert.strictEqual(lib.cardLink(null, ""), null);
});

test("askedOf finds the viewer's row of this run and the box says what is asked and that the press is on the card", () => {
    const row = {id: "run-abcdef12", expects: "go", expects_since: 1796000000, playbook: "delivery"};
    assert.strictEqual(lib.askedOf([{id: "x"}, row], "run-abcdef12"), row);
    assert.strictEqual(lib.askedOf([{id: "x"}], "run-abcdef12"), null);
    assert.strictEqual(lib.askedOf(null, "run-abcdef12"), null);
    assert.strictEqual(lib.askedOf({id: "run-abcdef12"}, "run-abcdef12"), null);
    const d = Object.assign({}, DETAIL, {state: "requested", thread: POST1, go_card: POST2});
    const view = lib.RunPageView(h, d, {account: (id) => id, now: 1796000600, root: "", asked: row});
    const all = texts(view).join("|");
    assert.ok(all.includes("You are asked: ") && all.includes("press the go on the card of this run") && all.includes("not on this page"));
    const card = anchors(view).filter((n) => texts(n).join("") === "Go to the card in chat");
    assert.strictEqual(card.length, 1);
    assert.strictEqual(card[0].props.href, "/_redirect/pl/" + POST2);
    assert.ok(!texts(lib.RunPageView(h, d, {account: (id) => id, root: ""})).join("|").includes("You are asked"));
    assert.strictEqual(lib.askedWhat({expects: "step", expects_step: "0100-a", current_what: "0100-a: build"}), "take step 0100-a: build");
});

test("the waits list links each row to its card in chat", () => {
    const rows = [{id: "run-aaaa0001", playbook: "pb", state: "requested", expects: "go", go_card: POST2, thread: POST1, version: 1, expects_since: 1796000000},
        {id: "run-bbbb0002", playbook: "pb", state: "running", expects: "step", expects_step: "1", current_what: "build", thread: POST1, version: 1}];
    const view = lib.WaitsView(h, rows, {now: 1796000100, root: "/chat", href: (r) => "/plug/ai-playbooks/" + r, nav() {}});
    const hrefs = anchors(view).map((n) => n.props.href).filter((x) => x.includes("_redirect"));
    assert.deepStrictEqual(hrefs, ["/chat/_redirect/pl/" + POST2, "/chat/_redirect/pl/" + POST1]);
    assert.ok(texts(view).join("|").includes("Go to the card in chat") && texts(view).join("|").includes("Open the thread in chat"));
    // the run and the playbook are real links
    assert.ok(anchors(view).some((n) => n.props.href === "/plug/ai-playbooks/run/run-aaaa0001") && anchors(view).some((n) => n.props.href === "/plug/ai-playbooks/pb"));
});

test("a run's page lists the facts of the request with its values, in the order of the names", () => {
    const d = Object.assign({}, DETAIL, {requested_by: "u9", trigger: "chat", go_by: "u8", go_at: 1796000300, values: {B: "2", A: "1"}});
    const view = lib.ValuesTable(h, d, {account: (id) => "name-of-" + id, now: 1796000400});
    const all = texts(view).join("|");
    assert.ok(all.includes("asked by name-of-u9") && all.includes("trigger: chat") && all.includes("go pressed by name-of-u8"));
    const th = []; walk(view, (n) => { if (n && n.type === "th") th.push(texts(n).join("")); });
    assert.deepStrictEqual(th, ["A", "B"]);
    assert.strictEqual(lib.ValuesTable(h, {values: null}, {account: (id) => id}), null);
});

test("the page keeps the step and the timeline filter in the address, and only a step of the run counts", () => {
    assert.deepStrictEqual(lib.runViewState("?step=2&tl=marks", ["1", "2"]), {step: "2", tl: "marks", events: false});
    assert.deepStrictEqual(lib.runViewState("?step=9&tl=zzz", ["1", "2"]), {step: "", tl: "all", events: false}, "a step the run does not have, a filter the page does not know");
    assert.deepStrictEqual(lib.runViewState("?step=<script>", ["1"]), {step: "", tl: "all", events: false});
    assert.deepStrictEqual(lib.runViewState("", undefined), {step: "", tl: "all", events: false});
    assert.strictEqual(lib.runViewState("?events=1", []).events, true, "the folded list of events is open when the address says so");
    assert.strictEqual(lib.queryString("?step=1&events=1", {events: ""}), "?step=1");
    assert.strictEqual(lib.queryString("?step=1", {tl: "marks"}), "?step=1&tl=marks");
    assert.strictEqual(lib.queryString("?tl=marks&step=1", {tl: "all"}), "?step=1");
    const tl = lib.timeline([{seq: 0, ev: "start", step: "1", at: 1}, {seq: 1, ev: "run-started", step: "", at: 2, plugin: true}, {seq: 2, ev: "done", step: "2", at: 3}]);
    assert.deepStrictEqual(lib.filterTimeline(tl, "all", "").map((e) => e.seq), [2, 1, 0]);
    assert.deepStrictEqual(lib.filterTimeline(tl, "step", "2").map((e) => e.seq), [2]);
    assert.deepStrictEqual(lib.filterTimeline(tl, "step", "").map((e) => e.seq), [2, 1, 0], "no step chosen: all of it");
    assert.deepStrictEqual(lib.filterTimeline(tl, "marks", "").map((e) => e.seq), [2, 0]);
    assert.deepStrictEqual(lib.filterTimeline(tl, "plugin", "").map((e) => e.seq), [1]);
    assert.deepStrictEqual(lib.filterTimeline(null, "marks", ""), []);
    // the page draws the chosen step on, and each box of the pipeline is a link that keeps the other keys
    const o = {account: (id) => id, search: "?tl=marks&step=2", nav() {}, href: (r) => "/plug/ai-playbooks/" + r};
    const view = lib.RunPageView(h, DETAIL, o);
    const on = []; walk(view, (n) => { if (n && n.props && n.props["aria-current"] === "true") on.push(n); });
    assert.strictEqual(on.length, 1);
    assert.ok(on[0].props.className.includes("aipb-job"));
    const step1 = anchors(view).find((n) => n.props.href === "/plug/ai-playbooks/run/0123456789abcdef?step=1&tl=marks");
    assert.ok(step1, "the other box keeps the filter of the timeline");
    const chips = btns(view).filter((b) => ["All", "This step", "Marks only", "Plugin events"].includes(texts(b).join("")));
    assert.deepStrictEqual(chips.map((b) => b.props["aria-pressed"]), [false, false, true, false]);
});

test("the title of the tab names the run, its playbook and its state", () => {
    assert.strictEqual(lib.runTitle(Object.assign({}, DETAIL, {state: "failed"})), "run 012345 · delivery · failed");
});

test("a row, a group and a playbook open by a real link when the view can make addresses, and by a button when it cannot", () => {
    const o = {now: 1796000100, withPlaybook: true, open() {}, openPlaybook() {}, href: (r) => "/plug/ai-playbooks/" + r, nav() {}};
    const card = lib.RunRowView(h, RUN, o);
    assert.deepStrictEqual(anchors(card).map((n) => n.props.href), ["/plug/ai-playbooks/run/0123456789abcdef"]);
    assert.strictEqual(btns(card).length, 0);
    const plain = lib.RunRowView(h, RUN, Object.assign({}, o, {href: undefined, nav: undefined}));
    assert.strictEqual(btns(plain).length, 1);
    const pb = lib.PlaybookCard(h, {name: "delivery", version: 1, runs: 0}, {account: (id) => id, href: o.href, nav: o.nav, openPlaybook() {}});
    assert.deepStrictEqual(anchors(pb).map((n) => n.props.href), ["/plug/ai-playbooks/delivery"]);
});

test("the runs list filters and sorts through the address and sends only what the server checks", () => {
    const day = (y, m, d, end) => Math.floor(new Date(y, m - 1, d + (end ? 1 : 0)).getTime() / 1000) - (end ? 1 : 0);
    assert.strictEqual(lib.dayTime("2026-12-01"), day(2026, 12, 1));
    assert.strictEqual(lib.dayTime("2026-12-01", true), day(2026, 12, 1, true));
    assert.strictEqual(lib.dayTime("2026-12-01", true) - lib.dayTime("2026-12-01") >= 23 * 3600 - 1, true);
    for (const bad of ["", "2026-13-01", "2026-02-30", "26-1-1", "2026-12-01x", "1970-01-01", undefined, "x"]) assert.strictEqual(lib.dayTime(bad), 0, String(bad));
    const st = lib.listState("?status=waits&by=alice&awaited=builder&since=2026-12-01&until=2026-12-05&rsort=duration&order=asc&page=2&playbook=delivery");
    assert.deepStrictEqual([st.status, st.by, st.awaited, st.since, st.until, st.rsort, st.order], ["waits", "alice", "builder", "2026-12-01", "2026-12-05", "duration", "asc"]);
    assert.strictEqual(lib.runsPath("/runs", st, 20), `/runs?limit=20&offset=20&status=waiting&playbook=delivery&started_by=alice&awaited=builder&since=${day(2026, 12, 1)}&until=${day(2026, 12, 5, true)}&sort=duration&order=asc&counts=1`);
    assert.strictEqual(lib.runsPath("/playbooks/x/runs", lib.listState("?by=bob&rsort=status"), 20), "/playbooks/x/runs?limit=20&offset=0&started_by=bob&sort=status&counts=1");
    // what the server would refuse never leaves the page: a bad value reads as no filter
    const bad = lib.listState("?by=a%20b&awaited=%3Bdrop&since=2026-02-30&until=x&rsort=name&order=up&status=any");
    assert.deepStrictEqual([bad.by, bad.awaited, bad.since, bad.until, bad.rsort, bad.order, bad.status], ["", "", "", "", "", "", "all"]);
    assert.strictEqual(lib.runsPath("/runs", bad, 20), "/runs?limit=20&offset=0&sort=start&order=desc&counts=1");
    assert.strictEqual(lib.runsFiltered(lib.listState("")), false);
    for (const q of ["?by=a", "?awaited=a", "?since=2026-01-01", "?until=2026-01-01", "?rsort=start", "?order=asc", "?status=active", "?playbook=x"]) assert.strictEqual(lib.runsFiltered(lib.listState(q)), true, q);
    // a change of any filter goes back to page 1 and a default is left out
    assert.strictEqual(lib.queryString("?page=3&status=active", {by: "alice"}), "?status=active&by=alice");
    assert.strictEqual(lib.queryString("?page=3&rsort=status", {order: "asc"}), "?rsort=status&order=asc");
    assert.strictEqual(lib.queryString("?by=alice&page=2", {by: ""}), "");
});

test("the filter bar holds the filters as removable tokens, takes a typed one on submit, and the sort and the order go through the address", () => {
    const calls = [], errs = [];
    const o = {now: NOW, open() {}, openPlaybook() {}, go: (c) => calls.push(c), setFilterError: (e) => errs.push(e)};
    const st = Object.assign({}, lib.listState("?by=alice&playbook=delivery&since=2026-12-01&rsort=duration&order=desc"));
    const view = lib.RunsPanel(h, st, {rows: RUNS60.slice(0, 3), total: 3}, o);
    // the tokens, in a fixed order, each with its own remove button
    const tokens = []; walk(view, (n) => { if (n && n.type === "span" && n.props.style === lib.S.token) tokens.push(n); });
    assert.deepStrictEqual(tokens.map((t) => texts(t)[0]), ["playbook = delivery", "started by = alice", "from = 2026-12-01"]);
    const xs = []; walk(view, (n) => { if (n && n.type === "button" && n.props.style === lib.S.tokenX) xs.push(n); });
    assert.deepStrictEqual(xs.map((x) => x.props["aria-label"]), ["remove the filter playbook = delivery", "remove the filter started by = alice", "remove the filter from = 2026-12-01", "clear all the filters"]);
    xs[1].props.onClick(); xs[3].props.onClick();
    assert.deepStrictEqual(calls, [{by: ""}, {playbook: "", by: "", awaited: "", since: "", until: ""}]);
    // typing a filter: applied, or said what is wrong
    const submit = (v) => { const f = []; walk(lib.RunsPanel(h, st, {rows: [], total: 0}, o), (n) => { if (n && n.type === "form") f.push(n); }); f[0].props.onSubmit({preventDefault() {}, target: {elements: {filter: {value: v}}}}); };
    calls.length = 0;
    submit("by=bob"); submit("to=2026-12-31"); submit("awaited = ops"); submit("by=Bad Name"); submit("when=now");
    assert.deepStrictEqual(calls, [{by: "bob"}, {until: "2026-12-31"}, {awaited: "ops"}]);
    assert.deepStrictEqual(errs.slice(0, 3), ["", "", ""]);
    assert.ok(errs[3].includes("A login") && errs[4].includes("is not a filter"));
    // the bar says what the form's input is for, and the error stays on screen
    const withErr = lib.RunsPanel(h, st, {rows: [], total: 0}, Object.assign({}, o, {filterError: "A day is written YYYY-MM-DD."}));
    assert.ok(texts(withErr).join("|").includes("A day is written YYYY-MM-DD."));
    // the sort and the order are not selects any more: a click on a head of the table sorts (see the test of the heads)
    const sel = []; walk(view, (n) => { if (n && n.type === "select") sel.push(n); });
    assert.strictEqual(sel.length, 0);
    // a plain address has no token and no clear-all
    const plain = []; walk(lib.RunsPanel(h, lib.listState(""), {rows: RUNS60.slice(0, 3), total: 3}, o), (n) => { if (n && n.type === "button" && n.props.style === lib.S.tokenX) plain.push(n); });
    assert.strictEqual(plain.length, 0, "nothing to clear");
    // "waiting for me" is the viewer's own list: an awaited token is not drawn
    assert.deepStrictEqual(lib.filterTokens(Object.assign({}, lib.listState(""), {status: "mine", awaited: "ops"}), "").map((t) => t.key), []);
});

test("a filter typed in the bar is read as a change of the address, and a wrong one is named", () => {
    for (const [text, want] of [["by=alice", {by: "alice"}], ["started by = alice", {by: "alice"}], ["started_by:alice", {by: "alice"}], ["awaited=ops-bot", {awaited: "ops-bot"}], ["playbook=db-vacuum", {playbook: "db-vacuum"}],
        ["from=2026-12-01", {since: "2026-12-01"}], ["since = 2026-12-01", {since: "2026-12-01"}], ["to=2026-12-31", {until: "2026-12-31"}], ["  BY = alice  ", {by: "alice"}]]) {
        assert.deepStrictEqual(lib.parseFilter(text, "").changes, want, text);
    }
    for (const [text, say] of [["", ""], ["alice", "Write a filter as name=value"], ["when=now", "is not a filter"], ["by=", "needs a value"], ["by=a b", "A login"], ["playbook=Bad_Name", "small letters"],
        ["from=2026-02-30", "YYYY-MM-DD"], ["to=tomorrow", "YYYY-MM-DD"], ["constructor=x", "is not a filter"], ["__proto__=x", "is not a filter"]]) {
        const r = lib.parseFilter(text, "");
        assert.strictEqual(r.changes, undefined, text);
        assert.ok(r.error.includes(say), text + ": " + r.error);
    }
    assert.ok(lib.parseFilter("playbook=db-vacuum", "db-vacuum").error.includes("one playbook"), "a playbook's own page does not filter by playbook");
    assert.deepStrictEqual(lib.parseFilter("by=alice", "db-vacuum").changes, {by: "alice"});
});
test("a playbook's card links its runs to the Runs tab filtered by it", () => {
    const o = {account: (id) => id, now: 1796000100, href: (r) => "/plug/ai-playbooks/" + r, nav() {}, openPlaybook() {}};
    const card = lib.PlaybookCard(h, {name: "delivery", version: 1, runs: 3, shared_at: 1796000000}, o);
    assert.deepStrictEqual(anchors(card).map((n) => [n.props.href, texts(n).join("")]), [["/plug/ai-playbooks/delivery", "delivery"], ["/plug/ai-playbooks/runs?playbook=delivery", "3 runs"]]);
    const none = lib.PlaybookCard(h, {name: "delivery", version: 1, runs: 0}, o);
    assert.deepStrictEqual(anchors(none).map((n) => n.props.href), ["/plug/ai-playbooks/delivery"]);
    assert.ok(texts(none).join("|").includes("0 runs"));
    assert.ok(texts(lib.PlaybookCard(h, {name: "delivery", version: 1, runs: 1}, Object.assign({}, o, {href: undefined}))).join("|").includes("1 run"));
});

test("an old link with status=waiting still shows what waits for the viewer", () => {
    assert.strictEqual(lib.listState("?status=waiting").status, "mine");
    assert.strictEqual(lib.listState("?status=waits").status, "waits");
    assert.strictEqual(lib.runsPath("/runs", lib.listState("?status=waits"), 20), "/runs?limit=20&offset=0&status=waiting&sort=start&order=desc&counts=1");
    assert.strictEqual(lib.runsPath("/runs", lib.listState("?status=waiting"), 20), "/runs?waits=me");
});

test("a period that ends before it begins is not asked, and the filters stay on screen with the words", () => {
    assert.strictEqual(lib.rangeBad(lib.listState("?since=2026-12-10&until=2026-12-01")), true);
    assert.strictEqual(lib.rangeBad(lib.listState("?since=2026-12-01&until=2026-12-01")), false);
    assert.strictEqual(lib.rangeBad(lib.listState("?since=2026-12-10")), false);
    const o = {now: NOW, open() {}, openPlaybook() {}, go() {}};
    const view = lib.RunsPanel(h, lib.listState("?since=2026-12-10&until=2026-12-01"), {rows: [], total: 0}, o);
    const all = texts(view).join("|");
    assert.ok(all.includes("The “from” day is after the “to” day") && all.includes("from = 2026-12-10") && all.includes("to = 2026-12-01"), "the dates are still there as tokens");
    // an answer of the server that refuses is said inside the panel, with the filters
    const err = lib.RunsPanel(h, lib.listState("?by=alice"), {rows: [], total: 0}, Object.assign({}, o, {error: "status is all, active, waiting or finished"}));
    assert.ok(texts(err).join("|").includes("status is all, active, waiting or finished") && texts(err).join("|").includes("started by = alice"));
    assert.ok(!texts(err).join("|").includes("No run matches"));
});

test("a playbook's own page is not filtered by its own name", () => {
    const own = Object.assign({}, lib.listState(""), {playbook: "delivery"});
    assert.strictEqual(lib.runsFiltered(own, "delivery"), false);
    assert.strictEqual(lib.runsFiltered(own, ""), true);
    assert.strictEqual(lib.runsFiltered(Object.assign({}, own, {by: "a"}), "delivery"), true);
    const o = {now: NOW, open() {}, openPlaybook() {}, go() {}, fixedPlaybook: "delivery"};
    const none = lib.RunsPanel(h, own, {rows: [], total: 0}, o);
    assert.ok(texts(none).join("|").includes("No run of this playbook yet."));
    let xs = 0; walk(none, (n) => { if (n && n.type === "button" && n.props.style === lib.S.tokenX) xs++; });
    assert.strictEqual(xs, 0, "the page's own playbook is no token, so there is nothing to clear");
    const calls = [];
    const filtered = lib.RunsPanel(h, Object.assign({}, own, {by: "alice"}), {rows: [], total: 0}, Object.assign({}, o, {go: (c) => calls.push(c)}));
    assert.ok(texts(filtered).join("|").includes("No run matches this filter"));
    const clear = []; walk(filtered, (n) => { if (n && n.type === "button" && n.props["aria-label"] === "clear all the filters") clear.push(n); });
    clear[0].props.onClick();
    assert.ok(!("playbook" in calls[0]) || calls[0].playbook === undefined, "the page's own playbook is not cleared");
});
test("the tab of a page that is not the tab itself says so, and a chip with nothing to act on is off", () => {
    const o = {href: (r) => "/plug/ai-playbooks/" + r, nav() {}};
    assert.strictEqual(anchors(lib.TabBar(h, "runs", o)).find((n) => n.props["aria-current"]).props["aria-current"], "page");
    assert.strictEqual(anchors(lib.TabBar(h, "runs", Object.assign({}, o, {exact: false}))).find((n) => n.props["aria-current"]).props["aria-current"], "true");
    const noStep = lib.RunPageView(h, Object.assign({}, DETAIL, {steps: [], timeline: []}), {account: (id) => id, search: ""});
    const chip = (v, text) => btns(v).find((b) => texts(b).join("") === text);
    assert.strictEqual(chip(noStep, "This step").props.disabled, true);
    assert.strictEqual(chip(noStep, "Marks only").props.disabled, undefined);
    const withStep = lib.RunPageView(h, DETAIL, {account: (id) => id, search: "?step=1"});
    assert.strictEqual(chip(withStep, "This step").props.disabled, undefined);
});

test("a failed refresh is told next to the time of the last one", () => {
    const o = {account: (id) => id, now: 1796000600, refreshedAt: 1796000500, onRefresh() {}, refreshFailed: "HTTP 502"};
    const all = texts(lib.RunPageView(h, Object.assign({}, DETAIL, {state: "running"}), o)).join("|");
    assert.ok(all.includes("could not refresh: HTTP 502") && all.includes("updated "));
    assert.ok(!texts(lib.RunPageView(h, Object.assign({}, DETAIL, {state: "running"}), Object.assign({}, o, {refreshFailed: ""}))).join("|").includes("could not refresh"));
});

// ── the end of a playbook and of a run (Decision 42): a state, a badge, a filter in the address, and the command that orders a card ──────────────

test("a cancelled run is finished, has its own badge with the word, and its page says who cancelled it and why", () => {
    assert.strictEqual(lib.stateWord("cancelled"), "cancelled");
    assert.strictEqual(lib.isFinished("cancelled"), true);
    assert.deepStrictEqual(lib.badgeOf({state: "cancelled"}), {word: "cancelled", tone: "neutral", glyph: "⊘"});
    assert.strictEqual(lib.runRow({id: "run-4589978166e80297", playbook: "p", state: "cancelled"}).finished, true);
    assert.strictEqual(lib.shouldPoll("cancelled", true), false);
    const tl = [{seq: 3, ev: "cancelled", at: 1796000500, label: "run cancelled", by: "carol", text: "a rehearsal"}, {seq: 2, ev: "go-ordered", at: 1796000400, label: "go card ordered"}];
    const e = lib.endingOf({state: "cancelled", timeline: tl});
    assert.strictEqual(e.headline, "the run was cancelled");
    assert.strictEqual(e.by, "carol");
    assert.strictEqual(e.text, "a rehearsal");
    const shown = texts(lib.EndingView(h, e, {state: "cancelled"}, {now: 1796000600})).join("|");
    assert.ok(shown.includes("the run was cancelled") && shown.includes("by carol") && shown.includes("a rehearsal"), shown);
    assert.strictEqual(lib.endingOf({state: "running", timeline: tl}), null, "a run that goes on has no ending");
});

test("the command that cancels a run is shown for a run of the plugin that has not ended, and nothing decides on the page", () => {
    const run = {id: "run-4589978166e80297", authority: "plugin", state: "running"};
    assert.strictEqual(lib.cancelHint(run), 'aipb playbook cancel run-4589978166e80297 --why "<the reason>"');
    assert.strictEqual(lib.cancelHint(Object.assign({}, run, {state: "requested"})), lib.cancelHint(run));
    for (const state of ["done", "stopped", "failed", "declined", "lapsed", "cancelled"]) assert.strictEqual(lib.cancelHint(Object.assign({}, run, {state})), "", state);
    assert.strictEqual(lib.cancelHint(Object.assign({}, run, {authority: "mirror"})), "", "a mirror run is stopped on its machine");
    assert.strictEqual(lib.cancelHint(Object.assign({}, run, {id: PAYLOAD})), "");
    assert.strictEqual(lib.cancelHint(null), "");
    const page = lib.RunPageView(h, Object.assign({}, DETAIL, run), {account: (id) => id, nav() {}, href: (r) => "/" + r});
    assert.ok(texts(page).join("|").includes("This page has no button that cancels"));
    assert.ok(!propNames(page).includes("onCancel"));
});

test("where the button that orders a card is shown, the run page and the playbook page do not say they have no such button", () => {
    const run = {id: "run-4589978166e80297", authority: "plugin", state: "running", may_cancel: true};
    const ask = h("button", {key: "b"}, "Request cancel…");
    const page = lib.RunPageView(h, Object.assign({}, DETAIL, run), {account: (id) => id, nav() {}, href: (r) => "/" + r, ask});
    const all = texts(page).join("|");
    assert.ok(!all.includes("has no button that cancels"), all);
    assert.ok(!all.includes("aipb playbook cancel"), "the command of a session is not repeated beside the button");
    assert.ok(all.includes("The button orders a card to the approvers; nothing changes until a person confirms it on the card."), all);
    const on = lib.archiveNote("old-one", {archived: true, archived_by: "carol"});
    for (const note of [on, lib.archiveNote("old-one", {archived: false})]) {
        const view = texts(lib.ArchiveView(h, note, true)).join("|");
        assert.ok(!view.includes("has no button") && !view.includes("aipb playbook"), view);
        assert.ok(view.includes("The button orders a card to the approvers; nothing changes until a person confirms it on the card."), view);
    }
});

test("the archived filter is in the address, and the list asks the server for the archived ones only when it is on", () => {
    assert.strictEqual(lib.listState("?archived=1").archived, true);
    for (const v of ["0", "yes", "", "true"]) assert.strictEqual(lib.listState("?archived=" + v).archived, false, v);
    assert.strictEqual(lib.listState("").archived, false);
    assert.strictEqual(lib.queryString("", {archived: "1"}), "?archived=1");
    assert.strictEqual(lib.queryString("?archived=1&q=x", {archived: ""}), "?q=x", "off is the plain address");
    assert.strictEqual(lib.queryString("?archived=1", {q: "a"}), "?q=a&archived=1", "other changes keep it");
    assert.strictEqual(lib.queryString("?status=active&archived=1", {}), "?status=active&archived=1", "its place in the address is fixed");
    assert.strictEqual(lib.queryString("?v=2&archived=1", {}), "?archived=1&v=2", "it comes before the version, as the list's own keys do")
    assert.strictEqual(lib.playbooksPath({archived: false}, 2), "/playbooks?n=2");
    assert.strictEqual(lib.playbooksPath({archived: true}, 2), "/playbooks?archived=1&n=2");
    assert.strictEqual(lib.playbooksPath(undefined, 0), "/playbooks?n=0");
});

test("the playbooks panel has the Archived chip, marked while it is on, and a card of an archived playbook says so", () => {
    const calls = [];
    const o = {account: (id) => id, now: 1796600000, openPlaybook() {}, go: (c) => calls.push(c)};
    const st = (x) => Object.assign({q: "", sort: "name", cat: ""}, x);
    const chip = (view) => { let f = null; walk(view, (n) => { if (n && n.type === "button" && texts(n).join("") === "Archived") f = n; }); return f; };
    const off = chip(lib.PlaybooksPanel(h, PBS, st({archived: false}), o));
    assert.strictEqual(off.props["aria-pressed"], false);
    off.props.onClick();
    assert.deepStrictEqual(calls.pop(), {archived: "1"});
    const on = chip(lib.PlaybooksPanel(h, PBS, st({archived: true}), o));
    assert.strictEqual(on.props["aria-pressed"], true);
    assert.deepStrictEqual(on.props.style, Object.assign({}, lib.S.chip, lib.S.chipOn), "the chip on is drawn as the others are");
    on.props.onClick();
    assert.deepStrictEqual(calls.pop(), {archived: ""});
    assert.ok(texts(lib.PlaybooksPanel(h, [], st({archived: true}), o)).join("|").includes("No playbook is archived."));
    assert.ok(texts(lib.PlaybooksPanel(h, [], st({archived: false}), o)).join("|").includes("No playbook yet"));
    const card = (p) => texts(lib.PlaybookCard(h, Object.assign({name: "old-one", version: 1, shared_by: "u1", shared_at: 1796000000}, p), o)).join("|");
    assert.ok(card({archived: true}).includes("archived"));
    assert.ok(!card({archived: false}).includes("archived"));
});

test("a playbook's page says whether it is archived and shows the exact command of the card; it has no button that archives", () => {
    const on = lib.archiveNote("old-one", {archived: true, archived_by: "carol"});
    assert.strictEqual(on.archived, true);
    assert.strictEqual(on.command, "aipb playbook archive old-one off");
    assert.ok(on.text.includes("takes no new runs") && on.text.includes("Archived by carol."));
    const off = lib.archiveNote("old-one", {archived: false});
    assert.strictEqual(off.command, "aipb playbook archive old-one");
    assert.strictEqual(off.text, "This playbook is not archived.");
    for (const bad of [null, undefined, {}, {archived: "yes"}, "x"]) assert.strictEqual(lib.archiveNote("old-one", bad), null);
    const view = lib.ArchiveView(h, on);
    const all = texts(view).join("|");
    assert.ok(all.includes("archived") && all.includes("aipb playbook archive old-one off") && all.includes("This page has no button that archives."), all);
    assert.ok(!propNames(view).includes("onClick"));
    assert.strictEqual(lib.ArchiveView(h, null), null);
    const evil = lib.ArchiveView(h, lib.archiveNote(PAYLOAD, {archived: true, archived_by: PAYLOAD}));
    assert.ok(texts(evil).join("|").includes(PAYLOAD), "drawn as text, never as markup");
});

// ── the runs look like GitLab's pipelines: a flat table with a strip of steps, a pipeline of jobs with the log of one ────────────────────────────────

const STRIP = [{id: "0100-build", state: "done"}, {id: "0200-migrate", state: "running"}, {id: "0300-wait", state: "waiting"}, {id: "0400-ship", state: "pending"}, {id: "0500-bad", state: "failed"}, {id: "0600-skip", state: "skipped"}];

test("the strip of a run has a segment for each step, shaped and written by its state, and says it in words for a reader that does not see it", () => {
    assert.deepStrictEqual(lib.stripOf({strip: STRIP}).map((x) => x.state), ["done", "running", "waiting", "pending", "failed", "skipped"]);
    // what is not a segment, or a state the page does not know, is cleaned: a strange state is pending, a segment with no id is dropped
    assert.deepStrictEqual(lib.stripOf({strip: [{id: "1", state: "zzz"}, {id: "", state: "done"}, null, "x", {id: "2", state: "__proto__"}, {id: "3"}]}), [{id: "1", state: "pending"}, {id: "2", state: "pending"}, {id: "3", state: "pending"}]);
    assert.deepStrictEqual(lib.stripOf({}), []);
    assert.deepStrictEqual(lib.stripOf(null), []);
    const view = lib.StepStrip(h, lib.stripOf({strip: STRIP}));
    const segs = []; walk(view, (n) => { if (n && n.type === "span" && n.props.role === "img") segs.push(n); });
    assert.deepStrictEqual(segs.map((x) => x.props["aria-label"]), ["step 0100-build: done", "step 0200-migrate: running", "step 0300-wait: waiting", "step 0400-ship: pending", "step 0500-bad: failed", "step 0600-skip: skipped"]);
    assert.deepStrictEqual(segs.map((x) => x.props.title), segs.map((x) => x.props["aria-label"]));
    // each state has its own look: no two share both the shape and the border
    const looks = new Set(segs.map((x) => JSON.stringify([x.props.style.borderRadius, x.props.style.border])));
    assert.strictEqual(looks.size, segs.length);
    assert.notStrictEqual(lib.Segment(h, "1", "failed").props.style.borderRadius, lib.Segment(h, "1", "done").props.style.borderRadius, "a failed step is a square, a done one a circle");
    const glyphs = []; walk(view, (n) => { if (n && n.type === "span" && n.props["aria-hidden"] === "true") glyphs.push(texts(n).join("")); });
    assert.deepStrictEqual(glyphs, ["✓", "▶", "…", "", "✕", "–"]);
    // a run with no strip (an older server) draws a dash, not an empty box
    assert.deepStrictEqual(texts(lib.StepStrip(h, [])), ["—"]);
    // every state of the server has a place in the table of looks
    for (const st of ["done", "running", "waiting", "pending", "failed", "stopped", "skipped", "off"]) assert.ok(lib.STEP_STATES[st], st);
});

test("a step of the run page is in the state the strip says, and without a strip in the one its mark says", () => {
    const d = {current_step: "2", strip: [{id: "1", state: "failed"}], steps: []};
    assert.strictEqual(lib.stepStateOf(d, {num: "1", what: "a", mark: "done"}), "failed", "the strip of the server is the one word");
    for (const [mark, cur, want] of [["done", "", "done"], ["run", "", "running"], ["rollback", "", "running"], ["stop", "", "stopped"], ["skip", "", "skipped"], ["off", "", "off"], ["wait", "2", "waiting"], ["wait", "9", "pending"], ["zz", "", "pending"]]) {
        assert.strictEqual(lib.stepStateOf({current_step: cur}, {num: "2", what: "b", mark}), want, mark + "/" + cur);
    }
});

test("a run's duration is its length when it ended and its age while it goes on, and a clock says it", () => {
    assert.strictEqual(lib.runDuration({state: "done", started_at: 100, last_at: 700}, 9999), 600);
    assert.strictEqual(lib.runDuration({state: "running", started_at: 100, last_at: 700}, 1000), 900);
    assert.strictEqual(lib.runDuration({state: "failed", started_at: 100, last_at: 0}, 9999), 0, "an ended run with no later line took no time");
    assert.strictEqual(lib.runDuration({state: "running", started_at: 0}, 1000), -1);
    assert.strictEqual(lib.runDuration({state: "running", started_at: 2000}, 1000), -1, "a start in the future is no age");
    assert.deepStrictEqual(["0", 9, 65, 3600, 3725, 90061, -1, "x", NaN, Infinity].map(lib.clock), ["00:00:00", "00:00:09", "00:01:05", "01:00:00", "01:02:05", "25:01:01", "", "", "", ""]);
    assert.strictEqual(lib.runRow({id: "run-aaaaaaaa", state: "running", started_at: 100}, 160).duration, 60);
    assert.strictEqual(lib.runRow({id: "run-aaaaaaaa", state: "running", started_at: 100, last_at: 150}, 160).lastTs, 150);
    assert.strictEqual(lib.runRow({id: "run-aaaaaaaa", state: "running", started_at: 100}, 160).lastTs, 100, "no last line: the start");
});

test("the list is flat, newest first as the server sent it, and is grouped by playbook only for ?group=playbook", () => {
    assert.strictEqual(lib.listState("").group, "");
    assert.strictEqual(lib.listState("?group=playbook").group, "playbook");
    assert.strictEqual(lib.listState("?group=zzz").group, "", "an unknown group is none");
    assert.strictEqual(lib.queryString("?group=playbook", {group: ""}), "");
    assert.strictEqual(lib.queryString("?status=active", {group: "playbook"}), "?status=active&group=playbook");
    assert.strictEqual(lib.runsFiltered(lib.listState("?group=playbook"), ""), false, "a group is no filter");
    // the rows come in the order the server sent them: the same playbook twice apart stays apart, and there is no heading
    const rows = [Object.assign({}, RUN, {id: "run-aaaaaaaaaaaa", playbook: "delivery"}), Object.assign({}, RUN, {id: "run-bbbbbbbbbbbb", playbook: "other"}), Object.assign({}, RUN, {id: "run-cccccccccccc", playbook: "delivery"})];
    const o = {now: NOW, open() {}, openPlaybook() {}, go() {}};
    const flat = lib.RunsPanel(h, lib.listState(""), {rows, total: 3}, o);
    const order = (v) => { const out = []; walk(v, (n) => { if (n && n.type === "tbody") out.push(n.props.key); }); return out; };
    assert.deepStrictEqual(order(flat), ["run-aaaaaaaaaaaa", "run-bbbbbbbbbbbb", "run-cccccccccccc"]);
    let heads = 0; walk(flat, (n) => { if (n && n.props && n.props.style === lib.S.group) heads++; });
    assert.strictEqual(heads, 0);
    // a sort or an order that is chosen is as flat as the default
    assert.deepStrictEqual(order(lib.RunsPanel(h, lib.listState("?rsort=duration&order=desc"), {rows, total: 3}, o)), order(flat));
    // the switch makes the groups: delivery first with two runs
    const grouped = lib.RunsPanel(h, lib.listState("?group=playbook"), {rows, total: 3}, o);
    assert.deepStrictEqual(order(grouped), ["run-aaaaaaaaaaaa", "run-cccccccccccc", "run-bbbbbbbbbbbb"]);
    heads = 0; walk(grouped, (n) => { if (n && n.props && n.props.style === lib.S.group) heads++; });
    assert.strictEqual(heads, 2);
    // on a playbook's own page a group has no meaning
    const own = lib.RunsPanel(h, lib.listState("?group=playbook"), {rows, total: 3}, Object.assign({}, o, {fixedPlaybook: "delivery"}));
    heads = 0; walk(own, (n) => { if (n && n.props && n.props.style === lib.S.group) heads++; });
    assert.strictEqual(heads, 0);
});

test("a row of the list shows the strip, the duration and how long ago, quiet for a run that is over, and nothing in the action cell decides", () => {
    const run = Object.assign({}, RUN, {id: "run-aaaaaaaaaaaa", strip: STRIP, started_at: NOW - 3000, last_at: NOW - 120});
    const row = lib.RunRowView(h, run, {now: NOW, account: (id) => "name-of-" + id, open() {}, openPlaybook() {}});
    const all = texts(row).join("|");
    assert.ok(all.includes("00:50:00") && all.includes("2 min ago") && all.includes("name-of-u1"), all);
    let segs = 0; walk(row, (n) => { if (n && n.props && n.props.role === "img") segs++; });
    assert.strictEqual(segs, 6);
    const cells = []; walk(row, (n) => { if (n && n.type === "td") cells.push(n); });
    assert.strictEqual(cells.length, 5);
    assert.deepStrictEqual(texts(cells[4]), ["no action"], "the cell for what a person may do with a run is kept, and empty");
    assert.deepStrictEqual(btns(cells[4]), []);
    // the strip carries no text of a step: only the id and the word
    assert.ok(!texts(cells[3]).join("|").includes("ship it"));
    // the glyph and the duration have their meaning in a title, so a glyph is never the only signal
    const titled = []; walk(row, (n) => { if (n && n.props && n.props.title && ["duration", "last activity"].includes(n.props.title)) titled.push(n.props.title); });
    assert.deepStrictEqual(titled, ["duration", "last activity"]);
});

const JOBS_RUN = Object.assign({}, RUN, {state: "running", current_step: "0200-migrate", current_what: "run the migration", current_by: "", current_who: "bob", waiting_since: 1796000300, strip: [{id: "0100-build", state: "done"}, {id: "0200-migrate", state: "waiting"}, {id: "0300-ship", state: "pending"}],
    steps: [{num: "0100-build", what: "0100-build: build it", who: "alice", mark: "done", by: "alice-session", at: 1796000200, why: "line one\nline two\nbuilt ok"},
        {num: "0200-migrate", what: "run the migration", who: "bob", mark: "wait"}, {num: "0300-ship", what: "ship it", who: "carol", mark: "wait"}],
    timeline: [{seq: 0, ev: "start", step: "0100-build", by: "alice-session", at: 1796000100, label: "step 0100-build started by alice-session"},
        {seq: 1, ev: "pinged", step: "0200-migrate", by: "carol", at: 1796000330, plugin: true, label: "pinged by carol (0200-migrate)"},
        {seq: 2, ev: "done", step: "0100-build", by: "alice-session", at: 1796000200, text: "built ok", label: "step 0100-build done by alice-session"},
        {seq: 3, ev: "notified", step: "0200-migrate", by: "p", at: 1796000300, plugin: true, label: "bob was asked"}]});

test("a job of the pipeline has its state, its id, its text, who and how long; the steps are a chain and the boxes are links", () => {
    const jobs = lib.stepJobs(JOBS_RUN, 1796000900);
    assert.deepStrictEqual(jobs.map((j) => [j.id, j.state, j.text, j.who, j.duration]), [["0100-build", "done", "build it", "alice", 100], ["0200-migrate", "waiting", "run the migration", "bob", -1], ["0300-ship", "pending", "ship it", "carol", -1]]);
    // a step that runs is as old as the line that started it
    const running = lib.stepJobs(Object.assign({}, JOBS_RUN, {strip: [{id: "0100-build", state: "running"}]}), 1796000400);
    assert.strictEqual(running[0].duration, 300);
    assert.deepStrictEqual(lib.stepJobs(null, 1), []);
    const view = lib.Pipeline(h, jobs, "0200-migrate", {at: (id) => "run/x?step=" + id, nav() {}, href: (r) => "/plug/ai-playbooks/" + r});
    assert.strictEqual(view.type, "ol");
    assert.strictEqual(view.props.className, "aipb-pipe");
    const boxes = anchors(view);
    assert.deepStrictEqual(boxes.map((a) => a.props.href), ["/plug/ai-playbooks/run/x?step=0100-build", "/plug/ai-playbooks/run/x?step=0200-migrate", "/plug/ai-playbooks/run/x?step=0300-ship"]);
    assert.deepStrictEqual(boxes.map((a) => a.props["aria-current"]), [undefined, "true", undefined], "the selected job is marked by aria-current");
    const first = texts(boxes[0]).join("|");
    for (const want of ["done", "0100-build", "build it", "alice-session", "00:01:40"]) assert.ok(first.includes(want), want + " in " + first);
    assert.ok(texts(boxes[1]).join("|").includes("waiting") && texts(boxes[1]).join("|").includes("bob"));
    // the word of the state is written in every box; a skipped one is dimmed and says skipped
    const skipped = lib.Pipeline(h, [{id: "9", text: "t", who: "w", state: "skipped", duration: -1, by: ""}], "", {at: (id) => "r?step=" + id, nav() {}, href: (r) => r});
    assert.ok(anchors(skipped)[0].props.className.includes("aipb-skipped") && texts(skipped).join("|").includes("skipped"));
    assert.ok(texts(lib.Pipeline(h, [], "", {})).join("").includes("could not be read"));
    // a step of a loop body carries its pass on its box and in its log
    const loopJob = lib.stepJobs(Object.assign({}, JOBS_RUN, {steps: [{num: "0200-migrate", what: "run the migration", who: "bob", mark: "run", iter: 2, by: "bob-session", at: 1796000180, why: ""}],
        timeline: [{seq: 0, ev: "start", step: "0200-migrate", by: "bob-session", at: 1796000180, label: "step 0200-migrate started by bob-session", iter: 2}]}), 1796000900);
    assert.strictEqual(loopJob[0].iter, 2);
    assert.ok(texts(lib.Pipeline(h, loopJob, "0200-migrate", {at: (id) => "run/x?step=" + id, nav() {}, href: (r) => "/plug/ai-playbooks/" + r})).join("|").includes("iteration 2"));
    assert.ok(texts(lib.JobLog(h, loopJob[0], lib.timeline([{seq: 0, ev: "start", step: "0200-migrate", by: "bob-session", at: 1796000180, label: "step 0200-migrate started by bob-session", iter: 2}]), {account: (id) => id, now: 1796000900})).join("|").includes("iteration 2"));
    // a click keeps the page: a plain click moves inside it
    const moved = [];
    const live = lib.Pipeline(h, jobs, "", {at: (id) => "run/x?step=" + id, nav: (r) => moved.push(r), href: (r) => "/plug/ai-playbooks/" + r});
    anchors(live)[2].props.onClick({button: 0, preventDefault() {}});
    assert.deepStrictEqual(moved, ["run/x?step=0300-ship"]);
});

test("the step in view is the one in the address, else the step in hand, else the first that failed, else the last", () => {
    const jobs = (states) => states.map((st, i) => ({id: "s" + i, state: st}));
    assert.strictEqual(lib.selectedStep(jobs(["done", "waiting", "pending"]), "s2", "s0"), "s0", "the address first");
    assert.strictEqual(lib.selectedStep(jobs(["done", "waiting", "pending"]), "s1", ""), "s1", "then the step in hand");
    assert.strictEqual(lib.selectedStep(jobs(["done", "failed", "failed"]), "", ""), "s1", "no step in hand: the first that failed");
    assert.strictEqual(lib.selectedStep(jobs(["done", "stopped", "pending"]), "", ""), "s1", "a stopped one counts as failed");
    assert.strictEqual(lib.selectedStep(jobs(["done", "done", "done"]), "", ""), "s2", "else the last");
    assert.strictEqual(lib.selectedStep(jobs(["pending", "pending", "pending"]), "", ""), "s0", "a run that has not begun: its first step, not its last");
    assert.strictEqual(lib.selectedStep(jobs(["done", "pending", "pending"]), "", ""), "s2", "one that has begun and has no step in hand: the last");
    assert.strictEqual(lib.selectedStep(jobs(["done"]), "nope", "nope"), "s0", "a step the run does not have is not chosen");
    assert.strictEqual(lib.selectedStep([], "", ""), "");
    assert.strictEqual(lib.selectedStep(null, undefined, undefined), "");
    // on the page: no step in the address shows the step in hand; the address shows another
    const log = (search) => { const v = lib.RunPageView(h, JOBS_RUN, {account: (id) => id, search, now: 1796000900, nav() {}, href: (r) => "/" + r}); const out = []; walk(v, (n) => { if (n && n.type === "section" && n.props.id === "job-log") out.push(n.props["aria-label"]); }); return out; };
    assert.deepStrictEqual(log(""), ["log of step 0200-migrate"]);
    assert.deepStrictEqual(log("?step=0100-build"), ["log of step 0100-build"]);
    assert.deepStrictEqual(log("?step=nope"), ["log of step 0200-migrate"]);
});

test("the log of a step has who, when, the proof as written with a copy, and the journal of the step with the newest last", () => {
    const copied = [];
    const o = {account: (id) => "name-of-" + id, now: 1796000900, copy: (t) => copied.push(t)};
    const job = lib.stepJobs(JOBS_RUN, 1796000900)[0];
    const entries = lib.timeline(JOBS_RUN.timeline).filter((e) => e.step === "0100-build");   // newest first, as the page has them
    const view = lib.JobLog(h, job, entries, o);
    const all = texts(view).join("|");
    for (const want of ["done", "0100-build", "build it", "who: alice", "marked by alice-session", "took 00:01:40", "proof", "Journal of this step"]) assert.ok(all.includes(want), want + " in " + all);
    // the proof keeps its lines in a monospace block that scrolls, which a keyboard reaches
    const pre = []; walk(view, (n) => { if (n && n.type === "pre") pre.push(n); });
    assert.strictEqual(pre.length, 1);
    assert.deepStrictEqual(texts(pre[0]), ["line one\nline two\nbuilt ok"]);
    assert.strictEqual(pre[0].props.style, lib.S.logBox);
    assert.strictEqual(lib.S.logBox.whiteSpace, "pre-wrap");
    assert.strictEqual(lib.S.logBox.overflow, "auto");
    assert.strictEqual(lib.S.logBox.maxHeight, 40 * 18, "about 40 lines");
    assert.strictEqual(pre[0].props.tabIndex, 0);
    const copy = btns(view); assert.deepStrictEqual(copy.map((b) => texts(b).join("")), ["Copy"]);
    copy[0].props.onClick();
    assert.deepStrictEqual(copied, ["line one\nline two\nbuilt ok"]);
    // the journal lines of this step only, the newest last
    const lines = []; walk(view, (n) => { if (n && n.props && n.props.role === "log") walk(n, (x) => { if (x.type === "div" && x.props.style === lib.S.logLine) lines.push(texts(x).join("")); }); });
    assert.strictEqual(lines.length, 2);
    assert.ok(lines[0].includes("started by alice-session") && lines[1].includes("done by alice-session") && lines[1].includes("built ok"), lines.join("\n"));
    assert.ok(!lines.join("").includes("pinged"), "a line of another step is not here");
    // a step with no proof says so, with no copy button; no step at all is no log
    const bare = lib.JobLog(h, lib.stepJobs(JOBS_RUN, 1)[1], [], Object.assign({}, o, {since: {step: "0200-migrate", ts: 1796000300, held: false}}));
    assert.ok(texts(bare).join("|").includes("No proof or reason yet.") && texts(bare).join("|").includes("waiting 10 min ago") && texts(bare).join("|").includes("No line of the journal names this step yet."));
    assert.strictEqual(btns(bare).length, 0);
    assert.strictEqual(lib.JobLog(h, null, [], o), null);
});

test("the run page has the pipeline before the log, the folded events after, and no button that agrees, starts, stops, cancels or confirms", () => {
    const d = Object.assign({}, JOBS_RUN, {authority: "plugin", may_ping: true});
    const view = lib.RunPageView(h, d, {account: (id) => id, now: 1796000900, search: "?step=0100-build", nav() {}, href: (r) => "/" + r, onPing() {}, copy() {}, onRefresh() {}, onToggleEvents() {}});
    const kinds = []; walk(view, (n) => { if (n && n.type === "ol" && n.props.className === "aipb-pipe") kinds.push("pipeline"); if (n && n.type === "section" && n.props.id === "job-log") kinds.push("log"); if (n && n.type === "details") kinds.push("events"); });
    assert.deepStrictEqual(kinds, ["pipeline", "log", "events"]);
    const labels = btns(view).filter((b) => b.props["aria-pressed"] === undefined).map((b) => texts(b).join("")).sort();
    assert.deepStrictEqual(labels, ["Copy", "Ping", "↻ Refresh"].sort(), "only copy, the ping that only asks, and refresh");
    for (const word of ["Agree", "Start", "Stop", "Cancel", "Confirm", "Approve", "Go"]) assert.ok(!labels.includes(word), word);
    // the events are folded unless the address opens them, and the fold is told to the address
    const fold = (search) => { const out = []; walk(lib.RunPageView(h, d, {account: (id) => id, search, now: 1796000900}), (n) => { if (n && n.type === "details") out.push(n); }); return out[0]; };
    assert.strictEqual(fold("").props.open, undefined);
    assert.strictEqual(fold("?events=1").props.open, true);
    const told = []; const f = lib.RunPageView(h, d, {account: (id) => id, now: 1796000900, onToggleEvents: (x) => told.push(x)}); const det = []; walk(f, (n) => { if (n && n.type === "details") det.push(n); });
    det[0].props.onToggle({target: {open: true}}); det[0].props.onToggle({target: {open: false}});
    assert.deepStrictEqual(told, [true], "a toggle that changes nothing is not told");
});

test("the chip 'This step' is on whenever a step is in view, also the default one, and filters the events by it", () => {
    const d = Object.assign({}, JOBS_RUN);
    const view = lib.RunPageView(h, d, {account: (id) => id, search: "?tl=step", now: 1796000900});
    const chip = btns(view).find((b) => texts(b).join("") === "This step");
    assert.strictEqual(chip.props.disabled, undefined);
    const shown = []; walk(view, (n) => { if (n && n.type === "details") walk(n, (x) => { if (x.type === "div" && x.props.style === lib.S.card) shown.push(texts(x).join("|")); }); });
    assert.strictEqual(shown.length, 2, "the two lines of the default step 0200-migrate");
    assert.ok(shown.every((t) => t.includes("0200-migrate") || t.includes("bob was asked")));
    const none = lib.RunPageView(h, Object.assign({}, JOBS_RUN, {steps: [], strip: []}), {account: (id) => id});
    assert.strictEqual(btns(none).find((b) => texts(b).join("") === "This step").props.disabled, true, "no step in view, nothing to filter by");
});

test("a run that is not finished shows two labelled blocks: the step in hand and who is waited for or working", () => {
    const now = 1796000900;
    const blocks = (d, extra) => {
        const out = {};
        const v = lib.RunPageView(h, d, Object.assign({account: (id) => id, now}, extra || {}));
        walk(v, (n) => { if (n && n.type === "section" && n.props && ["Step in hand", "Waiting for", "Working"].includes(n.props["aria-label"])) out[n.props["aria-label"]] = texts(n).join("|"); });
        return {view: v, out};
    };
    const LONG = "roll every storage volume over to the new primary node and wait until the cluster settles";
    // a role waits for the step in hand: the block says its say, the next says who waits and since when; the long do is said once, in the pipeline
    const sayRun = Object.assign({}, JOBS_RUN, {current_say: "turn the storage over", current_what: "0200-migrate: " + LONG,
        steps: [{num: "0100-build", what: "0100-build: build it", who: "alice", mark: "done", by: "alice-session", at: 1796000200, why: "built ok"},
            {num: "0200-migrate", what: "0200-migrate: " + LONG, who: "bob", mark: "wait"}, {num: "0300-ship", what: "ship it", who: "carol", mark: "wait"}]});
    const role = blocks(sayRun, {search: "?step=0100-build"});
    assert.deepStrictEqual(Object.keys(role.out), ["Step in hand", "Waiting for"]);
    assert.ok(role.out["Step in hand"].includes("Step in hand") && role.out["Step in hand"].includes("0200-migrate") && role.out["Step in hand"].includes("turn the storage over"), role.out["Step in hand"]);
    assert.ok(!role.out["Step in hand"].includes(LONG), "the block says the step's say, not its do: " + role.out["Step in hand"]);
    assert.ok(role.out["Waiting for"].includes("Waiting for") && role.out["Waiting for"].includes("bob (role)") && role.out["Waiting for"].includes("waiting 10 min ago"), role.out["Waiting for"]);
    const all = texts(role.view).join("|");
    assert.strictEqual(all.split(LONG).length - 1, 1, "the long do is said once (in the pipeline), not repeated: " + all);
    assert.ok(all.indexOf("Step in hand") < all.indexOf("Pipeline") && all.indexOf("Waiting for") < all.indexOf("Pipeline"));
    // a step without a say falls back to the first line of its do in the first block
    const plain = blocks(Object.assign({}, sayRun, {current_say: "", current_what: "0200-migrate: first line of the do"}));
    assert.ok(plain.out["Step in hand"].includes("0200-migrate") && plain.out["Step in hand"].includes("first line of the do"), plain.out["Step in hand"]);
    // a person's own step is a person, not a role; the kind comes from the server's lookup
    const person = blocks(Object.assign({}, JOBS_RUN, {current_who: "alice", current_who_kind: "person"}));
    assert.ok(person.out["Waiting for"].includes("alice (person)") && !person.out["Waiting for"].includes("alice (role)"), person.out["Waiting for"]);
    const roleWho = blocks(Object.assign({}, JOBS_RUN, {current_who: "infra", current_who_kind: ""}));
    assert.ok(roleWho.out["Waiting for"].includes("infra (role)"), roleWho.out["Waiting for"]);
    // a session holds the step: the block is titled Working and names the session
    const held = blocks(Object.assign({}, JOBS_RUN, {current_by: "infra-1", current_say: "turn the storage over"}));
    assert.deepStrictEqual(Object.keys(held.out), ["Step in hand", "Working"]);
    assert.ok(held.out["Working"].includes("Working") && held.out["Working"].includes("session infra-1") && held.out["Working"].includes("working 10 min ago"), held.out["Working"]);
    // a person is expected: an approver and what is asked of them
    const asked = blocks(Object.assign({}, RUN, {state: "requested", current_step: "", current_what: "", current_who: "", waiting_since: 0}));
    assert.deepStrictEqual(Object.keys(asked.out), ["Waiting for"]);
    assert.ok(asked.out["Waiting for"].includes("an approver") && asked.out["Waiting for"].includes("press the go on the card of this run"), asked.out["Waiting for"]);
    const stood = blocks(Object.assign({}, JOBS_RUN, {state: "stood", current_say: "turn the storage over"}));
    assert.ok(stood.out["Waiting for"].includes("an approver") && stood.out["Waiting for"].includes("decide what to do with the run that stands"), stood.out["Waiting for"]);
    const reagree = blocks(Object.assign({}, JOBS_RUN, {reagree_card: "abcdefghijklmnopqrstuvwxyz"}));
    assert.deepStrictEqual(Object.keys(reagree.out), ["Step in hand", "Waiting for"]);
    assert.ok(reagree.out["Waiting for"].includes("an approver") && reagree.out["Waiting for"].includes("press the re-agreement card: the playbook changed while this run goes on"), reagree.out["Waiting for"]);
    // a queued run, or one with neither a step nor an actor, shows no block; a finished run shows neither
    assert.deepStrictEqual(Object.keys(blocks(Object.assign({}, RUN, {state: "queued", current_step: "", current_what: "", current_who: "", current_by: "", waiting_since: 0, queue_position: 2, queue_length: 3, lock: "prod"})).out), []);
    assert.deepStrictEqual(Object.keys(blocks(Object.assign({}, RUN, {state: "running", current_step: "", current_what: "", current_who: "", current_by: "", steps: []})).out), []);
    // a finished run shows neither block, and a run with no actor only the step in hand
    assert.deepStrictEqual(Object.keys(blocks(Object.assign({}, JOBS_RUN, {state: "done"})).out), []);
    assert.deepStrictEqual(Object.keys(blocks(Object.assign({}, JOBS_RUN, {current_who: "", current_by: ""})).out), ["Step in hand"]);
});

test("a tab without a way to make addresses still links to its status, and a list has keys", () => {
    const tabs = []; walk(lib.RunTabs(h, "all", {go() {}}), (n) => { if (n && n.type === "a") tabs.push(n.props.href); });
    assert.deepStrictEqual(tabs, ["?status=mine", "?", "?status=active", "?status=waits", "?status=finished", "?status=stale"]);
    const withCount = []; walk(lib.RunTabs(h, "all", {go() {}, counts: {all: 3}}), (n) => { if (n && n.type === "a") withCount.push(n.children.map((c) => (typeof c === "string" ? c : c.props.key))); });
    assert.deepStrictEqual(withCount[1], ["All", "n"], "the count has a key beside the word");
});

// ── the Share button ────────────────────────────────────────────────────────────────────────────────────────────────────────

test("copyAddress hands the exact address to the clipboard, and falls back to a field when the clipboard is refused or missing", async () => {
    const url = "https://chat.example/team/ai-playbooks/runs?status=active&sort=start&page=2#top";
    const got = [];
    assert.strictEqual(await lib.copyAddress({writeText: (t) => { got.push(t); return Promise.resolve(); }}, url), "copied");
    assert.deepStrictEqual(got, [url]);   // the full address with its query and hash, untouched
    assert.strictEqual(await lib.copyAddress({writeText: () => Promise.reject(new Error("denied"))}, url), "manual");
    assert.strictEqual(await lib.copyAddress({writeText: () => { throw new Error("not allowed"); }}, url), "manual");
    assert.strictEqual(await lib.copyAddress({}, url), "manual");
    assert.strictEqual(await lib.copyAddress(undefined, url), "manual");
});

test("the Share button says Copied in a live region, and shows a field with the address only when the copy was refused", () => {
    const url = "https://chat.example/team/ai-playbooks/run/run-0123456789ab?step=0200-x";
    const view = (phase) => lib.ShareView(h, {phase, url}, {onShare() {}});
    const live = (v) => { const out = []; walk(v, (n) => { if (n && n.props && n.props["aria-live"]) out.push(n); }); return out; };
    const field = (v) => { const out = []; walk(v, (n) => { if (n && n.type === "input") out.push(n); }); return out; };
    assert.deepStrictEqual(live(view("idle")).map((n) => texts(n).join("")), [""]);   // the region exists before it speaks, so a reader announces the change
    assert.deepStrictEqual(live(view("copied")).map((n) => [n.props["aria-live"], texts(n).join("")]), [["polite", "Copied"]]);
    assert.strictEqual(field(view("idle")).length + field(view("copied")).length, 0);
    const manual = field(view("manual"));
    assert.strictEqual(manual.length, 1);
    assert.strictEqual(manual[0].props.value, url);
    assert.strictEqual(manual[0].props.readOnly, true);
    let selected = 0;
    manual[0].props.onFocus({target: {select: () => { selected++; }}});
    assert.strictEqual(selected, 1);
    const pressed = []; const btn = []; walk(lib.ShareView(h, {phase: "idle", url: ""}, {onShare: () => pressed.push(1)}), (n) => { if (n && n.type === "button") btn.push(n); });
    assert.strictEqual(btn.length, 1);
    assert.strictEqual(texts(btn[0]).join(""), "Share");
    btn[0].props.onClick();
    assert.strictEqual(pressed.length, 1);
});

test("the frame puts the Share button once next to the tabs on every page", () => {
    const theme = lib.themeOf(() => "");
    const o = {href: (r) => "/x/" + r, nav() {}, share: lib.ShareView(h, {phase: "idle", url: ""}, {onShare() {}})};
    for (const active of ["playbooks", "runs"]) {
        const page = lib.PageFrame(h, theme, active, null, o);
        const shares = []; walk(page, (n) => { if (n && n.type === "button" && texts(n).join("") === "Share") shares.push(n); });
        assert.strictEqual(shares.length, 1, active);
    }
    const bare = lib.PageFrame(h, theme, "runs", null, {href: (r) => r, nav() {}});   // a frame without it still draws the tabs
    const navs = []; walk(bare, (n) => { if (n && n.type === "nav") navs.push(n); });
    assert.strictEqual(navs.length, 1);
});

// ── asking for a card from the page (Decision 46) ───────────────────────────────────────────────────────────────────────────

const askOf = (st, o) => lib.AskView(h, st, Object.assign({key: "k", label: "Request cancel…", title: "t", field: "Reason", root: "/chat", onOpen() {}, onClose() {}, onText() {}, onSend() {}}, o || {}));
const buttonsOf = (v) => { const out = []; walk(v, (n) => { if (n && n.type === "button") out.push(n); }); return out; };

test("a cancel request is a button that opens a one-line form; it only orders a card, and says nothing changes until a press", () => {
    const calls = [];
    const closed = askOf({open: false}, {onOpen: () => calls.push("open")});
    assert.deepStrictEqual(buttonsOf(closed).map((b) => [texts(b).join(""), b.props["aria-expanded"]]), [["Request cancel…", "false"]]);
    buttonsOf(closed)[0].props.onClick();
    const open = askOf({open: true, text: "wrong host"}, {onSend: () => calls.push("send"), onClose: () => calls.push("close"), onText: (t) => calls.push("text:" + t)});
    const input = []; walk(open, (n) => { if (n && n.type === "input") input.push(n); });
    assert.strictEqual(input.length, 1);
    assert.strictEqual(input[0].props.maxLength, lib.ASK_WHY_MAX);
    assert.strictEqual(input[0].props.value, "wrong host");
    input[0].props.onChange({target: {value: "x"}});
    assert.ok(texts(open).join(" ").includes("Nothing changes until one of the approvers presses the card"));
    const [send, close] = buttonsOf(open);
    assert.deepStrictEqual([texts(send).join(""), send.props.disabled, texts(close).join("")], ["Send the request", false, "Close"]);
    let prevented = 0;
    open.props.onSubmit({preventDefault: () => prevented++});
    close.props.onClick();
    assert.deepStrictEqual(calls, ["open", "text:x", "send", "close"]);
    assert.strictEqual(prevented, 1);
    // an empty (or blank) reason is not sent, and a busy form does not send twice
    assert.strictEqual(buttonsOf(askOf({open: true, text: "   "}))[0].props.disabled, true);
    const busy = askOf({open: true, text: "r", busy: true});
    assert.deepStrictEqual(buttonsOf(busy).map((b) => [texts(b).join(""), b.props.disabled]), [["Sending…", true], ["Close", true]]);
    let sent = 0;
    askOf({open: true, text: "   "}, {onSend: () => sent++}).props.onSubmit({preventDefault() {}});
    askOf({open: true, text: "r", busy: true}, {onSend: () => sent++}).props.onSubmit({preventDefault() {}});
    assert.strictEqual(sent, 0);
});

test("once a card is ordered the control shows where it is and no button, from this press or from the server; a refusal shows its reason", () => {
    for (const v of [askOf({card: POST1}), askOf({open: false}, {card: POST1})]) {
        assert.strictEqual(buttonsOf(v).length, 0);
        const a = []; walk(v, (n) => { if (n && n.type === "a") a.push(n); });
        assert.deepStrictEqual(a.map((n) => n.props.href), ["/chat/_redirect/pl/" + POST1]);
        assert.ok(texts(v).join("").includes("A card was sent to the approvers in the thread") && texts(v).join("").includes("Nothing changes until"));
        assert.strictEqual(v.props["aria-live"], "polite");
    }
    const noId = askOf({card: "not an id"});   // a value that is not a post id never becomes a link
    const links = []; walk(noId, (n) => { if (n && n.type === "a") links.push(n); });
    assert.strictEqual(links.length, 0);
    const refused = askOf({open: true, text: "r", error: "this run is over already (done): nothing is left to cancel"});
    const alert = []; walk(refused, (n) => { if (n && n.props && n.props.role === "alert") alert.push(texts(n).join("")); });
    assert.deepStrictEqual(alert, ["this run is over already (done): nothing is left to cancel"]);
});

test("an archive request is one button that orders the card, named for the state, and its title says archiving hides and keeps the history", () => {
    const calls = [];
    const archive = askOf({}, {label: "Request archive", field: "", title: "Orders a card for the approvers. Archiving hides the playbook from the list and keeps its versions, runs and history; nothing is deleted.", onSend: () => calls.push("send")});
    const [b] = buttonsOf(archive);
    assert.strictEqual(texts(b).join(""), "Request archive");
    assert.ok(b.props.title.includes("hides the playbook") && b.props.title.includes("keeps its versions, runs and history") && b.props.title.includes("nothing is deleted"));
    b.props.onClick();
    assert.deepStrictEqual(calls, ["send"]);
    assert.strictEqual(buttonsOf(askOf({busy: true}, {field: ""}))[0].props.disabled, true);
});

test("the run page and the row of a run that is not finished carry the request; a finished run, a mirror and a page without it do not", () => {
    const ask = h("div", {className: "the-ask"}, "ASK");
    const has = (v) => { let n = 0; walk(v, (x) => { if (x && x.props && x.props.className === "the-ask") n++; }); return n; };
    const live = Object.assign({}, DETAIL, {authority: "plugin", state: "running", may_cancel: true});
    assert.strictEqual(has(lib.RunPageView(h, live, {account: (id) => id, now: NOW, ask})), 1);
    assert.strictEqual(has(lib.RunPageView(h, Object.assign({}, live, {state: "done"}), {account: (id) => id, now: NOW, ask})), 0, "a finished run has nothing to cancel");
    assert.strictEqual(has(lib.RunPageView(h, Object.assign({}, live, {authority: "mirror"}), {account: (id) => id, now: NOW, ask})), 0, "the tool keeps a mirror");
    assert.strictEqual(has(lib.RunPageView(h, live, {account: (id) => id, now: NOW})), 0);
    const row = (r, o) => lib.RunRowView(h, r, Object.assign({now: NOW, open() {}, account: (id) => id}, o));
    const asked = [];
    const mk = (r) => { asked.push(r.id); return ask; };
    assert.strictEqual(has(row(Object.assign({}, RUNS60[0], {authority: "plugin", state: "running", may_cancel: true}), {ask: mk})), 1);
    assert.strictEqual(has(row(Object.assign({}, RUNS60[0], {authority: "plugin", state: "done", may_cancel: true}), {ask: mk})), 0);
    assert.strictEqual(has(row(Object.assign({}, RUNS60[0], {authority: "mirror", state: "running", may_cancel: true}), {ask: mk})), 0);
    assert.strictEqual(asked.length, 1);
});

test("the only routes the page posts to are the start, the ping and the five requests (D82 adds the two that order a withdraw card); none of them is a route that carries out an act", () => {
    const src = require("node:fs").readFileSync(require.resolve("../webapp/main.js"), "utf8");
    const routes = [...src.matchAll(/(?:postApi\(|\{path: )`([^`]+)`/g)].map((m) => m[1].replace(/\$\{[^}]*\}/g, "{}")).sort();
    assert.deepStrictEqual(routes, ["/grants/{}/withdraw-request", "/permissions/{}/withdraw-request", "/playbooks/{}/archive-request", "/playbooks/{}/runs", "/runs/cancel-batch/card", "/runs/{}/cancel-request", "/runs/{}/ping"]);
    assert.ok(src.includes('postApi("/sources/import"'), "the re-import is the one other post");
});

test("the runs panel hands the request to the rows of its table, so a run that is not finished has it in its actions cell", () => {
    const rows = [Object.assign({}, RUNS60[0], {authority: "plugin", state: "running", may_cancel: true}), Object.assign({}, RUNS60[1], {authority: "plugin", state: "done"})];
    const seen = [];
    const o = {now: NOW, open() {}, openPlaybook() {}, go() {}, href: (r) => "/x/" + r, nav() {}, ask: (r) => { seen.push(r.id); return h("div", {className: "the-ask"}, "ASK"); }};
    const panel = lib.RunsPanel(h, lib.listState(""), {rows, total: 2}, o);
    let n = 0; walk(panel, (x) => { if (x && x.props && x.props.className === "the-ask") n++; });
    assert.strictEqual(n, 1);
    assert.deepStrictEqual(seen, [rows[0].id]);
});

test("the request to cancel is drawn only for a viewer who may (may_cancel), on the run page and in the row; an open card is still shown to anyone", () => {
    const ask = h("div", {className: "the-ask"}, "ASK");
    const has = (v) => { let n = 0; walk(v, (x) => { if (x && x.props && x.props.className === "the-ask") n++; }); return n; };
    const live = Object.assign({}, DETAIL, {authority: "plugin", state: "running"});
    const page = (extra) => lib.RunPageView(h, Object.assign({}, live, extra), {account: (id) => id, now: NOW, ask});
    assert.strictEqual(has(page({may_cancel: true})), 1);
    assert.strictEqual(has(page({may_cancel: false})), 0, "a viewer who would be refused sees no button");
    assert.strictEqual(has(page({})), 0, "only a true is a yes");
    assert.strictEqual(has(page({may_cancel: "yes"})), 0);
    assert.strictEqual(has(page({may_cancel: false, cancel_card: "c".repeat(26)})), 1, "the card that is open is shown to whoever looks");
    assert.ok(texts(page({may_cancel: false})).join("|").includes("This page has no button that cancels"), "a viewer who may not is told how a card is ordered");
    const row = (r) => lib.RunRowView(h, Object.assign({}, RUNS60[0], {authority: "plugin", state: "running"}, r), {now: NOW, open() {}, account: (id) => id, ask: () => ask});
    assert.strictEqual(has(row({may_cancel: true})), 1);
    assert.strictEqual(has(row({may_cancel: false})), 0);
    assert.strictEqual(has(row({})), 0);
});

test("a click on a head of the table sorts by it: the first click takes the server's own order, the next turns it round, and both are in the address", () => {
    const base = lib.listState("");
    assert.deepStrictEqual(lib.sortOf(base), {key: "start", order: "desc"});
    assert.deepStrictEqual(lib.sortOf(lib.listState("?rsort=playbook")), {key: "playbook", order: "asc"});
    assert.deepStrictEqual(lib.sortOf(lib.listState("?rsort=playbook&order=desc")), {key: "playbook", order: "desc"});
    assert.deepStrictEqual(lib.sortClick(base, "status"), {rsort: "status", order: ""});
    assert.deepStrictEqual(lib.sortClick(lib.listState("?rsort=status"), "status"), {rsort: "status", order: "desc"});
    assert.deepStrictEqual(lib.sortClick(lib.listState("?rsort=status&order=desc"), "status"), {rsort: "status", order: "asc"});
    assert.deepStrictEqual(lib.sortClick(base, "start"), {rsort: "start", order: "asc"}, "newest first is the default, so the click turns it");
    assert.deepStrictEqual(lib.sortClick(lib.listState("?rsort=start&order=asc"), "start"), {rsort: "", order: ""}, "and back to the plain address");
    assert.strictEqual(lib.queryString("?status=active", lib.sortClick(base, "duration")), "?status=active&rsort=duration");
    assert.strictEqual(lib.queryString("?status=active&rsort=duration", lib.sortClick(lib.listState("?rsort=duration"), "duration")), "?status=active&rsort=duration&order=asc");
    // the table: a head is a link with the sort of the address as aria-sort, and a click goes through `go`
    const calls = [];
    const sort = {state: lib.sortOf(lib.listState("?rsort=status")), at: (k) => "/runs" + lib.queryString("", lib.sortClick(lib.listState("?rsort=status"), k)), go: (k) => calls.push(k)};
    const table = lib.RunsView(h, RUNS60.slice(0, 2), {now: NOW, open() {}, sort});
    const ths = []; walk(table, (n) => { if (n && n.type === "th" && n.props["aria-sort"]) ths.push(n); });
    assert.deepStrictEqual(ths.map((t) => [texts(t).join(""), t.props["aria-sort"]]), [["Status ▲ ◷ ▦", "ascending"], ["Run", "none"], ["Started by", "none"]]);
    const links = []; walk(table, (n) => { if (n && n.type === "a" && n.props.title && n.props.title.startsWith("sort by")) links.push(n); });
    assert.deepStrictEqual(links.map((a) => a.props.title), ["sort by status", "sort by duration", "sort by last activity", "sort by playbook", "sort by the time the run began"]);
    assert.strictEqual(links[0].props.href, "/runs?rsort=status&order=desc");
    links[1].props.onClick({button: 0, preventDefault() {}});
    assert.deepStrictEqual(calls, ["duration"]);
    // a table with no sort (a group of the grouped view, the list of a playbook) has plain heads
    const plain = []; walk(lib.RunsView(h, RUNS60.slice(0, 1), {now: NOW, open() {}}), (n) => { if (n && n.type === "th" && n.props["aria-sort"]) plain.push(n); });
    assert.strictEqual(plain.length, 0);
});

test("the tab of what waits for the viewer is first, and is marked when something waits and the tab is not the one open", () => {
    assert.deepStrictEqual(lib.RUN_TABS.map((t) => t[1]), ["Waiting for me", "All", "Active", "Waiting for anyone", "Finished", "Stale"]);
    const tab = (current, mine) => { let out = null; walk(lib.RunTabs(h, current, {go() {}, counts: {mine}}), (n) => { if (n && n.type === "a" && texts(n).join("").startsWith("Waiting for me")) out = n; }); return out; };
    assert.strictEqual(tab("all", 3).props.style, lib.S.tabHot);
    assert.strictEqual(tab("all", 3).props.title, "3 cards wait for you");
    assert.strictEqual(tab("all", 0).props.style, lib.S.tab, "nothing waits: no mark");
    assert.strictEqual(tab("mine", 3).props.style, lib.S.tabOn, "the open tab is the open tab");
    let hot = null; walk(tab("all", 3), (n) => { if (n && n.type === "span" && n.props.style === lib.S.countHot) hot = n; });
    assert.ok(hot, "the count of a tab that is marked is marked too");
});

test("what waits for the viewer lists the cards that are of no run, with their words and their card", () => {
    const CARD = "d".repeat(26);
    const rows = [{id: "", playbook: "roll", version: 0, expects: "standing", expects_what: "on", expects_since: NOW - 600, card: CARD},
        {id: "", playbook: "", expects: "grant", expects_what: "off builder folder:ops", expects_since: NOW - 300, card: CARD},
        {id: "", playbook: "roll", version: 3, expects: "agree", expects_since: NOW - 120, card: CARD},
        {id: "", playbook: "roll", expects: "order", expects_what: "archive", expects_since: NOW - 60, card: CARD},
        Object.assign({}, WAITS[0], {expects: "reagree", card: CARD}), Object.assign({}, WAITS[0], {expects: "order", expects_what: "cancel", card: "e".repeat(26)})];
    const view = lib.WaitsView(h, rows, {now: NOW, open() {}, openPlaybook() {}, root: "/chat"});
    const all = texts(view).join("|");
    for (const want of ["press the card that gives the standing agreement of this playbook", "press the card of the grant: off builder folder:ops", "press the card that agrees the latest version",
        "press the card that archives this playbook", "press the re-agreement card", "press the card that cancels this run", "version 3"]) assert.ok(all.includes(want), want + " in " + all);
    const hrefs = []; walk(view, (n) => { if (n && n.type === "a" && n.props.target === "_blank") hrefs.push(n.props.href); });
    assert.strictEqual(hrefs.length, 6, "each wait has its card in chat");
    assert.strictEqual(hrefs[0], "/chat/_redirect/pl/" + CARD);
    // the two rows of one run keep their own keys
    const keys = view.children.map((c) => c.props.key);
    assert.strictEqual(new Set(keys).size, keys.length, keys.join());
    // the card of a run's row is its own card, before the run's go card
    assert.strictEqual(lib.cardLink({state: "requested", go_card: "a".repeat(26), card: CARD}, "").href, "/_redirect/pl/" + CARD);
    // a kind the page does not know is still a sentence, and a card that is not a post id is no link
    assert.ok(texts(lib.WaitsView(h, [{id: "", expects: "other", expects_since: NOW, card: "<b>"}], {now: NOW, open() {}, openPlaybook() {}})).join("|").includes("something is expected of you"));
});

test("the run page links the re-agreement card when the server gives one", () => {
    const REAGREE = "r".repeat(26);
    const o = {account: (id) => id, now: NOW, root: "/chat", nav() {}, href: (r) => "/" + r};
    const links = (d) => { const out = []; walk(lib.RunPageView(h, d, o), (n) => { if (n && n.type === "a" && n.props.target === "_blank") out.push([texts(n).join(""), n.props.href]); }); return out; };
    assert.ok(links(Object.assign({}, DETAIL, {reagree_card: REAGREE})).some(([t, href]) => t === "Open the re-agreement card" && href === "/chat/_redirect/pl/" + REAGREE));
    assert.ok(!links(DETAIL).some(([t]) => t.includes("re-agreement")), "no card, no link");
    assert.ok(!links(Object.assign({}, DETAIL, {reagree_card: "<script>"})).some(([t]) => t.includes("re-agreement")), "only a post id is a card");
    // and a viewer who is asked for it is told on the run page
    const asked = lib.AskedView(h, {id: DETAIL.id, expects: "reagree", expects_since: NOW - 30, card: REAGREE}, DETAIL, o);
    assert.ok(texts(asked).join("|").includes("press the re-agreement card"));
    let hit = null; walk(asked, (n) => { if (n && n.type === "a") hit = n.props.href; });
    assert.strictEqual(hit, "/chat/_redirect/pl/" + REAGREE);
});

test("the page of a playbook goes from the top: title with badges, what waits for you, runs, start, steps, README, then the folds, shut unless the address opens them", () => {
    const PLAN = {title: "t", goal: "g", steps: [{num: 1, who: "builder", what: "do it"}]};
    const d = {name: "roll", version: {n: 3, shared_by: "u", shared_at: 1790000000, plan: PLAN, text: "TEXT-OF-THE-PLAYBOOK", files: []}, versions: [{n: 1, files: 1, shared_by: "u", shared_at: 1}, {n: 3, files: 1, shared_by: "u", shared_at: 2}],
        cmp: 1, agreement: {approvers: ["alice"], edge_set: true, agreement: {version: 3, agreed_by_name: "alice", agreed_at: 1790000000, digest: "d".repeat(64)}},
        standing: {has_block: true, status: "active", until: 1796000000, history: []}, archive: {archived: true},
        waits: [Object.assign({}, WAITS[0], {playbook: "roll"}), Object.assign({}, WAITS[1], {playbook: "other"})]};
    const marks = {};
    const o = (open) => ({open, account: (id) => id, href: (r) => "/" + r, nav() {}, now: NOW, openPlaybook() {}, runs: h("div", {className: "x-runs"}, "RUNS"), start: h("div", {className: "x-start"}, "START"),
        readme: h("div", {className: "x-readme"}, "README"), files: [h("div", {className: "x-file"}, "FILE")], archiveAsk: h("div", {className: "x-arch"}, "ARCH"), onFold: (k, on) => { marks[k] = on; }, onPick() {}, onCompare() {}});
    const order = (view) => { const out = []; walk(view, (n) => {
        if (n && n.type === "h1") out.push("h1:" + texts(n).join(""));
        else if (n && n.type === "h2" && n.props.style === lib.S.h2) out.push("h2:" + texts(n).join(""));
        else if (n && n.type === "summary") out.push("fold:" + texts(n).join(""));
        else if (n && n.props && typeof n.props.className === "string" && n.props.className.startsWith("x-")) out.push(n.props.className);
    }); return out; };
    const page = (dd, open) => h("div", {}, lib.PlaybookPageView(h, dd, o(open)));
    const closed = page(d, []);
    assert.deepStrictEqual(order(closed), ["h1:roll", "h2:Waiting for you on this playbook", "h2:Runs", "x-runs", "h2:Start", "x-start", "h2:Steps", "h2:README", "x-readme",
        "fold:Playbook text", "fold:Files", "fold:Changes", "fold:Versions", "fold:Agreement, standing agreement and archive", "fold:What the agreement does not protect against"]);
    const all = texts(closed).join("|");
    for (const word of ["agreed v3", "archived", "standing agreement until"]) assert.ok(all.includes(word), word + " in " + all);
    assert.ok(!all.includes("TEXT-OF-THE-PLAYBOOK") && !all.includes("What this does not protect against: a press") && !all.includes("FILE"), "shut folds hold nothing");
    // only this playbook's waits are listed
    assert.ok(all.includes("roll") && texts(closed).filter((t) => t === "other").length === 0);
    // an open fold shows its content, and a press on its summary goes to the address
    const opened = page(d, ["text", "threats", "files"]);
    const oall = texts(opened).join("|");
    assert.ok(oall.includes("TEXT-OF-THE-PLAYBOOK") && oall.includes("What this does not protect against: a press") && oall.includes("FILE"));
    const details = []; walk(opened, (n) => { if (n && n.type === "details") details.push([n.props.id, n.props.open === true]); });
    assert.deepStrictEqual(details, [["sec-text", true], ["sec-files", true], ["sec-changes", false], ["sec-versions", false], ["sec-agreement", false], ["sec-threats", true]]);
    const det = []; walk(closed, (n) => { if (n && n.type === "details" && n.props.id === "sec-text") det.push(n); });
    det[0].props.onToggle({target: {open: true}});
    assert.deepStrictEqual(marks, {text: true});
    det[0].props.onToggle({target: {open: false}});   // a toggle that changes nothing is not a move
    assert.deepStrictEqual(marks, {text: true});
    // no waits, no section; not agreed, not archived, no standing: the badges say so
    const quiet = page(Object.assign({}, d, {waits: [], agreement: {approvers: [], edge_set: true, line: "l"}, standing: {has_block: false}, archive: {archived: false}}), []);
    const qall = texts(quiet).join("|");
    assert.ok(!qall.includes("Waiting for you on this playbook") && qall.includes("not agreed") && !qall.includes("standing agreement until"));
    assert.deepStrictEqual(lib.playbookBadges(null, null, null), []);
});

test("the folds that are open are in the address (?open=), only the known ones, in a fixed order", () => {
    assert.deepStrictEqual(lib.openSections(""), []);
    assert.deepStrictEqual(lib.openSections("?open=files,text"), ["text", "files"]);
    assert.deepStrictEqual(lib.openSections("?open=text,bogus,__proto__,threats,text"), ["text", "threats"]);
    assert.strictEqual(lib.openAfter("?open=text", "files", true), "text,files");
    assert.strictEqual(lib.openAfter("?open=text,files", "text", false), "files");
    assert.strictEqual(lib.openAfter("", "text", false), "");
    assert.strictEqual(lib.queryString("?v=2&open=text", {open: lib.openAfter("?v=2&open=text", "versions", true)}), "?v=2&open=text%2Cversions");
    assert.strictEqual(lib.queryString("?v=2&open=text", {open: lib.openAfter("?v=2&open=text", "text", false)}), "?v=2", "the last fold shut leaves no ?open=");
});

test("what a playbook is, at its top: agreed to a version or not agreed, archived, standing agreement with its end", () => {
    assert.deepStrictEqual(lib.playbookBadges({agreement: {version: 4}}, {status: "none"}, {archived: false}), [{tone: "ok", word: "agreed v4"}]);
    assert.deepStrictEqual(lib.playbookBadges({agreement: null}, {status: "expired"}, {archived: true}), [{tone: "wait", word: "not agreed"}, {tone: "neutral", word: "archived"}]);
    const b = lib.playbookBadges({agreement: {version: 1}}, {status: "active", until: 1796000000}, null);
    assert.strictEqual(b[1].tone, "info");
    assert.ok(b[1].word.startsWith("standing agreement until "));
    assert.strictEqual(lib.playbookBadges({agreement: {version: 1}}, {status: "active"}, null)[1].word, "standing agreement", "a standing agreement with no term has no end to say");
});

test("what the request posts: the route of each kind, the reason trimmed, the state of an archive; the words of its button; the card a refusal names", () => {
    assert.deepStrictEqual(lib.askRequest("cancel", "run-0123456789ab", "", "  wrong host \n"), {path: "/runs/run-0123456789ab/cancel-request", body: {why: "wrong host"}});
    assert.deepStrictEqual(lib.askRequest("archive", "old-one", "on", "ignored"), {path: "/playbooks/old-one/archive-request", body: {state: "on"}});
    assert.deepStrictEqual(lib.askRequest("archive", "old-one", "off"), {path: "/playbooks/old-one/archive-request", body: {state: "off"}});
    assert.strictEqual(lib.askRequest("cancel", "a/b", "", "r").path, "/runs/a%2Fb/cancel-request");   // a target is escaped, never a path of its own
    assert.deepStrictEqual([lib.askLabel("cancel", ""), lib.askLabel("archive", "on"), lib.askLabel("archive", "off")], ["Request cancel…", "Request archive", "Request restore"]);
    assert.ok(lib.askTitle("archive", "on").includes("hides the playbook") && lib.askTitle("archive", "on").includes("nothing is deleted"));
    assert.ok(lib.askTitle("archive", "off").includes("back to the list") && lib.askTitle("cancel", "").includes("only when one of them presses it"));
    assert.strictEqual(lib.askRefusedCard(Object.assign(new Error("x"), {body: {card: POST1}}), ""), POST1);
    assert.strictEqual(lib.askRefusedCard(new Error("x"), POST2), POST2);
    assert.strictEqual(lib.askRefusedCard(Object.assign(new Error("x"), {body: {error: "no card here"}}), ""), "");
});

test("a refused post keeps the body the plugin sent, so the page can name the open card", async () => {
    const post = lib.makePost(() => Promise.resolve({ok: false, status: 409, json: () => Promise.resolve({error: "asked for already", card: POST1})}), "/api", () => "tok");
    await assert.rejects(post("/runs/x/cancel-request", {why: "w"}), (e) => e.message === "asked for already" && e.body.card === POST1);
});

test("Share copies the address as it is in the bar, with the query and the hash, for two seconds", () => {
    assert.strictEqual(lib.shareUrl({href: "https://chat.example/t/ai-playbooks/runs?status=active&page=2#top", pathname: "/t/ai-playbooks/runs"}), "https://chat.example/t/ai-playbooks/runs?status=active&page=2#top");
    assert.strictEqual(lib.shareUrl(undefined), "");
    assert.strictEqual(lib.SHARE_MS, 2000);
    const manual = lib.ShareView(h, {phase: "manual", url: "u"}, {onShare() {}});
    const region = []; walk(manual, (n) => { if (n && n.props && n.props["aria-live"]) region.push(texts(n).join("")); });
    assert.deepStrictEqual(region, [""], "a refused copy does not say Copied");
});

test("the address of a standing agreement page is /permission/<id>, and an old /aipb address maps to it", () => {
    assert.strictEqual(lib.permissionIdOf("/plug/ai-playbooks/permission/12"), "12");
    assert.strictEqual(lib.permissionIdOf("/aipb/permission/12/"), "12");
    assert.strictEqual(lib.permissionIdOf("/plug/ai-playbooks/permission/0"), "");
    assert.strictEqual(lib.permissionIdOf("/plug/ai-playbooks/permission/x"), "");
    assert.deepStrictEqual(lib.viewOf("/plug/ai-playbooks/permission/12"), {view: "permission", id: "12", name: ""});
    assert.deepStrictEqual(lib.viewOf("/aipb/permission/7"), {view: "permission", id: "7", name: ""});
    assert.strictEqual(lib.oldAddress("/aipb/permission/12", "", "", ""), "/plug/ai-playbooks/permission/12");
    assert.strictEqual(lib.viewOf("/plug/ai-playbooks/run/run-abcdef12").view, "run");
    assert.strictEqual(lib.viewOf("/plug/ai-playbooks/delivery").view, "playbook");
});

test("the run page names the standing agreement it began under and links its page", () => {
    const o = {account: (id) => id, nav() {}, href: (rel) => "/plug/ai-playbooks/" + rel, openPlaybook() {}};
    const view = lib.RunPageView(h, Object.assign({}, DETAIL, {standing_id: 7}), o);
    const text = texts(view).join("|");
    assert.ok(text.includes("standing agreement #7"), text.slice(0, 300));
    let link = null;
    walk(view, (n) => { if (n && n.type === "a" && texts(n).join("") === "standing agreement #7") link = n; });
    assert.ok(link && link.props.href === "/plug/ai-playbooks/permission/7");
    assert.ok(!texts(lib.RunPageView(h, Object.assign({}, DETAIL, {standing_id: 0}), o)).join("|").includes("standing agreement #"));
});

test("StandingView shows the status and links every standing agreement of the playbook's history", () => {
    const o = {href: (rel) => "/plug/ai-playbooks/" + rel, nav() {}};
    const s = {playbook: "roll", has_block: true, status: "active", term: "2h", until: 1796007200,
        standing: {id: 9, given_by: "alice", term: "2h", until: 1796007200, state: "active"},
        history: [{id: 9, given_by: "alice", given_at: 1796000000, term: "2h", until: 1796007200, state: "active"},
            {id: 4, given_by: "carol", given_at: 1795000000, state: "withdrawn", withdrawn_why: "withdrawn on the card of carol"}]};
    const view = lib.StandingView(h, s, o);
    const text = texts(view).join("|");
    assert.ok(text.includes("active") && text.includes("@alice") && text.includes("term 2h"), text);
    assert.ok(text.includes("by @alice · term 2h · until " + lib.when(1796007200) + " · active"), text);
    assert.ok(text.includes("by @carol · no term · withdrawn"), text);
    const links = [];
    walk(view, (n) => { if (n && n.type === "a") links.push([texts(n).join(""), n.props.href]); });
    assert.deepStrictEqual(links, [["standing agreement #9", "/plug/ai-playbooks/permission/9"],
        ["standing agreement #4", "/plug/ai-playbooks/permission/4"]]);
    assert.ok(texts(lib.StandingView(h, {has_block: false, history: []}, o)).join("|").includes("no autorun: block"));
    assert.ok(texts(lib.StandingView(h, {has_block: true, status: "none", history: []}, o)).join("|").includes("No standing agreement"));
    assert.ok(texts(lib.StandingView(h, null, o)).join("|").includes("loading…"));
});

test("the address of a grant page is /grant/<id>, and an old /aipb address maps to it", () => {
    assert.strictEqual(lib.grantIdOf("/plug/ai-playbooks/grant/12"), "12");
    assert.strictEqual(lib.grantIdOf("/aipb/grant/12/"), "12");
    assert.strictEqual(lib.grantIdOf("/plug/ai-playbooks/grant/0"), "");
    assert.strictEqual(lib.grantIdOf("/plug/ai-playbooks/grant/x"), "");
    assert.deepStrictEqual(lib.viewOf("/plug/ai-playbooks/grant/12"), {view: "grant", id: "12", name: ""});
    assert.deepStrictEqual(lib.viewOf("/aipb/grant/7"), {view: "grant", id: "7", name: ""});
    assert.strictEqual(lib.oldAddress("/aipb/grant/12", "", "", ""), "/plug/ai-playbooks/grant/12");
});

test("the run page names the grant it began under and links its page", () => {
    const o = {href: (rel) => "/plug/ai-playbooks/" + rel, nav() {}, account: (x) => x, copy() {}, root: () => "", now: 1796000200};
    const view = lib.RunPageView(h, Object.assign({}, DETAIL, {grant_id: 7}), o);
    const text = texts(view).join("|");
    assert.ok(text.includes("grant #7"), text.slice(0, 400));
    let link = null;
    walk(view, (n) => { if (n && n.type === "a" && texts(n).join("") === "grant #7") link = n; });
    assert.ok(link && link.props.href === "/plug/ai-playbooks/grant/7");
    assert.ok(!texts(lib.RunPageView(h, Object.assign({}, DETAIL, {grant_id: 0}), o)).join("|").includes("grant #"));
});

test("the request for a withdraw card posts to the page's own route and says what it does (D82)", () => {
    assert.deepStrictEqual(lib.askRequest("withdraw-standing", 9, "", ""), {path: "/permissions/9/withdraw-request", body: {}});
    assert.deepStrictEqual(lib.askRequest("withdraw-grant", "5", "", ""), {path: "/grants/5/withdraw-request", body: {}});
    assert.strictEqual(lib.askRequest("withdraw-grant", "a/b", "", "").path, "/grants/a%2Fb/withdraw-request");
    assert.strictEqual(lib.askLabel("withdraw-standing", ""), "Request withdraw");
    assert.strictEqual(lib.askLabel("withdraw-grant", ""), "Request withdraw");
    // the card says who presses it: the Confirmers, as the post of the thread does (D82)
    const sent = texts(lib.AskView(h, {card: "c1"}, {key: "k", label: "Request withdraw", title: "t", field: "", root: "/chat", who: "Confirmers"})).join("|");
    assert.ok(sent.includes("sent to the Confirmers") && sent.includes("one of the Confirmers presses"), sent);
    assert.ok(texts(lib.AskView(h, {card: "c1"}, {key: "k", label: "Request cancel…", title: "t", field: "Reason", root: "/chat"})).join("|").includes("sent to the approvers"));
    assert.ok(/withdraw card/.test(lib.askTitle("withdraw-grant", "")) && /nothing changes|only when/i.test(lib.askTitle("withdraw-grant", "")));
});

test("the page of a standing agreement and of a grant offers the request only to who may and only while it stands (D82)", () => {
    const o = {href: (rel) => "/plug/ai-playbooks/" + rel, nav() {}};
    const btn = h("button", {key: "w"}, "Request withdraw");
    const sd = {id: 9, playbook: "roll", given_by: "alice", given_at: 1796000000, state: "active", may_withdraw: true, runs: []};
    assert.ok(texts(lib.PermissionView(h, sd, Object.assign({withdrawAsk: btn}, o))).includes("Request withdraw"));
    const noButton = texts(lib.PermissionView(h, Object.assign({}, sd, {may_withdraw: false}), Object.assign({withdrawAsk: btn}, o))).join("|");
    assert.ok(!noButton.includes("Request withdraw") && noButton.includes("aipb playbook autorun-ask roll off"), noButton);
    assert.ok(!texts(lib.PermissionView(h, Object.assign({}, sd, {state: "withdrawn", withdrawn_at: 1}), Object.assign({withdrawAsk: btn}, o))).join("|").includes("Request withdraw"));
    const gd = {id: 5, role: "deployer", kind: "tag", value: "incident", given_by: "alice", given_at: 1796000000, state: "active", may_withdraw: true, items: [], runs: []};
    assert.ok(texts(lib.GrantView(h, gd, Object.assign({withdrawAsk: btn}, o))).includes("Request withdraw"));
    const gNo = texts(lib.GrantView(h, Object.assign({}, gd, {may_withdraw: false}), Object.assign({withdrawAsk: btn}, o))).join("|");
    assert.ok(!gNo.includes("Request withdraw") && gNo.includes("grant-ask --off 5"), gNo);
    assert.ok(!texts(lib.GrantView(h, Object.assign({}, gd, {state: "expired"}), Object.assign({withdrawAsk: btn}, o))).join("|").includes("Request withdraw"));
});

test("GrantView shows the grant, its set with playbook links and its runs", () => {
    const o = {href: (rel) => "/plug/ai-playbooks/" + rel, nav() {}};
    const d = {id: 5, role: "deployer", kind: "folder", value: "playbooks/web-*", given_by: "alice", given_at: 1796000000,
        term: "12h", term_secs: 43200, until: 1796043200, state: "active",
        items: [{playbook: "roll", digest: "0123456789abcdef", title: "roll a release"}],
        runs: [{id: "run-0000000000a1", state: "running", status: "running", started_at: 1796000100}]};
    const view = lib.GrantView(h, d, o);
    const text = texts(view).join("|");
    for (const want of ["Grant #5 — role deployer", "folder:playbooks/web-*", "given by @alice", "term 12h", "state active", "roll"]) assert.ok(text.includes(want), want + ": " + text);
    const links = [];
    walk(view, (n) => { if (n && n.type === "a") links.push([texts(n).join(""), n.props.href]); });
    assert.ok(links.some(([t, href]) => t === "roll" && href === "/plug/ai-playbooks/roll"));
    assert.ok(links.some(([t, href]) => t === "run-0000000000a1" && href === "/plug/ai-playbooks/run/run-0000000000a1"));
    const ended = lib.GrantView(h, Object.assign({}, d, {state: "withdrawn", withdrawn_at: 1796001000, withdrawn_why: "withdrawn on the card of carol", runs: []}), o);
    assert.ok(texts(ended).join("|").includes("withdrawn on the card of carol"));
    assert.ok(texts(ended).join("|").includes("No runs were begun"));
    assert.ok(texts(lib.GrantView(h, null, o)).join("|").includes("loading…"));
});

test("PermissionView shows the agreement, its term and state, and its runs with links", () => {
    const o = {href: (rel) => "/plug/ai-playbooks/" + rel, nav() {}};
    const d = {id: 9, playbook: "roll", given_by: "alice", given_at: 1796000000, term: "2h", term_secs: 7200,
        until: 1796007200, state: "active", runs: [{id: "run-0000000000a1", state: "running", status: "running", started_at: 1796000100}]};
    const view = lib.PermissionView(h, d, o);
    const text = texts(view).join("|");
    for (const want of ["Standing agreement #9 — roll", "given by @alice", "term 2h", "state active"]) assert.ok(text.includes(want), want + ": " + text);
    const links = [];
    walk(view, (n) => { if (n && n.type === "a") links.push([texts(n).join(""), n.props.href]); });
    assert.ok(links.some(([t, href]) => t === "run-0000000000a1" && href === "/plug/ai-playbooks/run/run-0000000000a1"));
    assert.ok(links.some(([t, href]) => t.includes("the playbook roll") && href === "/plug/ai-playbooks/roll"));
    const ended = lib.PermissionView(h, Object.assign({}, d, {state: "withdrawn", withdrawn_at: 1796001000, withdrawn_why: "withdrawn on the card of carol", runs: []}), o);
    assert.ok(texts(ended).join("|").includes("withdrawn on the card of carol"));
    assert.ok(texts(ended).join("|").includes("No runs were begun"));
    assert.ok(texts(lib.PermissionView(h, null, o)).join("|").includes("loading…"));
});

test("the run page shows every wait of the run, and the waiting count says cards", () => {
    const rows = [{id: "run-abcdef12", expects: "go", expects_since: NOW - 60}, {id: "other", expects: "go"}, {id: "run-abcdef12", expects: "order", expects_what: "cancel", card: "k".repeat(26), expects_since: NOW - 30}];
    assert.deepStrictEqual(lib.askedAll(rows, "run-abcdef12").map((r) => r.expects), ["go", "order"]);
    assert.deepStrictEqual(lib.askedAll(null, "run-abcdef12"), []);
    assert.deepStrictEqual(lib.askedAll({id: "run-abcdef12"}, "run-abcdef12"), []);
    const o = {account: (id) => id, now: NOW, root: "/chat", nav() {}, href: (r) => "/" + r, asked: lib.askedAll(rows, "run-abcdef12")};
    const page = texts(lib.RunPageView(h, DETAIL, o)).join("|");
    assert.ok(page.includes("press the go on the card of this run") && page.includes("press the card that cancels this run"), page);
    assert.strictEqual(lib.waitsLabel(1), "1 card waits for you");
    assert.strictEqual(lib.waitsLabel(3), "3 cards wait for you");
    assert.strictEqual(lib.waitsLabel(0), "0 cards wait for you");
    let title = null; walk(lib.RunTabs(h, "all", {go() {}, counts: {mine: 3}}), (n) => { if (n && n.type === "a" && texts(n).join("").startsWith("Waiting for me")) title = n.props.title; });
    assert.strictEqual(title, "3 cards wait for you");
});

test("the page of a playbook asks only for the waits of that playbook", () => {
    assert.strictEqual(lib.waitsPath("roll"), "/runs?waits=me&playbook=roll");
    assert.strictEqual(lib.waitsPath(""), "");
    assert.strictEqual(lib.waitsPath("a/b"), "/runs?waits=me&playbook=a%2Fb");
});

// ── the Stale tab and the batch card (D75) ───────────────────────────────────────────────────────────────────────────────────────────

const STALE_PLUGIN = (n, extra) => Object.assign({}, RUN, {id: "run-stale" + String(n).padStart(4, "0"), authority: "plugin", state: "running", stale: true, may_cancel: true}, extra);

test("the Stale tab is in the address like the others, asks the server for status=stale and shows its count", () => {
    assert.strictEqual(lib.listState("?status=stale").status, "stale");
    assert.strictEqual(lib.queryString("", {status: "stale"}), "?status=stale");
    assert.strictEqual(lib.queryString("?status=stale&page=2", {status: "all"}), "", "back to All leaves no trace in the address");
    assert.strictEqual(lib.runsFiltered(lib.listState("?status=stale")), true);
    const st = lib.listState("?status=stale");
    assert.strictEqual(lib.runsPath("/runs", st, 20), "/runs?limit=20&offset=0&status=stale&sort=start&order=desc&counts=1");
    assert.strictEqual(lib.runsPath("/playbooks/x/runs", lib.scopeState(st, "x"), 20), "/playbooks/x/runs?limit=20&offset=0&status=stale&sort=start&order=desc&counts=1");
    const tabs = lib.RUN_TABS.map((t) => t[0]);
    assert.strictEqual(tabs[tabs.length - 1], "stale", "after Finished");
    const o = {now: NOW, open() {}, go() {}, counts: {all: 9, active: 2, waits: 1, finished: 3, stale: 4, mine: 0}, tabHref: (c) => "/x" + lib.queryString("?status=stale", c)};
    const seen = []; walk(lib.RunTabs(h, "stale", o), (n) => { if (n && n.type === "a") seen.push([texts(n).join(""), n.props["aria-current"]]); });
    assert.deepStrictEqual(seen.slice(-2), [["Finished3", undefined], ["Stale4", "page"]]);
});

test("a run that is stale carries a badge in its row; a run that is over carries none", () => {
    const row = (r) => lib.RunRowView(h, r, {now: NOW, open() {}, account: (id) => id});
    const badge = (v) => { let n = 0; walk(v, (x) => { if (x && x.type === "span" && texts(x).join("") === "stale") n++; }); return n; };
    assert.strictEqual(badge(row(STALE_PLUGIN(1))), 1);
    assert.strictEqual(badge(row(STALE_PLUGIN(1, {stale: false}))), 0);
    assert.strictEqual(badge(row(STALE_PLUGIN(1, {state: "done"}))), 0, "a finished run is never stale, whatever a row says");
    assert.strictEqual(lib.runRow(STALE_PLUGIN(1), NOW).stale, true);
});

test("a stale run the plugin only mirrors is shown as abandoned, a plugin run as stale (D83)", () => {
    const row = (r) => lib.RunRowView(h, r, {now: NOW, open() {}, account: (id) => id});
    const badges = (v) => { const out = []; walk(v, (x) => { if (x && x.type === "span" && ["stale", "abandoned"].includes(texts(x).join(""))) out.push(texts(x).join("")); }); return out; };
    assert.deepStrictEqual(badges(row(STALE_PLUGIN(1, {authority: "mirror", abandoned: true, may_cancel: false}))), ["abandoned"]);
    assert.deepStrictEqual(badges(row(STALE_PLUGIN(1))), ["stale"]);
    assert.deepStrictEqual(badges(row(STALE_PLUGIN(1, {abandoned: true, state: "done"}))), [], "a finished run is neither");
    assert.strictEqual(lib.runRow(STALE_PLUGIN(1, {abandoned: true}), NOW).abandoned, true);
    assert.strictEqual(lib.runRow(STALE_PLUGIN(1), NOW).abandoned, false);
});

test("the waits list names the watchdog card in words and links the card (D83)", () => {
    const r = Object.assign({}, STALE_PLUGIN(1), {expects: "watchdog", card: "abcdefghijklmnopqrstuvwxyz"});
    assert.match(lib.askedWhat(r), /watchdog|stale|keep waiting|end the run/);
    assert.notStrictEqual(lib.askedWhat(r), "something is expected of you");
});

test("the batch is the plugin's own runs that are not over; a mirror run is left out and said so", () => {
    const rows = [STALE_PLUGIN(1), STALE_PLUGIN(2), STALE_PLUGIN(3, {authority: "mirror", may_cancel: false}), STALE_PLUGIN(4, {state: "done"})];
    const plan = lib.batchOf(rows);
    assert.deepStrictEqual(plan, {ids: ["run-stale0001", "run-stale0002"], mirror: 1, denied: 0, ok: true});
    assert.strictEqual(lib.batchOf([STALE_PLUGIN(1), STALE_PLUGIN(2, {may_cancel: false})]).ok, false, "the viewer may order the card of each run or no button is offered");
    assert.strictEqual(lib.batchOf([STALE_PLUGIN(1), STALE_PLUGIN(2, {may_cancel: false})]).denied, 1);
    assert.strictEqual(lib.batchOf([STALE_PLUGIN(3, {authority: "mirror"})]).ok, false, "only mirror runs: nothing to order");
    assert.strictEqual(lib.batchOf([]).ok, false);
    assert.strictEqual(lib.batchOf(null).ok, false);
    assert.strictEqual(lib.batchOf(Array.from({length: 51}, (_, i) => STALE_PLUGIN(i))).ok, false, "a card holds 50 runs at most");
    assert.deepStrictEqual(lib.batchOf([STALE_PLUGIN(1, {id: "BAD id"})]).ids, [], "an id the server would refuse is not sent");
});

test("the Stale tab offers the button for the shown runs only when the viewer may cancel each; mirror runs are named under it", () => {
    const o = {now: NOW, open() {}, openPlaybook() {}, go() {}, counts: {}, tabHref: () => "/x", batchAsk: (plan) => h("button", {className: "the-batch"}, "BATCH " + plan.ids.join(","))};
    const st = Object.assign({}, lib.listState("?status=stale"));
    const has = (v) => { let n = 0; walk(v, (x) => { if (x && x.props && x.props.className === "the-batch") n++; }); return n; };
    const panel = (rows, extra) => lib.RunsPanel(h, st, {rows, total: rows.length}, Object.assign({}, o, extra));
    const good = [STALE_PLUGIN(1), STALE_PLUGIN(2), STALE_PLUGIN(3, {authority: "mirror", may_cancel: false})];
    assert.strictEqual(has(panel(good)), 1);
    const said = texts(panel(good)).join("|");
    assert.ok(said.includes("BATCH run-stale0001,run-stale0002") && !said.includes("run-stale0003,"), "the mirror run is not in the batch: " + said);
    assert.ok(said.includes("1 of the shown run is kept by the tool on the machine that made it"), said);
    assert.strictEqual(has(panel([STALE_PLUGIN(1), STALE_PLUGIN(2, {may_cancel: false})])), 0, "one run the viewer may not cancel: no button");
    assert.ok(texts(panel([STALE_PLUGIN(1), STALE_PLUGIN(2, {may_cancel: false})])).join("|").includes("You may not ask for the card of 1 of the shown plugin runs"));
    assert.strictEqual(has(lib.RunsPanel(h, Object.assign({}, st, {status: "all"}), {rows: good, total: 3}, o)), 0, "only on the Stale tab");
    assert.strictEqual(has(panel([])), 0, "nothing shown: nothing to cancel");
    assert.strictEqual(has(panel(good, {error: "boom"})), 0);
    assert.strictEqual(has(lib.RunsPanel(h, st, {rows: good, total: 3}, Object.assign({}, o, {batchAsk: undefined}))), 0, "a page without the control has no button");
});

test("what the batch button posts is one request with the runs, the reason and the thread; nothing decides on the page", () => {
    const req = lib.batchRequest(["run-stale0001", "run-stale0002"], "  gone \n", "https://chat.example/team/pl/" + "a".repeat(26));
    assert.deepStrictEqual(req, {path: "/runs/cancel-batch/card", body: {runs: ["run-stale0001", "run-stale0002"], why: "gone", thread: "a".repeat(26)}});
    assert.strictEqual(lib.batchRequest(["run-stale0001"], "w", "not a thread!").body.thread, "", "a thread the page cannot read is empty: the form does not send it");
    const view = (st) => lib.BatchAskView(h, st, {root: "/chat", count: 2, onOpen() {}, onClose() {}, onText() {}, onThread() {}, onSend() {}});
    assert.strictEqual(lib.BATCH_LABEL, "Request cancel of the shown runs…");
    assert.ok(texts(view({open: false})).join("|").includes(lib.BATCH_LABEL));
    const form = view({open: true, text: "gone", thread: "a".repeat(26)});
    let submit = null; walk(form, (n) => { if (n && n.type === "button" && n.props.type === "submit") submit = n; });
    assert.strictEqual(submit.props.disabled, false);
    for (const [text, thread] of [["", "a".repeat(26)], ["gone", ""], ["gone", "nope!"]]) {
        let sub = null; walk(view({open: true, text, thread}), (n) => { if (n && n.type === "button" && n.props.type === "submit") sub = n; });
        assert.strictEqual(sub.props.disabled, true, text + "/" + thread);
    }
    const sent = texts(view({card: "b".repeat(26)})).join("|");
    assert.ok(sent.includes("A card for these runs was sent to the approvers") && sent.includes("Nothing changes until one of the approvers presses the card."), sent);
});

test("a concept takes values on a person's Start: the box is there for a concept with no block, filled with the names or the version's values", () => {
    const o = {onText() {}, onThread() {}, onStart() {}, open() {}};
    const areaOf = (st) => { let a = null; walk(lib.StartView(h, st, o), (n) => { if (n && n.type === "textarea") a = n; }); return a; };
    assert.strictEqual(areaOf({hasBlock: false, hasConcept: false, text: "", thread: "", busy: false}), null, "a plain plan takes no values");
    assert.ok(areaOf({hasBlock: false, hasConcept: true, text: "HOST=", thread: "", busy: false}), "a concept with no block takes values from a person's Start");
    const tmpl = texts(lib.StartView(h, {hasBlock: false, hasConcept: true, template: true, names: ["HOST", "TAG"], text: "", thread: "", busy: false}, o)).join("|");
    assert.ok(tmpl.includes("template") && tmpl.includes("HOST, TAG"), "a template names the values every run needs: " + tmpl);
    assert.strictEqual(lib.startValuesText({template: true, names: ["HOST", "TAG"]}), "HOST=\nTAG=\n", "a template: one empty line for each name");
    assert.strictEqual(lib.startValuesText({template: false, names: ["HOST", "TAG"], values: {HOST: "host-a", TAG: "v1"}}), "", "a concept with values: an empty box runs it as agreed, the version's values are not put in");
    const asAgreed = texts(lib.StartView(h, {hasBlock: false, hasConcept: true, template: false, names: ["HOST", "TAG"], text: "", thread: "", busy: false}, o)).join("|");
    assert.ok(asAgreed.includes("empty") && asAgreed.includes("as agreed") && asAgreed.includes("all of them: HOST, TAG"), "the hint says what an empty box does and the names to give whole: " + asAgreed);
    assert.ok(tmpl.includes("all") && tmpl.includes("required"), "a template says every value is required: " + tmpl);
    assert.strictEqual(lib.startValuesText(null), "");
});

test("the page of a template says so", () => {
    const b = lib.playbookBadges({agreement: {version: 2}}, {status: "none", template: true, names: ["HOST"]}, null);
    assert.deepStrictEqual(b[b.length - 1], {tone: "info", word: "template"});
    assert.ok(!lib.playbookBadges({agreement: {version: 2}}, {status: "none"}, null).some((x) => x.word === "template"));
});

test("a run page shows the chosen variant and attempt of the step in hand, and the playbook page the mode and the variants", () => {
    const d = Object.assign({}, DETAIL, {state: "running", current_step: "2", current_what: "ship it", current_who: "bob",
        current_variant: "repair", current_attempt: 2, mode: "flexible",
        steps: [{num: "2", what: "ship it", who: "bob", mark: "run", variants: ["fresh", "repair"], variant: "repair", attempt: 2}]});
    const o = {account: (id) => id, now: 1796000700, href: (r) => "/" + r, nav() {}, search: ""};
    const runText = texts(lib.RunPageView(h, d, o)).join("|");
    assert.ok(runText.includes("mode flexible"), runText);
    assert.ok(runText.includes("chosen variant: repair · attempt 2"), runText);
    assert.ok(runText.includes("variant repair") && runText.includes("attempt 2"), runText);
    const pending = Object.assign({}, d, {current_variant: "", current_attempt: 0, current_choice: "fresh"});
    const pendingText = texts(lib.RunPageView(h, pending, o)).join("|");
    assert.ok(pendingText.includes("choice: fresh (not started)"), pendingText);
    assert.ok(pendingText.includes("choice fresh (not started)"), pendingText);
    assert.ok(!pendingText.includes("chosen variant:"), pendingText);
    const rows = lib.stepRows({title: "t", goal: "g", mode: "flexible", steps: [{num: "0100-install", who: "builder", what: "0100-install",
        variants: {fresh: {do: "do fresh", ensure: "fresh ok"}, repair: {do: "do repair", ensure: "repair ok"}}}]});
    assert.strictEqual(rows.mode, "flexible");
    assert.deepStrictEqual(rows.steps[0].variants.map((v) => v.name), ["fresh", "repair"]);
    const ordered = lib.stepRows({title: "t", goal: "g", mode: "flexible", steps: [{num: "0100-install", who: "builder", what: "0100-install",
        variants: {fresh: {do: "do fresh", ensure: "fresh ok"}, repair: {do: "do repair", ensure: "repair ok"}}}]},
        {"0100-install": ["repair", "fresh"]});
    assert.deepStrictEqual(ordered.steps[0].variants.map((v) => v.name), ["repair", "fresh"]);
    const stepsText = texts(lib.StepsView(h, rows, [])).join("|");
    assert.ok(stepsText.includes("Mode: flexible"), stepsText);
    assert.ok(stepsText.includes("variants: fresh, repair") && stepsText.includes("do repair"), stepsText);
    const PLAN = {title: "t", goal: "g", mode: "flexible", steps: [{num: "0100-install", who: "builder", what: "0100-install",
        variants: {fresh: {do: "do fresh", ensure: "fresh ok"}, repair: {do: "do repair", ensure: "repair ok"}}}]};
    const dd = {name: "roll", version: {n: 1, shared_by: "u", shared_at: 1790000000, plan: PLAN, text: "TEXT", files: []}, versions: [], cmp: 1,
        agreement: {approvers: ["alice"], edge_set: true, line: "l"}, standing: {has_block: false}, archive: {archived: false}, waits: []};
    const page = h("div", {}, lib.PlaybookPageView(h, dd, {open: [], account: (id) => id, href: (r) => "/" + r, nav() {}, now: 1796000700,
        runs: [], start: "s", readme: null, files: [], onPick() {}, onCompare() {}, onFold() {}}));
    const pageText = texts(page).join("|");
    assert.ok(pageText.includes("Mode: flexible") && pageText.includes("variants: fresh, repair"), pageText);
    /* a draft run and a draft playbook show the mode draft */
    {
        const draftDetail = Object.assign({}, d, {mode: "draft"});
        const draftRunText = texts(lib.RunPageView(h, draftDetail, o)).join("|");
        assert.ok(draftRunText.includes("mode draft"), draftRunText);
        const dRows = lib.stepRows({title: "t", goal: "g", mode: "draft", steps: [{num: "0100-check", who: "builder", what: "0100-check", done: "1 host", after: []}]});
        assert.strictEqual(dRows.mode, "draft");
        const dStepsText = texts(lib.StepsView(h, dRows, [])).join("|");
        assert.ok(dStepsText.includes("Mode: draft"), dStepsText);
        const dPlan = {title: "t", goal: "g", mode: "draft", steps: [{num: "0100-check", who: "builder", what: "0100-check", done: "1 host", after: []}]};
        const ddraft = {name: "probe", version: {n: 1, shared_by: "u", shared_at: 1790000000, plan: dPlan, text: "TEXT", files: []}, versions: [], cmp: 1,
            agreement: {approvers: ["alice"], edge_set: true, line: "l"}, standing: {has_block: false}, archive: {archived: false}, waits: []};
        const dPage = texts(h("div", {}, lib.PlaybookPageView(h, ddraft, {open: [], account: (id) => id, href: (r) => "/" + r, nav() {}, now: 1796000700,
            runs: [], start: "s", readme: null, files: [], onPick() {}, onCompare() {}, onFold() {}}))).join("|");
        assert.ok(dPage.includes("Mode: draft"), dPage);
    }
});
