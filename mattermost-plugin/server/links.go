package main

import (
	"strings"
)

// The addresses of the pages (design.md, Decision 31): a link in a post or a card is the server's SiteURL setting and the page's path; when the
// site is not known there is no link at all — a relative or a broken one is worse than none. The Python tool builds the same two links
// (src/aipb/plan_links.py); tests/vectors/links.json is run by both.

// siteBase is a site URL as a base of links: no spaces around, no trailing slash; "" for what is not an address of a page's host (no
// http or https scheme, no host, a query or a fragment).
func siteBase(site string) string {
	site = strings.TrimSpace(site)
	rest, ok := strings.CutPrefix(site, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(site, "http://")
	}
	if !ok || rest == "" || strings.ContainsAny(rest, "?# \t\r\n") || rest[0] == '/' {
		return ""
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
	return base + "/plug/" + pluginID + "/" + part
}

// RunLink is the link of a run's page on the site, "" when the site or the id is not usable.
func RunLink(site, id string) string {
	base, part := siteBase(site), pagePart(id)
	if base == "" || part == "" {
		return ""
	}
	return base + "/plug/" + pluginID + "/run/" + part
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

func (p *Plugin) runLink(id string) string        { return RunLink(p.siteURL(), id) }
func (p *Plugin) playbookLink(name string) string { return PlaybookLink(p.siteURL(), name) }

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
