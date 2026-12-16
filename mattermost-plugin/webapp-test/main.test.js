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
    assert.deepStrictEqual(["wait", "run", "done", "stop", "rollback", "skip", "off", "nope"].map(lib.markOf), ["⏳", "▶", "✅", "⛔", "↩", "⏭", "·", "?"]);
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

test("the list of runs has a row for each run, its link and no button that decides", () => {
    const opened = [];
    const view = lib.RunsView(h, [RUN, Object.assign({}, RUN, {id: "fedcba9876543210", playbook: "other", state: "failed", current_by: "alice-session"})],
        {withPlaybook: true, open: (id) => opened.push(["run", id]), openPlaybook: (n) => opened.push(["pb", n])});
    const all = texts(view).join("|");
    for (const want of ["delivery", "other", "run 01234567", "running", "failed", "step 2: ship it", "waits for bob", "held by alice-session", "waiting since ", "running since "]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    // a failed run's state is drawn in the warning colour, a running one's is not
    const states = {};
    walk(view, (n) => { if (n && n.type === "span" && n.children.length === 1 && ["running", "failed"].includes(n.children[0])) states[n.children[0]] = n.props.style; });
    assert.strictEqual(states.failed, lib.S.warn);
    assert.strictEqual(states.running, null);
    const buttons = [];
    walk(view, (n) => { if (n && n.type === "button") buttons.push(n); });
    assert.strictEqual(buttons.length, 4);
    buttons.forEach((b) => b.props.onClick());
    assert.deepStrictEqual(opened, [["pb", "delivery"], ["run", "0123456789abcdef"], ["pb", "other"], ["run", "fedcba9876543210"]]);
    // on a playbook's own page the playbook name is not repeated
    const own = lib.RunsView(h, [RUN], {withPlaybook: false, open() {}, openPlaybook() {}});
    assert.ok(texts(own).includes("Run 0123456789abcdef"));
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
    const view = lib.RunPageView(h, DETAIL, {account: (id) => "name-of-" + id, openPlaybook: (n) => back.push(n)});
    const all = texts(view).join("|");
    for (const want of ["Run of ", "delivery", "name-of-u1", "version 2", "failed", "✅", "⛔", "Step 1", "build", "built ok", "marked by alice-session",
        "failed → recovery x: red", "fix rounds 1", "Timeline, newest first", "done", "start", "step 2: ship it",
        "sent by name-of-u7", "a-newer-word", "tests are green", lib.when(1796000400) + " · ", "marked by alice-session · " + lib.when(1796000010)]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    const links = [];
    walk(view, (n) => { if (n && n.type === "button") links.push(n); });
    assert.strictEqual(links.length, 1);   // the way back to the playbook is the one control
    links[0].props.onClick();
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
        assert.ok(names.every((n) => ["style", "key", "onClick"].includes(n)), names.join());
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
    assert.strictEqual(row.stood, "stands since 2026-11-30 01:03 UTC");
    assert.strictEqual(lib.runRow(RUN).stood, "");
    const list = texts(lib.RunsView(h, [stood], {withPlaybook: false, open() {}, openPlaybook() {}})).join("|");
    assert.ok(list.includes("stood") && list.includes("stands since "), list);
    const page = texts(lib.RunPageView(h, Object.assign({}, DETAIL, stood, {steps: [], timeline: []}), {account: (id) => id, openPlaybook() {}})).join("|");
    assert.ok(page.includes("stands since ") && page.includes("a card in the thread"), page);
});

test("the clocks that stalled are said on the page, and clocks that run are not", () => {
    assert.strictEqual(lib.ClocksView(h, null), null);
    assert.strictEqual(lib.ClocksView(h, {stalled: false, last_tick: 1796000000}), null);
    const never = texts(lib.ClocksView(h, {stalled: true, last_tick: 0})).join("");
    assert.ok(never.includes("clocks stalled") && never.includes("never ticked"), never);
    const old = texts(lib.ClocksView(h, {stalled: true, last_tick: 1796000000})).join("");
    assert.ok(old.includes("clocks stalled") && old.includes("last tick 2026-11-30 00:53 UTC"), old);
    assert.ok(old.includes("reminders"), "it says what stops: " + old);
    const hostile = texts(lib.ClocksView(h, {stalled: true, last_tick: "<img src=x>"})).join("");
    assert.ok(!hostile.includes("<img"), hostile);
});

test("the page says when the clocks last ticked, and nothing when they never did", () => {
    assert.strictEqual(lib.ClocksLine(h, null), null);
    assert.strictEqual(lib.ClocksLine(h, {stalled: true, last_tick: 0}), null);
    assert.ok(texts(lib.ClocksLine(h, {stalled: false, last_tick: 1796000000})).join("").includes("last ticked 2026-11-30 00:53 UTC"));
    assert.ok(!texts(lib.ClocksLine(h, {stalled: false, last_tick: "<b>x</b>"}) || "").join("").includes("<b>"));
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
    for (const want of ["press the go", "decide what to do with the run that stands", "take step 0100-pre: Roll staging", "waiting 3 h", "waiting 2 h", "waiting 2 min", "since " + lib.when(1796000000), "other"]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    const buttons = [];
    walk(view, (n) => { if (n && n.type === "button") buttons.push(n); });
    assert.strictEqual(buttons.length, 6, "a link to the playbook and one to the run, for each row: no Go, Agree or Done here");
    assert.ok(buttons.every((b) => Object.keys(b.props).every((k) => ["style", "onClick"].includes(k))));
    buttons.forEach((b) => b.props.onClick());
    assert.deepStrictEqual(opened.filter((x) => x[0] === "run").map((x) => x[1]), ["run-aaaaaaaaaaaa", "run-bbbbbbbbbbbb", "run-cccccccccccc"]);
    assert.ok(texts(lib.WaitsView(h, [], {now: NOW})).join("").includes("Nothing waits for you"));
    assert.ok(texts(lib.WaitsView(h, null, {now: NOW})).join("").includes("Nothing waits for you"));
    // an expectation the page does not know is said as unknown, never as the server's own word
    assert.ok(texts(lib.WaitsView(h, [Object.assign({}, WAITS[0], {expects: PAYLOAD})], {now: NOW})).join("|").includes("something is expected of you"));
    const evil = lib.WaitsView(h, [Object.assign({}, WAITS[1], {playbook: PAYLOAD, id: PAYLOAD, expects_step: PAYLOAD, current_what: PAYLOAD, expects_since: PAYLOAD})], {now: NOW, open() {}, openPlaybook() {}});
    assert.ok(propNames(evil).every((n) => ["style", "key", "onClick"].includes(n)), propNames(evil).join());
});

test("the list of all runs is grouped, each row with its state, its place in the queue and its age", () => {
    const runs = [Object.assign({}, RUN, {id: "run-aaaaaaaaaaaa", playbook: "delivery", state: "stood", started_at: NOW - 600}),
        Object.assign({}, RUN, {id: "run-bbbbbbbbbbbb", playbook: "other", state: "queued", lock: "prod", queue_position: 2, queue_length: 3, started_at: NOW - 7200}),
        Object.assign({}, RUN, {id: "run-cccccccccccc", playbook: "delivery", state: "done", started_at: NOW - 3 * 86400}),
        Object.assign({}, RUN, {id: "run-dddddddddddd", playbook: "sorted", category: "ops/rollout", state: "running", started_at: NOW - 30})];
    const view = lib.AllRunsView(h, runs, {now: NOW, open() {}, openPlaybook() {}});
    const all = texts(view).join("|");
    // one heading per group, in the order the list came; a category, when the server gives one, is the group
    assert.deepStrictEqual(lib.runGroups(runs).map((g) => [g.name, g.runs.map((r) => r.id)]),
        [["delivery", ["run-aaaaaaaaaaaa", "run-cccccccccccc"]], ["other", ["run-bbbbbbbbbbbb"]], ["ops/rollout", ["run-dddddddddddd"]]]);
    for (const want of ["delivery", "other", "ops/rollout", "stood", "position 2 of 3 for prod", "done", "10 min", "2 h", "3 d", "less than a minute"]) {
        assert.ok(all.includes(want), want + " in " + all);
    }
    assert.ok(all.indexOf("delivery") < all.indexOf("other") && all.indexOf("other") < all.indexOf("ops/rollout"));
    assert.ok(texts(lib.AllRunsView(h, [], {now: NOW})).join("").includes("No run has been mirrored"));
    assert.deepStrictEqual(lib.runGroups(null), []);
});

test("the page of a run draws the one new button, Ping, only for who may press it, and it asks and decides nothing", () => {
    const base = Object.assign({}, DETAIL, {authority: "plugin", state: "running", current_step: "2", may_ping: true});
    const calls = [];
    const o = (extra) => Object.assign({account: (id) => id, openPlaybook() {}, onPing: (step) => calls.push(step), ping: {}}, extra);
    const buttons = (view) => { const out = []; walk(view, (n) => { if (n && n.type === "button") out.push(n); }); return out; };
    const view = lib.RunPageView(h, base, o());
    const ping = buttons(view).filter((b) => texts(b).join("") === "Ping");
    assert.strictEqual(ping.length, 1);
    assert.strictEqual(buttons(view).length, 2, "the way back to the playbook and Ping: nothing else");
    ping[0].props.onClick();
    assert.deepStrictEqual(calls, ["2"]);
    assert.ok(texts(view).join("|").includes("one mention of who waits"));
    // nobody may ping: no button; and not before the plugin gives the answer
    assert.strictEqual(buttons(lib.RunPageView(h, Object.assign({}, base, {may_ping: false}), o())).length, 1);
    assert.strictEqual(buttons(lib.RunPageView(h, Object.assign({}, base, {may_ping: "yes"}), o())).length, 1, "only a true is a yes");
    assert.strictEqual(buttons(lib.RunPageView(h, base, o({onPing: null}))).length, 1);
    // while it asks the button waits; the answer and the refusal are said
    const busy = buttons(lib.RunPageView(h, base, o({ping: {busy: true}}))).find((b) => texts(b).join("") === "pinging…");
    assert.strictEqual(busy.props.disabled, true);
    assert.ok(texts(lib.RunPageView(h, base, o({ping: {result: "thread"}}))).join("|").includes("Pinged: the mention is in the thread of the run."));
    assert.ok(texts(lib.RunPageView(h, base, o({ping: {result: "requester"}}))).join("|").includes("the thread is at its limit"));
    const refused = lib.RunPageView(h, base, o({ping: {error: "you pinged step 2 of this run 1 minute ago: wait 9 minutes"}}));
    assert.ok(texts(refused).join("|").includes("wait 9 minutes"));
    // the server's words are children
    const evil = lib.RunPageView(h, base, o({ping: {error: PAYLOAD}}));
    assert.ok(propNames(evil).every((n) => ["style", "key", "onClick", "disabled"].includes(n)), propNames(evil).join());
    assert.ok(texts(evil).some((t) => t.includes(PAYLOAD)));
    // a plugin run's page says what its one button does
    assert.ok(texts(view).join("|").includes("Ping only asks"));
});

test("an event of the plugin's own is told from a mark on the page of a run", () => {
    const view = lib.RunPageView(h, Object.assign({}, DETAIL, {timeline: TL}), {account: (id) => id, openPlaybook() {}});
    const all = texts(view).join("|");
    assert.strictEqual((all.match(/plugin/g) || []).length >= 3, true);
    const tags = [];
    walk(view, (n) => { if (n && n.type === "span" && n.children.join("") === " · plugin") tags.push(n); });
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
