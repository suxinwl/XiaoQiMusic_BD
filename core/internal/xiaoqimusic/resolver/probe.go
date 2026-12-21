package resolver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
)

// ProbeState represents lxserver's 3-state CDN audio liveness result.
type ProbeState string

const (
	ProbeOK      ProbeState = "ok"      // Confirmed playable (200/206 + non-HTML + readable byte)
	ProbeInvalid ProbeState = "invalid" // Confirmed dead/404/403/410/5xx/HTML error/trial clip
	ProbeTimeout ProbeState = "timeout" // Timed out; kept as degraded fallback candidate if deadline expires
)

var trialOrBadURLRe = regexp.MustCompile(`(?i)(jd-musicrep-ts|/musicrep-ts/|[^a-z0-9]-ts/|trialinfo|freetrial|/404\b|status=404|error\.html|/nf/resource/n1/69/32/588957081\b|/588957081\.mp3\b)`)

// ValidateCandidateURL filters out non-HTTP URLs, error pages, and known preview/trial clips
// (ported from lxserver's validateReturnedMusicUrl).
func ValidateCandidateURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", errors.New("empty-url")
	}
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("non-http-url")
	}
	if trialOrBadURLRe.MatchString(u) {
		return "", errors.New("trial-or-error-url")
	}
	return u, nil
}

// ProbeResult carries the 3-state outcome and optional content length from a Range: bytes=0-0 probe.
type ProbeResult struct {
	State         ProbeState
	Reason        string
	ContentLength int64
}

// ProbeAudioURL runs a 1-byte GET Range: bytes=0-0 liveness check (combining oo-music's probePlaybackURL
// with lxserver's 3-state ok/invalid/timeout classification).
func ProbeAudioURL(ctx context.Context, pool *media.TransportPool, rawURL, referer string, headers map[string]string, timeout time.Duration) ProbeResult {
	if _, err := ValidateCandidateURL(rawURL); err != nil {
		return ProbeResult{State: ProbeInvalid, Reason: err.Error()}
	}
	if timeout <= 0 {
		timeout = 2500 * time.Millisecond
	}
	pCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := pool.NewClient("app", timeout, timeout, nil)
	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ProbeResult{State: ProbeInvalid, Reason: "invalid-request"}
	}
	req.Header.Set("Range", "bytes=0-0")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	if referer != "" {
		req.Header.Set("Referer", referer)
	} else if u, err := url.Parse(rawURL); err == nil {
		req.Header.Set("Referer", u.Scheme+"://"+u.Host+"/")
	}
	for k, v := range headers {
		if !strings.EqualFold(k, "Host") {
			req.Header.Set(k, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(pCtx.Err(), context.DeadlineExceeded) {
			return ProbeResult{State: ProbeTimeout, Reason: "cdn-probe-timeout"}
		}
		if errors.Is(err, media.ErrBlockedHost) || errors.Is(err, media.ErrDomainNotAllow) {
			return ProbeResult{State: ProbeInvalid, Reason: "ssrf-blocked"}
		}
		return ProbeResult{State: ProbeInvalid, Reason: "cdn-request-failed"}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProbeResult{State: ProbeInvalid, Reason: fmt.Sprintf("cdn-http-%d", resp.StatusCode)}
	}

	ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/plain") {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ProbeResult{State: ProbeInvalid, Reason: "cdn-non-audio-" + ct}
	}

	if resp.ContentLength == 0 {
		return ProbeResult{State: ProbeInvalid, Reason: "cdn-empty-body"}
	}

	// Read 1 byte to verify stream actually delivers payload without downloading the entire file.
	if _, err := io.CopyN(io.Discard, resp.Body, 1); err != nil {
		return ProbeResult{State: ProbeInvalid, Reason: "cdn-read-failed"}
	}

	totalLen := resp.ContentLength
	if cr := resp.Header.Get("Content-Range"); strings.Contains(cr, "/") {
		parts := strings.Split(cr, "/")
		if len(parts) == 2 {
			var parsed int64
			if _, scanErr := fmt.Sscanf(parts[1], "%d", &parsed); scanErr == nil && parsed > 0 {
				totalLen = parsed
			}
		}
	}
	return ProbeResult{State: ProbeOK, ContentLength: totalLen}
}
