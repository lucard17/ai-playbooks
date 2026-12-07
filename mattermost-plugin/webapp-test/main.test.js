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
    assert.strictEqual(lib.nameOf("/team/plug/ai-playbooks/delivery/"), "delivery");
    for (const bad of ["/plug/ai-playbooks/", "/plug/ai-playbooks/Bad_Name", "/plug/ai-playbooks/..%2Fx", "/plug/ai-playbooks/%E0%A4%A",
        "/plug/ai-playbooks/a/b", "/plug/other/delivery", "/plug/ai-playbooks/<script>"]) {
        assert.strictEqual(lib.nameOf(bad), "", bad);
    }
});

test("stepRows takes only strings and numbers from the structure", () => {
    const rows = lib.stepRows(JSON.stringify({title: "t", goal: "g", steps: [
        {num: 1, who: "builder", what: "do it", after: [2, "x"], done: "CI green", if_not: {kind: "fix", n: 2, text: "then ask"}},
        {num: "preflight", who: {evil: 1}, what: ["a", "b"]}, null, "junk"]}));
    assert.strictEqual(rows.steps.length, 2);
    assert.strictEqual(rows.steps[0].after, "2, x");
    assert.strictEqual(rows.steps[0].ifNot, "fix 2 then ask");
    assert.strictEqual(typeof rows.steps[1].who, "string");
    for (const bad of ["", "not json", "[]", "null", '{"steps": 5}', '{"title": "no steps"}']) assert.strictEqual(lib.stepRows(bad), null, bad);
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
    const rows = lib.stepRows(JSON.stringify({steps: [{num: PAYLOAD, who: PAYLOAD, what: PAYLOAD, done: PAYLOAD, if_not: {kind: PAYLOAD}}]}));
    const diff = {from: 1, to: 2, text: {changed: true, diff: [{op: "+", text: PAYLOAD}]},
        files: [{path: PAYLOAD, status: "changed", diff: [{op: "-", text: PAYLOAD}, {op: " ", text: PAYLOAD}]}, {path: "same", status: "same"}]};
    const tree = h("div", {}, lib.StepsView(h, rows, PAYLOAD), lib.DiffView(h, diff),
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
    assert.ok(texts(lib.StepsView(h, {steps: []}, "u")).some((t) => t.includes("no steps")));
    assert.ok(texts(lib.StepsView(h, null, "u")).some((t) => t.includes("could not be laid out")));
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
    globalThis.window = {React: {createElement: h}, registerPlugin: (id, plugin) => { got = {id, plugin}; }};
    try { require(path); } finally { delete globalThis.window; delete require.cache[path]; }
    assert.strictEqual(got.id, "ai-playbooks");
    const seen = {routes: [], rhs: 0, header: 0, settings: null, subscribed: 0};
    const registry = {
        registerCustomRoute: (route, component) => { assert.strictEqual(typeof component, "function"); seen.routes.push(route); },
        registerRightHandSidebarComponent: () => { seen.rhs++; return {toggleRHSPlugin: {}}; },
        registerChannelHeaderButtonAction: () => { seen.header++; },
        registerUserSettings: (s) => { seen.settings = s; },
    };
    got.plugin.initialize(registry, {subscribe: () => { seen.subscribed++; }, dispatch: () => {}, getState: () => ({})});
    assert.deepStrictEqual(seen.routes, ["/:name", "/"]);   // the page lives at /plug/ai-playbooks/<name>
    assert.strictEqual(seen.rhs, 1);
    assert.strictEqual(seen.header, 1);
    assert.strictEqual(seen.subscribed, 1);
    const radio = seen.settings.sections[0].settings[0];
    assert.strictEqual(radio.name, "theme");
    assert.deepStrictEqual(radio.options.map((o) => o.value), ["mattermost", "playbooks"]);
});
