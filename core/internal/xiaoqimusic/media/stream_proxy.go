package media

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const defaultBrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// StreamProxy streams upstream audio/video/downloads with SSRF protection,
// full HTTP Range/206 passthrough, Safari MIME repair, no global body timeout,
// and optional Cache-on-Play local persistence.
type StreamProxy struct {
	pool   *TransportPool
	signer *TokenSigner
	cache  *CacheManager
}

func NewStreamProxy(pool *TransportPool, signer *TokenSigner, cache *CacheManager) *StreamProxy {
	return &StreamProxy{pool: pool, signer: signer, cache: cache}
}

// IsAppleAudioClient reports whether the HTTP request originates from an Apple iOS/macOS
// AVPlayer / CoreMedia / Safari / Flutter-iOS client that benefits from faststart FLAC-in-MP4.
func IsAppleAudioClient(r *http.Request) bool {
	if r == nil {
		return false
	}
	if strings.TrimSpace(r.URL.Query().Get("ios_m4a")) == "1" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(r.Header.Get("X-Client-Platform"))) {
	case "ios", "ipados", "macos", "darwin":
		return true
	case "android", "windows", "linux":
		return false
	}
	ua := strings.ToLower(r.Header.Get("User-Agent"))
	if ua == "" || strings.Contains(ua, "android") || strings.Contains(ua, "windows") {
		return false
	}
	return strings.Contains(ua, "applecoremedia") ||
		strings.Contains(ua, "iphone") ||
		strings.Contains(ua, "ipad") ||
		strings.Contains(ua, "ipod") ||
		strings.Contains(ua, "cfnetwork")
}

// ServeStream proxies an authenticated capability token (?tk=...) as an inline audio/video stream or file download.
func (sp *StreamProxy) ServeStream(w http.ResponseWriter, r *http.Request, expectedKind string, enableCacheOnPlay bool) {
	token := strings.TrimSpace(r.URL.Query().Get("tk"))
	claims, err := sp.signer.Verify(token, expectedKind)
	if err != nil {
		http.Error(w, "invalid or expired media token", http.StatusUnauthorized)
		return
	}

	// For Apple/iOS AVPlayer requesting a raw FLAC stream, transparently serve a lossless
	// faststart FLAC-in-MP4 (.m4a) container so AVPlayer seeks with millisecond precision
	// (eliminating Apple CoreAudio's ~10-12s VBR FLAC seek drift without re-encoding).
	wantAppleFLACM4A := expectedKind == "stream" &&
		claims.DecryptKeyHex == "" &&
		(claims.AppleFLACToM4A || (IsAppleAudioClient(r) && InferAudioExtension(claims.URL, claims.Quality) == ".flac"))
	if wantAppleFLACM4A {
		if sp.serveAppleFLACAsM4A(w, r, claims) {
			return
		}
	}

	// Serve from local audio cache first when present.
	if sp.cache != nil && claims.Source != "" && claims.TrackID != "" && claims.Quality != "" && expectedKind == "stream" {
		if cachedPath, ok := sp.cache.LookupAudio(claims.Source, claims.TrackID, claims.Quality); ok {
			release := sp.cache.Acquire(cachedPath)
			defer release()
			sp.serveLocalAudio(w, r, cachedPath, claims.Filename, false)
			return
		}
	}

	allowLoopback := false
	sp.pool.mu.RLock()
	allowLoopback = sp.pool.allowLoopbackForTest
	sp.pool.mu.RUnlock()

	parsedURL, err := ValidateOutboundURL(claims.URL, nil, allowLoopback)
	if err != nil {
		http.Error(w, "blocked upstream media URL", http.StatusForbidden)
		return
	}

	// Transparent pure-Go AES-128-CTR decryption for encrypted Soda Music MP4 containers.
	if claims.DecryptKeyHex != "" && IsValidAES128HexKey(claims.DecryptKeyHex) {
		sp.serveDecryptedMP4Stream(w, r, parsedURL, claims, expectedKind)
		return
	}

	// CRITICAL: totalTimeout MUST be 0 so long/paused streams are never aborted mid-playback;
	// only ResponseHeaderTimeout (20s) applies, and cancellation follows r.Context().
	client := sp.pool.NewClient("app", 0, 20*time.Second, nil)
	method := http.MethodGet
	if r.Method == http.MethodHead {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(r.Context(), method, parsedURL.String(), nil)
	if err != nil {
		http.Error(w, "failed to create upstream request", http.StatusBadGateway)
		return
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	if claims.Referer != "" {
		req.Header.Set("Referer", claims.Referer)
	} else {
		req.Header.Set("Referer", parsedURL.Scheme+"://"+parsedURL.Host+"/")
	}
	for k, v := range claims.Headers {
		if strings.EqualFold(k, "Host") {
			continue
		}
		req.Header.Set(k, v)
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	if ifRange := r.Header.Get("If-Range"); ifRange != "" {
		req.Header.Set("If-Range", ifRange)
	}

	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "upstream media fetch failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// Trigger background Cache-on-Play (deduplicated) if enabled and not yet cached.
	if enableCacheOnPlay && sp.cache != nil && expectedKind == "stream" && claims.Source != "" && claims.TrackID != "" && claims.Quality != "" && r.Method == http.MethodGet {
		go sp.cache.BackgroundCacheAudio(context.Background(), claims)
	}

	contentType := repairAudioMIME(resp.Header.Get("Content-Type"), parsedURL.Path, claims.Filename)
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	for _, hdr := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if val := resp.Header.Get(hdr); val != "" {
			w.Header().Set(hdr, val)
		}
	}
	if w.Header().Get("Accept-Ranges") == "" {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
	w.Header().Set("Cache-Control", "private, max-age=300")

	if expectedKind == "download" || r.URL.Query().Get("download") == "1" {
		fn := sanitizeFilename(claims.Filename)
		if fn == "" {
			fn = "track" + inferExtFromMIME(contentType, parsedURL.Path)
		} else if filepath.Ext(fn) == "" {
			fn += inferExtFromMIME(contentType, parsedURL.Path)
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, fn, url.PathEscape(fn)))
	}

	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	buf := make([]byte, 32*1024)
	_, _ = io.CopyBuffer(w, resp.Body, buf)
}

func (sp *StreamProxy) serveAppleFLACAsM4A(w http.ResponseWriter, r *http.Request, claims CapabilityClaims) bool {
	if sp.cache != nil && claims.Source != "" && claims.TrackID != "" && claims.Quality != "" {
		// Validate outbound URL before fetching unless a local raw/m4a cache file already exists.
		if _, ok := sp.cache.LookupAppleFLACM4A(claims.Source, claims.TrackID, claims.Quality); !ok {
			if _, okRaw := sp.cache.LookupAudio(claims.Source, claims.TrackID, claims.Quality); !okRaw {
				allowLoopback := false
				sp.pool.mu.RLock()
				allowLoopback = sp.pool.allowLoopbackForTest
				sp.pool.mu.RUnlock()
				if _, err := ValidateOutboundURL(claims.URL, nil, allowLoopback); err != nil {
					return false
				}
			}
		}
		m4aPath, err := sp.cache.EnsureAppleFLACM4A(r.Context(), claims)
		if err != nil || m4aPath == "" {
			return false
		}
		release := sp.cache.Acquire(m4aPath)
		defer release()
		w.Header().Set("X-Suxin-Container", "flac-mp4")
		sp.serveLocalAudio(w, r, m4aPath, replaceAudioExt(claims.Filename, ".m4a"), false)
		return true
	}

	allowLoopback := false
	sp.pool.mu.RLock()
	allowLoopback = sp.pool.allowLoopbackForTest
	sp.pool.mu.RUnlock()
	parsedURL, err := ValidateOutboundURL(claims.URL, nil, allowLoopback)
	if err != nil {
		return false
	}
	client := sp.pool.NewClient("app", 60*time.Second, 20*time.Second, nil)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return false
	}
	applyMediaHeaders(req, claims)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRemuxFLACBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxRemuxFLACBytes || !IsFLACPayload(raw) {
		return false
	}
	m4a, err := RemuxFLACToMP4(raw)
	if err != nil {
		return false
	}
	w.Header().Set("Content-Type", "audio/mp4")
	w.Header().Set("X-Suxin-Container", "flac-mp4")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeContent(w, r, "audio.m4a", time.Unix(1700000000, 0), bytes.NewReader(m4a))
	return true
}

func replaceAudioExt(filename, newExt string) string {
	fn := strings.TrimSpace(filename)
	if fn == "" {
		return "audio" + newExt
	}
	if ext := filepath.Ext(fn); ext != "" && len(ext) <= 6 {
		return strings.TrimSuffix(fn, ext) + newExt
	}
	return fn + newExt
}

func (sp *StreamProxy) serveDecryptedMP4Stream(w http.ResponseWriter, r *http.Request, parsedURL *url.URL, claims CapabilityClaims, expectedKind string) {
	client := sp.pool.NewClient("app", 60*time.Second, 20*time.Second, nil)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		http.Error(w, "failed to create upstream request", http.StatusBadGateway)
		return
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	if claims.Referer != "" {
		req.Header.Set("Referer", claims.Referer)
	} else {
		req.Header.Set("Referer", "https://music.douyin.com/")
	}
	for k, v := range claims.Headers {
		if strings.EqualFold(k, "Host") || strings.EqualFold(k, "X-Suxin-Decrypt-Key") {
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "upstream encrypted media fetch failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		http.Error(w, "upstream encrypted media unavailable", http.StatusBadGateway)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil || len(raw) == 0 {
		http.Error(w, "failed to read encrypted media", http.StatusBadGateway)
		return
	}
	decrypted, ct, ext, err := DecryptMP4Audio(raw, claims.DecryptKeyHex)
	if err != nil {
		// Fall back to serving raw payload if container was already plaintext.
		decrypted = raw
		ct = repairAudioMIME(resp.Header.Get("Content-Type"), parsedURL.Path, claims.Filename)
		ext = ".m4a"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
	w.Header().Set("Cache-Control", "private, max-age=300")
	if expectedKind == "download" || r.URL.Query().Get("download") == "1" {
		fn := sanitizeFilename(claims.Filename)
		if fn == "" {
			fn = "track" + ext
		} else if filepath.Ext(fn) == "" {
			fn += ext
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, fn, url.PathEscape(fn)))
	}
	http.ServeContent(w, r, "audio"+ext, time.Now(), bytes.NewReader(decrypted))
}

func (sp *StreamProxy) serveLocalAudio(w http.ResponseWriter, r *http.Request, filePath, filename string, download bool) {
	f, err := os.Open(filePath)
	if err != nil {
		http.Error(w, "cached file unavailable", http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, "cached file unreadable", http.StatusInternalServerError)
		return
	}
	ct := repairAudioMIME("", filePath, filename)
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("X-Suxin-Cache", "HIT")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
	if download && filename != "" {
		fn := sanitizeFilename(filename)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, fn, url.PathEscape(fn)))
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

// repairAudioMIME fixes broken CDN Content-Types (e.g., application/octet-stream or
// NetEase/Kuwo misreporting audio/mpeg for .flac files) and strips illegal charset
// parameters (e.g. "audio/mpeg; charset=UTF-8") so iOS AVPlayer & Safari play reliably.
func repairAudioMIME(upstreamCT, urlPath, filename string) string {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(upstreamCT, ";")[0]))
	ext := strings.ToLower(path.Ext(urlPath))
	if ext == "" && filename != "" {
		ext = strings.ToLower(filepath.Ext(filename))
	}
	// Explicit non-MP3 container extensions override lying CDN "audio/mpeg" headers
	// (e.g. NetEase CDN returns "audio/mpeg; charset=UTF-8" on .flac streams, which
	// breaks AVPlayer seeking on iOS by forcing indefinite/live MP3 parsing).
	if ct == "" ||
		ct == "audio/mpeg" ||
		ct == "audio/mp3" ||
		ct == "audio/x-mpeg" ||
		ct == "audio/mpeg3" ||
		ct == "audio/x-mpeg-3" ||
		ct == "application/octet-stream" ||
		ct == "application/x-www-form-urlencoded" ||
		ct == "binary/octet-stream" ||
		ct == "text/plain" {
		switch ext {
		case ".flac":
			return "audio/flac"
		case ".m4a", ".aac":
			return "audio/mp4"
		case ".ogg", ".opus":
			return "audio/ogg"
		case ".wav":
			return "audio/wav"
		}
	}
	switch ct {
	case "audio/mp3", "audio/x-mpeg", "audio/mpeg3", "audio/x-mpeg-3":
		return "audio/mpeg"
	case "audio/x-flac":
		return "audio/flac"
	case "audio/x-m4a", "audio/m4a", "audio/aac", "audio/x-aac", "audio/aacp":
		return "audio/mp4"
	}
	if ct != "" &&
		ct != "application/octet-stream" &&
		ct != "application/x-www-form-urlencoded" &&
		ct != "binary/octet-stream" &&
		ct != "text/plain" {
		return ct
	}
	switch ext {
	case ".mp3":
		return "audio/mpeg"
	case ".flac":
		return "audio/flac"
	case ".m4a", ".aac":
		return "audio/mp4"
	case ".ogg", ".opus":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".mp4":
		return "video/mp4"
	case ".m3u8":
		return "application/vnd.apple.mpegurl"
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return strings.ToLower(strings.TrimSpace(strings.Split(m, ";")[0]))
	}
	return "audio/mpeg"
}

// InferAudioExtension returns a clean audio file extension (.mp3, .flac, .m4a, .ogg, .wav)
// so iOS AVPlayer / Safari stream URLs always include an explicit container extension.
func InferAudioExtension(rawURL, quality string) string {
	if u, err := url.Parse(strings.TrimSpace(rawURL)); err == nil {
		switch strings.ToLower(path.Ext(u.Path)) {
		case ".flac":
			return ".flac"
		case ".m4a", ".aac":
			return ".m4a"
		case ".ogg", ".opus":
			return ".ogg"
		case ".wav":
			return ".wav"
		case ".mp3":
			return ".mp3"
		}
	}
	q := strings.ToLower(strings.TrimSpace(quality))
	switch {
	case strings.Contains(q, "flac") || strings.Contains(q, "master") || strings.Contains(q, "hires"):
		return ".flac"
	case strings.Contains(q, "aac") || strings.Contains(q, "m4a"):
		return ".m4a"
	default:
		return ".mp3"
	}
}

func inferExtFromMIME(ct, urlPath string) string {
	if ext := path.Ext(urlPath); ext != "" && len(ext) <= 6 {
		return ext
	}
	switch strings.ToLower(strings.Split(ct, ";")[0]) {
	case "audio/flac":
		return ".flac"
	case "audio/mp4":
		return ".m4a"
	case "audio/ogg":
		return ".ogg"
	case "audio/wav":
		return ".wav"
	case "video/mp4":
		return ".mp4"
	default:
		return ".mp3"
	}
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "", "<", "_", ">", "_", "|", "_")
	return strings.TrimSpace(replacer.Replace(name))
}
