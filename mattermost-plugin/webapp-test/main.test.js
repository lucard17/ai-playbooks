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
    assert.deepStrictEqual(Object.keys(light.vars).sort(), ["--accent", "--bg", "--hi", "--line", "--muted", "--panel", "--text", "--warn"]);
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
    assert.strictEqual(lib.when(86400), "1970-01-02 00:00 UTC");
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

test("inside Mattermost the plugin registers the page route of the share link, the panel and the dark-theme preference", () => {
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
    assert.deepStrictEqual(seen.routes, ["/:name", "/"]);   // the page lives at /plug/ai-playbooks/<name>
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
    } finally { delete globalThis.location; delete globalThis.window; }
    assert.strictEqual(seen.rhs, 0);      // no side panel: the thread of a plan keeps the right-hand side
    assert.strictEqual(seen.header, 0);   // and no button in the channel header; the page is a line of the product menu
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
    for (const sink of [/\bhref\s*:/, /\bsrc\s*:/, /setAttribute/, /outerHTML/, /insertAdjacentHTML/, /\.innerText\s*=/, /\.src\s*=/, /\.href\s*=/]) {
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
