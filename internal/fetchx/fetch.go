// Package fetchx fetches pages and decodes them to UTF-8, with special care for
// Chinese manufacturer sites (GB18030/GBK, often mislabeled as gb2312).
package fetchx

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html/charset"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const UserAgent = "bas-catalog/0.1 (educational UAS component catalog crawler)"

type Result struct {
	URL            string
	FinalURL       string
	Status         int
	Content        []byte
	Text           string
	Encoding       string
	EncodingSource string
	FetchedAt      string
	Header         http.Header
}

func looksChinese(b []byte) bool {
	n := len(b)
	if n > 8192 {
		n = 8192
	}
	if n == 0 {
		return false
	}
	high := 0
	for _, c := range b[:n] {
		if c >= 0x81 && c <= 0xFE {
			high++
		}
	}
	return float64(high)/float64(n) > 0.12
}

func isGBFamily(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "gb") || strings.Contains(name, "936") || name == "euc-cn"
}

// DecodeBytes decodes raw bytes to UTF-8 text. Pure function — unit-testable.
// Returns (text, encodingName, how).
func DecodeBytes(content []byte, contentType string) (string, string, string) {
	e, name, certain := charset.DetermineEncoding(content, contentType)
	how := "determine(" + name + ")"

	low := strings.ToLower(name)
	switch {
	case isGBFamily(low):
		// GB18030 is a lossless superset of GBK/GB2312 — always prefer it
		e, name, how = simplifiedchinese.GB18030, "gb18030", "determine->gb18030("+low+")"
	case !certain && (low == "windows-1252" || low == "iso-8859-1" || low == "") && looksChinese(content):
		e, name, how = simplifiedchinese.GB18030, "gb18030", "fallback-chinese"
	}

	if dec, err := e.NewDecoder().Bytes(content); err == nil {
		return string(dec), name, how
	}
	if dec, err := simplifiedchinese.GB18030.NewDecoder().Bytes(content); err == nil {
		return string(dec), "gb18030", "fallback-gb18030"
	}
	return string(content), "utf-8", "fallback-utf8"
}

// Fetcher fetches pages, optionally through a rotating residential proxy, with
// automatic retry + IP rotation on ban-like responses.
type Fetcher struct {
	Proxy   *ProxyOpts
	Delay   time.Duration
	Retries int    // extra attempts after the first (default 3)
	UA      string // overrides UserAgent when set
	// NoDirectFallback disables the last-resort direct attempt. By default, when
	// every proxied attempt fails at the transport level (the residential gateway
	// cannot tunnel some HTTPS hosts: "server gave HTTP response to HTTPS
	// client"), one direct request is made — a ban (403/429) never triggers it.
	NoDirectFallback bool
	// BrowserUA retries once with a mainstream browser User-Agent when a site
	// answers 403 to the crawler UA (common WAF default for unknown bots).
	BrowserUA bool
	// Timeout caps one request (default 45s); discovery uses a short one so
	// dead hosts do not hold a worker.
	Timeout time.Duration

	mu         sync.Mutex
	directHost map[string]bool // hosts the proxy cannot tunnel: go direct at once
	shared     *http.Client    // direct requests reuse connections; proxied ones must not
}

func (f *Fetcher) isDirect(rawURL string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.directHost[hostKey(rawURL)]
}

func (f *Fetcher) markDirect(rawURL string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.directHost == nil {
		f.directHost = map[string]bool{}
	}
	f.directHost[hostKey(rawURL)] = true
}

func hostKey(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil {
		return strings.ToLower(u.Host)
	}
	return rawURL
}

const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

func (f *Fetcher) ua() string {
	if f.UA != "" {
		return f.UA
	}
	return UserAgent
}

func (f *Fetcher) retries() int {
	if f.Retries <= 0 {
		return 3
	}
	return f.Retries
}

func (f *Fetcher) clientFor(forceNewIP, direct bool) *http.Client {
	viaProxy := f.Proxy != nil && !direct
	if !viaProxy {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.shared != nil {
			return f.shared
		}
	}
	tr := &http.Transport{
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          32,
		DisableKeepAlives:     viaProxy, // a fresh connection per request is what rotates the exit IP
	}
	if viaProxy {
		pu := f.Proxy.attemptURL(forceNewIP)
		tr.Proxy = http.ProxyURL(pu)
	}
	to := 45 * time.Second
	if f.Timeout > 0 {
		to = f.Timeout
		if to < tr.ResponseHeaderTimeout {
			tr.ResponseHeaderTimeout = to
			tr.TLSHandshakeTimeout = to
		}
	}
	c := &http.Client{Timeout: to, Transport: tr}
	if !viaProxy {
		f.shared = c
	}
	return c
}

// banned reports status codes that warrant rotating to a fresh IP and retrying.
func banned(status int) bool {
	switch status {
	case 403, 407, 408, 429, 444, 451, 503:
		return true
	}
	return false
}

// Do fetches a URL, rotating the proxy exit IP on transport errors or bans.
func (f *Fetcher) Do(rawURL string) (*Result, error) {
	var lastErr error
	ua := f.ua()
	if f.Proxy != nil && f.isDirect(rawURL) {
		return f.direct(rawURL, ua)
	}
	transportOnly := true // every failure so far was a transport error (not a ban)
	for attempt := 0; attempt <= f.retries(); attempt++ {
		res, ban, err := f.once(rawURL, ua, attempt > 0, false, attempt < f.retries())
		if err == nil && res.Status == 403 && f.BrowserUA && ua != browserUA {
			ua = browserUA
			attempt-- // one extra try with the browser UA (happens at most once)
			lastErr = fmt.Errorf("status 403")
			continue
		}
		if err == nil {
			if ua == browserUA {
				res.EncodingSource += " [browser-ua]"
			}
			return res, nil
		}
		lastErr = err
		if ban {
			transportOnly = false
			if f.BrowserUA && ua != browserUA && strings.Contains(err.Error(), "status 403") {
				ua = browserUA // the site blocks the crawler UA, not our IP
			}
		}
	}
	if f.Proxy != nil && !f.NoDirectFallback && transportOnly {
		res, err := f.direct(rawURL, ua)
		if err == nil {
			f.markDirect(rawURL) // next requests to this host skip the proxy
			return res, nil
		} else {
			lastErr = fmt.Errorf("%v; direct fallback: %w", lastErr, err)
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("fetch failed")
	}
	return nil, fmt.Errorf("after %d attempts: %w", f.retries()+1, lastErr)
}

// once makes one request. ban reports a ban-like status that was retried away.
func (f *Fetcher) once(rawURL, ua string, rotate, direct, mayRetry bool) (*Result, bool, error) {
	if f.Delay > 0 {
		time.Sleep(f.Delay)
	}
	client := f.clientFor(rotate, direct)
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	if banned(resp.StatusCode) && mayRetry {
		resp.Body.Close()
		return nil, true, fmt.Errorf("status %d (rotating)", resp.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	resp.Body.Close()
	if err != nil {
		return nil, false, err
	}
	text, enc, how := DecodeBytes(content, resp.Header.Get("Content-Type"))
	return &Result{
		URL: rawURL, FinalURL: resp.Request.URL.String(), Status: resp.StatusCode,
		Content: content, Text: text, Encoding: enc, EncodingSource: how,
		FetchedAt: time.Now().UTC().Format(time.RFC3339), Header: resp.Header,
	}, false, nil
}

// Fetch is a direct (no-proxy) convenience wrapper.
func Fetch(url string, delay time.Duration) (*Result, error) {
	return (&Fetcher{Delay: delay}).Do(url)
}

// direct makes one request without the proxy (with the browser-UA retry).
func (f *Fetcher) direct(rawURL, ua string) (*Result, error) {
	res, _, err := f.once(rawURL, ua, false, true, false)
	if err == nil && res.Status == 403 && f.BrowserUA && ua != browserUA {
		if r2, _, e2 := f.once(rawURL, browserUA, false, true, false); e2 == nil {
			res, err = r2, nil
			res.EncodingSource += " [browser-ua]"
		}
	}
	if err != nil {
		return nil, err
	}
	res.EncodingSource += " [direct]"
	return res, nil
}
