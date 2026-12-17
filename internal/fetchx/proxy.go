// Package fetchx — proxy support for ban-avoidance while crawling.
//
// Built for Thordata residential gateways. The exit IP is selected by encoding
// session parameters into the proxy username:
//
//	td-customer-<id>-country-<cc>-sessid-<rand>-sesstime-<min>
//
// A fresh sessid each attempt forces a new exit IP (rotation); a fixed sessid
// with sesstime keeps the same IP (sticky). Country is optional (empty = random).
package fetchx

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
)

// ProxyOpts describes a residential proxy gateway.
type ProxyOpts struct {
	Host          string // host:port, e.g. <id>.pr.thordata.net:9999
	User          string // base username, e.g. td-customer-xxxxxxxx
	Pass          string
	Country       string // "" = random exit
	StickyMinutes int    // 0 = rotate every attempt
	stickyID      string // stable session id when sticky
}

// ParseProxyURL parses http://user:pass@host:port into ProxyOpts.
func ParseProxyURL(raw string) (*ProxyOpts, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("bad proxy url: %w", err)
	}
	if u.User == nil {
		return nil, fmt.Errorf("proxy url needs user:pass")
	}
	pass, _ := u.User.Password()
	return &ProxyOpts{
		Host: u.Host,
		User: u.User.Username(),
		Pass: pass,
	}, nil
}

func randSession() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// username builds the session-encoded username for one attempt.
func (o *ProxyOpts) username(forceNewIP bool) string {
	parts := []string{o.User}
	if o.Country != "" {
		parts = append(parts, "country-"+strings.ToLower(o.Country))
	}
	if o.StickyMinutes > 0 && !forceNewIP {
		if o.stickyID == "" {
			o.stickyID = randSession()
		}
		parts = append(parts, "sessid-"+o.stickyID, fmt.Sprintf("sesstime-%d", o.StickyMinutes))
	} else {
		parts = append(parts, "sessid-"+randSession())
	}
	return strings.Join(parts, "-")
}

// attemptURL returns the proxy URL to use for an attempt. forceNewIP rotates.
func (o *ProxyOpts) attemptURL(forceNewIP bool) *url.URL {
	return &url.URL{
		Scheme: "http",
		Host:   o.Host,
		User:   url.UserPassword(o.username(forceNewIP), o.Pass),
	}
}

// Masked returns a credential-free description for logs.
func (o *ProxyOpts) Masked() string {
	if o == nil {
		return "direct (no proxy)"
	}
	cc := o.Country
	if cc == "" {
		cc = "random"
	}
	mode := "rotating"
	if o.StickyMinutes > 0 {
		mode = fmt.Sprintf("sticky %dm", o.StickyMinutes)
	}
	return fmt.Sprintf("proxy %s (country=%s, %s)", o.Host, cc, mode)
}
