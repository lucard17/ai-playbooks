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

test("inside Mattermost the plugin registers the page route of the share link, no side panel and the dark-theme preference", () => {
    const path = require.resolve("../webapp/main.js");
    delete require.cache[path];
    let got = null;
    const ticks = [], listeners = [];
    globalThis.window = {React: {createElement: h, useState: (v) => [v, (f) => ticks.push(f)], useEffect: (fn) => { fn(); }},
        addEventListener: () => {}, removeEventListener: () => {},
        WebappUtils: {browserHistory: {listen: (fn) => { listeners.push(fn); return () => {}; }}},
        registerPlugin: (id, plugin) => { got = {id, plugin}; }};
    const W = globalThis.window;
    try { require(path); } finally { delete globalThis.window; delete require.cache[path]; }
    assert.strictEqual(got.id, "ai-playbooks");
    const seen = {routes: [], rhs: 0, header: 0, settings: null, subscribed: 0};
    const registry = {
        registerCustomRoute: (route, component) => { assert.strictEqual(typeof component, "function"); seen.routes.push(route); seen.page = component; },
        registerRightHandSidebarComponent: () => { seen.rhs++; return {toggleRHSPlugin: {}}; },
        registerChannelHeaderButtonAction: (icon) => { seen.header++; seen.icon = icon; },
        registerProduct: (p) => { seen.product = p; },
        registerUserSettings: (s) => { seen.settings = s; },
    };
    got.plugin.initialize(registry, {subscribe: () => { seen.subscribed++; }, dispatch: () => {}, getState: () => ({})});
    assert.deepStrictEqual(seen.routes, ["/run/:id", "/:name", "/"]);   // the page lives at /plug/ai-playbooks/<name>, a run at /plug/ai-playbooks/run/<id>
    // the page is keyed by the playbook name: another name is another component, so a version picked on one is not carried over
    globalThis.location = {pathname: "/plug/ai-playbooks/alpha"};
    globalThis.window = W;   // the page reads window at render time
    try {
        const first = seen.page();
        assert.strictEqual(listeners.length, 1);   // a move inside the product re-renders the page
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
    assert.strictEqual(seen.product.baseURL, "/aipb");   // a line of the product switcher
    assert.strictEqual(seen.product.switcherText, "Playbooks");
    assert.strictEqual(seen.product.mainComponent, seen.page);
    assert.strictEqual(seen.subscribed, 1);
    const radio = seen.settings.sections[0].settings[0];
    assert.strictEqual(radio.name, "theme");
    assert.deepStrictEqual(radio.options.map((o) => o.value), ["mattermost", "playbooks"]);
    // the glyphs must exist in the compass-icons font of Mattermost 12.1.0 (checked against the server's CSS); a missing one renders 0x0
    const GLYPHS = ["icon-playlist-check", "icon-book-outline", "icon-book", "icon-file-text-outline", "icon-check-circle-outline"];
    const shown = seen.product.switcherIcon.type().props.className.split(" ").filter((c) => c !== "icon");
    assert.deepStrictEqual(shown.filter((c) => !GLYPHS.includes(c)), []);
    assert.ok(shown.length === 1);
    assert.ok(GLYPHS.includes(seen.settings.icon));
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

test("the page fills the whole main area, not one grid cell", () => {
    assert.strictEqual(lib.S.page.gridColumn, "1 / -1");
    assert.strictEqual(lib.S.page.width, "100%");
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
        "/aipb/run/%E0%A4%A", "/plug/other/run/0123456789abcdef", "/run/0123456789abcdef", "/aipb/0123456789abcdef", "/aipb", "", undefined, "/aipb/run/" + "a".repeat(65)]) {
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

test("the marks have their glyphs and an unknown one a question mark", () => {
    assert.deepStrictEqual(["wait", "run", "done", "stop", "rollback", "skip", "off", "nope"].map(lib.markOf), ["⏳", "▶", "✅", "⛔", "↩", "⏭", "–", "?"]);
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

test("the list of runs has a card for each run, its link and no button that decides", () => {
    const opened = [];
    const view = lib.RunsView(h, [RUN, Object.assign({}, RUN, {id: "fedcba9876543210", playbook: "other", state: "failed", current_by: "alice-session"})],
        {withPlaybook: true, open: (id) => opened.push(["run", id]), openPlaybook: (n) => opened.push(["pb", n])});
    const all = texts(view).join("|");
    for (const want of ["delivery", "other", "run 012345", "run fedcba", "waiting on bob", "failed", "version 2"]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    // the title is the playbook and the run's short label; the raw id is only the small secondary code
    const codes = [];
    walk(view, (n) => { if (n && n.type === "code") codes.push(texts(n).join("")); });
    assert.deepStrictEqual(codes, ["0123456789abcdef", "fedcba9876543210"]);
    assert.ok(!texts(view).includes("Run 0123456789abcdef"));
    const buttons = [];
    walk(view, (n) => { if (n && n.type === "button") buttons.push(n); });
    assert.strictEqual(buttons.length, 4);
    buttons.forEach((b) => b.props.onClick());
    assert.deepStrictEqual(opened, [["pb", "delivery"], ["run", "0123456789abcdef"], ["pb", "other"], ["run", "fedcba9876543210"]]);
    // on a playbook's own page the playbook name is not repeated
    const own = lib.RunsView(h, [RUN], {withPlaybook: false, open() {}, openPlaybook() {}});
    assert.ok(texts(own).includes("run 012345"));
    assert.strictEqual(texts(own).includes("delivery"), false);
    assert.ok(texts(lib.RunsView(h, [], {})).join("").includes("No run has been mirrored"));
    assert.ok(texts(lib.RunsView(h, null, {})).join("").includes("No run has been mirrored"));
});

const DETAIL = Object.assign({}, RUN, {state: "failed", steps: [
    {num: "1", what: "build", who: "alice", mark: "done", by: "alice-session", at: 1796000010, why: "built ok"},
    {num: "2", what: "ship it", who: "bob", mark: "stop", by: "bob-session", at: 1796000020, why: "failed → recovery x: red", round: 1}],
    timeline: [{seq: 0, ev: "start", step: "1", by: "alice-session", at: 1796000000, sent_by: "u7", label: "step 1 started by alice-session"},
        {seq: 1, ev: "done", step: "1", by: "alice-session", at: 1796000400, text: "tests are green", label: "step 1 done by alice-session"},
        {seq: 2, ev: "a-newer-word", step: "1", by: "x", at: 1796000500, label: "a-newer-word"}]});

test("a run page shows the steps with mark, who, when and proof, and the timeline", () => {
    const back = [];
    const view = lib.RunPageView(h, DETAIL, {account: (id) => "name-of-" + id, nav: (rel) => back.push(rel)});
    const all = texts(view).join("|");
    for (const want of ["delivery", " · run 012345 ", "name-of-u1", "version 2", "failed", "✅", "⛔", "Step 1", " — build", "built ok", "marked by alice-session",
        "failed → recovery x: red", "fix rounds 1", "Timeline, newest first", "done", "start", "Step 2",
        "sent by name-of-u7", "a-newer-word", "tests are green", lib.when(1796000400), lib.when(1796000010)]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    const links = [];
    walk(view, (n) => { if (n && n.type === "button" && !("aria-pressed" in n.props)) links.push(n); });   // the chips of the timeline filter are no control that acts
    assert.strictEqual(links.length, 0);   // no control at all: the way around is made of links
    const crumb = []; walk(view, (n) => { if (n && n.type === "a" && texts(n).join("") === "delivery") crumb.push(n); });
    assert.ok(crumb.length >= 1);
    crumb[0].props.onClick({button: 0, preventDefault() {}});
    assert.deepStrictEqual(back, ["delivery"]);
    const events = all.indexOf("Timeline");
    assert.ok(all.indexOf("start", events) > all.indexOf("done", events), "newest first");
    assert.ok(all.includes("a mirror of the journal"));
});

test("a run with no agreement on the server says that its marks count for nothing; one with no steps says why", () => {
    const o = {account: (id) => id, openPlaybook() {}};
    assert.ok(texts(lib.RunPageView(h, Object.assign({}, DETAIL, {status: "draft"}), o)).join("|").includes("no mark below counts"));
    assert.ok(texts(lib.RunPageView(h, Object.assign({}, DETAIL, {status: "changed"}), o)).join("|").includes("changed after it was agreed"));
    assert.strictEqual(texts(lib.RunPageView(h, DETAIL, o)).join("|").includes("no mark below counts"), false);
    assert.ok(texts(lib.RunPageView(h, Object.assign({}, DETAIL, {steps: [], timeline: []}), o)).join("|").includes("could not be read"));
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
        assert.ok(names.every((n) => ["style", "key", "onClick", "title", "aria-hidden", "aria-label", "aria-current", "aria-pressed", "disabled", "id", "role", "href", "target", "rel", "scope"].includes(n)), names.join());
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
    const o = {onText: (t) => calls.push(["text", t]), onStart: () => calls.push(["start"]), open: (id) => calls.push(["open", id])};
    const plain = lib.StartView(h, {hasBlock: false, text: "", busy: false}, o);
    const buttons = [];
    walk(plain, (n) => { if (n && n.type === "button") buttons.push(n); });
    assert.strictEqual(buttons.length, 1);
    assert.deepStrictEqual(texts(buttons[0]), ["Start"]);
    buttons[0].props.onClick();
    assert.deepStrictEqual(calls, [["start"]]);
    let area = false;
    walk(plain, (n) => { if (n && n.type === "textarea") area = true; });
    assert.strictEqual(area, false, "no values form for a plan with no autorun block: Start runs the agreed case as it is");
    assert.ok(texts(plain).join("|").includes("Start only asks"));
    assert.ok(texts(plain).join("|").includes("Nothing starts from this page"));
    // a concept with a block: the values go in a textarea, which the server checks against the bounds again
    const withBlock = lib.StartView(h, {hasBlock: true, text: "HOST=host-a", busy: true, error: "out of bounds: HOST=host-c is not in (host-a, host-b)",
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
    const evil = lib.StartView(h, {hasBlock: true, text: PAYLOAD, error: PAYLOAD, result: {run: PAYLOAD, message: PAYLOAD}}, o);
    assert.ok(propNames(evil).every((n) => ["style", "key", "onClick", "onChange", "disabled", "value", "rows"].includes(n)), propNames(evil).join());
    assert.ok(texts(evil).some((t) => t.includes(PAYLOAD)));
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

test("the list of all runs is grouped by playbook, the active first and the finished folded away", () => {
    const runs = [Object.assign({}, RUN, {id: "run-aaaaaaaaaaaa", playbook: "delivery", state: "stood", started_at: NOW - 600}),
        Object.assign({}, RUN, {id: "run-bbbbbbbbbbbb", playbook: "other", state: "queued", lock: "prod", queue_position: 2, queue_length: 3, started_at: NOW - 7200}),
        Object.assign({}, RUN, {id: "run-cccccccccccc", playbook: "delivery", state: "done", started_at: NOW - 3 * 86400}),
        Object.assign({}, RUN, {id: "run-dddddddddddd", playbook: "sorted", category: "ops/rollout", state: "running", started_at: NOW - 30})];
    const pbs = [];
    const view = lib.AllRunsView(h, runs, {now: NOW, open() {}, openPlaybook: (n) => pbs.push(n)});
    const all = texts(view).join("|");
    assert.deepStrictEqual(lib.runGroups(runs).map((g) => [g.name, g.runs.map((r) => r.id)]),
        [["delivery", ["run-aaaaaaaaaaaa", "run-cccccccccccc"]], ["other", ["run-bbbbbbbbbbbb"]], ["sorted", ["run-dddddddddddd"]]]);
    for (const want of ["delivery", "other", "sorted", "stood: needs a decision", "position 2 of 3 for prod", "done", "10 min ago", "2 h ago", "3 d ago", "just now", "Finished (1)"]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    // the finished run sits in a folded details, the others do not
    const folds = [];
    walk(view, (n) => { if (n && n.type === "details") folds.push(n); });
    assert.strictEqual(folds.length, 1);
    assert.ok(texts(folds[0]).join("|").includes("run cccccc") && !texts(folds[0]).join("|").includes("run aaaaaa"));
    assert.notStrictEqual(folds[0].props.open, true);
    assert.strictEqual(lib.AllRunsView(h, [runs[2]], {now: NOW, openFinished: true}).children.find((c) => c.type === "details").props.open, true, "the finished filter shows them open");
    // a group's heading is the playbook's link
    const heads = [];
    walk(view, (n) => { if (n && n.type === "button" && n.props.style === lib.S.link && ["delivery", "other", "sorted"].includes(texts(n).join(""))) heads.push(n); });
    heads.forEach((b) => b.props.onClick());
    assert.deepStrictEqual(pbs, ["delivery", "other", "sorted", "delivery"], "the finished group has its own heading");
    assert.ok(texts(lib.AllRunsView(h, [], {now: NOW})).join("").includes("No run has been mirrored"));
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
    assert.ok(texts(lib.RunPageView(h, base, o({ping: {result: "requester"}}))).join("|").includes("the thread is at its limit"));
    const refused = lib.RunPageView(h, base, o({ping: {error: "you pinged step 2 of this run 1 minute ago: wait 9 minutes"}}));
    assert.ok(texts(refused).join("|").includes("wait 9 minutes"));
    // the server's words are children
    const evil = lib.RunPageView(h, base, o({ping: {error: PAYLOAD}}));
    assert.ok(propNames(evil).every((n) => ["style", "key", "onClick", "disabled", "title", "aria-hidden", "aria-label", "aria-current", "aria-pressed", "disabled", "id", "role", "href", "target", "rel", "scope"].includes(n)), propNames(evil).join());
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
    assert.ok(texts(lib.AllRunsView(h, [{id: "run-aaaaaaaaaaaa", playbook: "constructor"}], {now: 1, open() {}, openPlaybook() {}})).join("|").includes("constructor"));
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
    const card = lib.RunCard(h, {id: "run-aaaaaaaaaa", playbook: "p", state: "running", current_step: "0100-first", current_what: "0100-first: open the page", current_who: "ai-playbooks", waiting_since: now - 34 * 60, started_at: now - 3600, version: 1},
        {now, open() {}, openPlaybook() {}, withPlaybook: true});
    const all = texts(card).join("|");
    for (const want of ["role: ", "ai-playbooks", " — ", "open the page", "waiting 34 min ago", "started 1 h ago", "waiting on ai-playbooks"]) assert.ok(all.includes(want), want + " in " + all);
    assert.strictEqual((all.match(/0100-first/g) || []).length, 1, "the step id once: " + all);
    const titles = [];
    walk(card, (n) => { if (n && n.props && n.props.title) titles.push(n.props.title); });
    assert.ok(titles.includes(lib.when(now - 34 * 60)) && titles.includes(lib.when(now - 3600)), titles.join());
    // a finished run says no one must act
    assert.ok(!texts(lib.RunCard(h, {id: "run-aaaaaaaaaa", playbook: "p", state: "done", current_who: "bob"}, {now, open() {}, openPlaybook() {}})).join("|").includes("role: "));
});

test("the address is the state: the filter, the search, the sort and the page are read from it and written back", () => {
    assert.deepStrictEqual(lib.listState(""), {status: "all", playbook: "", page: 1, q: "", sort: "name", cat: "", all: false, archived: false, by: "", awaited: "", since: "", until: "", rsort: "", order: ""});
    assert.deepStrictEqual(lib.listState("?status=waits&playbook=db-vacuum&page=3&q=roll%20out&sort=runs&cat=db&all=1"),
        {status: "waits", playbook: "db-vacuum", page: 3, q: "roll out", sort: "runs", cat: "db", all: true, archived: false, by: "", awaited: "", since: "", until: "", rsort: "", order: ""});
    // what is not valid falls back to the default
    assert.deepStrictEqual(lib.listState("?status=x&playbook=Bad_Name&page=-2&sort=zzz&all=yes"), {status: "all", playbook: "", page: 1, q: "", sort: "name", cat: "", all: false, archived: false, by: "", awaited: "", since: "", until: "", rsort: "", order: ""});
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
    assert.strictEqual(lib.runsPath("/runs", st({}), 20), "/runs?limit=20&offset=0");
    assert.strictEqual(lib.runsPath("/runs", st({page: 3, status: "finished", playbook: "db-vacuum"}), 20), "/runs?limit=20&offset=40&status=finished&playbook=db-vacuum");
    assert.strictEqual(lib.runsPath("/playbooks/x/runs", st({status: "active", playbook: "y"}), 20), "/playbooks/x/runs?limit=20&offset=0&status=active", "a playbook's own page filters by itself");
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

test("the runs panel has the filter chips, the playbook filter and a pager, all through the address, and no button that decides", () => {
    const calls = [];
    const o = {now: NOW, open() {}, openPlaybook() {}, playbooks: ["delivery", "other"], go: (c) => calls.push(c)};
    const view = lib.RunsPanel(h, {status: "active", playbook: "", page: 2}, {rows: RUNS60, total: 63}, o);
    const all = texts(view).join("|");
    for (const want of ["All", "Active", "Waiting for me", "Finished", "page 2 of 4", "runs 21–40 of 63", "← Previous", "Next →"]) assert.ok(all.includes(want), want + " in " + all);
    const chips = [];
    walk(view, (n) => { if (n && n.type === "button" && n.props["aria-pressed"] !== undefined) chips.push(n); });
    assert.deepStrictEqual(chips.map((c) => [texts(c).join(""), c.props["aria-pressed"]]), [["All", false], ["Active", true], ["Waiting", false], ["Waiting for me", false], ["Finished", false]]);
    chips[4].props.onClick();
    assert.deepStrictEqual(calls[0], {status: "finished"});
    const sel = []; walk(view, (n) => { if (n && n.type === "select") sel.push(n); });
    sel[0].props.onChange({target: {value: "other"}});
    assert.deepStrictEqual(calls[1], {playbook: "other"});
    const pager = []; walk(view, (n) => { if (n && n.type === "button" && ["← Previous", "Next →"].includes(texts(n).join(""))) pager.push(n); });
    pager[0].props.onClick(); pager[1].props.onClick();
    assert.deepStrictEqual(calls.slice(2), [{page: 1}, {page: 3}]);
    // on the first page the Newer button is off, on the last the Older one; one page has no pager at all
    const first = []; walk(lib.RunsPanel(h, {status: "all", playbook: "", page: 1}, {rows: RUNS60, total: 63}, o), (n) => { if (n && n.type === "button" && texts(n).join("") === "← Previous") first.push(n); });
    assert.strictEqual(first[0].props.disabled, true);
    const lastOlder = []; walk(lib.RunsPanel(h, {status: "all", playbook: "", page: 4}, {rows: RUNS60, total: 63}, o), (n) => { if (n && n.type === "button" && texts(n).join("") === "Next →") lastOlder.push(n); });
    assert.strictEqual(lastOlder[0].props.disabled, true);
    assert.strictEqual(first[0].props.disabled, true);
    assert.ok(!texts(lib.RunsPanel(h, {status: "all", playbook: "", page: 1}, {rows: RUNS60.slice(0, 5), total: 5}, o)).join("|").includes("Next →"));
    // no decision button: nothing here but the filter, the pager, the links and the id
    const bad = []; walk(view, (n) => { if (n && n.type === "button" && !(n.props["aria-pressed"] !== undefined) && !["← Previous", "Next →", "Clear the filters"].includes(texts(n).join("")) && !/^run |^(delivery|other)$/.test(texts(n).join(""))) bad.push(texts(n).join("")); });
    assert.deepStrictEqual(bad, []);
    // a playbook's own page has no playbook filter
    const own = []; walk(lib.RunsPanel(h, {status: "all", playbook: "", page: 1}, {rows: RUNS60, total: 20}, Object.assign({}, o, {fixedPlaybook: "delivery"})), (n) => { if (n && n.type === "select" && n.props["aria-label"] === "playbook") own.push(n); });
    assert.strictEqual(own.length, 0);
    // empty states: a filter that finds nothing, and no run at all
    assert.ok(texts(lib.RunsPanel(h, {status: "finished", playbook: "", page: 1}, {rows: [], total: 0}, o)).join("|").includes("No run matches this filter"));
    assert.ok(texts(lib.RunsPanel(h, {status: "all", playbook: "", page: 1}, {rows: [], total: 0}, o)).join("|").includes("No run has been mirrored"));
    assert.ok(texts(lib.RunsPanel(h, {status: "mine", playbook: "", page: 1}, {rows: [], total: 0}, o)).join("|").includes("Nothing waits for you here"));
});

test("makeGet in page mode returns the rows and the total the server counted", async () => {
    const fetchFn = (url, init) => Promise.resolve({ok: true, headers: {get: (k) => (k === "X-Total-Count" ? "63" : null)}, json: () => Promise.resolve([{id: "a"}])});
    const got = await lib.makeGet(fetchFn, "")("/x", "page");
    assert.deepStrictEqual(got, {rows: [{id: "a"}], total: 63});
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
    const held = texts(lib.RunCard(h, Object.assign({}, base, {current_by: "alice-session"}), {now, open() {}, openPlaybook() {}})).join("|");
    assert.ok(held.includes("since 20 min ago") && !held.includes("waiting 20 min ago"), held);
    const wait = texts(lib.RunCard(h, Object.assign({}, base, {current_who: "bob"}), {now, open() {}, openPlaybook() {}})).join("|");
    assert.ok(wait.includes("waiting 20 min ago") && !wait.includes("since 20"), wait);
    const page = texts(lib.RunPageView(h, Object.assign({}, DETAIL, {steps: [{num: "1", what: "build", who: "alice", mark: "done", by: "a", at: now - 3 * 3600, why: "ok"}]}),
        {account: (id) => id, openPlaybook() {}, now})).join("|");
    assert.ok(page.includes("3 h ago"), page);
    const pageHeld = texts(lib.RunPageView(h, Object.assign({}, DETAIL, base, {steps: [], timeline: [], current_by: "alice-session"}), {account: (id) => id, openPlaybook() {}, now})).join("|");
    assert.ok(pageHeld.includes("since 20 min ago"), pageHeld);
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
    assert.strictEqual(lib.runsPath("/playbooks/delivery/runs", lib.scopeState({status: "active", playbook: "other", page: 2}, "delivery"), 20), "/playbooks/delivery/runs?limit=20&offset=20&status=active");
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

test("the heading of the runs says how many match the filter", () => {
    const o = {now: NOW, open() {}, openPlaybook() {}, go() {}, heading: "Runs"};
    const head = (st, total) => { const hs = []; walk(lib.RunsPanel(h, st, {rows: RUNS60.slice(0, 2), total}, o), (n) => { if (n && n.type === "h3") hs.push(texts(n).join("")); }); return hs; };
    assert.deepStrictEqual(head({status: "all", playbook: "", page: 1}, 69), ["Runs · 69"]);
    assert.deepStrictEqual(head({status: "finished", playbook: "delivery", page: 1}, 12), ["Runs · 12"], "the total of the current query, not of all runs");
    assert.deepStrictEqual(lib.RunsPanel(h, {status: "all", playbook: "", page: 1}, {rows: [], total: 0}, Object.assign({}, o, {heading: ""})).children.filter((c) => c && c.type === "h3"), []);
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
    assert.strictEqual(ping[0].props.style, lib.S.chip);
    const start = []; walk(lib.StartView(h, {hasBlock: false, text: "", busy: false}, {onText() {}, onStart() {}, open() {}}), (n) => { if (n && n.type === "button" && texts(n).join("") === "Start") start.push(n); });
    assert.strictEqual(start[0].props.style, lib.S.chip);
    assert.strictEqual(lib.markOf("off"), "–");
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
    for (const t of ["Playbooks", "Runs", "delivery"]) assert.ok(byText(t).length >= 1, t);
    assert.strictEqual(byText("Playbooks")[0].props.href, "/plug/ai-playbooks/");
    assert.strictEqual(byText("Runs")[0].props.href, "/plug/ai-playbooks/runs");
    byText("Runs")[0].props.onClick({button: 0, preventDefault() {}});
    byText("the playbook")[0].props.onClick({button: 0, preventDefault() {}});
    assert.deepStrictEqual(moved, ["runs", "delivery"]);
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
    assert.deepStrictEqual(buttons.map((b) => texts(b).join("")).sort(), ["Copy", "↻ Refresh"], "copy and refresh only: no button that agrees, goes or stops");
    buttons.forEach((b) => b.props.onClick());
    assert.deepStrictEqual([copied, refreshed.length], [["fedcba98765432100123456789abcdef"], 1]);
    assert.ok(all.includes("refreshes every 20 s") && all.includes("updated "));
    // a finished run says it does not refresh; a run with no chat ids shows no chat link and no values table
    const fin = texts(lib.RunPageView(h, Object.assign({}, DETAIL, {state: "done"}), o)).join("|");
    assert.ok(fin.includes("finished; the page does not refresh"));
    const bare = lib.RunPageView(h, Object.assign({}, DETAIL, {thread: "", go_card: "bad id", values: undefined, prev_run: "", next_run: ""}), o);
    assert.ok(!texts(bare).join("|").includes("in chat") && !texts(bare).join("|").includes("Values") && !texts(bare).join("|").includes("the run before"));
});

test("the error page of a run still has its way around", () => {
    const view = lib.RunCrumbs(h, {playbook: "", short: "abc"}, {href: (r) => "/x/" + r, nav() {}});
    assert.deepStrictEqual(anchors(view).map((n) => texts(n).join("")), ["Playbooks", "Runs"]);
    assert.ok(texts(view).join("").includes("run abc"));
});

test("the address names its view: the front page, the Runs tab, one run or one playbook", () => {
    for (const base of ["/plug/ai-playbooks", "/aipb", "/team/plug/ai-playbooks"]) {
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

test("the tab bar is on every page, marks the chosen tab by more than colour, and its tabs are links", () => {
    const moved = [];
    const o = {href: (rel) => "/aipb/" + rel, nav: (rel) => moved.push(rel)};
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
    assert.deepStrictEqual(tabs.map((n) => n.props.href), ["/aipb/", "/aipb/runs"]);
    tabs.forEach((n) => n.props.onClick({button: 0, preventDefault() {}}));
    assert.deepStrictEqual(moved, ["", "runs"]);
    assert.strictEqual(lib.S.tabOn.fontWeight, 700);
    assert.ok(lib.S.tabOn.borderBottom.includes("3px solid var(--accent)"));
});

test("a step's mark is said in a glyph and in a word", () => {
    for (const [m, w] of [["wait", "waiting"], ["run", "running"], ["done", "done"], ["stop", "stopped"], ["rollback", "rolled back"], ["skip", "skipped"], ["off", "off"], ["zz", "unknown"], [undefined, "unknown"]]) assert.strictEqual(lib.markWord(m), w, String(m));
    const view = lib.RunPageView(h, DETAIL, {account: (id) => id, nav() {}, href: (r) => "/" + r});
    const all = texts(view).join("|");
    assert.ok(all.includes("✅|") && all.includes("done") && all.includes("stopped"));
    const glyphs = []; walk(view, (n) => { if (n && n.type === "span" && n.props["aria-hidden"] === "true") glyphs.push(texts(n).join("")); });
    assert.ok(glyphs.includes("✅") && glyphs.includes("⛔"));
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
    const view = lib.WaitsView(h, rows, {now: 1796000100, root: "/chat", href: (r) => "/aipb/" + r, nav() {}});
    const hrefs = anchors(view).map((n) => n.props.href).filter((x) => x.includes("_redirect"));
    assert.deepStrictEqual(hrefs, ["/chat/_redirect/pl/" + POST2, "/chat/_redirect/pl/" + POST1]);
    assert.ok(texts(view).join("|").includes("Go to the card in chat") && texts(view).join("|").includes("Open the thread in chat"));
    // the run and the playbook are real links
    assert.ok(anchors(view).some((n) => n.props.href === "/aipb/run/run-aaaa0001") && anchors(view).some((n) => n.props.href === "/aipb/pb"));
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
    assert.deepStrictEqual(lib.runViewState("?step=2&tl=marks", ["1", "2"]), {step: "2", tl: "marks"});
    assert.deepStrictEqual(lib.runViewState("?step=9&tl=zzz", ["1", "2"]), {step: "", tl: "all"}, "a step the run does not have, a filter the page does not know");
    assert.deepStrictEqual(lib.runViewState("?step=<script>", ["1"]), {step: "", tl: "all"});
    assert.deepStrictEqual(lib.runViewState("", undefined), {step: "", tl: "all"});
    assert.strictEqual(lib.queryString("?step=1", {tl: "marks"}), "?step=1&tl=marks");
    assert.strictEqual(lib.queryString("?tl=marks&step=1", {tl: "all"}), "?step=1");
    const tl = lib.timeline([{seq: 0, ev: "start", step: "1", at: 1}, {seq: 1, ev: "run-started", step: "", at: 2, plugin: true}, {seq: 2, ev: "done", step: "2", at: 3}]);
    assert.deepStrictEqual(lib.filterTimeline(tl, "all", "").map((e) => e.seq), [2, 1, 0]);
    assert.deepStrictEqual(lib.filterTimeline(tl, "step", "2").map((e) => e.seq), [2]);
    assert.deepStrictEqual(lib.filterTimeline(tl, "step", "").map((e) => e.seq), [2, 1, 0], "no step chosen: all of it");
    assert.deepStrictEqual(lib.filterTimeline(tl, "marks", "").map((e) => e.seq), [2, 0]);
    assert.deepStrictEqual(lib.filterTimeline(tl, "plugin", "").map((e) => e.seq), [1]);
    assert.deepStrictEqual(lib.filterTimeline(null, "marks", ""), []);
    // the page draws the chosen step on, with its id for the address, and each step is a link that keeps the other keys
    const o = {account: (id) => id, search: "?tl=marks&step=2", nav() {}, href: (r) => "/aipb/" + r};
    const view = lib.RunPageView(h, DETAIL, o);
    const on = []; walk(view, (n) => { if (n && n.props && n.props["aria-current"] === "true") on.push(n); });
    assert.strictEqual(on.length, 1);
    assert.strictEqual(on[0].props.id, "step-2");
    assert.strictEqual(on[0].props.style, lib.S.cardOn);
    const step1 = anchors(view).find((n) => texts(n).join("") === "Step 1");
    assert.strictEqual(step1.props.href, "/aipb/run/0123456789abcdef?step=1&tl=marks");
    const chips = btns(view).filter((b) => ["All", "This step", "Marks only", "Plugin events"].includes(texts(b).join("")));
    assert.deepStrictEqual(chips.map((b) => b.props["aria-pressed"]), [false, false, true, false]);
});

test("the title of the tab names the run, its playbook and its state", () => {
    assert.strictEqual(lib.runTitle(Object.assign({}, DETAIL, {state: "failed"})), "run 012345 · delivery · failed");
});

test("a row, a group and a playbook open by a real link when the view can make addresses, and by a button when it cannot", () => {
    const o = {now: 1796000100, withPlaybook: true, open() {}, openPlaybook() {}, href: (r) => "/aipb/" + r, nav() {}};
    const card = lib.RunCard(h, RUN, o);
    assert.deepStrictEqual(anchors(card).map((n) => n.props.href), ["/aipb/delivery", "/aipb/run/0123456789abcdef"]);
    assert.strictEqual(btns(card).length, 0);
    const plain = lib.RunCard(h, RUN, Object.assign({}, o, {href: undefined, nav: undefined}));
    assert.strictEqual(btns(plain).length, 2);
    const pb = lib.PlaybookCard(h, {name: "delivery", version: 1, runs: 0}, {account: (id) => id, href: o.href, nav: o.nav, openPlaybook() {}});
    assert.deepStrictEqual(anchors(pb).map((n) => n.props.href), ["/aipb/delivery"]);
});

test("the runs list filters and sorts through the address and sends only what the server checks", () => {
    const day = (y, m, d, end) => Math.floor(new Date(y, m - 1, d + (end ? 1 : 0)).getTime() / 1000) - (end ? 1 : 0);
    assert.strictEqual(lib.dayTime("2026-12-01"), day(2026, 12, 1));
    assert.strictEqual(lib.dayTime("2026-12-01", true), day(2026, 12, 1, true));
    assert.strictEqual(lib.dayTime("2026-12-01", true) - lib.dayTime("2026-12-01") >= 23 * 3600 - 1, true);
    for (const bad of ["", "2026-13-01", "2026-02-30", "26-1-1", "2026-12-01x", "1970-01-01", undefined, "x"]) assert.strictEqual(lib.dayTime(bad), 0, String(bad));
    const st = lib.listState("?status=waits&by=alice&awaited=builder&since=2026-12-01&until=2026-12-05&rsort=duration&order=asc&page=2&playbook=delivery");
    assert.deepStrictEqual([st.status, st.by, st.awaited, st.since, st.until, st.rsort, st.order], ["waits", "alice", "builder", "2026-12-01", "2026-12-05", "duration", "asc"]);
    assert.strictEqual(lib.runsPath("/runs", st, 20), `/runs?limit=20&offset=20&status=waiting&playbook=delivery&started_by=alice&awaited=builder&since=${day(2026, 12, 1)}&until=${day(2026, 12, 5, true)}&sort=duration&order=asc`);
    assert.strictEqual(lib.runsPath("/playbooks/x/runs", lib.listState("?by=bob&rsort=status"), 20), "/playbooks/x/runs?limit=20&offset=0&started_by=bob&sort=status");
    // what the server would refuse never leaves the page: a bad value reads as no filter
    const bad = lib.listState("?by=a%20b&awaited=%3Bdrop&since=2026-02-30&until=x&rsort=name&order=up&status=any");
    assert.deepStrictEqual([bad.by, bad.awaited, bad.since, bad.until, bad.rsort, bad.order, bad.status], ["", "", "", "", "", "", "all"]);
    assert.strictEqual(lib.runsPath("/runs", bad, 20), "/runs?limit=20&offset=0");
    assert.strictEqual(lib.runsFiltered(lib.listState("")), false);
    for (const q of ["?by=a", "?awaited=a", "?since=2026-01-01", "?until=2026-01-01", "?rsort=start", "?order=asc", "?status=active", "?playbook=x"]) assert.strictEqual(lib.runsFiltered(lib.listState(q)), true, q);
    // a change of any filter goes back to page 1 and a default is left out
    assert.strictEqual(lib.queryString("?page=3&status=active", {by: "alice"}), "?status=active&by=alice");
    assert.strictEqual(lib.queryString("?page=3&rsort=status", {order: "asc"}), "?rsort=status&order=asc");
    assert.strictEqual(lib.queryString("?by=alice&page=2", {by: ""}), "");
});

test("the runs panel offers the filters and the sort, commits a typed one on leave or Enter, and shows a chosen order flat", () => {
    const calls = [];
    const o = {now: NOW, open() {}, openPlaybook() {}, playbooks: ["delivery"], go: (c) => calls.push(c)};
    const st = Object.assign({}, lib.listState(""), {by: "alice", rsort: "duration", order: "desc"});
    const view = lib.RunsPanel(h, st, {rows: RUNS60.slice(0, 3), total: 3}, o);
    const inputs = []; walk(view, (n) => { if (n && n.type === "input") inputs.push(n); });
    assert.deepStrictEqual(inputs.map((i) => [i.props["aria-label"], i.props.defaultValue || i.props.value || ""]), [["started by", "alice"], ["awaited", ""], ["from", ""], ["to", ""]]);
    inputs[0].props.onBlur({target: {value: "alice"}});
    assert.deepStrictEqual(calls, [], "no change, no move");
    inputs[0].props.onBlur({target: {value: " bob "}});
    inputs[2].props.onChange({target: {value: "2026-12-01"}});
    let blurred = 0; inputs[1].props.onKeyDown({key: "Enter", target: {blur() { blurred++; }}}); inputs[1].props.onKeyDown({key: "a", target: {blur() { blurred++; }}});
    assert.deepStrictEqual([calls, blurred], [[{by: "bob"}, {since: "2026-12-01"}], 1]);
    const sel = {}; walk(view, (n) => { if (n && n.type === "select") sel[n.props["aria-label"]] = n; });
    assert.ok(sel["sort the runs"] && sel["order of the runs"] && sel.playbook);
    sel["sort the runs"].props.onChange({target: {value: "activity"}});
    assert.deepStrictEqual(calls[2], {rsort: "activity"});
    const opts = []; walk(sel["sort the runs"], (n) => { if (n && n.type === "option") opts.push(texts(n).join("")); });
    assert.deepStrictEqual(opts, ["default", "start", "last activity", "status", "duration", "playbook"]);
    // a chosen order is flat (no groups, no fold); the default is the groups
    const folds = (v) => { const out = []; walk(v, (n) => { if (n && n.type === "details") out.push(n); }); return out.length; };
    assert.strictEqual(folds(view), 0);
    const clear = []; walk(view, (n) => { if (n && n.type === "button" && texts(n).join("") === "Clear the filters") clear.push(n); });
    clear[0].props.onClick();
    assert.deepStrictEqual(calls[3], {status: "", playbook: "", by: "", awaited: "", since: "", until: "", rsort: "", order: ""});
    const plain = []; walk(lib.RunsPanel(h, lib.listState(""), {rows: RUNS60.slice(0, 3), total: 3}, o), (n) => { if (n && n.type === "button" && texts(n).join("") === "Clear the filters") plain.push(n); });
    assert.strictEqual(plain.length, 0, "nothing to clear");
    // "waiting for me" has no awaited filter: the list is the viewer's own
    const mine = []; walk(lib.RunsPanel(h, Object.assign({}, lib.listState(""), {status: "mine"}), {rows: [], total: 0}, o), (n) => { if (n && n.type === "input") mine.push(n.props["aria-label"]); });
    assert.deepStrictEqual(mine, ["started by", "from", "to"]);
});

test("a playbook's card links its runs to the Runs tab filtered by it", () => {
    const o = {account: (id) => id, now: 1796000100, href: (r) => "/aipb/" + r, nav() {}, openPlaybook() {}};
    const card = lib.PlaybookCard(h, {name: "delivery", version: 1, runs: 3, shared_at: 1796000000}, o);
    assert.deepStrictEqual(anchors(card).map((n) => [n.props.href, texts(n).join("")]), [["/aipb/delivery", "delivery"], ["/aipb/runs?playbook=delivery", "3 runs"]]);
    const none = lib.PlaybookCard(h, {name: "delivery", version: 1, runs: 0}, o);
    assert.deepStrictEqual(anchors(none).map((n) => n.props.href), ["/aipb/delivery"]);
    assert.ok(texts(none).join("|").includes("0 runs"));
    assert.ok(texts(lib.PlaybookCard(h, {name: "delivery", version: 1, runs: 1}, Object.assign({}, o, {href: undefined}))).join("|").includes("1 run"));
});

test("an old link with status=waiting still shows what waits for the viewer", () => {
    assert.strictEqual(lib.listState("?status=waiting").status, "mine");
    assert.strictEqual(lib.listState("?status=waits").status, "waits");
    assert.strictEqual(lib.runsPath("/runs", lib.listState("?status=waits"), 20), "/runs?limit=20&offset=0&status=waiting");
    assert.strictEqual(lib.runsPath("/runs", lib.listState("?status=waiting"), 20), "/runs?waits=me");
});

test("a period that ends before it begins is not asked, and the filters stay on screen with the words", () => {
    assert.strictEqual(lib.rangeBad(lib.listState("?since=2026-12-10&until=2026-12-01")), true);
    assert.strictEqual(lib.rangeBad(lib.listState("?since=2026-12-01&until=2026-12-01")), false);
    assert.strictEqual(lib.rangeBad(lib.listState("?since=2026-12-10")), false);
    const o = {now: NOW, open() {}, openPlaybook() {}, go() {}};
    const view = lib.RunsPanel(h, lib.listState("?since=2026-12-10&until=2026-12-01"), {rows: [], total: 0}, o);
    const all = texts(view).join("|");
    assert.ok(all.includes("The “from” day is after the “to” day") && all.includes("Clear the filters"));
    assert.ok(propNames(view).includes("defaultValue"), "the dates are still there");
    // an answer of the server that refuses is said inside the panel, with the filters
    const err = lib.RunsPanel(h, lib.listState("?by=alice"), {rows: [], total: 0}, Object.assign({}, o, {error: "status is all, active, waiting or finished"}));
    assert.ok(texts(err).join("|").includes("status is all, active, waiting or finished") && texts(err).join("|").includes("Clear the filters"));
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
    assert.ok(!texts(none).join("|").includes("Clear the filters"));
    const calls = [];
    const filtered = lib.RunsPanel(h, Object.assign({}, own, {status: "active"}), {rows: [], total: 0}, Object.assign({}, o, {go: (c) => calls.push(c)}));
    assert.ok(texts(filtered).join("|").includes("No run matches this filter"));
    const clear = []; walk(filtered, (n) => { if (n && n.type === "button" && texts(n).join("") === "Clear the filters") clear.push(n); });
    clear[0].props.onClick();
    assert.ok(!("playbook" in calls[0]) || calls[0].playbook === undefined, "the page's own playbook is not cleared");
});

test("a date keeps what is typed and is applied when it is a whole real day, one entry the first time and in place after", () => {
    const calls = [];
    const o = {now: NOW, open() {}, openPlaybook() {}, go: (c, r) => calls.push([c, !!r])};
    const input = (st) => { const out = []; walk(lib.RunsPanel(h, st, {rows: [], total: 0}, o), (n) => { if (n && n.type === "input" && n.props.type === "date" && n.props["aria-label"] === "from") out.push(n); }); return out[0]; };
    const empty = input(lib.listState(""));
    assert.strictEqual(empty.props.value, undefined, "uncontrolled: the typed text is the field's own");
    for (const partial of ["0002-12-17", "0020-12-17", "2026-02-30", "x"]) empty.props.onChange({target: {value: partial}});
    assert.deepStrictEqual(calls, [], "a partial year or a day that does not exist is not applied");
    empty.props.onChange({target: {value: "2026-12-17"}});
    assert.deepStrictEqual(calls, [[{since: "2026-12-17"}, false]], "the first apply is an entry of its own");
    const set = input(lib.listState("?since=2026-12-17"));
    set.props.onChange({target: {value: "2026-12-18"}});
    set.props.onChange({target: {value: "2026-12-17"}});   // the same as the address: nothing
    assert.deepStrictEqual(calls[1], [{since: "2026-12-18"}, true], "a change of an applied date replaces the entry");
    assert.strictEqual(calls.length, 2);
    set.props.onChange({target: {value: ""}});
    assert.deepStrictEqual(calls[2], [{since: ""}, true]);
    set.props.onBlur({target: {value: "2026-12-19"}});
    assert.deepStrictEqual(calls[3], [{since: "2026-12-19"}, false]);
    let blurred = 0; set.props.onKeyDown({key: "Enter", target: {blur() { blurred++; }}});
    assert.strictEqual(blurred, 1);
    assert.notStrictEqual(empty.props.key, set.props.key, "emptying or setting the field remounts it, typing does not");
});

test("the tab of a page that is not the tab itself says so, and a chip with nothing to act on is off", () => {
    const o = {href: (r) => "/aipb/" + r, nav() {}};
    assert.strictEqual(anchors(lib.TabBar(h, "runs", o)).find((n) => n.props["aria-current"]).props["aria-current"], "page");
    assert.strictEqual(anchors(lib.TabBar(h, "runs", Object.assign({}, o, {exact: false}))).find((n) => n.props["aria-current"]).props["aria-current"], "true");
    const noStep = lib.RunPageView(h, DETAIL, {account: (id) => id, search: ""});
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
