package media

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	qqCoverSizeRe  = regexp.MustCompile(`T002R\d+x\d+M000`)
	wyCoverParamRe = regexp.MustCompile(`([?&])param=\d+y\d+`)
)

type coverCacheEntry struct {
	data        []byte
	contentType string
	expiresAt   time.Time
}

// CoverProxy implements lxserver's semaphore-limited, CDN-dimension-rewriting,
// stale-on-error cover image proxy so QQ/NetEase cover CDNs never throttle clients.
type CoverProxy struct {
	pool     *TransportPool
	signer   *TokenSigner
	cacheDir string

	sem chan struct{}

	mu         sync.RWMutex
	mem        map[string]coverCacheEntry
	maxEntries int
}

func NewCoverProxy(pool *TransportPool, signer *TokenSigner, dataDir string, concurrency int) *CoverProxy {
	if concurrency < 6 {
		concurrency = 12
	}
	dir := filepath.Join(dataDir, "covers")
	_ = os.MkdirAll(dir, 0700)
	return &CoverProxy{
		pool:       pool,
		signer:     signer,
		cacheDir:   dir,
		sem:        make(chan struct{}, concurrency),
		mem:        make(map[string]coverCacheEntry),
		maxEntries: 1024,
	}
}

// RewriteCoverSize rewrites QQ & NetEase cover CDN URLs to request exact dimensions without server-side transcoding.
func RewriteCoverSize(rawURL string, size int) string {
	if size <= 0 {
		return rawURL
	}
	if size < 64 {
		size = 64
	}
	if size > 1200 {
		size = 1200
	}
	if strings.Contains(rawURL, "y.gtimg.cn") {
		target := 300
		if size > 500 {
			target = 800
		} else if size > 300 {
			target = 500
		}
		return qqCoverSizeRe.ReplaceAllString(rawURL, "T002R"+strconv.Itoa(target)+"x"+strconv.Itoa(target)+"M000")
	}
	if strings.Contains(rawURL, "music.126.net") {
		sz := strconv.Itoa(size)
		if wyCoverParamRe.MatchString(rawURL) {
			return wyCoverParamRe.ReplaceAllString(rawURL, "${1}param="+sz+"y"+sz)
		}
		sep := "?"
		if strings.Contains(rawURL, "?") {
			sep = "&"
		}
		return rawURL + sep + "param=" + sz + "y" + sz
	}
	return rawURL
}

// ServeCover proxies a cover image referenced either by signed ?tk=... or safe whitelisted cover CDN ?url=...
func (cp *CoverProxy) ServeCover(w http.ResponseWriter, r *http.Request) {
	var rawURL string
	if tk := strings.TrimSpace(r.URL.Query().Get("tk")); tk != "" {
		claims, err := cp.signer.Verify(tk, "cover")
		if err != nil {
			http.Error(w, "invalid cover token", http.StatusUnauthorized)
			return
		}
		rawURL = claims.URL
	} else if u := strings.TrimSpace(r.URL.Query().Get("url")); u != "" {
		// Only allow known music cover CDNs when unsigned (all 6 platforms including Soda/Douyin).
		parsed, err := ValidateOutboundURL(u, []string{
			"*.gtimg.cn", "*.music.126.net", "*.126.net", "*.kugou.com", "*.kuwo.cn", "*.migu.cn", "*.qq.com",
			"*.douyinpic.com", "*.byteimg.com", "*.pstatp.com", "*.snssdk.com", "*.qishui.com", "*.douyin.com", "*.bytedance.net", "*.bytecdntp.com",
		}, cp.allowLoopback())
		if err != nil {
			http.Error(w, "cover host not allowed", http.StatusForbidden)
			return
		}
		rawURL = parsed.String()
	} else {
		http.Error(w, "missing cover url", http.StatusBadRequest)
		return
	}

	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	fetchURL := RewriteCoverSize(rawURL, size)
	key := coverCacheKey(fetchURL)

	// 1. Fresh memory cache hit.
	cp.mu.RLock()
	entry, found := cp.mem[key]
	cp.mu.RUnlock()
	if found && time.Now().Before(entry.expiresAt) {
		writeCoverResponse(w, entry.data, entry.contentType, "HIT")
		return
	}

	// 2. Disk cache hit.
	diskPath := filepath.Join(cp.cacheDir, key+".img")
	if info, err := os.Stat(diskPath); err == nil && time.Since(info.ModTime()) < 7*24*time.Hour {
		if data, err := os.ReadFile(diskPath); err == nil && len(data) > 0 {
			ct := http.DetectContentType(data)
			cp.putMem(key, data, ct)
			writeCoverResponse(w, data, ct, "DISK")
			return
		}
	}

	// 3. Semaphore-throttled upstream fetch with retry + original-URL fallback.
	select {
	case cp.sem <- struct{}{}:
		defer func() { <-cp.sem }()
	case <-r.Context().Done():
		return
	}

	data, ct, err := cp.fetchWithRetry(r, fetchURL)
	if err != nil && fetchURL != rawURL {
		data, ct, err = cp.fetchWithRetry(r, rawURL)
	}
	if err != nil {
		// Graceful STALE fallback if we have an expired memory or disk copy.
		if found && len(entry.data) > 0 {
			writeCoverResponse(w, entry.data, entry.contentType, "STALE")
			return
		}
		if stale, rErr := os.ReadFile(diskPath); rErr == nil && len(stale) > 0 {
			writeCoverResponse(w, stale, http.DetectContentType(stale), "STALE")
			return
		}
		http.Error(w, "cover unavailable", http.StatusBadGateway)
		return
	}

	cp.putMem(key, data, ct)
	_ = os.WriteFile(diskPath, data, 0600)
	writeCoverResponse(w, data, ct, "MISS")
}

func coverRefererForHost(host string, fallback string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	switch {
	case strings.HasSuffix(h, ".126.net"):
		return "https://music.163.com/"
	case strings.HasSuffix(h, ".gtimg.cn") || strings.HasSuffix(h, ".qq.com"):
		return "https://y.qq.com/"
	case strings.HasSuffix(h, ".kugou.com"):
		return "https://www.kugou.com/"
	case strings.HasSuffix(h, ".kuwo.cn"):
		return "https://www.kuwo.cn/"
	case strings.HasSuffix(h, ".migu.cn"):
		return "https://music.migu.cn/"
	case strings.HasSuffix(h, ".douyinpic.com") || strings.HasSuffix(h, ".byteimg.com") || strings.HasSuffix(h, ".pstatp.com") || strings.HasSuffix(h, ".qishui.com"):
		return "https://music.douyin.com/"
	default:
		return fallback
	}
}

func (cp *CoverProxy) fetchWithRetry(r *http.Request, target string) ([]byte, string, error) {
	// Kuwo's kwcdn.kuwo.cn HTTPS certificate has a hostname mismatch; fetch over HTTP server-side
	// so browsers and iOS ATS still receive clean HTTPS from /media/cover.
	if u, err := url.Parse(target); err == nil && strings.EqualFold(u.Scheme, "https") && strings.HasSuffix(strings.ToLower(u.Hostname()), ".kwcdn.kuwo.cn") {
		u.Scheme = "http"
		target = u.String()
	}
	client := cp.pool.NewClient("app", 10*time.Second, 8*time.Second, nil)
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(time.Duration(attempt*250) * time.Millisecond):
			case <-r.Context().Done():
				return nil, "", r.Context().Err()
			}
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", defaultBrowserUA)
		if u, err := url.Parse(target); err == nil {
			req.Header.Set("Referer", coverRefererForHost(u.Hostname(), u.Scheme+"://"+u.Host+"/"))
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			lastErr = io.EOF
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil || len(body) == 0 {
			lastErr = readErr
			continue
		}
		ct := resp.Header.Get("Content-Type")
		if ct == "" || !strings.HasPrefix(ct, "image/") {
			ct = http.DetectContentType(body)
		}
		return body, ct, nil
	}
	return nil, "", lastErr
}

func (cp *CoverProxy) putMem(key string, data []byte, ct string) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	if len(cp.mem) >= cp.maxEntries {
		// Evict expired or arbitrary oldest entry.
		now := time.Now()
		for k, v := range cp.mem {
			if now.After(v.expiresAt) || len(cp.mem) >= cp.maxEntries {
				delete(cp.mem, k)
				if len(cp.mem) < cp.maxEntries {
					break
				}
			}
		}
	}
	cp.mem[key] = coverCacheEntry{
		data:        data,
		contentType: ct,
		expiresAt:   time.Now().Add(24 * time.Hour),
	}
}

func (cp *CoverProxy) allowLoopback() bool {
	cp.pool.mu.RLock()
	defer cp.pool.mu.RUnlock()
	return cp.pool.allowLoopbackForTest
}

func coverCacheKey(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:16])
}

func writeCoverResponse(w http.ResponseWriter, data []byte, ct, cacheState string) {
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Cache", cacheState)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
