package main

import (
	"strconv"
	"strings"
)

// The addresses of the pages (design.md, Decision 31): a link in a post or a card is the server's SiteURL setting and the page's path; when the
// site is not known there is no link at all — a relative or a broken one is worse than none. The Python tool builds the same two links
// (src/aipb/plan_links.py); tests/vectors/links.json is run by both.

// maxLink is the longest link there is: a card's text has 300 characters and the words before the link need their room.
const maxLink = 200

// siteChar is what a base of links is made of: letters, digits and `-._~:/%`. No `@`, `;`, `|`, back-tick or space: a card clears them
// out of its text, and the link in it would no longer be the one that was built.
func siteChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~:/%", c) >= 0
}

// siteBase is a site URL as a base of links: no spaces around, no trailing slash; "" for what is not an address of a page's host (no
// http or https scheme, no host, a query or a fragment, a user name, any character a URL does not need).
func siteBase(site string) string {
	site = strings.TrimSpace(site)
	rest, ok := strings.CutPrefix(site, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(site, "http://")
	}
	if !ok || rest == "" || rest[0] == '/' {
		return ""
	}
	for i := 0; i < len(rest); i++ {
		if !siteChar(rest[i]) {
			return ""
		}
	}
	return strings.TrimRight(site, "/")
}

// pagePart is one segment of a page's path: every byte but a letter, a digit and `-._~` as %XX, so that no name or id can leave its place.
func pagePart(s string) string {
	if s == "" || s == "." || s == ".." {
		return ""
	}
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

// PlaybookLink is the link of a playbook's page on the site, "" when the site or the name is not usable.
func PlaybookLink(site, name string) string {
	base, part := siteBase(site), pagePart(name)
	if base == "" || part == "" {
		return ""
	}
	return fitLink(base + "/plug/" + pluginID + "/" + part)
}

// fitLink is the link, or "" when it is too long for a card.
func fitLink(link string) string {
	if len(link) > maxLink {
		return ""
	}
	return link
}

// DiffLink is the link of a playbook's page on the diff between two versions: version `to` shown and compared with `from`;
// "" when the site or the name is not usable, the versions are not both valid, or the link is too long.
func DiffLink(site, name string, from, to int) string {
	base := PlaybookLink(site, name)
	if base == "" || from <= 0 || to <= 0 || from == to {
		return ""
	}
	return fitLink(base + "?v=" + strconv.Itoa(to) + "&from=" + strconv.Itoa(from) + "&open=changes")
}

// RunLink is the link of a run's page on the site, "" when the site or the id is not usable.
func RunLink(site, id string) string {
	base, part := siteBase(site), pagePart(id)
	if base == "" || part == "" {
		return ""
	}
	return fitLink(base + "/plug/" + pluginID + "/run/" + part)
}

// PermissionLink is the link of a standing agreement's page on the site (D63), "" when the site or the id is not usable.
func PermissionLink(site string, id int64) string {
	if id <= 0 {
		return ""
	}
	base, part := siteBase(site), pagePart(strconv.FormatInt(id, 10))
	if base == "" || part == "" {
		return ""
	}
	return fitLink(base + "/plug/" + pluginID + "/permission/" + part)
}

// GrantLink is the link of a grant's page on the site (D64), "" when the site or the id is not usable.
func GrantLink(site string, id int64) string {
	if id <= 0 {
		return ""
	}
	base, part := siteBase(site), pagePart(strconv.FormatInt(id, 10))
	if base == "" || part == "" {
		return ""
	}
	return fitLink(base + "/plug/" + pluginID + "/grant/" + part)
}

// siteURL is the server's SiteURL setting as a base of links ("" when it is not set).
func (p *Plugin) siteURL() string {
	if p.API == nil {
		return ""
	}
	cfg := p.API.GetConfig()
	if cfg == nil || cfg.ServiceSettings.SiteURL == nil {
		return ""
	}
	return siteBase(*cfg.ServiceSettings.SiteURL)
}

func (p *Plugin) diffLink(name string, from, to int) string {
	return DiffLink(p.siteURL(), name, from, to)
}
func (p *Plugin) runLink(id string) string        { return RunLink(p.siteURL(), id) }
func (p *Plugin) playbookLink(name string) string { return PlaybookLink(p.siteURL(), name) }
func (p *Plugin) permissionLink(id int64) string  { return PermissionLink(p.siteURL(), id) }
func (p *Plugin) grantLink(id int64) string       { return GrantLink(p.siteURL(), id) }

// withLink puts a link on the last line of a text: nothing is added when there is no link, or the text ends with it already.
func withLink(msg string, links ...string) string {
	var have []string
	for _, l := range links {
		if l != "" && !strings.Contains(msg, l) {
			have = append(have, l)
		}
	}
	if len(have) == 0 {
		return msg
	}
	return strings.TrimRight(msg, " \n") + "\n" + strings.Join(have, " ")
}

// withRun is a text about a run with the run's link on its last line.
func (p *Plugin) withRun(run Run, msg string, extra ...string) string {
	return withLink(msg, append(extra, p.runLink(run.ID))...)
}
