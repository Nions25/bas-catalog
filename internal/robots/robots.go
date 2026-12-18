// Package robots is a small, forgiving robots.txt matcher: enough to be a polite
// crawler (honor Disallow/Allow for our user-agent, longest-match wins).
package robots

import (
	"strconv"
	"strings"
)

type rule struct {
	allow bool
	path  string
}

type group struct {
	agents []string
	rules  []rule
	delay  float64
}

// Rules holds the directives that apply to one user-agent.
type Rules struct {
	rules      []rule
	CrawlDelay float64
	Sitemaps   []string // Sitemap: lines (they apply to every agent)
}

// Parse selects the group matching ua (or "*") and returns its rules.
func Parse(body, ua string) *Rules {
	ua = strings.ToLower(ua)
	var groups []*group
	var cur *group
	lastWasAgent := false
	var maps []string

	for _, ln := range strings.Split(body, "\n") {
		if i := strings.IndexByte(ln, '#'); i >= 0 {
			ln = ln[:i]
		}
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		k, v, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch k {
		case "sitemap":
			maps = append(maps, v)
		case "user-agent":
			if !lastWasAgent {
				cur = &group{}
				groups = append(groups, cur)
			}
			cur.agents = append(cur.agents, strings.ToLower(v))
			lastWasAgent = true
		case "disallow":
			if cur != nil {
				cur.rules = append(cur.rules, rule{false, v})
			}
			lastWasAgent = false
		case "allow":
			if cur != nil {
				cur.rules = append(cur.rules, rule{true, v})
			}
			lastWasAgent = false
		case "crawl-delay":
			if cur != nil {
				cur.delay, _ = strconv.ParseFloat(v, 64)
			}
			lastWasAgent = false
		}
	}

	var star, specific *group
	for _, g := range groups {
		for _, a := range g.agents {
			if a == "*" {
				star = g
			} else if a != "" && strings.Contains(ua, a) {
				specific = g
			}
		}
	}
	chosen := specific
	if chosen == nil {
		chosen = star
	}
	if chosen == nil {
		return &Rules{Sitemaps: maps}
	}
	return &Rules{rules: chosen.rules, CrawlDelay: chosen.delay, Sitemaps: maps}
}

// Allowed reports whether a path (with query) may be fetched: longest matching
// pattern wins, a tie allows. "*" matches any run of characters and a final
// "$" anchors the end, as in RFC 9309.
func (r *Rules) Allowed(path string) bool {
	if r == nil {
		return true
	}
	best, bestLen := true, -1
	for _, rl := range r.rules {
		if rl.path == "" {
			continue // empty Disallow = allow everything
		}
		if n := len(rl.path); match(rl.path, path) && (n > bestLen || n == bestLen && rl.allow) {
			bestLen, best = n, rl.allow
		}
	}
	return best
}

func match(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	pattern = strings.TrimSuffix(pattern, "$")
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	rest := path[len(parts[0]):]
	for i, p := range parts[1:] {
		if anchored && i == len(parts)-2 {
			return strings.HasSuffix(rest, p)
		}
		j := strings.Index(rest, p)
		if j < 0 {
			return false
		}
		rest = rest[j+len(p):]
	}
	return !anchored || rest == ""
}
