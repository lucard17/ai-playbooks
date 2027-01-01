// Web half of the ai-playbooks plugin. Plain JavaScript, no bundler: Mattermost exposes React on window.
// Stage 1: read a shared playbook. The page (/plug/ai-playbooks/<name>, in the centre of the channel area) reads only the plugin's
// own read routes with the person's Mattermost session; the web part never holds a token. Nothing from the server is ever
// put into the page as HTML: every text is a React child, so React escapes it. No Agree and no marks here (stages 2 and 3).
(function () {
    "use strict";
    const ID = "ai-playbooks";
    const NAME = /^[a-z0-9][a-z0-9-]*$/;
    const TEXT_LIMIT = 256 * 1024;   // a file larger than this is shown as its size and sha256 only

    // ── pure helpers (also run by the Node tests, see the end of the file) ──────────────────────────────────────
    const str = (v) => (v === null || v === undefined ? "" : String(v));
    const hex = (c) => { const m = /^#?([0-9a-f]{6})$/i.exec(str(c).trim()); if (m) return m[1]; const r = /rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(str(c)); return r ? r.slice(1, 4).map((x) => (+x).toString(16).padStart(2, "0")).join("") : null; };
    const rgb = (x) => [0, 2, 4].map((i) => parseInt(x.slice(i, i + 2), 16));
    const mix = (a, b, t) => "#" + rgb(a).map((v, i) => Math.round(v * (1 - t) + rgb(b)[i] * t).toString(16).padStart(2, "0")).join("");

    // WCAG contrast of two colours (hex without #) and the colour `c` moved towards `fg` until it reads on every `bgs` at 4.5:1 (AA for small text).
    const lum = (x) => { const [r, g, b] = rgb(x).map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); }); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
    const contrast = (a, b) => { const x = lum(a), y = lum(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
    function readable(c, bgs, fg) {
        let t = 0, out = c;
        while (t <= 1 && !bgs.every((b) => contrast(out.slice(1), b) >= 4.5)) { t += 0.05; out = mix(c.slice(1), fg, t); }
        return out;
    }

    // The Mattermost theme as the variables of ai-plan's page: --bg --panel --line --muted --text --hi --accent --warn.
    // `get(name)` reads a CSS variable of the Mattermost page.
    function themeOf(get) {
        const v = (n, d) => hex(get(n) || "") || d;
        const bg = v("--center-channel-bg", "ffffff"), fg = v("--center-channel-color", "3f4350");
        const hi = v("--button-bg", "1c58d9"), warn = v("--away-indicator", "ffbc1f"), link = v("--link-color", hi);
        const dark = rgb(bg).reduce((s, x) => s + x, 0) < 384;
        const panel = mix(bg, fg, 0.05), bgs = [bg, panel.slice(1)];
        return {dark, vars: {"--bg": "#" + bg, "--panel": panel, "--line": mix(bg, fg, 0.16), "--muted": readable(mix(bg, fg, 0.64), bgs, fg),
            "--text": "#" + fg, "--hi": dark ? "#" + fg : "#" + link, "--accent": readable("#" + link, bgs, fg), "--warn": "#" + warn, "--warn-text": readable("#" + warn, bgs, fg)}};
    }
    // The plugin's own dark theme, the person's choice in Settings > Plugin preferences.
    const OWN_DARK = {dark: true, vars: {"--bg": "#14171c", "--panel": "#1b1f26", "--line": "#2d333d", "--muted": "#8b94a3",
        "--text": "#e3e7ee", "--hi": "#e3e7ee", "--accent": "#6ea8ff", "--warn": "#e3b341", "--warn-text": "#e3b341"}};
    const pickTheme = (pref, mm) => (pref === "playbooks" ? OWN_DARK : mm);

    // The playbook name of a page address: /plug/ai-playbooks/<name> (or an old /aipb/<name> until it is replaced); "" when there is none or it is not a valid name.
    function nameOf(pathname) {
        const m = /\/(?:plug\/ai-playbooks|aipb)\/([^/?#]+)\/?$/.exec(str(pathname));
        if (!m) return "";
        let n = "";
        try { n = decodeURIComponent(m[1]); } catch (e) { return ""; }
        return NAME.test(n) ? n : "";
    }

    // The address of a page of the plugin: the centre of the channel area, under /plug/ai-playbooks. `base` is the site's own path (window.basename); `to` is relative to the base.
    function centreHref(base, to) {
        return str(base).replace(/\/$/, "") + "/plug/" + ID + (to ? "/" + str(to) : "/");
    }

    // An old /aipb address of the product page mapped to the centre base, with its query and hash kept; "" when the address is not one.
    function oldAddress(pathname, search, hash, base) {
        const b = str(base).replace(/\/$/, "");
        let p = str(pathname);
        if (b && p.indexOf(b + "/") === 0) p = p.slice(b.length);
        const m = /^\/aipb(?:\/|$)(.*)$/.exec(p);
        if (!m) return "";
        return centreHref("", m[1].replace(/^\//, "")) + str(search) + str(hash);
    }

    // The frame of a draft playbook as plain strings and lists (a field of another shape cannot reach the page as an object); null
    // when there is no frame.
    function frameRows(f) {
        if (!f || typeof f !== "object" || Array.isArray(f)) return null;
        const text = (v) => (typeof v === "string" ? v : typeof v === "number" ? String(v) : "");
        const list = (x) => (Array.isArray(x) ? x.map(text).filter(Boolean) : []);
        const allow = f.allow && typeof f.allow === "object" && !Array.isArray(f.allow)
            ? Object.keys(f.allow).filter((k) => typeof k === "string").sort().map((k) => ({k, words: list(f.allow[k])}))
                .filter((x) => x.words.length > 0).map((x) => x.k + ": " + x.words.join(" ")).join("; ") : "";
        const out = {
            author: text(f.author), performers: list(f.performers).join(", "), allow,
            order: list(f.order).join(", "), once: list(f.once).join(", "), require: list(f.require), must: list(f.must),
            attempts: f.attempts === undefined || f.attempts === null ? "" : text(f.attempts),
        };
        return out.author || out.performers || out.allow || out.order || out.once || out.require.length || out.must.length || out.attempts ? out : null;
    }

    // The frame of a draft playbook on a page: author, performers, the allowed operations, order, one-time operations, require,
    // must and attempts.
    function FrameView(h, f, title) {
        // Rows from stepRows are already plain strings and lists; a raw frame from the API is made plain here.
        const plain = (v) => (typeof v === "string" ? v : "");
        const normalized = f && typeof f === "object" && !Array.isArray(f) && typeof f.author === "string" &&
            typeof f.performers === "string" && typeof f.allow === "string" && typeof f.order === "string" &&
            typeof f.once === "string" && typeof f.attempts === "string" && Array.isArray(f.require) && Array.isArray(f.must);
        const fr = normalized ? {author: plain(f.author), performers: plain(f.performers), allow: plain(f.allow), order: plain(f.order),
            once: plain(f.once), require: f.require.map(plain).filter(Boolean), must: f.must.map(plain).filter(Boolean),
            attempts: plain(f.attempts)} : frameRows(f);
        if (!fr || (!fr.author && !fr.performers && !fr.allow && !fr.order && !fr.once && !fr.require.length && !fr.must.length && !fr.attempts)) return null;
        const rows = [["Author", fr.author], ["Performers", fr.performers], ["Allowed", fr.allow], ["Order", fr.order],
            ["One-time", fr.once], ["Must", fr.must.join("; ")], ["Attempts", fr.attempts]].filter((x) => x[1]);
        return h("div", {style: S.box, "aria-label": str(title) || "draft frame"}, [
            h("strong", {key: "ft"}, str(title) || "Frame (Mode: draft)"),
            ...rows.map((x, i) => h("div", {key: "f" + i}, h("span", {style: S.muted}, x[0] + ": "), x[1])),
            ...fr.require.map((r, i) => h("div", {key: "rq" + i}, h("span", {style: S.muted}, "Require: "), r)),
        ]);
    }

    // The plan the plugin parsed from the text itself (`plan` of a version) as rows for the page; null when it is not usable. Only
    // strings and numbers are taken, so a field of another shape cannot reach the page as an object.
    function stepRows(p, order) {
        if (!p || typeof p !== "object" || !Array.isArray(p.steps)) return null;
        return {title: str(p.title), goal: str(p.goal), mode: str(p.mode), frame: frameRows(p.frame), steps: p.steps.filter((s) => s && typeof s === "object").map((s) => {
            const keys = s.variants && typeof s.variants === "object" && !Array.isArray(s.variants) ? Object.keys(s.variants).filter((k) => typeof k === "string") : [];
            const listed = order && typeof order === "object" && Array.isArray(order[str(s.num)]) ? order[str(s.num)].map(str).filter((k) => keys.includes(k)) : [];
            const names = listed.concat(keys.filter((k) => !listed.includes(k)));
            return {
            num: str(s.num), who: str(s.who), what: str(s.what), after: Array.isArray(s.after) ? s.after.map(str).join(", ") : "",
            done: str(s.done), within: str(s.within), confirm: str(s.confirm),
            variants: names.map((k) => ({
                name: str(k), do: str(s.variants[k] && s.variants[k].do), ensure: str(s.variants[k] && s.variants[k].ensure)})),
            ifNot: s.if_not && typeof s.if_not === "object" ? [str(s.if_not.kind), str(s.if_not.n && s.if_not.n !== 0 ? s.if_not.n : ""), str(s.if_not.text)].filter(Boolean).join(" ") : ""};
        })};
    }

    function humanSize(n) {
        n = Number(n) || 0;
        return n < 1024 ? n + " B" : n < 1048576 ? (n / 1024).toFixed(1) + " KiB" : (n / 1048576).toFixed(1) + " MiB";
    }

    // What a copy looks like on the page: its text in full, or (binary or large) its size and sha256.
    function fileView(bytes, sha) {
        const size = bytes.length;
        if (size > TEXT_LIMIT) return {kind: "big", size, sha};
        for (let i = 0; i < size; i++) if (bytes[i] === 0) return {kind: "binary", size, sha};
        try { return {kind: "text", text: new TextDecoder("utf-8", {fatal: true}).decode(bytes), size, sha}; } catch (e) { return {kind: "binary", size, sha}; }
    }

    // The README comes first and is not listed again among the files.
    function splitReadme(files) {
        const list = Array.isArray(files) ? files : [];
        return {readme: list.find((f) => f.key === "readme") || null, others: list.filter((f) => f.key !== "readme")};
    }

    // A copy above the display limit is never downloaded: the version answer already says how large it is.
    const tooBig = (f) => Number(f.size) > TEXT_LIMIT;

    // The counts of the tabs the server put in a header of the list: only a number for each known status counts; {} when there is none or it is not that.
    function countsOf(header) {
        let c = null;
        try { c = JSON.parse(str(header)); } catch (e) { return {}; }
        if (!c || typeof c !== "object" || Array.isArray(c)) return {};
        const out = {};
        for (const k of ["all", "active", "waiting", "stale", "finished"]) if (Number.isInteger(c[k]) && c[k] >= 0) out[k] = c[k];
        return Object.keys(out).length === 5 ? {counts: out} : {};
    }

    // GET of a read route of the plugin with the person's session cookie; no token and no credentials header.
    function makeGet(fetchFn, base) {
        return (path, as) => fetchFn(base + path, {credentials: "same-origin", headers: {"X-Requested-With": "XMLHttpRequest"}})
            .then((r) => (r.ok ? (as === "bytes" ? r.arrayBuffer().then((b) => new Uint8Array(b))
                : as === "page" ? r.json().then((rows) => Object.assign({rows, total: Number(r.headers && r.headers.get && r.headers.get("X-Total-Count")) || (Array.isArray(rows) ? rows.length : 0)}, countsOf(r.headers && r.headers.get && r.headers.get("X-Run-Counts"))))
                : r.json())
                : r.json().catch(() => ({})).then((b) => { throw new Error(b.error || `HTTP ${r.status}`); })));
    }

    // A time as the viewer's own clock shows it ("2026-12-16 19:55"); `tz` is an IANA zone for the tests, the browser's zone otherwise. "" for a time that is not one.
    function localTime(ts, tz) {
        if (!(Number(ts) > 0)) return "";
        const o = {year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23"};
        if (tz) o.timeZone = tz;
        const p = {};
        try { new Intl.DateTimeFormat("en-CA", o).formatToParts(new Date(Number(ts) * 1000)).forEach((x) => { p[x.type] = x.value; }); } catch (e) { return "—"; }   // a time too large for a date
        return `${p.year}-${p.month}-${p.day} ${p.hour}:${p.minute}`;
    }
    const when = localTime;

    // Names of accounts by id. `read(id)` is the profile Mattermost already holds; a missing one is fetched once with
    // `fetchUser(id)` and `changed()` asks the page to draw again. A failed lookup keeps the id and is not repeated.
    function makeAccounts(read, fetchUser, changed) {
        const names = {}, asked = new Set();
        return (id) => {
            if (!id) return "";
            const u = read(id);
            if (u && u.username) return u.username;
            if (names[id]) return names[id];
            if (!asked.has(id)) {
                asked.add(id);
                fetchUser(id).then((p) => { if (p && p.username) { names[id] = String(p.username); changed(); } }, () => {});
            }
            return id;
        };
    }

    // ── views: pure functions of (h, data); h is React.createElement. Server text only ever goes in as a child string. ──
    const TONES = {ok: "#3fa66b", info: "#4a8df0", wait: "#d9a21b", bad: "#e0524f", neutral: "#8b94a3"};
    const S = {
        page: {gridArea: "center", width: "100%", minWidth: 0, height: "100%", overflow: "auto", padding: 16, boxSizing: "border-box", containerType: "inline-size", background: "var(--bg)", color: "var(--text)", fontSize: 14, lineHeight: 1.5},
        h2: {fontSize: 16, margin: "20px 0 8px", color: "var(--text)"},
        muted: {color: "var(--muted)", fontSize: 12},
        box: {border: "1px solid var(--line)", background: "var(--panel)", borderRadius: 6, padding: "8px 12px", margin: "6px 0"},
        pre: {margin: 0, padding: 8, background: "var(--panel)", border: "1px solid var(--line)", borderRadius: 4, overflow: "auto", whiteSpace: "pre-wrap", wordBreak: "break-word", fontFamily: "monospace", fontSize: 12},
        warn: {color: "var(--warn-text)"},
        faint: {color: "var(--muted)", fontSize: 11, margin: "24px 0 0"},
        card: {border: "1px solid var(--line)", background: "var(--panel)", borderRadius: 8, padding: "10px 14px", margin: "8px 0", display: "flex", flexDirection: "column", gap: 3},
        cardHead: {display: "flex", flexWrap: "wrap", alignItems: "center", gap: 6},
        title: {fontWeight: 600, fontSize: 15},
        right: {marginLeft: "auto"},
        id: {fontSize: 11, color: "var(--muted)", background: "none", cursor: "copy"},
        stepId: {fontFamily: "monospace", fontSize: 12, fontWeight: 600},
        badge: (tone) => { const c = TONES[tone] || TONES.neutral; return {display: "inline-block", padding: "0 8px", borderRadius: 10, fontSize: 12, fontWeight: 600, lineHeight: "20px", whiteSpace: "nowrap",
            color: "var(--text)", border: "1px solid " + c, background: `color-mix(in srgb, ${c} 20%, var(--bg))`}; },
        chips: {display: "inline-flex", gap: 4, flexWrap: "wrap"},
        chip: {border: "1px solid var(--line)", background: "var(--bg)", color: "var(--text)", borderRadius: 14, padding: "2px 12px", cursor: "pointer", font: "inherit", fontSize: 12},
        chipOn: {borderColor: "var(--accent)", fontWeight: 700, boxShadow: "inset 0 0 0 1px var(--accent)"},
        bar: {display: "flex", flexWrap: "wrap", alignItems: "center", gap: 8, margin: "6px 0"},
        group: {margin: "14px 0 0", fontWeight: 600},
        fold: {margin: "12px 0"},
        summary: {cursor: "pointer", fontWeight: 600, color: "var(--text)"},
        callout: {borderLeft: "4px solid var(--accent)", padding: "4px 12px", margin: "8px 0", background: "var(--panel)"},
        input: {border: "1px solid var(--line)", background: "var(--bg)", color: "var(--text)", borderRadius: 4, padding: "4px 8px", font: "inherit", fontSize: 13},
        link: {color: "var(--accent)", cursor: "pointer", background: "none", border: 0, padding: 0, font: "inherit", textDecoration: "underline"},
        top: {display: "flex", alignItems: "flex-start", gap: 12, flexWrap: "wrap"},
        share: {display: "inline-flex", alignItems: "center", gap: 8, margin: "4px 0 0 auto"},
        shareField: {font: "inherit", fontSize: 12, width: 280, maxWidth: "100%", boxSizing: "border-box", border: "1px solid var(--line)", background: "var(--bg)", color: "var(--text)", borderRadius: 4, padding: "3px 6px"},
        tabs: {display: "flex", flex: "1 1 auto", gap: 4, borderBottom: "1px solid var(--line)", margin: "0 0 12px"},
        tab: {color: "var(--accent)", padding: "6px 14px", textDecoration: "none", borderBottom: "3px solid transparent"},
        tabOn: {color: "var(--text)", padding: "6px 14px", textDecoration: "none", fontWeight: 700, borderBottom: "3px solid var(--accent)"},
        sortHead: {color: "var(--text)", textDecoration: "none", cursor: "pointer"},
        sortOn: {color: "var(--text)", textDecoration: "none", cursor: "pointer", fontWeight: 800},
        tabHot: {color: "var(--warn-text)", padding: "6px 14px", textDecoration: "none", fontWeight: 700, borderBottom: "3px solid var(--warn-text)"},
        countHot: {display: "inline-block", marginLeft: 6, padding: "0 7px", borderRadius: 10, fontSize: 12, lineHeight: "18px", background: "var(--bg)", color: "var(--warn-text)", border: "1px solid var(--warn-text)", fontWeight: 700},
        count: {display: "inline-block", marginLeft: 6, padding: "0 7px", borderRadius: 10, fontSize: 12, lineHeight: "18px", background: "var(--line)", color: "var(--text)", fontWeight: 600},
        filterBar: {display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap", border: "1px solid var(--line)", background: "var(--bg)", borderRadius: 6, padding: "6px 8px", margin: "8px 0"},
        token: {display: "inline-flex", alignItems: "center", gap: 4, border: "1px solid var(--line)", background: "var(--panel)", borderRadius: 4, padding: "0 4px 0 8px", fontSize: 13, lineHeight: "22px"},
        tokenX: {border: 0, background: "none", color: "var(--text)", cursor: "pointer", font: "inherit", fontSize: 14, padding: "0 4px", lineHeight: "20px"},
        filterInput: {flex: "1 1 220px", minWidth: 160, border: 0, outline: "none", background: "transparent", color: "var(--text)", font: "inherit", fontSize: 13, padding: "4px 6px"},
        pill: {display: "inline-block", border: "1px solid var(--line)", background: "var(--panel)", borderRadius: 4, padding: "0 6px", fontFamily: "monospace", fontSize: 12, lineHeight: "20px", color: "var(--text)", whiteSpace: "nowrap"},
        runLink: {color: "var(--accent)", fontSize: 15, fontWeight: 600, textDecoration: "none"},
        logBox: {margin: 0, padding: 8, background: "var(--panel)", border: "1px solid var(--line)", borderRadius: 4, overflow: "auto", maxHeight: 720, whiteSpace: "pre-wrap", wordBreak: "break-word", fontFamily: "monospace", fontSize: 12, lineHeight: "18px"},
        logLine: {fontFamily: "monospace", fontSize: 12, lineHeight: "18px", whiteSpace: "pre-wrap", wordBreak: "break-word"},
        chipStart: {border: "1px solid var(--line)", background: "var(--bg)", color: "var(--text)", borderRadius: 14, padding: "2px 12px", cursor: "pointer", font: "inherit", fontSize: 12, alignSelf: "flex-start"},
        jobLink: {color: "var(--text)", textDecoration: "none"},
        panel: {border: "1px solid var(--line)", background: "var(--bg)", borderRadius: 6, padding: "10px 14px", margin: "10px 0"},
    };

    // The one small stylesheet of the pages: what an inline style cannot say (keyboard focus, hover, a table that turns into lines on a narrow screen, the
    // arrow between the jobs of a run). It is a constant of this file, never made of server text; it keeps to the page's own colour variables.
    const CSS = [
        ".aipb a:focus-visible,.aipb button:focus-visible,.aipb summary:focus-visible,.aipb pre:focus-visible,.aipb input:focus-visible,.aipb select:focus-visible{outline:2px solid var(--accent);outline-offset:2px}",
        ".aipb a:hover{text-decoration:underline}",
        ".aipb-vh{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}",
        ".aipb-runs{width:100%;border-collapse:collapse}",
        ".aipb-runs th{text-align:left;font-weight:700;font-size:14px;padding:14px 12px;border-bottom:1px solid var(--line)}",
        ".aipb-runs td{padding:14px 12px;vertical-align:top;border-top:1px solid var(--line)}",
        ".aipb-runs tbody:first-of-type td{border-top:0}",
        ".aipb-runs tbody:hover td{background:var(--panel)}",
        ".aipb-runs .aipb-quiet{color:var(--muted)}",
        ".aipb-runs .aipb-quiet .aipb-seg{opacity:.8}",
        ".aipb-pipe{display:flex;flex-wrap:wrap;gap:14px 34px;list-style:none;margin:8px 0;padding:0}",
        ".aipb-pipe>li{position:relative;display:flex}",
        ".aipb-pipe>li:not(:last-child)::after{content:\"\\2192\";position:absolute;right:-26px;top:50%;transform:translateY(-50%);color:var(--muted);font-size:18px}",
        ".aipb-job{display:flex;flex-direction:column;gap:2px;width:210px;box-sizing:border-box;padding:8px 10px;border:1px solid var(--line);border-left-width:5px;border-radius:6px;background:var(--panel);color:var(--text);text-decoration:none}",
        ".aipb-job:hover{border-color:var(--accent);text-decoration:none}",
        ".aipb-job[aria-current=true]{border-color:var(--accent);box-shadow:inset 0 0 0 1px var(--accent);background:var(--bg)}",
        ".aipb-job.aipb-skipped{opacity:.6}",
        "@container (max-width:760px){.aipb-runs thead{display:none}.aipb-runs,.aipb-runs tbody{display:block}.aipb-runs tr{display:flex;flex-wrap:wrap;align-items:flex-start;gap:6px 16px;padding:10px 4px;border-top:1px solid var(--line)}.aipb-runs tbody:first-of-type tr{border-top:0}.aipb-runs td{display:block;padding:0;border:0}.aipb-runs td.aipb-main{flex:1 1 100%;order:-1}.aipb-pipe{gap:10px 30px}.aipb-job{width:100%;max-width:none}.aipb-pipe>li{flex:1 1 200px}.aipb-pipe>li:not(:last-child)::after{content:\"\\2193\";right:auto;left:50%;top:auto;bottom:-16px;transform:translateX(-50%)}}",
    ].join("\n");

    function Note(h, text, warn) { return h("div", {style: Object.assign({padding: 12}, warn ? S.warn : S.muted)}, text); }

    function StepsView(h, rows, errors) {
        if (!rows) return h("div", {}, Note(h, "The steps could not be read from the playbook text; the text below is complete."),
            (errors || []).map((e, i) => h("div", {key: i, style: S.warn}, str(e))));
        return h("div", {}, h("div", {style: S.muted}, "Steps as read by the plugin from the playbook text" + (rows.mode === "flexible" ? " · Mode: flexible" : rows.mode === "draft" ? " · Mode: draft" : "")),
            rows.frame ? FrameView(h, rows.frame, "Frame (Mode: draft)") : null,
            rows.steps.length === 0 ? Note(h, "The playbook has no steps.") : rows.steps.map((s, i) => h("div", {key: i, style: S.box},
                h("div", {}, h("strong", {}, "Step " + s.num), " — ", stepLabel(s.num, s.what).text || s.what),
                h("div", {style: S.muted}, "who: " + s.who + (s.after ? " · after: " + s.after : "") + (s.within ? " · within: " + s.within : "") + (s.confirm ? " · confirm: " + s.confirm : "")),
                s.done ? h("div", {}, "done when: " + s.done) : null,
                s.variants && s.variants.length ? h("div", {}, "variants: " + s.variants.map((v) => v.name).join(", "),
                    s.variants.map((v, j) => h("div", {key: j, style: S.muted}, "  " + v.name + ": do: " + v.do + " · done when: " + v.ensure))) : null,
                s.ifNot ? h("div", {}, "if not: " + s.ifNot) : null)));
    }

    function DiffView(h, diff) {
        if (!diff) return null;
        const rows = (lines) => lines.map((l, i) => h("div", {key: i, style: {fontFamily: "monospace", fontSize: 12, whiteSpace: "pre-wrap", wordBreak: "break-word",
            background: l.op === "+" ? "rgba(46,160,67,0.18)" : l.op === "-" ? "rgba(248,81,73,0.18)" : "none"}}, (l.op === " " ? "  " : l.op + " ") + l.text));
        const one = (title, d, i) => h("div", {key: i, style: S.box}, h("strong", {}, title), " ",
            !!d.exec_from !== !!d.exec_to ? h("div", {style: S.muted}, "executable bit: " + (d.exec_from ? "yes" : "no") + " to " + (d.exec_to ? "yes" : "no")) : null,
            d.too_large ? Note(h, "too large to compare line by line") : d.binary ? Note(h, "binary content changed") : d.diff && d.diff.length ? rows(d.diff) : null);
        const text = diff.text || {};
        const files = (diff.files || []).filter((f) => f.status !== "same");
        return h("div", {}, h("div", {style: S.muted}, "Version " + diff.from + " to version " + diff.to),
            text.changed ? one("playbook text", text, "text") : h("div", {style: S.muted}, "The playbook text is the same."),
            files.length === 0 ? h("div", {style: S.muted}, "No file changed.") : files.map((f, i) => one(f.path + " — " + f.status, f, i)));
    }

    function VersionsView(h, versions, current, onPick) {
        return h("div", {}, versions.slice().reverse().map((v) => h("div", {key: v.n, style: S.box},
            h("button", {style: S.link, onClick: () => onPick(v.n)}, "Version " + v.n), v.n === current ? " (shown)" : "",
            h("span", {style: S.muted}, " · " + v.files + " file(s) · shared by " + v.shared_by + " · " + when(v.shared_at)))));
    }

    // Where the playbook stands: agreed or not, by whom, and how to agree. It has no button — the person presses a card of ai-most's edge
    // in the plan's thread; the page only shows what that card must say, so it can be compared.
    function AgreementView(h, a, o) {
        if (!a) return Note(h, "loading…");
        const list = Array.isArray(a.approvers) ? a.approvers.map(str).join(", ") : "";
        const ag = a.agreement;
        return h("div", {}, [
            ag ? h("div", {key: "a", style: S.box}, h("strong", {}, `Agreed to version ${str(ag.version)} by ${str(ag.agreed_by_name)}`),
                    h("span", {style: S.muted}, ` · ${when(ag.agreed_at)} · digest ${str(ag.digest).slice(0, 12)}`))
                : h("div", {key: "n", style: S.box}, h("strong", {}, "Not agreed"),
                    h("div", {}, "To agree, a person on the approvers list presses ✅ on the playbook's agreement card in its thread in Mattermost, on any device. This page has no button: the plugin checks that press on the server itself."),
                    h("div", {style: S.muted}, "The card must name exactly this line:"),
                    h("pre", {style: S.pre}, str(a.line))),
            a.ended ? h("div", {key: "e", style: S.muted}, `The agreement of version ${str(a.ended.version)} ended: ${str(a.ended.ended_why)}.`) : null,
            a.carried && a.carried.length ? h("div", {key: "c", style: S.muted}, "Unchanged steps: " + a.carried.map(str).join(", ")) : null,
            a.changed && a.changed.length ? h("div", {key: "x", style: S.muted}, "Changed or new steps: " + a.changed.map(str).join(", ")) : null,
            h("div", {key: "p", style: S.muted}, "May agree: " + (list || "nobody listed")),
            a.edge_set ? null : h("div", {key: "w", style: S.warn}, "The plugin setting EdgeAccount is not set: no person's act is taken until it names ai-most's edge account."),
            o && o.threats === false ? null : h("div", {key: "l", style: S.muted}, THREATS),
        ]);
    }
    const THREATS = "What this does not protect against: a press made through the Mattermost API with a person's token, and a session that holds Mattermost server admin. " +
        "Where the chat and the agents run on one machine under one operating-system user, that is a conscious risk; the agreement is real on a separate chat server or with sandboxed agents.";

    // The standing agreement of a playbook: its status and every standing agreement given, each with a link to its page (D63).
    function StandingView(h, s, o) {
        if (!s) return Note(h, "loading…");
        if (!s.has_block) return Note(h, "This playbook has no autorun: block: no standing agreement can be given to it.");
        const hist = Array.isArray(s.history) ? s.history : [];
        const linkOf = (id) => {
            const rel = "permission/" + encodeURIComponent(id);
            return Link(h, o.href(rel), "standing agreement #" + str(id), () => o.nav(rel));
        };
        const line = (x) => {
            const parts = ["by @" + str(x.given_by), x.term ? "term " + str(x.term) : "no term", x.until ? "until " + when(x.until) : "", str(x.state || "")].filter(Boolean);
            return h("div", {key: "h" + str(x.id), style: S.box}, linkOf(x.id), h("span", {style: S.muted}, " · " + parts.join(" · ")));
        };
        const cur = s.standing;
        return h("div", {}, [
            h("div", {key: "s", style: S.box}, h("strong", {}, "Standing agreement: " + str(s.status || "none")),
                cur ? h("span", {style: S.muted}, " · " + ["@" + str(cur.given_by), s.term ? "term " + str(s.term) : "no term",
                    s.until ? "until " + when(s.until) : "", cur.withdrawn_why ? str(cur.withdrawn_why) : ""].filter(Boolean).join(" · ")) : null),
            hist.length ? hist.map(line) : Note(h, "No standing agreement was given yet.")
        ]);
    }

    // The archive of a playbook on its page: a badge and the words when it is archived, and always the exact command that orders the card that changes it.
    // With the button beside it (`withButton`) the note says what the button does and nothing else; without it the note names the command of a session.
    const BUTTON_NOTE = "The button orders a card to the approvers; nothing changes until a person confirms it on the card.";
    function ArchiveView(h, note, withButton) {
        if (!note) return null;
        if (withButton) return h("div", {key: "ar", style: note.archived ? S.callout : S.muted, role: "note"},
            note.archived ? h("strong", {}, "archived ") : null, note.text, " ", BUTTON_NOTE);
        return h("div", {key: "ar", style: note.archived ? S.callout : S.muted, role: "note"},
            note.archived ? h("strong", {}, "archived ") : null, note.text, " ", note.archived ? "To bring it back, a session orders a card that a person presses: " : "To archive it, a session orders a card that a person presses: ",
            h("code", {}, note.command), ". This page has no button that archives.");
    }

    function FileBody(h, view) {
        if (!view) return Note(h, "loading…");
        if (view.kind === "text") return h("pre", {style: S.pre}, view.text);
        return Note(h, (view.kind === "big" ? "Too large to show: " : "Not text: ") + humanSize(view.size) + " · sha256 " + view.sha);
    }

    // ── runs (stage 3a): what the plugin mirrors of the local journals; the page reads, it decides nothing ────────────────────
    const RUN_ID = /^[a-z0-9][a-z0-9-]{7,63}$/;
    const ASK_WHY_MAX = 200;   // the characters of the reason a cancel card carries (the plugin's own limit)
    const STATE_WORDS = {running: "running", done: "done", stopped: "stopped", failed: "failed", requested: "requested", queued: "queued", declined: "declined", lapsed: "lapsed", stood: "stood", cancelled: "cancelled"};
    const WAIT_WORDS = {go: "press the go on the card of this run", card: "decide what to do with the run that stands",
        reagree: "press the re-agreement card: the playbook changed while this run goes on", agree: "press the card that agrees the latest version of this playbook from git",
        watchdog: "answer the watchdog's card: this run's step has gone stale — keep waiting, postpone or end the run"};
    // What the card of an order, a standing agreement or a grant asks of the viewer (the kind of the wait says which, `expects_what` says what it orders).
    const ORDER_WORDS = {cancel: "press the card that cancels this run", archive: "press the card that archives this playbook", restore: "press the card that brings this playbook back from the archive"};
    const FINISHED = ["done", "stopped", "failed", "declined", "lapsed", "cancelled"];   // the same set as runFinished on the server

    // The run id of a page address: /plug/ai-playbooks/run/<id> (or an old /aipb/run/<id> until it is replaced); "" when there is none.
    function runIdOf(pathname) {
        const m = /\/(?:plug\/ai-playbooks|aipb)\/run\/([^/?#]+)\/?$/.exec(str(pathname));
        if (!m) return "";
        let id = "";
        try { id = decodeURIComponent(m[1]); } catch (e) { return ""; }
        return RUN_ID.test(id) ? id : "";
    }
    // The standing agreement id of a page address: /plug/ai-playbooks/permission/<id>; "" when there is none.
    function permissionIdOf(pathname) {
        const m = /\/(?:plug\/ai-playbooks|aipb)\/permission\/([0-9]+)\/?$/.exec(str(pathname));
        return m && Number(m[1]) > 0 && Number(m[1]) <= 9007199254740991 ? m[1] : "";
    }
    // The grant id of a page address: /plug/ai-playbooks/grant/<id>; "" when there is none.
    function grantIdOf(pathname) {
        const m = /\/(?:plug\/ai-playbooks|aipb)\/grant\/([0-9]+)\/?$/.exec(str(pathname));
        return m && m[1] !== "0" && Number(m[1]) <= 9007199254740991 ? m[1] : "";
    }
    // Which view a page address is: the front page (the Playbooks tab), the Runs tab, one run, one standing agreement, one grant of a
    // set of playbooks, or one playbook (name "" when the address names none).
    const FRONT = /\/(?:plug\/ai-playbooks|aipb)\/?$/, RUNS_TAB = /\/(?:plug\/ai-playbooks|aipb)\/runs\/?$/;
    function viewOf(pathname) {
        const gid = grantIdOf(pathname);
        if (gid) return {view: "grant", id: gid, name: ""};
        const pid = permissionIdOf(pathname);
        if (pid) return {view: "permission", id: pid, name: ""};
        const run = runIdOf(pathname);
        if (run) return {view: "run", id: run, name: ""};
        if (RUNS_TAB.test(str(pathname))) return {view: "runs", id: "", name: ""};
        if (FRONT.test(str(pathname))) return {view: "playbooks", id: "", name: ""};
        return {view: "playbook", id: "", name: nameOf(pathname)};
    }
    const stateWord = (s) => STATE_WORDS[str(s)] || "unknown";
    const stateBad = (s) => s === "failed" || s === "stopped" || s === "stood";
    const isFinished = (word) => FINISHED.includes(word);

    // How long ago a time was, in the biggest unit that fits; "" for a time that is not one or is still to come.
    function ago(ts, now) {
        const t = Number(ts), s = Math.floor(Number(now) - t);
        if (!(t > 0) || !(s >= 0)) return "";
        if (s < 60) return "less than a minute";
        const m = Math.floor(s / 60);
        if (m < 60) return m + " min";
        const hh = Math.floor(m / 60);
        return hh < 48 ? hh + " h" : Math.floor(hh / 24) + " d";
    }
    // The same as a phrase for a line of text: "34 min ago", "just now"; with `seconds` a time under a minute is in seconds ("5 s ago").
    function agoWords(ts, now, seconds) {
        const a = ago(ts, now);
        if (!a) return "";
        if (a !== "less than a minute") return a + " ago";
        return seconds ? Math.floor(Number(now) - Number(ts)) + " s ago" : "just now";
    }

    // A step as the page names it: its id, and the words after it. The plan's text often starts with the id ("0100-first: open the page"); it is said once.
    function stepLabel(num, what) {
        const id = str(num).trim();
        let text = str(what).trim();
        if (id) for (const sep of [": ", " — ", " - ", " "]) if (text.startsWith(id + sep)) { text = text.slice(id.length + sep.length).trim(); break; }
        if (text === id) text = "";
        return {id, text};
    }

    // The short label of a run: the id without its "run-"; a long hex id is cut to six characters, a readable one stays, so a title is "<playbook> · run 458997".
    const shortId = (id) => { const x = str(id).replace(/^run-/, ""); return /^[0-9a-f]{7,}$/.test(x) ? x.slice(0, 6) : x.slice(0, 16); };

    // A link of the page: a real anchor (so it opens in a new tab and shows its address), which a plain click turns into a move inside the page.
    const plainClick = (e) => !!e && !e.defaultPrevented && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && (e.button === undefined || e.button === 0);
    function Link(h, href, label, go, style, current, className, title) {
        return h("a", {href: str(href), style: style || S.link, className: className || undefined, "aria-current": current || undefined, title: title || undefined, onClick: (e) => { if (plainClick(e)) { e.preventDefault(); go(); } }}, label);
    }
    // A move to another page of the plugin: a real link when the page can make addresses (`o.href`, `o.nav`), else a button that calls `fallback`.
    function NavLink(h, o, rel, label, style, fallback) {
        if (o && o.href instanceof Function && o.nav instanceof Function) return Link(h, o.href(rel), label, () => o.nav(rel), style);
        return h("button", {style: style || S.link, onClick: fallback}, label);
    }
    // The address of a post of the chat (a card, a thread) that Mattermost redirects to its team's permalink; "" when the id is not a post id.
    const POST_ID = /^[a-z0-9]{26}$/;
    const permalink = (root, id) => (POST_ID.test(str(id)) ? str(root).replace(/\/$/, "") + "/_redirect/pl/" + str(id) : "");
    // The values of a run as rows by name; the value of a name that holds a secret is never shown, whatever the server sent.
    const SECRET_NAME = /^[A-Za-z0-9_]*(?:TOKEN|KEY|SECRET|PASS)[A-Za-z0-9_]*$/i;
    function valueRows(values) {
        if (!values || typeof values !== "object" || Array.isArray(values)) return [];
        return Object.keys(values).sort().map((k) => ({name: k, value: SECRET_NAME.test(k) ? "(secret)" : str(values[k])}));
    }
    const shortHash = (s) => str(s).slice(0, 12);
    // A page that is reloaded keeps showing the answer it had until the new one comes: the place on the page is not lost.
    const keepData = (st, last) => (st && (st.loading || st.error) && last ? {data: last, path: st.path} : st);
    const REFRESH_SECONDS = 20;
    // The page of a run asks again by itself only while the run goes on and the tab is seen.
    const shouldPoll = (state, visible) => !!visible && !isFinished(stateWord(state));
    // What the viewer is asked for is read again only when the run has moved: a new line, a new state or a new step (D72). `prev` is {stamp, n}; `n`
    // is the number the request of the waits carries, so a new number is a new request.
    const waitsStamp = (run) => (run && typeof run === "object" ? [run.last_at, run.state, run.current_step, Array.isArray(run.events) ? run.events.length : run.events].map((x) => str(x)).join("|") : "");
    const waitsForced = (prev) => ({stamp: prev.stamp, n: prev.n + 1});   // the Refresh button always asks
    const waitsAfter = (prev, run) => {
        const stamp = waitsStamp(run);
        if (!stamp || stamp === prev.stamp) return prev;
        return {stamp, n: prev.stamp ? prev.n + 1 : prev.n};   // the first look at the run is the request the page already made
    };
    // The one request of the front page that counts the runs of every tab: the header carries all four (D72).
    const COUNTS_PATH = "/runs?limit=1&counts=1";
    const countOf = (res, key) => (res && res.data && res.data.counts && Number.isInteger(res.data.counts[key]) ? res.data.counts[key] : "…");

    // The last line of the timeline that decided how a run ended, with the words a person reads it in; null while the run goes on or has no such line.
    const DECIDING = {fail: "failed", stop: "stopped", "go-lapsed": "nobody pressed the go in time", "go-declined": "the go was declined",
        "go-stale": "a newer version of the playbook is in force", stood: "the run stands: it needs a decision", cancelled: "the run was cancelled"};
    const ENDED_STATES = ["failed", "stopped", "lapsed", "declined", "stood", "cancelled"];
    function endingOf(d) {
        if (!d || !ENDED_STATES.includes(stateWord(d.state))) return null;
        const e = timeline(d.timeline).find((x) => DECIDING[x.ev]);   // newest first
        if (!e) return null;
        const at = e.step && (e.ev === "fail" || e.ev === "stop") ? ` at step ${e.step}` : "";
        return {ev: e.ev, headline: (e.ev === "fail" || e.ev === "stop" ? DECIDING[e.ev] : "") + at || DECIDING[e.ev], step: e.step, by: e.by, text: e.text, at: e.at, when: e.when};
    }

    // The place in the chat a person goes to act on a run: the card that waits for them (the go card of a run that waits for its go, the stand card of one
    // that stands), else the thread of the run. A card is a post of the chat, so it has an address like the thread.
    function cardLink(r, root) {
        if (!r || typeof r !== "object") return null;
        const state = str(r.state);
        let id = "", kind = "thread";
        if (POST_ID.test(str(r.card))) { id = r.card; kind = "card"; }   // a wait that is a card of its own (D74)
        else if ((state === "stood" || r.expects === "card") && POST_ID.test(str(r.stand_card))) { id = r.stand_card; kind = "card"; }
        else if ((state === "requested" || r.expects === "go") && POST_ID.test(str(r.go_card))) { id = r.go_card; kind = "card"; }
        if (!id) id = r.thread;
        const href = permalink(root, id);
        return href ? {href, kind, label: kind === "card" ? "Go to the card" : "Open the thread"} : null;
    }

    // What is asked of the viewer, as the waits list says it: the words of the step, or of the card.
    function askedWhat(r) {
        const lab = stepLabel(r.expects_step, r.current_what);
        if (r.expects === "step") return `take step ${lab.id}${lab.text ? ": " + lab.text : ""}`;
        if (r.expects === "order") return ORDER_WORDS[str(r.expects_what)] || "press a card that orders a change";
        if (r.expects === "standing") return str(r.expects_what) === "off" ? "press the card that withdraws the standing agreement of this playbook" : "press the card that gives the standing agreement of this playbook";
        if (r.expects === "grant") return "press the card of the grant: " + str(r.expects_what);
        return WAIT_WORDS[str(r.expects)] || "something is expected of you";
    }
    // The row of the waits list that is this run's ("" asked of the viewer when none).
    // Every row of the waits list that is this run's: a run may wait for the viewer on more than one card (its go, and a card that orders its cancel).
    const askedAll = (waits, id) => (Array.isArray(waits) ? waits.filter((r) => r && typeof r === "object" && r.id === id) : []);
    // What the count of the waits counts: cards (and steps), each one a wait, so a run that waits on two cards counts twice.
    const waitsLabel = (n) => n + (n === 1 ? " card waits for you" : " cards wait for you");
    // The path of the waits of the viewer, those of one playbook when it is named: the server filters, the page does not fetch the whole server's list.
    const waitsPath = (name) => (name ? "/runs?waits=me&playbook=" + encodeURIComponent(name) : "");
    const askedOf = (waits, id) => (Array.isArray(waits) ? waits.find((r) => r && typeof r === "object" && r.id === id) || null : null);

    // The title of the browser's tab for a run's page.
    const runTitle = (d) => { const x = runRow(d); return `run ${x.short} · ${x.playbook} · ${x.badge.word}`; };

    // The part of the address the page of a run keeps: the step in view (one of the run's own step ids) and what the timeline shows.
    const TL_MODES = ["all", "step", "marks", "plugin"];
    function runViewState(search, stepIds) {
        const q = queryOf(search);
        return {step: (stepIds || []).includes(q.step) ? q.step : "", tl: TL_MODES.includes(q.tl) ? q.tl : "all", events: q.events === "1"};
    }
    function filterTimeline(list, tl, step) {
        const rows = Array.isArray(list) ? list : [];
        if (tl === "step") return step ? rows.filter((e) => e.step === step) : rows;
        if (tl === "marks") return rows.filter((e) => !e.plugin);
        if (tl === "plugin") return rows.filter((e) => e.plugin);
        return rows;
    }

    // What a step's line says: the proof of a step that is done, the reason of any other mark.
    const proofLabel = (mark) => (mark === "done" ? "proof" : "reason");

    // Who must act, as the page says it: an approver (a person) for a go or a stood run, the one the plan names (a role) for a step, the session that holds a step.
    function actorOf(r) {
        const state = str(r.state);
        if (state === "requested" || state === "stood" || r.expects === "go" || r.expects === "card") return {kind: "person", text: "an approver"};
        if (r.current_by) return {kind: "session", text: str(r.current_by)};
        if (r.current_who) return {kind: "role", text: str(r.current_who)};
        return null;
    }
    // What that one must do, in words of the step's own line (the `say` of a block step) or of the card.
    function doOf(r) {
        if (r.expects === "step" || !WAIT_WORDS[str(r.expects)]) {
            const lab = stepLabel(r.expects === "step" ? r.expects_step : r.current_step, r.current_what);
            if (r.current_by) return lab.text ? `is on it: ${lab.text}` : "is on it";
            if (lab.text || lab.id) return lab.text || `take step ${lab.id}`;
        }
        if (WAIT_WORDS[str(r.expects)]) return WAIT_WORDS[str(r.expects)];
        if (str(r.state) === "requested") return WAIT_WORDS.go;
        if (str(r.state) === "stood") return WAIT_WORDS.card;
        return "";
    }

    // The two labelled blocks on top of a run's page (D91): "Step in hand" with the step's id and its short line (its say when
    // the plan gives one, else the first line of its do), and "Waiting for" with who is needed now and for how long — a role, a
    // person's own step, or an approver with what is asked of them; a step held by a session is titled "Working" instead.
    // Each block appears only when it has content; a finished run shows neither.
    function runBlocks(h, d, x, o) {
        if (x.finished) return null;
        const lab = stepLabel(str(d.current_step), str(d.current_what)), say = str(d.current_say).trim(), short = say || lab.text;
        const blocks = [];
        if (lab.id || short) {
            const variant = str(d.current_variant), attempt = Number(d.current_attempt) > 0 ? Number(d.current_attempt) : 0;
            const choice = str(d.current_choice);
            blocks.push(h("section", {key: "hand", "aria-label": "Step in hand"},
                h("h2", {style: S.h2}, "Step in hand"),
                h("div", {style: S.callout}, joinDot([h("span", {style: S.stepId}, lab.id), short || "",
                    variant && attempt ? "variant " + variant : "", attempt ? "attempt " + attempt : "",
                    choice && !variant ? "choice " + choice + " (not started)" : ""]))));
        }
        const state = str(d.state), words = state === "requested" ? WAIT_WORDS.go : state === "stood" ? WAIT_WORDS.card : str(d.reagree_card) ? WAIT_WORDS.reagree : "";
        let actor = null;
        if (words) actor = {kind: "person", text: "an approver"};
        else if (d.current_by) actor = {kind: "session", text: str(d.current_by)};
        else if (d.current_who) actor = {kind: str(d.current_who_kind) === "person" ? "person" : "role", text: str(d.current_who)};
        if (actor) {
            const held = actor.kind === "session", head = held ? "Working" : "Waiting for";
            let who;
            if (actor.kind === "person" && actor.text === "an approver") who = h("span", {}, "an approver — " + words);
            else if (actor.kind === "person") who = h("span", {}, str(actor.text) + " (person)");
            else if (held) who = h("span", {}, "session " + str(actor.text));
            else who = h("span", {}, str(actor.text) + " (role)");
            const since = Number(x.sinceTs) > 0 ? Time(h, x.sinceTs, o.now, held ? "working " : "waiting ") : null;
            blocks.push(h("section", {key: "wait", "aria-label": head},
                h("h2", {style: S.h2}, head),
                h("div", {style: S.callout}, joinDot([who, since]))));
        }
        return blocks.length ? h("div", {key: "s"}, blocks) : null;
    }

    // The coloured badge of a run: the word, a tone (ok, info, wait, bad, neutral) and a glyph. The word is always there: colour is never the only signal.
    function badgeOf(r) {
        const state = stateWord(r.state), actor = actorOf(r);
        switch (state) {
        case "done": return {word: "done", tone: "ok", glyph: "✓"};
        case "failed": return {word: "failed", tone: "bad", glyph: "✕"};
        case "stopped": return {word: "stopped", tone: "bad", glyph: "■"};
        case "stood": return {word: "stood: needs a decision", tone: "bad", glyph: "!"};
        case "requested": return {word: "waiting for go", tone: "wait", glyph: "⏳"};
        case "queued": return {word: "queued", tone: "wait", glyph: "⏳"};
        case "declined": return {word: "declined", tone: "neutral", glyph: "–"};
        case "lapsed": return {word: "lapsed", tone: "neutral", glyph: "–"};
        case "cancelled": return {word: "cancelled", tone: "neutral", glyph: "⊘"};
        case "running":
            if (!r.current_by && r.current_who && actor) return {word: "waiting on " + actor.text, tone: "wait", glyph: "⏳"};
            return {word: "running", tone: "info", glyph: "▶"};
        default: return {word: "unknown", tone: "neutral", glyph: "?"};
        }
    }

    // One run as a row: the step in hand, who has it, and since when (the server says when the tool's clock did). `now` gives its age.
    function runRow(r, now) {
        const lab = stepLabel(r.current_step, r.current_what);
        const step = lab.id ? `step ${lab.id}${lab.text ? ": " + lab.text : ""}` : "";
        const who = r.current_by ? `held by ${str(r.current_by)}` : r.current_who ? `waits for ${str(r.current_who)}` : "";
        const queue = Number(r.queue_position) > 0 ? `position ${Number(r.queue_position)} of ${Number(r.queue_length) || Number(r.queue_position)} for ${str(r.lock)}` : "";
        const state = stateWord(r.state);
        return {id: str(r.id), short: shortId(r.id), playbook: str(r.playbook), version: str(r.version), state, bad: stateBad(r.state), finished: isFinished(state), step, stepId: lab.id, stepText: lab.text, who, queue,
            actor: actorOf(r), todo: doOf(r), badge: badgeOf(r), stale: r.stale === true && !isFinished(state), abandoned: r.abandoned === true && r.stale === true && !isFinished(state),
            since: Number(r.waiting_since) > 0 ? when(r.waiting_since) : "", sinceTs: Number(r.waiting_since) || 0,
            age: now === undefined ? "" : ago(r.started_at, now), startedTs: Number(r.started_at) || 0,
            stood: r.state === "stood" && Number(r.stood_at) > 0 ? "stands since " + when(r.stood_at) : "",
            strip: stripOf(r), lastTs: Number(r.last_at) > 0 ? Number(r.last_at) : Number(r.started_at) || 0, duration: runDuration(r, now)};
    }

    // The states of a step as the list's strip and the run page's jobs say them: a glyph and a tone; the word is always written too, so colour is never the only signal.
    const STEP_STATES = {done: {glyph: "✓", tone: "ok"}, running: {glyph: "▶", tone: "info"}, waiting: {glyph: "…", tone: "wait"}, pending: {glyph: "", tone: "neutral"},
        failed: {glyph: "✕", tone: "bad"}, stopped: {glyph: "■", tone: "bad"}, skipped: {glyph: "–", tone: "neutral"}, off: {glyph: "", tone: "neutral"}};
    const stepStateWord = (w) => (Object.prototype.hasOwnProperty.call(STEP_STATES, w) ? w : "pending");
    // The strip a run row carries (the server's `strip`: one {id, state} for each step): only well-formed segments, with a state this page knows.
    function stripOf(r) {
        const list = r && Array.isArray(r.strip) ? r.strip : [];
        return list.filter((x) => x && typeof x === "object" && str(x.id) !== "").map((x) => ({id: str(x.id), state: stepStateWord(str(x.state))}));
    }
    // A step of the run page as a state word: the strip of the server when it has the step, else the step's own mark (a step that waits is "waiting" only when it is the one in hand).
    const MARK_STATES = {done: "done", run: "running", rollback: "running", stop: "stopped", skip: "skipped", off: "off"};
    function stepStateOf(d, s) {
        const id = stepLabel(s.num, s.what).id, seg = stripOf(d).find((x) => x.id === id);
        if (seg) return seg.state;
        return MARK_STATES[str(s.mark)] || (str(s.mark) === "wait" && str(d.current_step) === id ? "waiting" : "pending");
    }

    // How long a run lasted (a run that ended: from its start to its last line) or has lasted (one that goes on: from its start to now), in seconds; -1 when it is not known.
    function runDuration(r, now) {
        const from = Number(r.started_at);
        if (!(from > 0)) return -1;
        const finished = isFinished(stateWord(r.state)), to = finished ? Number(r.last_at) : Number(now);
        return finished && !(to > from) ? 0 : to >= from ? Math.floor(to - from) : -1;
    }
    // Seconds as a clock, "00:12:05"; "" for what is not a time. Hours go past 24 when they must.
    function clock(sec) {
        const n = Number(sec);
        if (!(n >= 0) || !isFinite(n)) return "";
        const t = Math.floor(n), two = (x) => String(x).padStart(2, "0");
        return `${two(Math.floor(t / 3600))}:${two(Math.floor(t / 60) % 60)}:${two(t % 60)}`;
    }

    // The address as state: the query of the front page and of a playbook's page, read into values the page can trust, and written back.
    const MAX_PAGE = 1e6;   // a page far beyond any list: held here so the offset stays a number the server takes
    const STATUSES = ["all", "active", "waits", "mine", "finished", "stale"], SORTS = ["name", "changed", "runs"], PAGE_SIZE = 20;
    const RUN_SORTS = ["start", "activity", "status", "duration", "playbook"], WHO = /^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$/, DAY = /^(\d{4})-(\d{2})-(\d{2})$/;
    // A day of the address (YYYY-MM-DD) as the viewer's own midnight in seconds; 0 when it is not a real day. `end` is the last second of that day.
    function dayTime(day, end) {
        const m = DAY.exec(str(day));
        if (!m) return 0;
        const y = +m[1], mo = +m[2] - 1, d = +m[3], t = new Date(y, mo, d + (end ? 1 : 0));
        if (new Date(y, mo, d).getMonth() !== mo || y < 1971) return 0;
        return Math.floor(t.getTime() / 1000) - (end ? 1 : 0);
    }
    function queryOf(search) {
        const out = {};
        try { new URLSearchParams(str(search)).forEach((v, k) => { if (!(k in out)) out[k] = v; }); } catch (e) { /* no query */ }
        return out;
    }
    function listState(search) {
        const q = queryOf(search), page = parseInt(q.page, 10), day = (v) => (dayTime(v) ? str(v) : "");
        const status = q.status === "waiting" ? "mine" : q.status;   // an old link: "waiting" meant what waits for the viewer
        return {status: STATUSES.includes(status) ? status : "all", playbook: NAME.test(str(q.playbook)) ? q.playbook : "", page: page >= 1 ? Math.min(page, MAX_PAGE) : 1,
            q: str(q.q).slice(0, 80), sort: SORTS.includes(q.sort) ? q.sort : "name", cat: str(q.cat).slice(0, 80), all: q.all === "1", archived: q.archived === "1",
            by: WHO.test(str(q.by)) ? q.by : "", awaited: WHO.test(str(q.awaited)) ? q.awaited : "", since: day(q.since), until: day(q.until),
            rsort: RUN_SORTS.includes(q.rsort) ? q.rsort : "", order: q.order === "asc" || q.order === "desc" ? q.order : "",
            group: q.group === "playbook" ? "playbook" : ""};
    }
    // A period whose end is before its start: the server would refuse it, so it is not asked.
    const rangeBad = (st) => !!(st.since && st.until && dayTime(st.since) > dayTime(st.until));
    // Whether the runs list is narrowed or ordered by anything but its default.
    // `fixed` is the playbook a page is of: that one is not a filter the person chose.
    const runsFiltered = (st, fixed) => !!(st.status !== "all" || (st.playbook && st.playbook !== fixed) || st.by || st.awaited || st.since || st.until || st.rsort || st.order);
    // The query of `search` with `changes` put over it: a value that is empty or is the default is left out, so a plain address stays plain, and a change of
    // a filter goes back to the first page. Keys the page does not know are kept. "" or "?a=b&…".
    const QUERY_ORDER = ["status", "playbook", "by", "awaited", "since", "until", "rsort", "order", "group", "page", "q", "sort", "cat", "all", "archived", "v", "from", "step", "tl", "events", "open"];
    function queryString(search, changes) {
        const q = queryOf(search), dflt = {status: "all", page: "1", sort: "name", all: "0", archived: "0", tl: "all", events: "0"}, ch = Object.assign({}, changes);
        if (!("page" in ch) && ["status", "playbook", "by", "awaited", "since", "until", "rsort", "order"].some((k) => k in ch)) ch.page = 1;   // the runs' page; a search or a sort of the playbooks leaves it where it is
        for (const k of Object.keys(ch)) { const v = str(ch[k]); if (v === "" || v === dflt[k]) delete q[k]; else q[k] = v; }
        const keys = QUERY_ORDER.filter((k) => k in q).concat(Object.keys(q).filter((k) => !QUERY_ORDER.includes(k)).sort());
        return keys.length ? "?" + keys.map((k) => encodeURIComponent(k) + "=" + encodeURIComponent(q[k])).join("&") : "";
    }

    // The sort of the runs table by the click on a head (D74): `key` is one of RUN_SORTS. The server's own order of each sort is the one a first click gets; a
    // click on the sort in force turns it round. The change goes into the address (rsort, order) like every other state of the page.
    const SORT_DEFAULT_ORDER = {start: "desc", activity: "desc", duration: "desc", status: "asc", playbook: "asc"};
    const sortOf = (st) => { const key = RUN_SORTS.includes(st && st.rsort) ? st.rsort : "start"; return {key, order: st && (st.order === "asc" || st.order === "desc") ? st.order : SORT_DEFAULT_ORDER[key]}; };
    function sortClick(st, key) {
        const now = sortOf(st);
        if (now.key !== key) return {rsort: key === "start" ? "" : key, order: ""};
        const turned = now.order === "asc" ? "desc" : "asc";
        return key === "start" && turned === "desc" ? {rsort: "", order: ""} : {rsort: key, order: turned};
    }
    // The folds of a playbook's page that are open: the page keeps them in the address (?open=text,files); a name the page does not know is left out.
    const OPEN_KEYS = ["text", "files", "changes", "versions", "agreement", "threats"];
    function openSections(search) { const want = str(queryOf(search).open).split(","); return OPEN_KEYS.filter((k) => want.includes(k)); }
    const openAfter = (search, key, on) => { const now = openSections(search).filter((k) => k !== key); if (on) now.push(key); return OPEN_KEYS.filter((k) => now.includes(k)).join(","); };
    // What a playbook is, said at the top of its page: whether the latest version is agreed, whether it is archived and whether a standing agreement holds.
    function playbookBadges(agr, stand, arch) {
        const out = [];
        const ag = agr && typeof agr === "object" ? agr.agreement : null;
        if (agr && typeof agr === "object") out.push(ag ? {tone: "ok", word: "agreed v" + str(ag.version)} : {tone: "wait", word: "not agreed"});
        if (arch && arch.archived === true) out.push({tone: "neutral", word: "archived"});
        if (stand && stand.template === true) out.push({tone: "info", word: "template"});
        if (stand && stand.status === "active") out.push({tone: "info", word: "standing agreement" + (Number(stand.until) > 0 ? " until " + when(stand.until) : "")});
        return out;
    }

    // How a list of `total` rows falls into pages of `size`: the page asked for, held between the first and the last.
    function pageOf(total, page, size) {
        const n = Math.max(0, Number(total) || 0), sz = size > 0 ? size : PAGE_SIZE, pages = Math.max(1, Math.ceil(n / sz));
        const p = Math.min(Math.max(1, Number(page) || 1), pages);
        return {page: p, pages, offset: (p - 1) * sz, size: sz, total: n, from: n ? (p - 1) * sz + 1 : 0, to: Math.min(n, p * sz)};
    }
    // On a playbook's own page the playbook is that page's, whatever the address says.
    const scopeState = (st, fixed) => (fixed ? Object.assign({}, st, {playbook: fixed}) : st);
    // The last page when the one asked for is beyond it (0 when the page is fine or there is nothing to show): the address is then put right.
    function needsClamp(total, page, size) { const pg = pageOf(total, page, size); return Number(total) > 0 && Number(page) > pg.pages ? pg.pages : 0; }
    // The items with a " · " between them only: an empty one leaves no separator behind.
    function joinDot(items) {
        const out = [];
        (Array.isArray(items) ? items : []).filter((x) => x !== null && x !== undefined && x !== false && x !== "").forEach((x, i) => { if (i) out.push(" · "); out.push(x); });
        return out;
    }
    // The path of the playbooks list the front page asks for: the playbooks that are not archived, or (?archived=1) the archived ones only.
    const playbooksPath = (st, again) => "/playbooks?" + (st && st.archived ? "archived=1&" : "") + "n=" + str(again);
    // What a playbook's page says of its archive: the state and the exact command that orders the card that changes it. The page decides nothing.
    function archiveNote(name, view) {
        if (!view || typeof view !== "object" || typeof view.archived !== "boolean") return null;
        const n = str(name), on = view.archived;
        return {archived: on, command: `aipb playbook archive ${n}${on ? " off" : ""}`,
            text: on ? "This playbook is archived: it is hidden from the Playbooks tab and takes no new runs; its versions and runs stay." + (view.archived_by ? ` Archived by ${str(view.archived_by)}.` : "")
                : "This playbook is not archived."};
    }
    // How a run that has not ended is cancelled: the command that orders the card (a person presses it; this page has no button). "" for a run that is over
    // or that the plugin only mirrors.
    function cancelHint(d) {
        if (!d || typeof d !== "object" || d.authority !== "plugin" || isFinished(stateWord(d.state)) || !RUN_ID.test(str(d.id))) return "";
        return `aipb playbook cancel ${str(d.id)} --why "<the reason>"`;
    }
    const PLAYBOOKS_SHOWN = 8;
    // The first rows of the playbooks list; all of them when asked for (?all=1), when it is short, or when a search or a category narrows it.
    function visiblePlaybooks(rows, st, limit) {
        const n = limit || PLAYBOOKS_SHOWN;
        if (!Array.isArray(rows) || rows.length <= n || st.all || str(st.q).trim() || st.cat) return {rows: Array.isArray(rows) ? rows : [], hidden: 0};
        return {rows: rows.slice(0, n), hidden: rows.length - n};
    }

    // The path of the runs the server pages: `base` is /runs or a playbook's runs; "waiting for me" has no server page (the person's own list is short).
    function runsPath(base, st, size) {
        if (st.status === "mine") return "/runs?waits=me";
        const n = size || PAGE_SIZE, q = [`limit=${n}`, `offset=${(Math.max(1, st.page || 1) - 1) * n}`];
        if (st.status === "active" || st.status === "finished" || st.status === "stale") q.push("status=" + st.status);
        if (st.status === "waits") q.push("status=waiting");
        if (st.playbook && base === "/runs") q.push("playbook=" + encodeURIComponent(st.playbook));
        if (st.by) q.push("started_by=" + encodeURIComponent(st.by));
        if (st.awaited) q.push("awaited=" + encodeURIComponent(st.awaited));
        const since = dayTime(st.since), until = dayTime(st.until, true);
        if (since) q.push("since=" + since);
        if (until) q.push("until=" + until);
        q.push("sort=" + (st.rsort || "start"));   // what the page asks for is a pure order of time unless a sort is chosen; the server's own default floats the runs that stand
        if (st.order || !st.rsort) q.push("order=" + (st.order || "desc"));
        q.push("counts=1");   // and how many runs each tab holds under these filters, in the same answer
        return base + "?" + q.join("&");
    }
    // The list of what waits for the viewer cut for the filter and the page (that route is not paged by the server).
    function waitsPage(rows, st, size) {
        const list = (Array.isArray(rows) ? rows : []).filter((r) => r && typeof r === "object" && (!st.playbook || r.playbook === st.playbook));
        const pg = pageOf(list.length, st.page, size);
        return {rows: list.slice(pg.offset, pg.offset + pg.size), total: list.length};
    }

    // When the clocks last ticked, as a quiet line under the list ("" when they never did: the banner above says so). Late: more than three ticks.
    function ClocksLine(h, c, now) {
        if (!c || typeof c !== "object" || !(Number(c.last_tick) > 0)) return null;
        const tick = Number(c.tick_seconds) > 0 ? Number(c.tick_seconds) : 10;
        const late = c.stalled === true || (now !== undefined && Number(now) - Number(c.last_tick) > 3 * tick);
        const when_ = now === undefined ? when(c.last_tick) : agoWords(c.last_tick, now, true) || "just now";
        return late ? h("div", {style: S.warn, title: "last tick " + when(c.last_tick)}, `clocks late: last tick ${when_}; reminders and windows may not run`)
            : h("div", {style: S.faint, title: "last tick " + when(c.last_tick)}, `clocks ok, ticked ${when_}`);
    }

    // The plugin's clocks: a banner only when they have stalled (the last tick is old, or there was none): a reminder, a window and a lapse
    // are not running then (design.md, Risks). null when they run.
    function ClocksView(h, c) {
        if (!c || typeof c !== "object" || c.stalled !== true) return null;
        const last = Number(c.last_tick) > 0 ? `last tick ${when(c.last_tick)}` : "the clocks have never ticked";
        return Note(h, `The plugin's clocks stalled (${last}): reminders, windows and the lapse of a go card are not running until they tick again.`, true);
    }

    // The timeline of a run as the server made it (the marks and the plugin's own events, oldest first, each with its words): shown newest first.
    function timeline(entries) {
        const list = Array.isArray(entries) ? entries : [];
        return list.filter((e) => e && typeof e === "object").map((e) => {
            const iter = Number(e.iter) || 0, label = str(e.label || e.ev);
            return {
                seq: Number(e.seq), when: when(e.at), at: Number(e.at) || 0, ev: str(e.ev), label: label + (iter > 0 ? ` (iteration ${iter})` : ""), iter,
                step: str(e.step), by: str(e.by), as: str(e.as), sent: str(e.sent_by), plugin: e.plugin === true, text: str(e.text)};
        }).reverse();
    }

    // A time in words with the exact one on hover: "34 min ago" (the viewer's clock in the tooltip); the exact time alone when there is no `now`.
    function Time(h, ts, now, prefix) {
        const exact = when(ts);
        if (!exact) return null;
        return h("span", {title: exact}, (prefix || "") + (now === undefined ? exact : agoWords(ts, now) || exact));
    }

    // The badge: a glyph and the word, tinted by the tone over the page's own colours; the text keeps the theme's text colour, so it reads in light and dark.
    function Badge(h, b) {
        return h("span", {style: S.badge(b.tone)}, h("span", {"aria-hidden": "true"}, b.glyph), " ", b.word);
    }

    // The id of a run, small and secondary; a click copies it when the page can.
    function RunId(h, id, o) {
        return h("code", {style: S.id, title: o && o.copy ? "copy the id: " + id : id, onClick: o && o.copy ? () => o.copy(id) : undefined}, str(id));
    }

    // One segment of a run's strip: a small mark for one step, coloured and shaped by its state (a ring or a square, a glyph inside), and said in words for a reader that does not see it.
    function Segment(h, id, state) {
        const k = STEP_STATES[stepStateWord(state)], c = TONES[k.tone], word = `step ${id}: ${stepStateWord(state)}`;
        const shape = {done: {borderRadius: 9, border: "1px solid " + c, background: `color-mix(in srgb, ${c} 35%, var(--bg))`}, running: {borderRadius: 9, border: "2px solid " + c, background: `color-mix(in srgb, ${c} 20%, var(--bg))`},
            waiting: {borderRadius: 9, border: "2px dashed " + c, background: "var(--bg)"}, pending: {borderRadius: 9, border: "1px solid var(--line)", background: "var(--bg)"},
            failed: {borderRadius: 3, border: "2px solid " + c, background: `color-mix(in srgb, ${c} 30%, var(--bg))`}, stopped: {borderRadius: 3, border: "2px solid " + c, background: `color-mix(in srgb, ${c} 30%, var(--bg))`},
            skipped: {borderRadius: 9, border: "1px dashed var(--muted)", background: "var(--bg)"}, off: {borderRadius: 9, border: "1px dotted var(--line)", background: "var(--bg)"}}[stepStateWord(state)];
        return h("span", Object.assign({key: id, className: "aipb-seg", role: "img", title: word, "aria-label": word,
            style: Object.assign({display: "inline-flex", alignItems: "center", justifyContent: "center", width: 18, height: 18, boxSizing: "border-box", fontSize: 10, lineHeight: 1, fontWeight: 700, color: "var(--text)"}, shape)}), h("span", {"aria-hidden": "true"}, k.glyph));
    }
    // The strip of a run: one segment for each step, in the plan's order; nothing when the server sent none.
    function StepStrip(h, strip) {
        if (!strip || !strip.length) return h("span", {style: S.muted}, "—");
        return h("span", {role: "group", "aria-label": "steps of the run", style: {display: "inline-flex", flexWrap: "wrap", gap: 4, alignItems: "center"}}, strip.map((x) => Segment(h, x.id, x.state)));
    }

    // One run as a row of the runs table, like GitLab's list of jobs: its status with the time it took and how long ago it last moved; its title with small chips
    // (the step in hand, the version, who has it); who started it and at which step it is; the strip of its steps; and a cell kept free for what a person may do with a run.
    // A run that is over is quieter, not hidden. Nothing here decides.
    function RunRowView(h, r, o) {
        const x = runRow(r, o.now), account = o.account || str;
        const nav = (rel, label, style, fallback) => NavLink(h, o, rel, label, style, fallback);
        const chips = [x.stepId && !x.finished ? h("span", {key: "st", style: S.pill, title: x.stepText ? "step " + x.stepId + ": " + x.stepText : "step " + x.stepId}, x.stepId) : null,
            h("span", {key: "v", style: S.pill}, "v" + x.version),
            x.who && !x.finished ? h("span", {key: "w", style: S.pill}, x.who) : null,
            x.queue ? h("span", {key: "q", style: S.pill}, x.queue) : null,
            x.stood ? h("span", {key: "sd", style: Object.assign({}, S.pill, S.warn)}, x.stood) : null,
            x.stale ? h("span", {key: "sl", style: Object.assign({}, S.pill, S.warn), title: x.abandoned ? "the machine that kept this run has sent no line for a long time (the plugin setting StaleAfter); the plugin only mirrors it and cannot end it" : "no line for a long time (the plugin setting StaleAfter); the run is not over"}, x.abandoned ? "abandoned" : "stale") : null];
        const todo = !x.finished && x.actor && x.todo && !r.current_by ? `${x.actor.text} — ${x.todo}` : "";
        const time = (glyph, what, text, title) => h("div", {key: what, style: {display: "flex", gap: 6, alignItems: "baseline", fontSize: 13}, title}, h("span", {"aria-hidden": "true", title: what}, glyph), h("span", {}, text));
        return h("tbody", {key: x.id, className: x.finished ? "aipb-quiet" : undefined},
            h("tr", {},
                h("td", {style: {whiteSpace: "nowrap"}}, Badge(h, x.badge),
                    x.duration >= 0 ? time("◷", "duration", clock(x.duration), "duration " + clock(x.duration)) : null,
                    x.lastTs ? time("▦", "last activity", agoWords(x.lastTs, o.now) || when(x.lastTs), "last activity " + when(x.lastTs)) : null),
                h("td", {className: "aipb-main"},
                    nav("run/" + encodeURIComponent(x.id), `#${x.short}: ${x.playbook}`, S.runLink, () => o.open(x.id)),
                    h("div", {style: {display: "flex", flexWrap: "wrap", gap: 6, margin: "4px 0 0"}}, chips),
                    todo ? h("div", {style: S.muted}, todo, x.sinceTs ? h("span", {key: "since"}, " · ", Time(h, x.sinceTs, o.now, "waiting ")) : null) : null),
                h("td", {}, h("div", {}, account(r.started_by) || "—"), x.stepId && !x.finished ? h("div", {style: S.muted}, "Step: " + x.stepId) : null),
                h("td", {}, StepStrip(h, x.strip)),
                h("td", {style: {textAlign: "right"}}, (typeof o.ask === "function" && r.authority === "plugin" && r.may_cancel === true && !x.finished ? o.ask(r) : null) || h("span", {className: "aipb-vh"}, "no action"))));
    }

    // The heads of the table of runs. With `sort` ({state, at(key), go(key)}) a head is a link that sorts by it: Status, and the two small glyphs of its cell that
    // the rows show (duration, last activity), the playbook of the Run column and the start time of the Started by column; aria-sort says which one is in force.
    function SortHeads(h, sort) {
        const cols = [["Status", ["status", "duration", "activity"]], ["Run", ["playbook"]], ["Started by", ["start"]], ["Steps", []]];
        const names = {status: "Status", duration: "◷", activity: "▦", playbook: "Run", start: "Started by"};
        const titles = {status: "sort by status", duration: "sort by duration", activity: "sort by last activity", playbook: "sort by playbook", start: "sort by the time the run began"};
        return cols.map(([text, keys]) => {
            if (!sort || !keys.length) return h("th", {key: text, scope: "col"}, text);
            const on = keys.includes(sort.state.key);
            const link = (k) => Link(h, sort.at(k), [names[k], k === sort.state.key ? (sort.state.order === "asc" ? " ▲" : " ▼") : ""], () => sort.go(k), k === sort.state.key ? S.sortOn : S.sortHead, "", undefined, titles[k]);
            return h("th", {key: text, scope: "col", "aria-sort": on ? (sort.state.order === "asc" ? "ascending" : "descending") : "none"},
                keys.map((k, i) => h("span", {key: k}, i ? " " : null, link(k))));
        });
    }

    // The table of runs: the heads of its columns and one row for each run.
    function RunsView(h, runs, o) {
        if (!Array.isArray(runs) || !runs.length) return Note(h, o && o.empty ? o.empty : "No run has been mirrored yet. A run appears here when a shared playbook is marked with `aipb`.");
        return h("table", {className: "aipb-runs", "aria-label": "runs"}, h("thead", {}, h("tr", {}, SortHeads(h, o && o.sort), h("th", {key: "act", scope: "col"}, h("span", {className: "aipb-vh"}, "Actions")))),
            runs.map((r) => RunRowView(h, r, o)));
    }

    // The runs in groups, one for each playbook (its name a link), in the order the runs came.
    function runGroups(runs) {
        const groups = [], at = new Map();
        for (const r of Array.isArray(runs) ? runs : []) {
            if (!r || typeof r !== "object") continue;
            const name = str(r.playbook);
            if (!at.has(name)) { at.set(name, groups.length); groups.push({name, runs: []}); }
            groups[at.get(name)].runs.push(r);
        }
        return groups;
    }

    // The same rows under a heading for each playbook: only when the address asks for it (?group=playbook). Nothing is folded away.
    function GroupedRunsView(h, runs, o) {
        const list = Array.isArray(runs) ? runs.filter((r) => r && typeof r === "object") : [];
        if (!list.length) return RunsView(h, [], o);
        return h("div", {}, runGroups(list).map((g) => h("div", {key: g.name},
            h("div", {style: S.group}, NavLink(h, o, encodeURIComponent(g.name), g.name, S.link, () => o.openPlaybook(g.name)), h("span", {style: S.muted}, ` · ${g.runs.length} on this page`)),
            RunsView(h, g.runs, o))));
    }

    // What waits for the viewer: for each run what is expected and since when. A link to the playbook and one to the run; nothing here decides.
    function WaitsView(h, waits, o) {
        if (!Array.isArray(waits) || !waits.length) return Note(h, "Nothing waits for you. Steps and cards where you are the actor or an approver show up here.");
        return h("div", {}, waits.map((r) => {
            const x = runRow(r, o.now), link = cardLink(r, o.root === undefined ? "" : o.root);
            if (!x.id) {   // a card that is of no run (a standing agreement, a grant, an archive, the agreement of a version): its playbook, what it asks, since when
                const name = NAME.test(str(r.playbook)) ? str(r.playbook) : "";
                return h("div", {key: "c:" + str(r.card) + str(r.expects), style: S.card},
                    h("div", {style: S.cardHead}, name ? NavLink(h, o, encodeURIComponent(name), name, S.link, () => o.openPlaybook(name)) : null, name ? " · " : null,
                        h("span", {style: S.title}, str(r.expects) === "grant" ? "grant" : str(r.expects) === "agree" ? "agreement of a version" : str(r.expects) === "standing" ? "standing agreement" : "card")),
                    h("div", {}, h("strong", {}, "You: "), askedWhat(r)),
                    h("div", {style: S.muted}, joinDot([Time(h, r.expects_since, o.now, "waiting "), Number(r.version) > 0 ? "version " + Number(r.version) : null,
                        link ? h("a", {href: link.href, style: S.link, target: "_blank", rel: "noopener noreferrer"}, link.label + " in chat") : null])));
            }
            return h("div", {key: x.id + ":" + str(r.expects) + ":" + str(r.card), style: S.card},
                h("div", {style: S.cardHead},
                    NavLink(h, o, encodeURIComponent(x.playbook), x.playbook, S.link, () => o.openPlaybook(x.playbook)), " · ",
                    NavLink(h, o, "run/" + encodeURIComponent(x.id), `run ${x.short}`, Object.assign({}, S.link, S.title), () => o.open(x.id)), " ", Badge(h, x.badge),
                    h("span", {style: S.right}, RunId(h, x.id, o))),
                h("div", {}, h("strong", {}, "You: "), askedWhat(r)),
                h("div", {style: S.muted}, joinDot([Time(h, r.expects_since, o.now, "waiting "), "version " + x.version,
                    link ? h("a", {href: link.href, style: S.link, target: "_blank", rel: "noopener noreferrer"}, link.label + " in chat") : null])));
        }));
    }

    // The filter chips: a button each, the chosen one marked (aria-pressed, a border and bold type, not colour alone). `pick(value)` changes the address.
    function Chips(h, label, options, current, pick) {
        return h("span", {style: S.chips, role: "group", "aria-label": label}, options.map(([value, text, off]) =>
            h("button", Object.assign({key: value, style: Object.assign({}, S.chip, value === current ? S.chipOn : null), "aria-pressed": value === current, onClick: () => pick(value)}, off ? {disabled: true, title: "choose a step first"} : null), text)));
    }

    // The tabs at the top of every page of the plugin: the catalog and the runs. The chosen one is marked by aria-current, bold type and a line under it, not by colour alone.
    function TabBar(h, active, o) {
        const tab = ([key, rel, text]) => Link(h, o.href(rel), text, () => o.nav(rel), key === active ? S.tabOn : S.tab, key === active ? (o.exact === false ? "true" : "page") : "");
        return h("nav", {"aria-label": "sections", style: S.tabs}, [["playbooks", "", "Playbooks"], ["runs", "runs", "Runs"]].map((t) => h("span", {key: t[0]}, tab(t))));
    }

    // The frame of every page: the stylesheet, the one bar of tabs (nothing below repeats it) and the page's own parts.
    function PageFrame(h, theme, active, children, o) {
        return h("div", {className: "aipb", style: Object.assign({}, S.page, theme.vars)}, h("style", {key: "css"}, CSS),
            h("div", {key: "top", style: S.top}, TabBar(h, active, {href: o.href, nav: o.nav, exact: o.exact !== false}), o.share || null), o.extra || null, children);
    }

    // Asking for a card (Decision 46). Cancelling a run and archiving a playbook are decisions of a person's press on a card; this control only ORDERS the
    // card (the plugin's bot draws it in the run's thread) and changes nothing by itself. `st` is {open, text, busy, error, card}; `o.card` is a card the
    // plugin already holds open for this (read from the server), so the control shows where it is instead of ordering another.
    const ASK_NOTE = "Nothing changes until one of the approvers presses the card.";
    function AskView(h, st, o) {
        const card = str(st.card || o.card), href = card ? permalink(o.root === undefined ? "" : o.root, card) : "";
        const who = o.who || "approvers";   // who presses the card: the approvers, or for a withdrawal the Confirmers (D82)
        if (card) {
            return h("div", {key: o.key || "ask", style: S.callout, role: "status", "aria-live": "polite"},
                "A card was sent to the " + who + " in the thread: ", href ? h("a", {href, style: S.link}, "open the card") : "the card is in the thread", ". " + ASK_NOTE.replace("approvers", who));
        }
        const busy = !!st.busy, err = st.error ? h("div", {key: "er", style: S.warn, role: "alert"}, str(st.error)) : null;
        if (!o.field) {   // a button that orders the card at once
            return h("div", {key: o.key || "ask"}, h("button", {type: "button", style: S.chip, disabled: busy, onClick: o.onSend, title: o.title, "aria-label": o.label}, busy ? "Sending…" : o.label), err);
        }
        if (!st.open) {
            return h("div", {key: o.key || "ask"}, h("button", {type: "button", style: S.chip, onClick: o.onOpen, "aria-expanded": "false", title: o.title, "aria-label": o.label}, o.label));
        }
        const empty = !str(st.text).trim();
        return h("form", {key: o.key || "ask", style: {display: "flex", flexDirection: "column", gap: 6, margin: "6px 0"}, onSubmit: (e) => { if (e && e.preventDefault) e.preventDefault(); if (!empty && !busy) o.onSend(); }},
            h("label", {style: S.muted}, o.field + " (one line)"),
            h("input", {type: "text", value: str(st.text), maxLength: ASK_WHY_MAX, style: S.shareField && Object.assign({}, S.shareField, {width: 420}), disabled: busy, autoFocus: true, "aria-label": o.field, onChange: (e) => o.onText(e.target.value)}),
            h("div", {style: S.muted}, "This orders a card for the approvers in the thread of the run. " + ASK_NOTE),
            h("div", {style: S.bar}, h("button", {type: "submit", style: S.chip, disabled: empty || busy}, busy ? "Sending…" : "Send the request"),
                h("button", {type: "button", style: S.chip, disabled: busy, onClick: o.onClose}, "Close")),
            err);
    }

    // What the AskBox posts and says, as plain functions: the route and body of a request, the words of its button, and the card a refusal names.
    function askRequest(kind, target, state, text) {
        if (kind === "archive") return {path: `/playbooks/${encodeURIComponent(target)}/archive-request`, body: {state}};
        if (kind === "withdraw-standing") return {path: `/permissions/${encodeURIComponent(target)}/withdraw-request`, body: {}};
        if (kind === "withdraw-grant") return {path: `/grants/${encodeURIComponent(target)}/withdraw-request`, body: {}};
        return {path: `/runs/${encodeURIComponent(target)}/cancel-request`, body: {why: str(text).trim()}};
    }
    function askLabel(kind, state) { if (kind === "withdraw-standing" || kind === "withdraw-grant") return "Request withdraw"; return kind === "archive" ? (state === "off" ? "Request restore" : "Request archive") : "Request cancel…"; }
    function askTitle(kind, state) {
        if (kind === "withdraw-standing" || kind === "withdraw-grant") return "Orders the withdraw card in the thread where this was given; it is withdrawn only when one of the confirmers presses the card.";
        if (kind !== "archive") return "Orders a card for the approvers in the thread of this run; the run is cancelled only when one of them presses it.";
        return "Orders a card for the approvers. " + (state === "off" ? "Restoring brings the playbook back to the list." : "Archiving hides the playbook from the list and keeps its versions, runs and history; nothing is deleted.");
    }
    // The batch of the Stale tab (D75): the runs shown that the one card may cancel are the plugin's own runs that are not over. A mirror run is listed but kept by the tool
    // on its machine, so it is not in the batch. The button is offered only when the viewer may order the card of each run of the batch (`may_cancel`, D74).
    const BATCH_MAX = 50;
    function batchOf(rows) {
        const list = (Array.isArray(rows) ? rows : []).filter((r) => r && typeof r === "object" && !isFinished(stateWord(r.state)));
        const own = list.filter((r) => r.authority === "plugin" && RUN_ID.test(str(r.id)));
        const denied = own.filter((r) => r.may_cancel !== true).length;
        return {ids: own.map((r) => str(r.id)), mirror: list.length - own.length, denied, ok: own.length > 0 && own.length <= BATCH_MAX && denied === 0};
    }
    // What the batch button posts: the one route that orders the card of a batch; the thread is the post id or the link the person typed.
    function batchRequest(ids, text, thread) {
        return {path: `/runs/cancel-batch/card`, body: {runs: Array.isArray(ids) ? ids.map(str) : [], why: str(text).trim(), thread: threadIdOf(thread)}};
    }
    // The control of the batch: a button, then a form with the reason and the thread, then (once ordered) the place of the card. It only orders the card; nothing changes until it is pressed.
    const BATCH_LABEL = "Request cancel of the shown runs…";
    function BatchAskView(h, st, o) {
        const card = str(st.card), href = card ? permalink(o.root === undefined ? "" : o.root, card) : "";
        if (card) {
            return h("div", {key: "batch-ask", style: S.callout, role: "status", "aria-live": "polite"},
                "A card for these runs was sent to the approvers in the thread: ", href ? h("a", {href, style: S.link}, "open the card") : "the card is in the thread", ". " + ASK_NOTE);
        }
        const busy = !!st.busy, err = st.error ? h("div", {key: "er", style: S.warn, role: "alert"}, str(st.error)) : null;
        const title = "Orders one card for the approvers in the thread you name; the runs are cancelled only when one of them presses it.";
        if (!st.open) return h("div", {key: "batch-ask"}, h("button", {type: "button", style: S.chip, onClick: o.onOpen, "aria-expanded": "false", title, "aria-label": BATCH_LABEL}, BATCH_LABEL));
        const empty = !str(st.text).trim() || !threadIdOf(st.thread);
        return h("form", {key: "batch-ask", style: {display: "flex", flexDirection: "column", gap: 6, margin: "6px 0"}, onSubmit: (e) => { if (e && e.preventDefault) e.preventDefault(); if (!empty && !busy) o.onSend(); }},
            h("label", {style: S.muted}, "Reason (one line)"),
            h("input", {type: "text", value: str(st.text), maxLength: ASK_WHY_MAX, style: S.shareField && Object.assign({}, S.shareField, {width: 420}), disabled: busy, autoFocus: true, "aria-label": "Reason", onChange: (e) => o.onText(e.target.value)}),
            h("label", {style: S.muted}, "Thread: the id of the post the thread starts at, or the link to it (the card is drawn there)"),
            h("input", {type: "text", value: str(st.thread), placeholder: "post id or link", style: S.shareField && Object.assign({}, S.shareField, {width: 420}), disabled: busy, "aria-label": "thread of the card", onChange: (e) => o.onThread(e.target.value)}),
            h("div", {style: S.muted}, `This orders one card for ${o.count} run${o.count === 1 ? "" : "s"} in that thread. ` + ASK_NOTE),
            h("div", {style: S.bar}, h("button", {type: "submit", style: S.chip, disabled: empty || busy}, busy ? "Sending…" : "Send the request"),
                h("button", {type: "button", style: S.chip, disabled: busy, onClick: o.onClose}, "Close")),
            err);
    }
    // Under the tabs of the Stale tab: the button of the batch when the viewer may order it, and the words that say what is left out. `o.batchAsk(plan)` makes the control with its state.
    function BatchPanel(h, rows, o) {
        const batch = batchOf(rows);
        if (!batch.ids.length && !batch.mirror) return null;
        const notes = [];
        if (batch.mirror) notes.push(h("div", {key: "mirror", style: S.muted}, `${batch.mirror} of the shown run${batch.mirror === 1 ? " is" : "s are"} kept by the tool on the machine that made ${batch.mirror === 1 ? "it" : "them"}: ${batch.mirror === 1 ? "it is" : "they are"} listed here but not in the batch; stop ${batch.mirror === 1 ? "it" : "them"} there (aipb playbook stop).`));
        if (batch.denied) notes.push(h("div", {key: "denied", style: S.muted}, `You may not ask for the card of ${batch.denied} of the shown plugin runs, so no card is offered for the batch.`));
        if (!batch.ids.length) notes.push(h("div", {key: "none", style: S.muted}, "No shown run is the plugin's to cancel."));
        return h("div", {key: "batch", "aria-label": "cancel the shown runs"}, batch.ok && typeof o.batchAsk === "function" ? o.batchAsk(batch) : null, notes);
    }
    const askRefusedCard = (e, before) => (e && e.body && e.body.card ? str(e.body.card) : str(before));   // a refusal that names the open card shows it

    // The Share button of every page: it copies the exact address in the bar (the path and the query: filters, sort, page, ?step) and says so for two seconds;
    // when the clipboard is refused it shows the address in a field to select. It orders nothing: it only hands the address to the person.
    async function copyAddress(clipboard, url) {
        try {
            if (!clipboard || typeof clipboard.writeText !== "function") return "manual";
            await clipboard.writeText(url);
            return "copied";
        } catch (e) { return "manual"; }
    }
    const SHARE_MS = 2000;   // how long "Copied" is shown
    const shareUrl = (loc) => str(loc && loc.href);   // the address as it is in the bar, with its query and hash
    function ShareView(h, st, o) {
        return h("span", {key: "share", style: S.share},
            h("button", {type: "button", style: S.chip, onClick: o.onShare, title: "Copy the address of this page", "aria-label": "Share: copy the address of this page"}, "Share"),
            h("span", {role: "status", "aria-live": "polite", style: S.muted}, st.phase === "copied" ? "Copied" : ""),
            st.phase === "manual" ? h("input", {type: "text", readOnly: true, value: str(st.url), style: S.shareField, "aria-label": "Address of this page: select it and copy",
                onFocus: (e) => { if (e && e.target && e.target.select) e.target.select(); }, autoFocus: true}) : null);
    }

    // The tabs of the runs, as GitLab's list of jobs has them: a link each (the address keeps it), the chosen one marked by aria-current, bold type and a line under it, with the
    // count of runs it holds when the page knows it (`o.counts`, by tab key). `o.tabHref(changes)` is the address of a tab; `o.go` moves to it.
    const RUN_TABS = [["mine", "Waiting for me"], ["all", "All"], ["active", "Active"], ["waits", "Waiting for anyone"], ["finished", "Finished"], ["stale", "Stale"]];
    function RunTabs(h, current, o) {
        const counts = o.counts || {};
        const hot = (key) => key === "mine" && counts.mine > 0;   // what waits for the viewer is marked when there is something
        return h("nav", {"aria-label": "which runs", style: S.tabs}, RUN_TABS.map(([key, text]) => h("span", {key}, Link(h, o.tabHref ? o.tabHref({status: key}) : queryString("", {status: key}) || "?", [text, Number.isFinite(counts[key]) ? h("span", {key: "n", style: hot(key) ? S.countHot : S.count}, String(counts[key])) : null].filter((x) => x !== null),
            () => o.go({status: key}), key === current ? S.tabOn : hot(key) ? S.tabHot : S.tab, key === current ? "page" : "", undefined, key === "mine" && Number.isFinite(counts.mine) ? waitsLabel(counts.mine) : undefined))));
    }

    // The filters in force as tokens ("playbook = delivery" with a ✕ that removes it): what the address carries, each one removable on its own.
    function filterTokens(st, fixed) {
        const out = [];
        if (st.playbook && !fixed) out.push({key: "playbook", label: "playbook", value: st.playbook});
        if (st.by) out.push({key: "by", label: "started by", value: st.by});
        if (st.awaited && st.status !== "mine") out.push({key: "awaited", label: "awaited", value: st.awaited});
        if (st.since) out.push({key: "since", label: "from", value: st.since});
        if (st.until) out.push({key: "until", label: "to", value: st.until});
        return out;
    }
    // What a person types in the filter bar ("by=alice", "playbook=delivery", "from=2026-12-01") as a change of the address, or the words that say what is wrong.
    const FILTER_KEYS = {playbook: "playbook", by: "by", "started by": "by", started_by: "by", awaited: "awaited", from: "since", since: "since", to: "until", until: "until"};
    function parseFilter(text, fixed) {
        const m = /^\s*([A-Za-z_ ]+?)\s*[=:]\s*(.*?)\s*$/.exec(str(text));
        const hint = "Write a filter as name=value: playbook, by, awaited, from or to (for example by=alice or from=2026-12-01).";
        if (!m) return {error: str(text).trim() ? hint : ""};
        const key = Object.prototype.hasOwnProperty.call(FILTER_KEYS, m[1].toLowerCase()) ? FILTER_KEYS[m[1].toLowerCase()] : "", v = m[2];
        if (!key) return {error: '"' + m[1].slice(0, 20) + '" is not a filter. ' + hint};
        if (!v) return {error: m[1].slice(0, 20) + " needs a value."};
        if (key === "playbook" && fixed) return {error: "This page is of one playbook; the Runs tab filters by playbook."};
        if (key === "playbook" && !NAME.test(v)) return {error: "A playbook name is small letters, digits and dashes."};
        if ((key === "by" || key === "awaited") && !WHO.test(v)) return {error: "A login, a role or a session name is letters, digits and . _ @ -."};
        if ((key === "since" || key === "until") && !dayTime(v)) return {error: "A day is written YYYY-MM-DD."};
        return {changes: {[key]: v}};
    }

    // The one bar under the tabs: the tokens of the filters in force, a field to add one, the search button and a clear-all. The address keeps them all.
    function FilterBar(h, st, o) {
        const tokens = filterTokens(st, o.fixedPlaybook);
        const apply = (text) => {
            const r = parseFilter(text, o.fixedPlaybook);
            if (o.setFilterError) o.setFilterError(r.error || "");
            if (r.changes) o.go(r.changes);
        };
        const names = o.fixedPlaybook ? "by=login  awaited=who  from=2026-12-01  to=2026-12-31" : "playbook=name  by=login  awaited=who  from=2026-12-01  to=2026-12-31";
        return h("div", {key: "fb"},
            h("form", {role: "search", "aria-label": "filter the runs", style: S.filterBar, onSubmit: (e) => { e.preventDefault(); apply(e.target && e.target.elements && e.target.elements.filter ? e.target.elements.filter.value : ""); }},
                tokens.map((t) => h("span", {key: t.key, style: S.token}, t.label + " = " + t.value,
                    h("button", {type: "button", style: S.tokenX, "aria-label": "remove the filter " + t.label + " = " + t.value, title: "remove", onClick: () => o.go({[t.key]: ""})}, "✕"))),
                h("input", {name: "filter", type: "text", key: "f:" + tokens.map((t) => t.key + t.value).join(","), style: S.filterInput, "aria-label": "add a filter", placeholder: "Filter: " + names}),
                tokens.length ? h("button", {type: "button", style: S.tokenX, "aria-label": "clear all the filters", title: "clear all", onClick: () => o.go({playbook: o.fixedPlaybook ? undefined : "", by: "", awaited: "", since: "", until: ""})}, "✕") : null,
                h("button", {type: "submit", style: S.chip, "aria-label": "apply the filter"}, "Filter"),
                o.fixedPlaybook ? null : h("button", {type: "button", key: "group", style: Object.assign({}, S.chip, st.group === "playbook" ? S.chipOn : null), "aria-pressed": st.group === "playbook",
                    title: "put the runs of one playbook together", onClick: () => o.go({group: st.group === "playbook" ? "" : "playbook"})}, "Group by playbook")),
            o.filterError ? Note(h, str(o.filterError), true) : null);
    }

    // The runs under a heading: the tabs (which runs, with their counts), the one filter bar, the order and the grouping, the table, the pager. `st` is the
    // address as state, `data` what the server answered ({rows, total}); `o.go(changes)` puts a change in the address.
    function RunsPanel(h, st, data, o) {
        const pg = pageOf(data.total, st.page, PAGE_SIZE);
        const filtered = runsFiltered(st, o.fixedPlaybook), bad = rangeBad(st);
        const sortHref = (k) => (o.tabHref ? o.tabHref(sortClick(st, k)) : queryString("", sortClick(st, k)) || "?");
        const own = {now: o.now, open: o.open, openPlaybook: o.openPlaybook, copy: o.copy, href: o.href, nav: o.nav, account: o.account, ask: o.ask, root: o.root,
            sort: st.status === "mine" ? null : {state: sortOf(st), at: sortHref, go: (k) => o.go(sortClick(st, k))}};
        return h("div", {},
            RunTabs(h, st.status, o),   // the top is two rows: which runs, then the filter with the grouping; the order is the click on a head of the table
            FilterBar(h, st, o),
            st.status === "stale" && !o.error && Array.isArray(data.rows) && data.rows.length ? BatchPanel(h, data.rows, o) : null,
            bad ? Note(h, "The “from” day is after the “to” day, so no run can match. Change one of them or clear the filters.", true) : o.error ? Note(h, str(o.error), true)
            : data.rows.length ? (st.status === "mine" ? WaitsView(h, data.rows, own) : st.group === "playbook" && !o.fixedPlaybook ? GroupedRunsView(h, data.rows, own) : RunsView(h, data.rows, own))
                : Note(h, st.status === "mine" ? "Nothing waits for you here." : filtered ? "No run matches this filter." : o.fixedPlaybook ? "No run of this playbook yet." : "No run has been mirrored yet. A run appears here when a shared playbook is marked with `aipb`."),
            pg.pages > 1 || pg.page > 1 ? h("div", {style: S.bar},
                h("button", {style: S.chip, disabled: pg.page <= 1, onClick: () => o.go({page: pg.page - 1})}, "← Previous"),
                h("span", {style: S.muted}, ` page ${pg.page} of ${pg.pages} · runs ${pg.from}–${pg.to} of ${pg.total} `),
                h("button", {style: S.chip, disabled: pg.page >= pg.pages, onClick: () => o.go({page: pg.page + 1})}, "Next →")) : null);
    }

    // Ping: the one new button of a run's page. It asks the plugin for one mention of who waits for the step in hand; the plugin checks who asks.
    function PingView(h, d, o) {
        const st = o.ping || {};
        return h("div", {key: "ping", style: S.card},
            h("button", {style: S.chipStart, disabled: !!st.busy, onClick: () => o.onPing(str(d.current_step))}, st.busy ? "pinging…" : "Ping"),
            h("span", {style: S.muted}, " Ping posts one mention of who waits for the step in the thread of the run. Ping only asks; it decides nothing."),
            st.result ? h("div", {}, "Pinged: the mention is in the thread of the run.") : null,
            st.error ? Note(h, str(st.error), true) : null);
    }

    // The way around the plugin from a run's page: the tabs above already give the catalog and the runs, so this line is only what they do not: the playbook, then this run.
    function RunCrumbs(h, x, o) {
        const href = o.href || ((r) => "/" + r), nav = o.nav || (() => {});
        const link = (rel, label) => Link(h, href(rel), label, () => nav(rel));
        return h("nav", {key: "nav", "aria-label": "breadcrumb", style: S.bar}, joinDot([x.playbook ? link(encodeURIComponent(x.playbook), x.playbook) : null, `run ${x.short}`]).map((p) => (p === " · " ? " › " : p)));
    }

    // Where the run's own cards are in the chat: its thread, its go card and, while it stands, its stand card (links, not presses: a decision is pressed on the card).
    function ChatLinks(h, d, o) {
        const root = o.root === undefined ? "" : o.root, thread = permalink(root, d.thread), card = permalink(root, d.go_card), stand = str(d.state) === "stood" ? permalink(root, d.stand_card) : "";
        const reagree = permalink(root, d.reagree_card);
        if (!thread && !card && !stand && !reagree) return null;
        const a = (href, label) => h("a", {href, style: S.link, target: "_blank", rel: "noopener noreferrer"}, label);
        return h("div", {key: "cl", style: S.bar}, joinDot([thread ? a(thread, "Open the thread of this run in chat") : null, card ? a(card, "Open its go card in chat") : null,
            stand ? a(stand, "Open the card that asks what to do, in chat") : null, reagree ? a(reagree, "Open the re-agreement card") : null]));
    }

    // How the run was asked for (who, how, who pressed the go and when) and the values it was asked with, as a table in the order of their names.
    function ValuesTable(h, d, o) {
        const rows = valueRows(d.values), account = (o && o.account) || str;
        const facts = joinDot([d.requested_by ? "asked by " + account(d.requested_by) : "", d.trigger ? "trigger: " + str(d.trigger) : "",
            d.go_by ? h("span", {}, "go pressed by " + account(d.go_by), Number(d.go_at) > 0 ? [" ", Time(h, d.go_at, o && o.now)] : null) : null]);
        if (!rows.length && !facts.length) return null;
        return h("div", {key: "vals"}, h("h2", {style: S.h2}, "Values"),
            facts.length ? h("div", {style: S.muted}, facts) : null,
            rows.length ? h("table", {style: {borderCollapse: "collapse"}, "aria-label": "values of the run"}, h("tbody", {}, rows.map((r) => h("tr", {key: r.name},
                h("th", {scope: "row", style: {textAlign: "left", padding: "2px 12px 2px 0", fontFamily: "monospace", fontSize: 12}}, r.name),
                h("td", {style: {padding: "2px 0", fontFamily: "monospace", fontSize: 12, wordBreak: "break-word"}}, r.value))))) : null);
    }

    // What is asked of the viewer on this run, from the waits list: the words, since when, and the way to the card. The page decides nothing.
    function AskedView(h, row, d, o) {
        if (!row) return null;
        const link = cardLink(Object.assign({}, d, {expects: row.expects, card: row.card}), o.root === undefined ? "" : o.root);
        return h("div", {key: "asked", style: S.callout, role: "note"}, h("strong", {}, "You are asked: "), askedWhat(row),
            Number(row.expects_since) > 0 ? h("span", {style: S.muted}, " · ", Time(h, row.expects_since, o.now, "waiting ")) : null,
            row.expects !== "step" ? h("div", {style: S.muted}, "The press is made on the card in the thread of this run, not on this page.") : null,
            link ? h("div", {}, h("a", {href: link.href, style: S.link, target: "_blank", rel: "noopener noreferrer"}, link.label + " in chat")) : null);
    }

    // Why a run that has ended, lapsed or stands did so: the last deciding line of its timeline, said in words.
    function EndingView(h, e, d, o) {
        if (!e) return null;
        const link = cardLink(d, o.root === undefined ? "" : o.root);
        return h("div", {key: "end", style: S.callout, role: "note"}, h("strong", {}, "Why this run ended: "), e.headline,
            h("div", {style: S.muted}, joinDot([e.when ? h("span", {title: e.when}, e.at && o.now !== undefined ? (agoWords(e.at, o.now) || e.when) : e.when) : null, e.by ? "by " + e.by : null, "the last deciding line of the timeline"])),
            e.text ? h("div", {}, e.text) : null,
            link ? h("div", {}, h("a", {href: link.href, style: S.link, target: "_blank", rel: "noopener noreferrer"}, link.label + " in chat")) : null);
    }

    // The steps of a run as jobs: each with its state (the strip's word), who has it, who marked it and when, its proof or reason, and how long it took or has been going
    // (from the line that started it to the line that ended it, taken from the timeline). `now` gives the time of a step that still runs; -1 when a time is not known.
    const STEP_ENDS = ["done", "fail", "stop", "rolled-back", "decide"];
    function stepJobs(d, now) {
        const steps = d && Array.isArray(d.steps) ? d.steps.filter((x) => x && typeof x === "object") : [];
        const tl = timeline(d && d.timeline).slice().reverse();   // oldest first
        return steps.map((x) => {
            const lab = stepLabel(x.num, x.what), state = stepStateOf(d, x);
            let start = 0, end = 0;
            for (const e of tl) if (lab.id && e.step === lab.id) { if (e.ev === "start" && !start) start = e.at; if (STEP_ENDS.includes(e.ev)) end = e.at; }
            const ended = ["done", "failed", "stopped"].includes(state);
            const duration = start > 0 && ended && end >= start ? end - start : start > 0 && state === "running" && Number(now) >= start ? Math.floor(Number(now) - start) : -1;
            return {id: lab.id, text: lab.text, who: str(x.who), state, mark: str(x.mark), by: str(x.by), at: Number(x.at) || 0, why: str(x.why), round: x.round ? str(x.round) : "", iter: Number(x.iter) || 0, start, end, duration};
        });
    }
    // The step in view: the one the address names, else the step in hand, else the first that failed, else the last.
    function selectedStep(jobs, current, requested) {
        const ids = (Array.isArray(jobs) ? jobs : []).map((j) => j.id).filter(Boolean);
        if (ids.includes(str(requested))) return str(requested);
        if (ids.includes(str(current))) return str(current);
        const bad = (jobs || []).find((j) => j.id && (j.state === "failed" || j.state === "stopped"));
        if (bad) return bad.id;
        const begun = (jobs || []).some((j) => ["done", "running"].includes(j.state));   // a run that has not begun has no last step to look at: its first
        return ids.length ? ids[begun ? ids.length - 1 : 0] : "";
    }

    // The pipeline of a run, like the stages of a GitLab pipeline: one box for each step, left to right, an arrow between them (the steps are a chain in the plan's order; no
    // edge is made up). A box is a real link that puts the step in the address; the chosen one is marked by aria-current. The word of the state is always written.
    function Pipeline(h, jobs, on, o) {
        if (!jobs.length) return Note(h, "The steps of this version could not be read, so there are none to show.");
        return h("ol", {key: "pipe", className: "aipb-pipe", "aria-label": "steps of the run"}, jobs.map((j, i) => {
            const k = STEP_STATES[j.state], selected = !!j.id && j.id === on;
            const body = [h("span", {key: "s", style: {fontWeight: 700}}, h("span", {"aria-hidden": "true"}, k.glyph || "○"), " ", j.state),
                h("span", {key: "i", style: S.stepId}, j.id || "step"),
                j.iter > 0 ? h("span", {key: "it", style: S.muted}, `iteration ${j.iter}`) : null,
                j.text ? h("span", {key: "t", style: {fontSize: 13, overflow: "hidden", display: "-webkit-box", WebkitLineClamp: 2, WebkitBoxOrient: "vertical", wordBreak: "break-word"}}, j.text) : null,
                h("span", {key: "m", style: S.muted}, joinDot([j.by || j.who, j.duration > 0 ? clock(j.duration) : ""]))];
            const cls = "aipb-job" + (j.state === "skipped" ? " aipb-skipped" : ""), tone = Object.assign({}, S.jobLink, {borderLeftColor: TONES[k.tone]});
            return h("li", {key: "j" + i}, j.id ? Link(h, o.href(o.at(j.id)), body, () => o.nav(o.at(j.id)), tone, selected ? "true" : "", cls) : h("div", {className: cls, style: tone}, body));
        }));
    }

    // The log of the step in view, like the page of a GitLab job: who, by whom, when and how long; the proof (or the reason) as it was written, in monospace with its lines kept and a scroll
    // after about 40 lines; and the lines of the journal that name this step, the newest last.
    function JobLog(h, j, entries, o) {
        if (!j) return null;
        const k = STEP_STATES[j.state], now = o.now, account = o.account || str;
        const lines = (Array.isArray(entries) ? entries : []).slice().reverse();   // newest last
        return h("section", {key: "job", id: "job-log", "aria-label": "log of step " + (j.id || ""), style: S.panel},
            h("h2", {style: Object.assign({}, S.h2, {margin: "0 0 4px"})}, h("span", {"aria-hidden": "true"}, k.glyph || "○"), " ", j.state, " · ", h("span", {style: S.stepId}, j.id || "step"), j.text ? " — " + j.text : ""),
            h("div", {style: S.muted}, joinDot([`who: ${j.who}`, j.by ? "marked by " + j.by : "", j.at > 0 ? Time(h, j.at, now) : null, j.duration > 0 ? "took " + clock(j.duration) : "", j.iter > 0 ? `iteration ${j.iter}` : "", o.since && j.id === o.since.step ? Time(h, o.since.ts, now, o.since.held ? "since " : "waiting ") : null, j.round ? `fix rounds ${j.round}` : ""])),
            j.why ? h("div", {key: "why", style: {margin: "8px 0 0"}},
                h("div", {style: S.bar}, h("strong", {}, proofLabel(j.mark)), o.copy ? h("button", {style: S.chip, onClick: () => o.copy(j.why), title: "copy the " + proofLabel(j.mark), "aria-label": "copy the " + proofLabel(j.mark)}, "Copy") : null),
                h("pre", {style: S.logBox, tabIndex: 0, "aria-label": proofLabel(j.mark) + " of step " + (j.id || "")}, j.why))
                : h("div", {key: "nowhy", style: S.muted}, j.state === "done" ? "No proof was written for this step." : "No proof or reason yet."),
            h("h3", {key: "jh", style: {fontSize: 14, margin: "12px 0 4px"}}, "Journal of this step"),
            lines.length ? h("div", {key: "jl", role: "log", "aria-label": "journal of step " + (j.id || ""), style: {borderTop: "1px solid var(--line)", paddingTop: 4}}, lines.map((e) => h("div", {key: "l" + e.seq, style: S.logLine},
                h("span", {style: S.muted, title: e.when}, e.when + "  "), h("strong", {}, e.label), e.as ? h("span", {style: S.muted}, `  as ${e.as}`) : null, e.sent ? h("span", {style: S.muted}, `  sent by ${account(e.sent)}`) : null, e.text ? "  — " + e.text : "")))
                : Note(h, "No line of the journal names this step yet."));
    }

    // The page of one run, like a GitLab pipeline page: its header, the pipeline of its steps as boxes, the log of the step in view, then all the events folded.
    function RunPageView(h, d, o) {
        const x = runRow(d, o.now), steps = Array.isArray(d.steps) ? d.steps : [];
        const now = o.now, href = o.href || ((r) => "/" + r), nav = o.nav || (() => {});
        const stepIds = steps.map((s) => stepLabel(s.num, s.what).id).filter(Boolean);
        const view = runViewState(o.search, stepIds);
        const at = (id) => "run/" + encodeURIComponent(x.id) + queryString(o.search, {step: id});
        const evAt = (changes) => "run/" + encodeURIComponent(x.id) + queryString(o.search, changes);
        const copyBtn = (text, what) => (o.copy && text ? h("button", {style: S.chip, onClick: () => o.copy(text), title: "copy the " + what, "aria-label": "copy the " + what}, "Copy") : null);
        const near = (rel, label) => (rel ? Link(h, href("run/" + encodeURIComponent(rel)), label, () => nav("run/" + encodeURIComponent(rel))) : null);
        const jobs = stepJobs(d, now), on = selectedStep(jobs, d.current_step, view.step), job = jobs.find((j) => j.id && j.id === on) || null;
        const all = timeline(d.timeline), tl = filterTimeline(all, view.tl, on);
        return h("div", {}, [
            RunCrumbs(h, x, o),
            h("h1", {key: "t", style: {fontSize: 20, margin: "0 0 4px"}}, `${x.playbook} · run ${x.short} `, Badge(h, x.badge)),
            h("div", {key: "m", style: S.muted}, joinDot([RunId(h, x.id, o), `started by ${o.account(d.started_by)}`,
                Time(h, d.started_at, now, "started "), x.duration >= 0 ? (x.finished ? "took " : "going for ") + clock(x.duration) : "", Time(h, d.last_at, now, "last activity ")])),
            h("div", {key: "vd", style: S.bar}, h("span", {style: S.muted}, `version ${x.version}`),
                str(d.mode) === "flexible" ? h("span", {style: S.muted}, "mode flexible") : str(d.mode) === "draft" ? h("span", {style: S.muted}, "mode draft") : null,
                d.digest ? h("span", {style: S.muted, title: str(d.digest)}, "digest ", h("code", {}, shortHash(d.digest))) : null, copyBtn(d.digest, "digest"),
                Link(h, href(encodeURIComponent(x.playbook)), "the playbook", () => nav(encodeURIComponent(x.playbook)))),
            str(d.current_variant) && Number(d.current_attempt) > 0 ? h("div", {key: "cv", style: S.muted}, "chosen variant: " + str(d.current_variant) +
                " · attempt " + Number(d.current_attempt)) : str(d.current_choice) ? h("div", {key: "cv", style: S.muted}, "choice: " + str(d.current_choice) + " (not started)") : null,
            d.standing_id ? h("div", {key: "sa", style: S.muted}, "under the ",
                Link(h, href("permission/" + encodeURIComponent(d.standing_id)), "standing agreement #" + str(d.standing_id), () => nav("permission/" + encodeURIComponent(d.standing_id)))) : null,
            d.grant_id ? h("div", {key: "gr", style: S.muted}, "under the ",
                Link(h, href("grant/" + encodeURIComponent(d.grant_id)), "grant #" + str(d.grant_id), () => nav("grant/" + encodeURIComponent(d.grant_id)))) : null,
            d.frame ? h("div", {key: "fr"}, FrameView(h, d.frame, "Frame (Mode: draft)")) : null,
            ChatLinks(h, d, o),
            h("div", {key: "rf", style: S.bar}, typeof o.onRefresh === "function" ? h("button", {style: S.chip, onClick: o.onRefresh}, "↻ Refresh") : null,
                h("span", {style: S.muted}, x.finished ? "This run is finished; the page does not refresh by itself." : `The page refreshes every ${REFRESH_SECONDS} s while this run goes on and the tab is shown.`),
                o.refreshFailed ? h("span", {style: S.warn}, "could not refresh: " + str(o.refreshFailed) + " — retry with Refresh") : null,
                o.refreshedAt ? h("span", {style: S.muted, title: when(o.refreshedAt)}, "updated " + (now === undefined ? when(o.refreshedAt) : agoWords(o.refreshedAt, now, true) || "just now")) : null),
            cancelHint(d) && o.ask && (d.may_cancel === true || POST_ID.test(str(d.cancel_card))) ? h("div", {key: "ak"}, o.ask, h("div", {style: S.muted}, BUTTON_NOTE)) : null,
            Array.isArray(o.asked) ? o.asked.map((row, i) => h("div", {key: "asked" + i}, AskedView(h, row, d, o))) : AskedView(h, o.asked, d, o),
            EndingView(h, endingOf(d), d, o),
            runBlocks(h, d, x, o),
            d.status === "draft" || d.status === "changed" ? h("div", {key: "w", style: S.warn},
                d.status === "draft" ? "The server holds no agreement of this version of the playbook, so no mark below counts."
                    : "The playbook changed after it was agreed: the marks below are of the agreed content.") : null,
            x.queue ? h("div", {key: "q", style: S.muted}, x.queue) : null,
            x.stood ? h("div", {key: "st", style: S.warn}, x.stood + ": a card in the thread of the run asks the approvers what to do (run the step now, wait once more or stop the run).") : null,
            h("h2", {key: "sh", style: S.h2}, "Pipeline"),
            Pipeline(h, jobs, on, {at, nav, href}),
            JobLog(h, job, all.filter((e) => on && e.step === on), Object.assign({}, o, {since: x.sinceTs && !x.finished && x.stepId ? {step: x.stepId, ts: x.sinceTs, held: !!d.current_by} : null})),
            d.may_ping === true && typeof o.onPing === "function" ? PingView(h, d, o) : null,
            h("details", {key: "ev", id: "events", style: S.fold, open: view.events ? true : undefined, onToggle: typeof o.onToggleEvents === "function" ? (e) => { if (e.target && e.target.open !== view.events) o.onToggleEvents(!!e.target.open); } : undefined},
                h("summary", {style: S.summary}, `All events (${all.length}), newest first`),
                h("div", {key: "tf", style: S.bar}, Chips(h, "Timeline", [["all", "All"], ["step", "This step", !on], ["marks", "Marks only"], ["plugin", "Plugin events"]], view.tl, (v) => nav(evAt({tl: v, events: 1})))),
                tl.length ? tl.map((e) => h("div", {key: "e" + e.seq, style: S.card},
                    h("div", {}, joinDot([h("span", {style: S.muted, title: e.when}, e.at && now !== undefined ? (agoWords(e.at, now) || e.when) : e.when), h("strong", {}, e.label),
                        e.as ? h("span", {style: S.muted}, `as ${e.as}`) : null, e.plugin ? h("span", {style: S.muted}, "plugin") : null,
                        e.sent ? h("span", {style: S.muted}, `sent by ${o.account(e.sent)}`) : null])),
                    e.text ? h("div", {}, e.text) : null)) : Note(h, view.tl === "all" ? "No event yet." : "No event matches this filter.")),
            ValuesTable(h, d, o),
            h("div", {key: "k", style: S.muted}, d.authority === "plugin"
                ? "This run is kept by the plugin: its journal is here, and its go is pressed on the card in its thread. This page has no button that decides."
                : "This is a mirror of the journal on the machine where the playbook runs; that journal decides. This page has no button that changes anything."),
            cancelHint(d) && !(o.ask && (d.may_cancel === true || POST_ID.test(str(d.cancel_card)))) ? h("div", {key: "cx", style: S.muted}, "To cancel this run, a session orders a card that a person presses: ", h("code", {}, cancelHint(d)), ". This page has no button that cancels.") : null,
            d.prev_run || d.next_run ? h("div", {key: "pn", style: S.bar, "aria-label": "runs of this playbook"}, joinDot([near(d.prev_run, "← the run before this one"), near(d.next_run, "the run after this one →")])) : null,
        ]);
    }

    // The withdrawal on the page of a standing agreement or a grant (D82): while it stands, the button that orders the withdraw card for a person who may press it (the
    // page decides nothing: the card does), else the command a session uses. Nothing for an agreement that is over.
    function WithdrawAskView(h, d, o, command) {
        if (!d || d.state !== "active") return null;
        if (d.may_withdraw === true && o.withdrawAsk) return h("div", {key: "wd", style: S.muted, role: "note"}, o.withdrawAsk, " The button orders the withdraw card in the thread where this was given; nothing changes until a confirmer presses it.");
        return h("div", {key: "wd", style: S.muted, role: "note"}, "To withdraw it, a session orders a card that a person presses: ", h("code", {}, command), ". This page has no button for you.");
    }

    // The page of one standing agreement (D63): who gave it, its term and state, and the runs begun under it.
    function PermissionView(h, d, o) {
        if (!d) return Note(h, "loading…");
        const href = o.href || ((r) => "/" + r), nav = o.nav || (() => {});
        const runs = Array.isArray(d.runs) ? d.runs : [];
        const runRows = runs.map(function (r) {
            return h("tr", {key: "r" + str(r.id)},
                h("td", {}, Link(h, href("run/" + encodeURIComponent(r.id)), str(r.id), () => nav("run/" + encodeURIComponent(r.id)))),
                h("td", {}, stateWord(r.state) + (r.status ? " (" + str(r.status) + ")" : "")),
                h("td", {}, when(r.started_at)));
        });
        const term = d.term ? str(d.term) : (d.term_secs ? str(d.term_secs) + " s" : "no term");
        const facts = ["given by @" + str(d.given_by), "given " + when(d.given_at), "term " + term,
            d.until ? "until " + when(d.until) : "", "state " + str(d.state)].filter(Boolean);
        return h("div", {}, [
            h("h1", {key: "t", style: {fontSize: 20, margin: "0 0 4px"}}, "Standing agreement #" + str(d.id) + " — " + str(d.playbook)),
            h("div", {key: "m", style: S.muted}, facts.join(" · ")),
            d.withdrawn_at ? h("div", {key: "w", style: S.muted}, "Ended " + when(d.withdrawn_at) + ": " + str(d.withdrawn_why || d.state)) : null,
            h("div", {key: "p", style: S.bar}, Link(h, href(encodeURIComponent(d.playbook)), "the playbook " + str(d.playbook), () => nav(encodeURIComponent(d.playbook)))),
            WithdrawAskView(h, d, o, "aipb playbook autorun-ask " + str(d.playbook) + " off"),
            h("h2", {key: "rh", style: S.h2}, "Runs under this standing agreement"),
            runs.length ? h("table", {key: "rtb"}, h("tbody", {}, runRows)) : Note(h, "No runs were begun under this standing agreement.")
        ]);
    }

    // The page of one grant of a set of playbooks (D64): who it is for, which selector and term, its set and its runs.
    function GrantView(h, d, o) {
        if (!d) return Note(h, "loading…");
        const href = o.href || ((r) => "/" + r), nav = o.nav || (() => {});
        const runs = Array.isArray(d.runs) ? d.runs : [];
        const items = Array.isArray(d.items) ? d.items : [];
        const runRows = runs.map(function (r) {
            return h("tr", {key: "r" + str(r.id)},
                h("td", {}, Link(h, href("run/" + encodeURIComponent(r.id)), str(r.id), () => nav("run/" + encodeURIComponent(r.id)))),
                h("td", {}, stateWord(r.state) + (r.status ? " (" + str(r.status) + ")" : "")),
                h("td", {}, when(r.started_at)));
        });
        const term = d.term ? str(d.term) : (d.term_secs ? str(d.term_secs) + " s" : "no term");
        const facts = ["role " + str(d.role), str(d.kind) + ":" + str(d.value), "given by @" + str(d.given_by), "given " + when(d.given_at), "term " + term,
            d.until ? "until " + when(d.until) : "", "state " + str(d.state)].filter(Boolean);
        const rows = items.map(function (it) {
            return h("tr", {key: "i" + str(it.playbook)},
                h("td", {}, Link(h, href(encodeURIComponent(it.playbook)), str(it.playbook), () => nav(encodeURIComponent(it.playbook)))),
                h("td", {}, h("code", {title: str(it.digest)}, shortHash(it.digest))),
                h("td", {}, str(it.title)));
        });
        return h("div", {}, [
            h("h1", {key: "t", style: {fontSize: 20, margin: "0 0 4px"}}, "Grant #" + str(d.id) + " — role " + str(d.role)),
            h("div", {key: "m", style: S.muted}, facts.join(" · ")),
            d.withdrawn_at ? h("div", {key: "w", style: S.muted}, "Ended " + when(d.withdrawn_at) + ": " + str(d.withdrawn_why || d.state)) : null,
            WithdrawAskView(h, d, o, "aipb playbook grant-ask --off " + str(d.id) + " --thread <post>"),
            h("h2", {key: "ih", style: S.h2}, "Playbooks of the set"),
            items.length ? h("table", {key: "itb"}, h("tbody", {}, rows)) : Note(h, "The set has no playbooks."),
            h("h2", {key: "rh", style: S.h2}, "Runs under this grant"),
            runs.length ? h("table", {key: "rtb"}, h("tbody", {}, runRows)) : Note(h, "No runs were begun under this grant.")
        ]);
    }

    // ── Start (slice 2): the page only asks for a run; the plugin checks who asks and the bounds, and a go card decides ───────────────
    const VALUE_NAME = /^[A-Z][A-Z0-9_]*$/;
    const THREAD_ID = /^[A-Za-z0-9_-]{1,64}$/;

    // The id of the post a run's thread starts at: a bare post id, or the link to the post in the chat (…/pl/<id>); "" when it is neither.
    function threadIdOf(spec) {
        const s = str(spec).trim();
        if (!s) return "";
        if (THREAD_ID.test(s)) return s;
        let path = s.split("#")[0].split("?")[0];
        if (/^[a-z][a-z0-9+.-]*:\/\//i.test(path)) {
            const rest = path.replace(/^[a-z][a-z0-9+.-]*:\/\//i, "");
            const cut = rest.indexOf("/");
            path = cut < 0 ? "" : rest.slice(cut);
        }
        const parts = path.split("/").filter(Boolean);
        for (let i = parts.length - 2; i >= 0; i--) if (parts[i] === "pl" && THREAD_ID.test(parts[i + 1])) return parts[i + 1];
        return "";
    }

    // The values a person types, one NAME=value per line (a line that starts with # is a note); {values, error}. The plugin checks them
    // against the bounds of the concept again: this only reads the lines.
    function parseValuesText(text) {
        const values = {};
        for (const raw of str(text).split(/\r\n|\r|\n/)) {
            const line = raw.trim();
            if (!line || line[0] === "#") continue;
            const i = line.indexOf("=");
            const name = i < 0 ? "" : line.slice(0, i).trim();
            if (!VALUE_NAME.test(name)) return {values: {}, error: `"${line.slice(0, 40)}" is not NAME=value`};
            if (Object.prototype.hasOwnProperty.call(values, name)) return {values: {}, error: `${name} is given twice`};
            values[name] = line.slice(i + 1).trim();
        }
        return {values, error: ""};
    }

    // What the Start box's values are filled with before the person writes: a template, its placeholders as empty NAME= lines; nothing else.
    function startValuesText(info) {
        if (!info || typeof info !== "object") return "";
        const names = Array.isArray(info.names) ? info.names.map(str) : [];
        if (info.template === true) return names.map((n) => n + "=\n").join("");
        return "";   // a concept with values: an empty box runs the version as agreed; the version's values are not put in
    }

    // The body of the Start request: the values and the id of the thread its starter named; no thread, no request.
    function runRequestBody(valuesText, threadText) {
        const parsed = parseValuesText(valuesText);
        if (parsed.error) return {body: null, error: parsed.error};
        const thread = threadIdOf(threadText);
        if (!thread) return {body: null, error: "A run needs a thread: paste the id of the post the thread starts at, or the link to it."};
        return {body: {values: parsed.values, thread}, error: ""};
    }

    // POST of a route of the plugin with the person's session: the marker header, the CSRF token Mattermost asks for, and a JSON body; no token
    // of the person is held here. The answer is the JSON of the route, or an Error that says what the plugin said.
    function makePost(fetchFn, base, csrf) {
        return (path, body) => fetchFn(base + path, {method: "POST", credentials: "same-origin",
            headers: {"X-Requested-With": "XMLHttpRequest", "Content-Type": "application/json", "X-CSRF-Token": str(csrf())}, body: JSON.stringify(body)})
            .then((r) => r.json().catch(() => ({})).then((b) => { if (!r.ok) throw Object.assign(new Error(b.error || `HTTP ${r.status}`), {body: b}); return b; }));
    }

    // The Start box of a playbook's page: one button that asks, the thread its starter named, and (for a concept with an `autorun:` block)
    // the values it asks with. It decides nothing: the run it makes waits for its go, which an approver presses on a card in the run's thread.
    // A fold of a playbook's page: closed unless the address says it is open (?open=text,files); the press on its summary goes into the address, and its content is
    // only made when it is open.
    function Fold(h, key, title, open, o, children) {
        return h("details", {key: "f:" + key, id: "sec-" + key, style: S.fold, open: open ? true : undefined,
            onToggle: typeof o.onFold === "function" ? (e) => { if (e.target && e.target.open !== open) o.onFold(key, !!e.target.open); } : undefined},
            h("summary", {style: S.summary}, title), open ? children : null);
    }

    // The page of one playbook, from the top: its name with what it is (agreed, archived, standing agreement); what waits for the viewer on it; its latest runs; the start; the
    // steps; the README; then the folds (text, files, changes, versions, agreement and standing, what the agreement does not protect against). `d` is what the server gave, `o`
    // the parts that are components (`o.start`, `o.runs`, `o.archiveAsk`, `o.readme`, `o.files`) and the moves; the folds that are open are `o.open` (from the address).
    function PlaybookPageView(h, d, o) {
        const v = d.version, open = Array.isArray(o.open) ? o.open : [], badges = playbookBadges(d.agreement, d.standing, d.archive);
        const waits = (Array.isArray(d.waits) ? d.waits : []).filter((r) => r && typeof r === "object" && r.playbook === d.name);
        const fold = (key, title, children) => Fold(h, key, title, open.includes(key), o, children);
        const same = Array.isArray(d.versions) ? d.versions : [];
        return [
            h("div", {key: "t", style: {display: "flex", flexWrap: "wrap", alignItems: "center", gap: 8}}, h("h1", {style: {fontSize: 20, margin: "0 0 4px"}}, d.name),
                badges.map((b) => h("span", {key: b.word, style: S.badge(b.tone)}, b.word))),
            h("div", {key: "m", style: S.muted}, v ? "Version " + v.n + " · shared by " + o.account(v.shared_by) + " · " + when(v.shared_at) : ""),
            d.oneError ? Note(h, d.oneError, true) : null,
            waits.length ? h("div", {key: "w"}, h("h2", {style: S.h2}, "Waiting for you on this playbook"), WaitsView(h, waits, o)) : null,
            h("div", {key: "r"}, h("h2", {style: S.h2}, "Runs"), o.runs),
            h("div", {key: "s"}, h("h2", {style: S.h2}, "Start"), o.start),
            v ? [
                h("h2", {key: "sh", style: S.h2}, "Steps"),
                StepsView(h, stepRows(v.plan, v.variant_order), v.plan_errors),
                o.readme ? h("div", {key: "rd"}, h("h2", {style: S.h2}, "README"), o.readme) : null,
                fold("text", "Playbook text", h("pre", {style: S.pre}, v.text)),
                fold("files", "Files", (o.files || []).length ? o.files : Note(h, "This version has no other files.")),
                fold("changes", "Changes", [same.length > 1 ? h("div", {key: "dp", style: S.muted}, "Compare version ", h("select", {value: d.cmp, "aria-label": "version to compare with", onChange: (e) => o.onCompare(Number(e.target.value))},
                    same.filter((x) => x.n !== v.n).map((x) => h("option", {key: x.n, value: x.n}, String(x.n)))), " with version " + v.n) : Note(h, "Only one version so far."),
                    d.diff ? (d.diff.error ? Note(h, d.diff.error, true) : d.diff.loading ? Note(h, "loading…") : DiffView(h, d.diff.data)) : null]),
            ] : (d.loading ? Note(h, "loading…") : null),
            fold("versions", "Versions", VersionsView(h, same, v ? v.n : 0, o.onPick)),
            fold("agreement", "Agreement, standing agreement and archive", [
                d.agreementError ? Note(h, d.agreementError, true) : h("div", {key: "ag"}, h("h3", {style: S.h2}, "Agreement"), AgreementView(h, d.agreement, {threats: false})),
                h("div", {key: "sa"}, h("h3", {style: S.h2}, "Standing agreement"), StandingView(h, d.standing, {href: o.href, nav: o.nav})),
                h("div", {key: "ar"}, h("h3", {style: S.h2}, "Archive"), ArchiveView(h, archiveNote(d.name, d.archive), !!o.archiveAsk), o.archiveAsk || null)]),
            fold("threats", "What the agreement does not protect against", h("div", {style: S.muted}, THREATS)),
        ];
    }

    function StartView(h, st, o) {
        return h("div", {style: S.box},
            h("strong", {}, "Start a run"),
            h("div", {style: S.muted}, "Start only asks. The plugin checks who you are and the bounds, makes the run and orders its go card in the run's thread; an approver presses the go there. Nothing starts from this page."),
            h("div", {}, h("div", {style: S.muted}, "Thread: the id of the post the thread starts at, or the link to it (the starter opens the thread; the plugin's bot never opens one)"),
                h("input", {type: "text", value: str(st.thread), placeholder: "post id or link", "aria-label": "thread of the run", style: S.input, onChange: (e) => o.onThread(e.target.value)})),
            st.hasBlock || st.hasConcept ? h("div", {}, h("div", {style: S.muted}, st.hasBlock ? "Values, one NAME=value per line — checked again on the server against the bounds of the concept"
                : st.template ? "This playbook is a template: every run needs its own values, and all of them are required (" + (Array.isArray(st.names) ? st.names.map(str).join(", ") : "") + "), one NAME=value per line. The approver sees them on the go card."
                    : "Values, one NAME=value per line. An empty box runs the version as agreed; to change a value give all of them: " + (Array.isArray(st.names) ? st.names.map(str).join(", ") : "") + ". The approver sees them on the go card."),
                h("textarea", {value: str(st.text), rows: 4, style: S.pre, onChange: (e) => o.onText(e.target.value)})) : null,
            h("button", {style: S.chip, disabled: !!st.busy, onClick: o.onStart}, st.busy ? "asking…" : "Start"),
            st.error ? Note(h, str(st.error), true) : null,
            st.result ? h("div", {}, str(st.result.message), " ", h("button", {style: S.link, onClick: () => o.open(str(st.result.run))}, "Run " + str(st.result.run))) : null);
    }


    // The category of a playbook: the folder the server gives (a playbook from git), else the part of the name before its first "-" when at least two
    // playbooks of the list share it; "" otherwise. The plan format has no category header, so none is read from the text.
    const prefixOf = (name) => { const n = str(name), i = n.indexOf("-"); return i > 0 ? n.slice(0, i) : ""; };
    function prefixCounts(list) {
        const counts = new Map();
        (Array.isArray(list) ? list : []).forEach((p) => { if (p && typeof p === "object" && !str(p.category)) { const x = prefixOf(p.name); if (x) counts.set(x, (counts.get(x) || 0) + 1); } });
        return counts;
    }
    function categoryOf(p, counts) {
        const c = str(p.category);
        if (c) return c;
        const x = prefixOf(p.name);
        return x && counts && counts.get(x) >= 2 ? x : "";
    }

    // The playbooks that match the search (the name, the title or the goal, any case) and the category chosen ("" for any).
    function filterPlaybooks(list, q, cat) {
        const all = (Array.isArray(list) ? list : []).filter((p) => p && typeof p === "object"), counts = prefixCounts(all), needle = str(q).trim().toLowerCase();
        return all.filter((p) => (!needle || [p.name, p.title, p.goal].some((t) => str(t).toLowerCase().includes(needle))) && (!cat || categoryOf(p, counts) === cat));
    }
    // A sorted copy: by name, by the time of the last version (newest first) or by the number of runs (most first, then by name).
    function sortPlaybooks(list, sort) {
        const by = (a, b) => (str(a.name) < str(b.name) ? -1 : str(a.name) > str(b.name) ? 1 : 0);
        const f = sort === "changed" ? (a, b) => (Number(b.shared_at) || 0) - (Number(a.shared_at) || 0) || by(a, b)
            : sort === "runs" ? (a, b) => (Number(b.runs) || 0) - (Number(a.runs) || 0) || by(a, b) : by;
        return (Array.isArray(list) ? list : []).slice().sort(f);
    }
    // The groups of a list in the order of the category names, the playbooks of no category first; `counts` is of the whole list when the list is a cut of it.
    function categoryGroups(list, counts) {
        const by = new Map(), all = (Array.isArray(list) ? list : []).filter((p) => p && typeof p === "object"), cnt = counts || prefixCounts(all);
        all.forEach((p) => {
            const c = categoryOf(p, cnt);
            if (!by.has(c)) by.set(c, []);
            by.get(c).push(p);
        });
        return Array.from(by.keys()).sort().map((c) => ({category: c, items: by.get(c)}));
    }

    const normName = (t) => str(t).toLowerCase().replace(/[-_\s]+/g, " ").trim();
    // One playbook as a card: its name (a link), its title and goal, and one line of meta.
    function PlaybookCard(h, p, o) {
        return h("div", {key: p.name, style: S.card},
            h("div", {style: S.cardHead}, NavLink(h, o, encodeURIComponent(str(p.name)), str(p.name), Object.assign({}, S.link, S.title), () => o.openPlaybook(p.name)),
                p.title && normName(p.title) !== normName(p.name) ? h("span", {style: S.muted}, str(p.title)) : null,
                p.gone ? h("span", {style: S.warn}, "gone from the repository") : null,
                p.archived ? h("span", {style: S.warn}, "archived") : null),
            p.goal ? h("div", {}, str(p.goal)) : null,
            h("div", {style: S.muted}, `version ${str(p.version)} · ${p.source === "git" ? "from git, commit " + str(p.source_sha).slice(0, 12) : o.account(p.shared_by)} · `,
                Time(h, p.shared_at, o.now, "changed ") || "", " · ", Number(p.runs) > 0 && o.href instanceof Function && o.nav instanceof Function
                    ? NavLink(h, o, "runs?playbook=" + encodeURIComponent(str(p.name)), `${Number(p.runs)} run${Number(p.runs) === 1 ? "" : "s"}`, S.link, () => {})
                    : `${Number(p.runs) || 0} run${Number(p.runs) === 1 ? "" : "s"}`));
    }

    // The playbooks of the front page: the search, the sort, the category, then the groups (a fold each) and an empty state. The address holds all of it.
    function PlaybooksPanel(h, list, st, o) {
        const all = Array.isArray(list) ? list : [], counts = prefixCounts(all);
        const shown = sortPlaybooks(filterPlaybooks(all, st.q, st.cat), st.sort);
        const cats = Array.from(new Set(all.map((p) => categoryOf(p, counts)).filter(Boolean))).sort();
        const vis = visiblePlaybooks(shown, st), groups = categoryGroups(vis.rows, counts);
        return h("div", {},
            h("div", {style: S.bar},
                h("input", {type: "search", value: st.q, placeholder: "Search name, title or goal", "aria-label": "search playbooks", style: S.input, onChange: (e) => o.go({q: e.target.value}, true)}),
                Chips(h, "Sort", [["name", "Name"], ["changed", "Recently changed"], ["runs", "Most runs"]], st.sort, (v) => o.go({sort: v})),
                cats.length ? h("label", {style: S.muted}, " category ", h("select", {style: S.input, value: st.cat, "aria-label": "category", onChange: (e) => o.go({cat: e.target.value})},
                    h("option", {key: "", value: ""}, "all"), cats.map((c) => h("option", {key: c, value: c}, c)))) : null,
                h("button", {style: Object.assign({}, S.chip, st.archived ? S.chipOn : null), "aria-pressed": !!st.archived, onClick: () => o.go({archived: st.archived ? "" : "1"})}, "Archived"),
                h("span", {style: S.muted}, shown.length === all.length ? `${all.length} playbooks` : `${shown.length} of ${all.length} playbooks`)),
            !shown.length ? h("div", {style: S.muted}, all.length ? h("span", {}, `No playbook matches ${st.q ? "“" + st.q + "”" : "this filter"}. `,
                    h("button", {style: S.link, onClick: () => o.go({q: "", cat: ""})}, "Clear the search"))
                : st.archived ? "No playbook is archived." : "No playbook yet. Share one with `aipb playbook share <name>`, or point the plugin at a repository.")
                : groups.map((g) => h("details", {key: "c:" + g.category, open: true, style: S.fold},
                    h("summary", {style: S.summary}, g.category ? g.category + "/" : "Other", h("span", {style: S.muted}, ` · ${g.items.length}`)),
                    g.items.map((p) => PlaybookCard(h, p, o)))),
            vis.hidden ? h("div", {style: S.bar}, h("button", {style: S.chip, onClick: () => o.go({all: "1"})}, `Show all ${shown.length} playbooks`)) : null,
            st.all && shown.length > PLAYBOOKS_SHOWN && !str(st.q).trim() && !st.cat ? h("div", {style: S.bar}, h("button", {style: S.chip, onClick: () => o.go({all: ""})}, `Show the first ${PLAYBOOKS_SHOWN}`)) : null);
    }

    // The import of playbooks from git as the page tells it: the source, the state (imported, failed, held) with its time and its reason,
    // what was not taken and what is gone. The token and the webhook secret are never in what the server sends, only whether they are set.
    function SourceView(h, s, o) {
        if (!s || typeof s !== "object" || (!s.configured && !s.config_error)) return null;
        const place = `${str(s.kind)} ${str(s.repo)} @ ${str(s.ref)}${s.root ? " · folder " + str(s.root) : ""}`;
        const state = s.status === "failed" ? h("div", {style: S.warn}, `The last import failed ${when(s.at)}${Number(s.fails) > 1 ? ` (${Number(s.fails)} times in a row)` : ""}: ${str(s.error)}. The playbooks below are the stored copies; the next look is ${when(s.next_at)}.`)
            : s.status === "held" ? h("div", {style: S.warn}, `${str(s.error)}`)
            : s.status === "ok" ? h("div", {style: S.muted}, `Commit ${str(s.last_sha).slice(0, 12)} imported ${when(s.ok_at)}.`)
            : h("div", {style: S.muted}, "Nothing has been imported yet.");
        return h("div", {style: S.box},
            h("strong", {}, "Playbooks from git"), h("span", {style: S.muted}, " · " + place),
            s.config_error ? h("div", {style: S.warn}, str(s.config_error)) : null,
            state,
            (s.problems || []).map((x, i) => h("div", {key: "p" + i, style: S.warn}, "Not taken: " + str(x))),
            (s.gone || []).length ? h("div", {style: S.muted}, "Gone from the repository (no new runs, their runs go on): " + s.gone.map(str).join(", ")) : null,
            s.can_reimport && s.status === "held" && o && o.onReimport ? h("button", {style: S.chip, onClick: o.onReimport}, "Re-import the head of the branch") : null);
    }

    // ── the stateful shell ───────────────────────────────────────────────────────────────────────────────────────
    const lib = {WithdrawAskView, centreHref, oldAddress, askRequest, askLabel, askTitle, askRefusedCard, batchOf, batchRequest, BatchAskView, BatchPanel, BATCH_LABEL, shareUrl, SHARE_MS, AskView, ASK_WHY_MAX, copyAddress, ShareView, playbooksPath, archiveNote, cancelHint, ArchiveView, rangeBad, dayTime, runsFiltered, viewOf, permissionIdOf, PermissionView, grantIdOf, GrantView, StandingView, TabBar, plainClick, Link, permalink, valueRows, shortHash, keepData, shouldPoll, waitsStamp, waitsAfter, waitsForced, COUNTS_PATH, countOf, proofLabel, endingOf, cardLink, askedOf, askedAll, waitsLabel, waitsPath, askedWhat, runTitle, runViewState, filterTimeline, NavLink, AskedView, EndingView, RunCrumbs, ChatLinks, ValuesTable, settled, scopeState, needsClamp, joinDot, visiblePlaybooks, localTime, agoWords, stepLabel, shortId, actorOf, doOf, badgeOf, queryOf, listState, queryString, pageOf, runsPath, waitsPage, RunsPanel, RunRowView, RunTabs, RUN_TABS, SortHeads, sortOf, sortClick, openSections, openAfter, OPEN_KEYS, playbookBadges, PlaybookPageView, Fold, WAIT_WORDS, ORDER_WORDS, FilterBar, filterTokens, parseFilter, PageFrame, Segment, StepStrip, stepJobs, selectedStep, Pipeline, JobLog, stepStateOf, stripOf, STEP_STATES, runDuration, clock, CSS, Badge, Time, Chips, isFinished, contrast, readable, filterPlaybooks, sortPlaybooks, categoryOf, PlaybookCard, PlaybooksPanel, parseValuesText, startValuesText, threadIdOf, runRequestBody, makePost, StartView, makeAccounts, makeGet, splitReadme, tooBig, themeOf, pickTheme, OWN_DARK, nameOf, runIdOf, runRow, timeline, ago, runGroups, categoryGroups, SourceView, GroupedRunsView, WaitsView, stateWord, RunsView, RunPageView, stepRows, frameRows, FrameView, humanSize, fileView, when, ClocksView, ClocksLine, StepsView, AgreementView, DiffView, VersionsView, FileBody, Note, S, TEXT_LIMIT};
    if (typeof window === "undefined" || !window.registerPlugin) {
        if (typeof module !== "undefined") module.exports = lib;   // the Node tests
        return;
    }

    const React = window.React;
    const h = React.createElement;
    const root = () => (window.basename || "").replace(/\/$/, "");
    const API = () => `${root()}/plugins/${ID}/api/v1`;
    const get = makeGet((url, init) => fetch(url, init), "");
    const api = (path, as) => get(API() + path, as);
    const csrfToken = () => { const m = /(?:^|;\s*)MMCSRF=([^;]*)/.exec(document.cookie || ""); return m ? decodeURIComponent(m[1]) : ""; };
    const postApi = (path, body) => makePost((url, init) => fetch(url, init), API(), csrfToken)(path, body);

    let mmStore = null;
    const pref = (name, d) => { const p = mmStore && mmStore.getState().entities.preferences.myPreferences[`pp_${ID}--${name}`]; return (p && p.value) || d; };
    const mmTheme = () => { const cs = getComputedStyle(document.documentElement); return themeOf((n) => cs.getPropertyValue(n)); };
    const currentTheme = () => pickTheme(pref("theme", "mattermost"), mmTheme());
    const listeners = new Set();
    let last = "";
    // Mattermost applies the theme's variables after the store changes: look again a little later too
    function recheck() { const t = JSON.stringify(currentTheme()); if (t !== last) { last = t; listeners.forEach((f) => f()); } }
    function onStore() { recheck(); setTimeout(recheck, 50); setTimeout(recheck, 400); }
    function useTheme() {
        const [t, setT] = React.useState(currentTheme());
        React.useEffect(() => { const f = () => setT(currentTheme()); listeners.add(f); f(); return () => listeners.delete(f); }, []);
        return t;
    }
    // The state of a fetch belongs to the path it was made for: on the render right after the path changed, the state still held the
    // answer of the previous path (a waits list read as the page of all runs) and the view broke. Another path's state is "loading".
    function settled(st, path) { return st && st.path === path ? st : {loading: true, path}; }
    function useGet(path, as) {
        const [st, setSt] = React.useState({loading: true, path});
        React.useEffect(() => {
            let live = true;
            setSt({loading: true, path});
            if (!path) return undefined;
            api(path, as).then((data) => live && setSt({data, path}), (error) => live && setSt({error: error.message || "failed", path}));
            return () => { live = false; };
        }, [path]);
        return settled(st, path);
    }
    const accountListeners = new Set();
    const account = makeAccounts((id) => mmStore && mmStore.getState().entities.users.profiles[id],
        (id) => get(`${root()}/api/v4/users/${encodeURIComponent(id)}`), () => accountListeners.forEach((f) => f()));
    // a view that shows names draws again when a missing profile has arrived
    function useAccounts() {
        const [, bump] = React.useState(0);
        React.useEffect(() => { const f = () => bump((x) => x + 1); accountListeners.add(f); return () => accountListeners.delete(f); }, []);
    }

    function FileBox({name, n, f, open0}) {
        const [open, setOpen] = React.useState(!!open0);
        const big = tooBig(f);
        const q = open && !big ? `/playbooks/${encodeURIComponent(name)}/versions/${n}/file?key=${encodeURIComponent(f.key)}` : "";
        const st = useGet(q, "bytes");
        const sha = str(f.sha256);
        const view = big ? {kind: "big", size: f.size, sha} : st.data ? fileView(st.data, sha) : null;
        return h("details", {style: S.box, open: open || undefined, onToggle: (e) => setOpen(e.target.open)},
            h("summary", {}, f.path, h("span", {style: S.muted}, ` · ${f.key}${f.exec ? " · executable" : ""} · sha256 ${sha.slice(0, 12)}`)),
            open ? (st.error ? Note(h, st.error, true) : FileBody(h, view)) : null);
    }

    // The page of one playbook is keyed by its name: another name starts with fresh state (version picks do not carry over).
    function Page() {
        const [, setTick] = React.useState(0);  // the product's route stays mounted when the address changes inside it
        React.useEffect(() => {
            const rerender = () => setTick((t) => t + 1);
            const bh = window.WebappUtils && window.WebappUtils.browserHistory;
            const unlisten = bh && bh.listen ? bh.listen(rerender) : null;
            window.addEventListener("popstate", rerender);
            return () => { if (typeof unlisten === "function") unlisten(); window.removeEventListener("popstate", rerender); };
        }, []);
        const v = viewOf(location.pathname);
        if (v.view === "run") return h(RunPage, {key: "run:" + v.id, id: v.id});
        if (v.view === "permission") return h(PermissionPage, {key: "permission:" + v.id, id: v.id});
        if (v.view === "grant") return h(GrantPage, {key: "grant:" + v.id, id: v.id});
        if (v.view === "playbooks") return h(List, null);   // the front page: what waits for you, then the catalog
        if (v.view === "runs") return h(RunsTab, null);
        return h(PageFor, {key: v.name || "none", name: v.name});
    }

    // The centre of the channel area is the only door of the page: every link and every move the pages make stays on that base.
    const relPath = (to) => centreHref("", to);
    const hrefOf = (to) => centreHref(root(), to);   // the real address of a page of the plugin, for a link
    // An old /aipb address (the product page, removed) is replaced by the centre address at once, its query and hash kept, so old links keep working.
    function redirectOld() {
        if (typeof location === "undefined") return;
        const target = oldAddress(location.pathname, location.search, location.hash, root());
        if (!target) return;
        const bh = window.WebappUtils && window.WebappUtils.browserHistory;
        if (bh && bh.replace) bh.replace(target); else location.replace(root() + target);
    }
    function go(to) {
        const bh = window.WebappUtils && window.WebappUtils.browserHistory;
        if (bh) bh.push(relPath(to)); else location.assign(hrefOf(to));
    }
    const openPlaybook = (name) => go(encodeURIComponent(name));
    const openRun = (id) => go("run/" + encodeURIComponent(id));

    // The address as state: a change of the filter, the search, the page or the chosen version goes into the query (a search as one is typed replaces the
    // entry, the rest adds one), so a reload, a pasted link and Back keep the place. The path is kept as it is.
    function navigate(changes, replace) {
        const bh = window.WebappUtils && window.WebappUtils.browserHistory;
        const rel = location.pathname.startsWith(root()) ? location.pathname.slice(root().length) : location.pathname;
        const url = rel + queryString(location.search, changes);
        if (bh && (replace ? bh.replace : bh.push)) (replace ? bh.replace : bh.push)(url);
        else { history[replace ? "replaceState" : "pushState"](null, "", root() + url); window.dispatchEvent(new PopStateEvent("popstate")); }
    }
    const copyText = (t) => { try { navigator.clipboard.writeText(t); } catch (e) { /* no clipboard */ } };
    const nowSec = () => Math.floor(Date.now() / 1000);

    // Every view of the plugin has the same bar of tabs on top; `active` is the tab it belongs to.
    const frame = (theme, active, children, extra, exact) => PageFrame(h, theme, active, children, {href: hrefOf, nav: go, exact, extra, share: h(Share, {key: "share"})});

    // The state of the Share button is its own: the address is read at the press, so a filter changed a moment ago is in it.
    function Share() {
        const [st, setSt] = React.useState({phase: "idle", url: ""});
        const timer = React.useRef(null);
        React.useEffect(() => () => { if (timer.current) clearTimeout(timer.current); }, []);
        const onShare = () => {
            const url = shareUrl(location);
            copyAddress(navigator.clipboard, url).then((phase) => {
                setSt({phase, url});
                if (timer.current) clearTimeout(timer.current);
                if (phase === "copied") timer.current = setTimeout(() => setSt({phase: "idle", url: ""}), SHARE_MS);
            });
        };
        return ShareView(h, st, {onShare});
    }

    // The request for a card (AskView) with its own state. It posts to the plugin, which has its bot draw the card; the page is read again afterwards, so
    // that the card the server holds is shown, and a refusal says why (the run is over, a card is asked for already, the viewer may not).
    function AskBox({kind, target, state, card, onDone}) {
        const [st, setSt] = React.useState({open: false, text: "", busy: false, error: "", card: ""});
        const send = () => {
            setSt((x) => Object.assign({}, x, {busy: true, error: ""}));
            const done = typeof onDone === "function" ? onDone : () => {};
            const req = askRequest(kind, target, state, st.text);
            postApi(req.path, req.body)
                .then((r) => { setSt({open: false, text: "", busy: false, error: "", card: str(r.card)}); done(); },
                    (e) => { setSt((x) => Object.assign({}, x, {busy: false, error: e.message, card: askRefusedCard(e, x.card)})); done(); });
        };
        return AskView(h, st, {key: "ask:" + kind + ":" + target, label: askLabel(kind, state), title: askTitle(kind, state), field: kind === "cancel" ? "Reason" : "", card, root: root(), who: kind.startsWith("withdraw") ? "Confirmers" : "approvers",
            onOpen: () => setSt((x) => Object.assign({}, x, {open: true})), onClose: () => setSt((x) => Object.assign({}, x, {open: false, error: ""})),
            onText: (t) => setSt((x) => Object.assign({}, x, {text: t})), onSend: send});
    }

    // The batch request of the Stale tab, with its own state; the page is read again afterwards so that the card the server holds is shown.
    function BatchBox({ids, onDone}) {
        const [st, setSt] = React.useState({open: false, text: "", thread: "", busy: false, error: "", card: ""});
        const send = () => {
            setSt((x) => Object.assign({}, x, {busy: true, error: ""}));
            const req = batchRequest(ids, st.text, st.thread);
            postApi(req.path, req.body)
                .then((r) => { setSt((x) => Object.assign({}, x, {open: false, busy: false, error: "", card: str(r.card)})); onDone(); },
                    (e) => { setSt((x) => Object.assign({}, x, {busy: false, error: e.message, card: askRefusedCard(e, x.card)})); onDone(); });
        };
        return BatchAskView(h, st, {root: root(), count: ids.length, onOpen: () => setSt((x) => Object.assign({}, x, {open: true})), onClose: () => setSt((x) => Object.assign({}, x, {open: false, error: ""})),
            onText: (t) => setSt((x) => Object.assign({}, x, {text: t})), onThread: (t) => setSt((x) => Object.assign({}, x, {thread: t})), onSend: send});
    }

    const askOf = (r) => h(AskBox, {key: "ask:" + r.id, kind: "cancel", target: r.id});   // the actions cell of a run that is not finished (the row shows it only to who may)
    const LATEST_RUNS = 5;   // the runs a playbook's page lists before the way to all of them

    // The runs: all of them (the Runs tab) or those of one playbook; the filter and the page are in the address.
    function RunsSection({base, fixedPlaybook}) {
        const st = scopeState(listState(location.search), fixedPlaybook);
        const path = rangeBad(st) ? "" : runsPath(base, st, PAGE_SIZE);   // a period that ends before it begins is not asked
        const res = useGet(path, st.status === "mine" ? undefined : "page"), clocks = useGet("/clocks");
        const [filterError, setFilterError] = React.useState("");
        // the counts of the tabs come with the list itself (the same filters); what waits for the viewer is its own short list, asked once
        const waits = useGet(st.status === "mine" ? "" : "/runs?waits=me");
        const mineRows = st.status === "mine" ? res.data : waits.data;
        const mine = Array.isArray(mineRows) ? mineRows.filter((x) => x && (!st.playbook || x.playbook === st.playbook)).length : undefined;
        const c = res.data && res.data.counts;
        const counts = c ? {all: c.all, active: c.active, waits: c.waiting, finished: c.finished, stale: c.stale, mine} : {mine};
        const now = nowSec();
        let data = null;
        if (res.data) data = st.status === "mine" ? waitsPage(res.data, st, PAGE_SIZE) : res.data;
        const clamp = data && st.status !== "mine" ? needsClamp(data.total, st.page, PAGE_SIZE) : 0;   // a page past the last: the address goes to the last page
        React.useEffect(() => { if (clamp) navigate({page: clamp}, true); }, [clamp]);
        const tabHref = (changes) => root() + location.pathname.slice(root().length) + queryString(location.search, changes);
        const o = {now, open: openRun, openPlaybook, copy: copyText, fixedPlaybook, go: navigate, href: hrefOf, nav: go, error: res.error, account, counts, tabHref, filterError, setFilterError, ask: askOf, batchAsk: (plan) => h(BatchBox, {key: "batch:" + plan.ids.join(","), ids: plan.ids, onDone: () => {}}), root: root()};
        return h("div", {}, ClocksView(h, clocks.data),
            path && (res.loading || clamp) ? h("div", {key: "load"}, RunTabs(h, st.status, o), Note(h, "loading…")) : RunsPanel(h, st, data || {rows: [], total: 0}, o),   // a refused ask keeps the filters on screen, with the words
            ClocksLine(h, clocks.data, now));
    }

    // The runs that wait for the viewer, at the top of the front page.
    function WaitsSection({waits}) {
        return waits.loading ? Note(h, "loading…") : waits.error ? Note(h, waits.error, true) : WaitsView(h, waits.data, {now: nowSec(), open: openRun, openPlaybook, copy: copyText, href: hrefOf, nav: go, root: root()});
    }

    function RunPage({id}) {
        const theme = useTheme();
        useAccounts();
        const [again, setAgain] = React.useState(0), [ping, setPing] = React.useState({}), [refreshedAt, setRefreshedAt] = React.useState(0);
        const [, tickNow] = React.useState(0);
        const last = React.useRef(null), lastWaits = React.useRef(null);
        const fresh = useGet(`/runs/${encodeURIComponent(id)}?n=${again}`), clocks = useGet("/clocks");
        const [waitsSeen, setWaitsSeen] = React.useState({stamp: "", n: 0});
        const freshWaits = useGet(`/runs?waits=me&n=${waitsSeen.n}`);   // what is asked of the viewer: read again when the run has moved, so a card that was pressed stops being asked
        React.useEffect(() => { setWaitsSeen((prev) => waitsAfter(prev, fresh.data)); }, [fresh.data]);
        if (fresh.data) last.current = fresh.data;
        if (freshWaits.data) lastWaits.current = freshWaits.data;
        const st = keepData(fresh, last.current);   // a refresh keeps the page as it is until the new answer comes
        const refresh = () => { setAgain((n) => n + 1); setWaitsSeen(waitsForced); };
        const lost = !!(fresh.error && !last.current);   // a run that cannot be loaded is not asked for again by the clock
        React.useEffect(() => { if (fresh.data) setRefreshedAt(nowSec()); }, [fresh.data]);
        const finished = !!(st.data && isFinished(stateWord(st.data.state)));
        React.useEffect(() => {
            if (finished || lost) return undefined;
            const t = setInterval(() => { if (!document.hidden) tickNow((n) => n + 1); }, 5000);   // only the "updated N s ago" words
            return () => clearInterval(t);
        }, [finished, lost]);
        React.useEffect(() => { const t = st.data ? runTitle(st.data) : ""; if (!t) return undefined; const old = document.title; document.title = t; return () => { document.title = old; }; }, [st.data && runTitle(st.data)]);
        React.useEffect(() => {
            if (finished || lost) return undefined;
            const tick = () => { if (shouldPoll(st.data && st.data.state, !document.hidden)) setAgain((n) => n + 1); };
            const timer = setInterval(tick, REFRESH_SECONDS * 1000);
            const seen = () => { if (!document.hidden) tick(); };
            document.addEventListener("visibilitychange", seen);
            return () => { clearInterval(timer); document.removeEventListener("visibilitychange", seen); };
        }, [finished, lost]);
        const onPing = (step) => {
            setPing({busy: true});
            postApi(`/runs/${encodeURIComponent(id)}/ping`, {step})
                .then((r) => { setPing({result: str(r.delivered)}); setAgain((n) => n + 1); }, (e) => setPing({error: e.message}));
        };
        const box = (children) => frame(theme, "runs", children, ClocksView(h, clocks.data), false);
        if (st.loading) return box(Note(h, "loading…"));
        if (st.error) return box([RunCrumbs(h, {playbook: "", short: shortId(id)}, {href: hrefOf, nav: go}), Note(h, st.error === "not found" ? "No run with this id has been mirrored." : "Could not load: " + st.error, true)]);
        return box([RunPageView(h, st.data, {account, openPlaybook, ping, onPing, now: nowSec(), copy: copyText, href: hrefOf, nav: go, root: root(), refreshedAt, refreshFailed: fresh.error && last.current ? fresh.error : "", search: location.search, onToggleEvents: (open) => navigate({events: open ? 1 : ""}, true), asked: askedAll(lastWaits.current, id), onRefresh: refresh,
            ask: h(AskBox, {key: "ask:cancel:" + id, kind: "cancel", target: id, card: st.data.cancel_card, onDone: refresh})}), ClocksLine(h, clocks.data, nowSec())]);
    }

    // Start: the one new button of the page. It posts a request; the answer says the run waits for its go (or for an agreement).
    function StartBox({name}) {
        const info = useGet(`/playbooks/${encodeURIComponent(name)}/standing`);
        const [typed, setText] = React.useState(null);   // null: the person has not written yet, the box shows what the version asks for
        const text = typed === null ? startValuesText(info.data) : typed;
        const [thread, setThread] = React.useState("");
        const [busy, setBusy] = React.useState(false);
        const [result, setResult] = React.useState(null);
        const [error, setError] = React.useState("");
        const start = () => {
            const req = runRequestBody(text, thread);
            setResult(null);
            if (req.error) { setError(req.error); return; }
            setBusy(true); setError("");
            postApi(`/playbooks/${encodeURIComponent(name)}/runs`, req.body)
                .then((r) => { setResult(r); setBusy(false); }, (e) => { setError(e.message); setBusy(false); });
        };
        const d = info.data || {};
        return StartView(h, {hasBlock: !!d.has_block, hasConcept: !!d.has_concept, template: d.template === true, names: d.names, text, thread, busy, result, error}, {onText: setText, onThread: setThread, onStart: start, open: openRun});
    }

    function PermissionPage({id}) {
        const theme = useTheme();
        useAccounts();
        const [again, setAgain] = React.useState(0);
        const st = useGet(`/permissions/${encodeURIComponent(id)}` + (again ? `?n=${again}` : ""));
        const box = (children) => frame(theme, "playbooks", children, null, false);
        if (st.loading) return box(Note(h, "loading…"));
        if (st.error) return box(Note(h, st.error === "not found" ? "No standing agreement #" + id + " exists." : "Could not load: " + st.error, true));
        const withdrawAsk = st.data && st.data.may_withdraw === true && st.data.state === "active"
            ? h(AskBox, {key: "ask:withdraw:" + id, kind: "withdraw-standing", target: id, card: st.data.withdraw_open_card, onDone: () => setAgain((x) => x + 1)}) : null;
        return box(PermissionView(h, st.data, {now: nowSec(), href: hrefOf, nav: go, withdrawAsk}));
    }

    function GrantPage({id}) {
        const theme = useTheme();
        useAccounts();
        const [again, setAgain] = React.useState(0);
        const st = useGet(`/grants/${encodeURIComponent(id)}` + (again ? `?n=${again}` : ""));
        const box = (children) => frame(theme, "playbooks", children, null, false);
        if (st.loading) return box(Note(h, "loading…"));
        if (st.error) return box(Note(h, st.error === "not found" ? "No grant #" + id + " exists." : "Could not load: " + st.error, true));
        const withdrawAsk = st.data && st.data.may_withdraw === true && st.data.state === "active"
            ? h(AskBox, {key: "ask:withdraw:" + id, kind: "withdraw-grant", target: id, card: st.data.withdraw_open_card, onDone: () => setAgain((x) => x + 1)}) : null;
        return box(GrantView(h, st.data, {now: nowSec(), href: hrefOf, nav: go, withdrawAsk}));
    }

    // The five latest runs of a playbook, and the way to all of them: the Runs tab filtered by this playbook.
    function LatestRuns({name}) {
        const st = {status: "all", page: 1, rsort: "", order: "", playbook: name};
        const res = useGet(runsPath("/playbooks/" + encodeURIComponent(name) + "/runs", st, LATEST_RUNS), "page");
        const now = nowSec();
        if (res.loading) return Note(h, "loading…");
        if (res.error) return Note(h, res.error, true);
        const rows = res.data && Array.isArray(res.data.rows) ? res.data.rows : [], total = res.data ? Number(res.data.total) || 0 : 0;
        const o = {now, open: openRun, openPlaybook, copy: copyText, href: hrefOf, nav: go, account, ask: askOf, root: root()};
        return h("div", {}, rows.length ? RunsView(h, rows, o) : Note(h, "No run of this playbook yet."),
            h("div", {style: S.bar}, NavLink(h, o, "runs" + queryString("", {playbook: name}), "all runs of this playbook (" + total + ")", S.link, () => go("runs" + queryString("", {playbook: name})))));
    }

    function PageFor({name}) {
        const theme = useTheme();
        useAccounts();
        const vs = useGet(name ? `/playbooks/${encodeURIComponent(name)}/versions` : "");
        const q = queryOf(location.search);   // the version shown (?v=) and the one it is compared with (?from=) are in the address, and so are the folds that are open (?open=)
        const pick = parseInt(q.v, 10) > 0 ? parseInt(q.v, 10) : 0, from = parseInt(q.from, 10) > 0 ? parseInt(q.from, 10) : 0;
        const open = openSections(location.search);
        const setPick = (x) => navigate({v: x || ""}), setFrom = (x) => navigate({from: x || ""});
        const latest = vs.data && vs.data.length ? vs.data[vs.data.length - 1].n : 0;
        const n = pick || latest;
        const one = useGet(name && n ? `/playbooks/${encodeURIComponent(name)}/versions/${n}` : "");
        const cmp = from || (n > 1 ? n - 1 : 0);
        const agr = useGet(name ? `/playbooks/${encodeURIComponent(name)}/agreement` : "");
        const stand = useGet(name ? `/playbooks/${encodeURIComponent(name)}/standing` : "");
        const waits = useGet(waitsPath(name));
        const [archAgain, setArchAgain] = React.useState(0);
        const arch = useGet(name ? `/playbooks/${encodeURIComponent(name)}/archive?n=${archAgain}` : "");
        const diff = useGet(name && n && cmp && cmp !== n && (open.includes("changes") || from) ? `/playbooks/${encodeURIComponent(name)}/diff?from=${cmp}&to=${n}` : "");   // read only when it is to be seen
        const box = (children) => frame(theme, "playbooks", children, null, false);
        if (!name) return box(Note(h, "This address names no playbook. Open one from the list on the Playbooks page.", true));
        if (vs.loading) return box(Note(h, "loading…"));
        if (vs.error) return box(Note(h, vs.error === "not found" ? "No playbook named " + name + " has been shared." : "Could not load: " + vs.error, true));
        if (!vs.data.length) return box(Note(h, "Nothing has been shared under this name yet."));
        const v = one.data;
        const {readme, others} = splitReadme(v && v.files);
        const archived = arch.data && typeof arch.data.archived === "boolean";
        return box(PlaybookPageView(h, {name, version: v, versions: vs.data, cmp, agreement: agr.data, agreementError: agr.error, standing: stand.data, archive: arch.data,
            waits: Array.isArray(waits.data) ? waits.data : [], oneError: one.error, loading: one.loading, diff: cmp && cmp !== n && (open.includes("changes") || from) ? diff : null}, {
            open, account, href: hrefOf, nav: go, now: nowSec(), openPlaybook, root: root(), copy: copyText,
            onFold: (key, on) => navigate({open: openAfter(location.search, key, on)}, true), onCompare: (x) => navigate({from: x}), onPick: (x) => navigate({v: x, from: ""}),
            runs: h(LatestRuns, {key: "runs:" + name, name}), start: h(StartBox, {name, key: "start:" + name}),
            readme: readme && v ? h(FileBox, {name, n: v.n, f: readme, open0: true, key: v.n + "readme"}) : null,
            files: v ? others.map((f, i) => h(FileBox, {key: v.n + ":" + i, name, n: v.n, f})) : [],
            archiveAsk: archived ? h(AskBox, {key: "ask:archive:" + name, kind: "archive", target: name, state: arch.data.archived ? "off" : "on", card: arch.data.ask_card, onDone: () => setArchAgain((x) => x + 1)}) : null}));
    }

    // The Playbooks tab: the counts, what waits for the viewer, the source of the playbooks, the catalog.
    function List() {
        const theme = useTheme();
        useAccounts();
        const [again, setAgain] = React.useState(0);
        const ls = listState(location.search), st = useGet(playbooksPath(ls, again)), source = useGet("/source?n=" + again), waits = useGet("/runs?waits=me");
        const counts = useGet(COUNTS_PATH, "page");
        const [reimported, setReimported] = React.useState("");
        const reimport = () => postApi("/sources/import", {}).then(() => setAgain((x) => x + 1), (e) => setReimported(e.message || "the re-import failed"));
        const list = st.data || [];
        const nWaits = Array.isArray(waits.data) ? waits.data.length : "…";
        const head = (text, n) => h("h3", {style: {margin: "24px 0 8px"}}, text, h("span", {style: S.muted}, ` · ${n}`));
        return frame(theme, "playbooks", [
            h("div", {key: "ov", style: S.bar, "aria-label": "overview"}, [[(nWaits === "…" ? "…" : waitsLabel(nWaits)), nWaits !== 0 && nWaits !== "…" ? "wait" : "neutral", "runs?status=mine"], [countOf(counts, "active") + " active runs", "info", "runs?status=active"], [countOf(counts, "finished") + " finished", "ok", "runs?status=finished"],
                [(st.data ? list.length : "…") + " playbooks", "neutral"]].map(([t, tone, rel]) => (rel ? h("span", {key: t}, Link(h, hrefOf(rel), t, () => go(rel), Object.assign({}, S.badge(tone), {textDecoration: "none"}))) : h("span", {key: t, style: S.badge(tone)}, t)))),
            head("Waits for you", nWaits), h(WaitsSection, {key: "w", waits}),
            head("Playbooks", st.data ? list.length : "…"), SourceView(h, source.data, {onReimport: reimport}),
            reimported ? Note(h, reimported, true) : null,
            st.loading ? Note(h, "loading…") : st.error ? Note(h, st.error, true) : PlaybooksPanel(h, list, ls, {account, now: nowSec(), openPlaybook, go: navigate, href: hrefOf, nav: go})]);
    }

    // The Runs tab: every run, with its filters and its page in the address.
    function RunsTab() {
        const theme = useTheme();
        useAccounts();
        return frame(theme, "runs", h(RunsSection, {base: "/runs", fixedPlaybook: ""}));
    }

    // a glyph that exists in the compass-icons font of Mattermost 12.1.0 (clipboard-text-outline does not)
    const GLYPH = "icon-playlist-check";
    const Icon = () => h("i", {className: "icon " + GLYPH, style: {fontSize: 18}});
    // the icon of Mattermost's right-hand rail (the app bar): a checklist in the colour of the rail's icons, as a data URL (registerAppBarComponent takes a URL)
    const APP_ICON = "data:image/svg+xml,%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%20viewBox%3D%220%200%2024%2024%22%20fill%3D%22none%22%20stroke%3D%22%23ffffff%22%20stroke-opacity%3D%220.8%22%20stroke-width%3D%222%22%20stroke-linecap%3D%22round%22%20stroke-linejoin%3D%22round%22%3E%3Cpath%20d%3D%22M3%206l2%202%203-5M3%2012l2%202%203-5M3%2018l2%202%203-5%22%2F%3E%3Cpath%20d%3D%22M11%206h10M11%2012h10M11%2018h10%22%2F%3E%3C%2Fsvg%3E";

    const settings = () => ({
        uiName: "ai-playbooks", icon: GLYPH,
        sections: [{title: "Theme", settings: [{name: "theme", type: "radio", default: "mattermost", options: [
            {value: "mattermost", text: "Follow the Mattermost theme"}, {value: "playbooks", text: "The plugin's own dark theme"}]}]}],
    });

    class PluginClass {
        initialize(registry, store) {
            mmStore = store;
            // the centre of the channel area is the only door: no product page and no line of the product switcher
            const openCentre = () => {
                const bh = window.WebappUtils && window.WebappUtils.browserHistory;
                if (bh && bh.push) bh.push(`/plug/${ID}/`); else location.assign(root() + `/plug/${ID}/`);
            };
            // the app-bar icon (right-hand rail) and the channel-header button both open the page in the centre
            if (registry.registerAppBarComponent) registry.registerAppBarComponent({iconUrl: APP_ICON, action: openCentre, tooltipText: "Playbooks"});
            registry.registerChannelHeaderButtonAction(h(Icon), openCentre, "Playbooks", "Playbooks");
            registry.registerCustomRoute && registry.registerCustomRoute("/run/:id", Page);
            registry.registerCustomRoute && registry.registerCustomRoute("/permission/:id", Page);
            registry.registerCustomRoute && registry.registerCustomRoute("/grant/:id", Page);
            registry.registerCustomRoute && registry.registerCustomRoute("/:name", Page);
            registry.registerCustomRoute && registry.registerCustomRoute("/", Page);
            registry.registerUserSettings && registry.registerUserSettings(settings());
            redirectOld();
            if (typeof window !== "undefined" && window.addEventListener) window.addEventListener("popstate", redirectOld);
            store.subscribe(onStore);
        }
    }
    window.registerPlugin(ID, new PluginClass());
})();
