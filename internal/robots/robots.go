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
}

// Parse selects the group matching ua (or "*") and returns its rules.
func Parse(body, ua string) *Rules {
	ua = strings.ToLower(ua)
	var groups []*group
	var cur *group
	lastWasAgent := false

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
		return &Rules{}
	}
	return &Rules{rules: chosen.rules, CrawlDelay: chosen.delay}
}

// Allowed reports whether path may be fetched (longest match wins; tie -> allow).
func (r *Rules) Allowed(path string) bool {
	if r == nil {
		return true
	}
	best := rule{allow: true}
	bestLen := -1
	for _, rl := range r.rules {
		p := strings.TrimRight(rl.path, "*")
		if p == "" {
			continue // empty Disallow = allow everything
		}
		if strings.HasPrefix(path, p) && len(p) > bestLen {
			bestLen, best = len(p), rl
		}
	}
	if bestLen == -1 {
		return true
	}
	return best.allow
}
