package media

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

var (
	ErrBlockedHost     = errors.New("outbound host blocked by SSRF policy")
	ErrDomainNotAllow  = errors.New("outbound host is not in allowed domain list")
	ErrUnsupportedURL  = errors.New("only http and https URLs are permitted")
	ErrTooManyRedirect = errors.New("too many HTTP redirects")
)

var blockedCIDRs []netip.Prefix

func init() {
	cidrs := []string{
		"0.0.0.0/8",
		"10.0.0.0/8",
		"100.64.0.0/10",    // CGNAT
		"127.0.0.0/8",      // Loopback
		"169.254.0.0/16",   // Link-local / Cloud metadata
		"172.16.0.0/12",    // Private
		"192.0.0.0/24",     // IETF protocol
		"192.0.2.0/24",     // TEST-NET-1
		"192.168.0.0/16",   // Private
		"198.18.0.0/15",    // Benchmarking / Proxy Fake-IP (Clash/Mihomo)
		"198.51.100.0/24",  // TEST-NET-2
		"203.0.113.0/24",   // TEST-NET-3
		"224.0.0.0/4",      // Multicast
		"240.0.0.0/4",      // Reserved
		"::/128",           // Unspecified
		"::1/128",          // Loopback
		"fc00::/7",         // ULA
		"fe80::/10",        // Link-local
		"ff00::/8",         // Multicast
		"2001:db8::/32",    // Documentation
	}
	for _, c := range cidrs {
		blockedCIDRs = append(blockedCIDRs, netip.MustParsePrefix(c))
	}
}

// IsBlockedIP returns true if ip falls within any loopback, private, link-local,
// CGNAT, ULA, multicast, or proxy Fake-IP range (matching lxserver's security.ts).
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	for _, p := range blockedCIDRs {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// IsFakeIP detects proxy Fake-IP pollution (198.18.0.0/15).
func IsFakeIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return netip.MustParsePrefix("198.18.0.0/15").Contains(addr.Unmap())
}

// MatchAllowedDomain checks whether hostname matches at least one allowed pattern
// (exact match like "api.example.com" or wildcard suffix like "*.example.com").
func MatchAllowedDomain(hostname string, allowlist []string) bool {
	hostname = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hostname), "."))
	if hostname == "" || len(allowlist) == 0 {
		return false
	}
	for _, rule := range allowlist {
		r := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rule), "."))
		if r == "" {
			continue
		}
		if r == "*" {
			return true
		}
		if strings.HasPrefix(r, "*.") {
			suffix := r[1:] // ".example.com"
			base := r[2:]   // "example.com"
			if hostname == base || strings.HasSuffix(hostname, suffix) {
				return true
			}
			continue
		}
		if hostname == r {
			return true
		}
	}
	return false
}

// ValidateOutboundURL verifies scheme, optional domain allowlist, and non-private hostname literals.
func ValidateOutboundURL(rawURL string, allowlist []string, allowLoopbackForTest bool) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return nil, ErrUnsupportedURL
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, ErrUnsupportedURL
	}
	host := parsed.Hostname()
	if host == "" {
		return nil, ErrUnsupportedURL
	}
	if len(allowlist) > 0 && !MatchAllowedDomain(host, allowlist) {
		return nil, fmt.Errorf("%w: %s", ErrDomainNotAllow, host)
	}
	if !allowLoopbackForTest {
		lower := strings.ToLower(host)
		if lower == "localhost" || strings.HasSuffix(lower, ".localhost") || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
			return nil, fmt.Errorf("%w: %s", ErrBlockedHost, host)
		}
		if ip := net.ParseIP(host); ip != nil && IsBlockedIP(ip) {
			return nil, fmt.Errorf("%w: %s", ErrBlockedHost, host)
		}
	}
	return parsed, nil
}

// TransportPool manages 3-category outbound HTTP transports (music, source, app)
// with SSRF DNS-pinning protection and optional proxy routing.
type TransportPool struct {
	mu                   sync.RWMutex
	cfg                  store.ProxyConfig
	allowLoopbackForTest bool
}

func NewTransportPool(cfg store.ProxyConfig) *TransportPool {
	return &TransportPool{cfg: cfg}
}

// SetAllowLoopbackForTest enables localhost dialing strictly inside unit tests.
func (p *TransportPool) SetAllowLoopbackForTest(allow bool) {
	p.mu.Lock()
	p.allowLoopbackForTest = allow
	p.mu.Unlock()
}

// UpdateConfig hot-reloads proxy settings from admin configuration.
func (p *TransportPool) UpdateConfig(cfg store.ProxyConfig) {
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
}

func (p *TransportPool) resolveProxyURL(category string) string {
	p.mu.RLock()
	cfg := p.cfg
	p.mu.RUnlock()

	var prof store.ProxyProfile
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "direct":
		return ""
	case "music":
		prof = cfg.Music
	case "source":
		prof = cfg.Source
	case "app":
		prof = cfg.App
	}
	if prof.Direct {
		return ""
	}
	if prof.Enabled && strings.TrimSpace(prof.URL) != "" {
		return strings.TrimSpace(prof.URL)
	}
	if cfg.Fallback.Enabled && strings.TrimSpace(cfg.Fallback.URL) != "" {
		return strings.TrimSpace(cfg.Fallback.URL)
	}
	return ""
}

// NewClient constructs an SSRF-hardened *http.Client for the given category.
// Set responseHeaderTimeout > 0 and totalTimeout == 0 for long-lived audio streaming proxies
// so paused playback is never killed mid-stream!
func (p *TransportPool) NewClient(category string, totalTimeout, responseHeaderTimeout time.Duration, allowlist []string) *http.Client {
	p.mu.RLock()
	allowLoopback := p.allowLoopbackForTest
	p.mu.RUnlock()

	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	safeDialContext := func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if allowLoopback {
			return dialer.DialContext(ctx, network, addr)
		}
		ips, err := resolveWithFakeIPFallback(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, fmt.Errorf("dns lookup failed for %s: %w", host, err)
		}
		var safeIP net.IP
		for _, ip := range ips {
			if !IsBlockedIP(ip) {
				safeIP = ip
				break
			}
		}
		if safeIP == nil {
			return nil, fmt.Errorf("%w: %s resolved to blocked IP", ErrBlockedHost, host)
		}
		// DNS Pinning: connect directly to the validated IP so DNS rebinding cannot bypass SSRF checks.
		return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
	}

	tr := &http.Transport{
		DialContext:           safeDialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: responseHeaderTimeout,
		ExpectContinueTimeout: 1 * time.Second,
	}

	if proxyRaw := p.resolveProxyURL(category); proxyRaw != "" {
		if proxyURL, err := url.Parse(proxyRaw); err == nil {
			switch strings.ToLower(proxyURL.Scheme) {
			case "socks5", "socks5h":
				if socksDialer, err := proxy.FromURL(proxyURL, dialer); err == nil {
					tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
						host, _, err := net.SplitHostPort(addr)
						if err == nil && !allowLoopback {
							if ip := net.ParseIP(host); ip != nil && IsBlockedIP(ip) {
								return nil, fmt.Errorf("%w: %s", ErrBlockedHost, host)
							}
						}
						if cd, ok := socksDialer.(proxy.ContextDialer); ok {
							return cd.DialContext(ctx, network, addr)
						}
						return socksDialer.Dial(network, addr)
					}
				}
			case "http", "https":
				tr.Proxy = http.ProxyURL(proxyURL)
			}
		}
	}

	return &http.Client{
		Transport: tr,
		Timeout:   totalTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return ErrTooManyRedirect
			}
			if _, err := ValidateOutboundURL(req.URL.String(), allowlist, allowLoopback); err != nil {
				return err
			}
			// Strip sensitive headers across cross-host redirects.
			if len(via) > 0 && !strings.EqualFold(via[0].URL.Host, req.URL.Host) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
				req.Header.Del("X-User-Token")
			}
			return nil
		},
	}
}

func resolveWithFakeIPFallback(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err == nil && len(ips) > 0 {
		allFake := true
		for _, ip := range ips {
			if !IsFakeIP(ip) {
				allFake = false
				break
			}
		}
		if !allFake {
			return ips, nil
		}
	}
	// Fake-IP fallback via public Chinese DNS (223.5.5.5 / 119.29.29.29), matching lxserver security.ts.
	for _, dnsAddr := range []string{"223.5.5.5:53", "119.29.29.29:53"} {
		r := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				d := net.Dialer{Timeout: 2 * time.Second}
				return d.DialContext(ctx, "udp", dnsAddr)
			},
		}
		if pubIPs, pErr := r.LookupIP(ctx, "ip", host); pErr == nil && len(pubIPs) > 0 {
			return pubIPs, nil
		}
	}
	return ips, err
}
