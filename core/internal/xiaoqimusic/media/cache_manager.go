package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CacheStats summarizes local disk usage under SUXIN_PLUGIN_DATA.
type CacheStats struct {
	AudioFiles int   `json:"audioFiles"`
	AudioBytes int64 `json:"audioBytes"`
	CoverFiles int   `json:"coverFiles"`
	CoverBytes int64 `json:"coverBytes"`
	TotalBytes int64 `json:"totalBytes"`
	MaxBytes   int64 `json:"maxBytes"`
}

// CacheManager manages Cache-on-Play audio files, 4-way parallel Range downloads,
// and CacheUsageGuard-protected LRU eviction (inspired by lxserver's cacheCleanup.ts & parallelDownload.ts).
type CacheManager struct {
	pool     *TransportPool
	dataDir  string
	audioDir string
	coverDir string

	mu          sync.Mutex
	maxBytes    int64
	inUse       map[string]int       // Active reader refcounts
	handoff     map[string]time.Time // 30s grace window after reader closes
	downloading map[string]struct{}  // Dedup concurrent Cache-on-Play downloads
	remuxing    map[string]*remuxCall
	rangeSem    chan struct{}        // Global cap of 8 concurrent range chunks
}

type remuxCall struct {
	done chan struct{}
	path string
	err  error
}

func NewCacheManager(pool *TransportPool, dataDir string, maxSizeMB int) *CacheManager {
	if maxSizeMB <= 0 {
		maxSizeMB = 2048
	}
	audioDir := filepath.Join(dataDir, "audio")
	coverDir := filepath.Join(dataDir, "covers")
	_ = os.MkdirAll(audioDir, 0700)
	_ = os.MkdirAll(coverDir, 0700)
	return &CacheManager{
		pool:        pool,
		dataDir:     dataDir,
		audioDir:    audioDir,
		coverDir:    coverDir,
		maxBytes:    int64(maxSizeMB) * 1024 * 1024,
		inUse:       map[string]int{},
		handoff:     map[string]time.Time{},
		downloading: map[string]struct{}{},
		remuxing:    map[string]*remuxCall{},
		rangeSem:    make(chan struct{}, 8),
	}
}

func (cm *CacheManager) SetMaxSizeMB(mb int) {
	if mb < 64 {
		mb = 64
	}
	cm.mu.Lock()
	cm.maxBytes = int64(mb) * 1024 * 1024
	cm.mu.Unlock()
}

func audioCacheStem(source, trackID, quality string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(source) + ":" + trackID + ":" + strings.ToLower(quality)))
	return hex.EncodeToString(sum[:16])
}

// LookupAudio checks whether a cached audio file exists for (source, trackID, quality).
func (cm *CacheManager) LookupAudio(source, trackID, quality string) (string, bool) {
	stem := audioCacheStem(source, trackID, quality)
	for _, ext := range []string{".flac", ".mp3", ".m4a", ".ogg", ".wav"} {
		p := filepath.Join(cm.audioDir, stem+ext)
		if info, err := os.Stat(p); err == nil && info.Size() > 0 {
			now := time.Now()
			_ = os.Chtimes(p, now, now) // Touch mtime for LRU ordering
			return p, true
		}
	}
	return "", false
}

// LookupAppleFLACM4A checks whether a faststart FLAC-in-MP4 (.iosflac.m4a) cache file exists.
func (cm *CacheManager) LookupAppleFLACM4A(source, trackID, quality string) (string, bool) {
	stem := audioCacheStem(source, trackID, quality)
	p := filepath.Join(cm.audioDir, stem+".iosflac.m4a")
	if info, err := os.Stat(p); err == nil && info.Size() > 0 {
		now := time.Now()
		_ = os.Chtimes(p, now, now)
		return p, true
	}
	return "", false
}

// EnsureAppleFLACM4A returns a cached faststart FLAC-in-MP4 (.iosflac.m4a) file path for Apple AVPlayer,
// deduplicating concurrent Range requests (e.g. AVPlayer's bytes=0-1 probe + immediate bytes=0-N fetch).
func (cm *CacheManager) EnsureAppleFLACM4A(ctx context.Context, claims CapabilityClaims) (string, error) {
	if claims.Source == "" || claims.TrackID == "" || claims.Quality == "" {
		return "", fmt.Errorf("missing track identity for Apple FLAC cache")
	}
	if p, ok := cm.LookupAppleFLACM4A(claims.Source, claims.TrackID, claims.Quality); ok {
		return p, nil
	}
	stem := audioCacheStem(claims.Source, claims.TrackID, claims.Quality)
	cm.mu.Lock()
	if existing, ok := cm.remuxing[stem]; ok {
		cm.mu.Unlock()
		select {
		case <-existing.done:
			return existing.path, existing.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	call := &remuxCall{done: make(chan struct{})}
	cm.remuxing[stem] = call
	cm.mu.Unlock()

	go func() {
		defer func() {
			cm.mu.Lock()
			delete(cm.remuxing, stem)
			cm.mu.Unlock()
			close(call.done)
		}()
		remuxCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		call.path, call.err = cm.buildAppleFLACM4A(remuxCtx, claims, stem)
	}()

	select {
	case <-call.done:
		return call.path, call.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (cm *CacheManager) buildAppleFLACM4A(ctx context.Context, claims CapabilityClaims, stem string) (string, error) {
	finalPath := filepath.Join(cm.audioDir, stem+".iosflac.m4a")
	if info, err := os.Stat(finalPath); err == nil && info.Size() > 0 {
		return finalPath, nil
	}

	var raw []byte
	// Reuse locally cached raw .flac when already present.
	if cachedPath, ok := cm.LookupAudio(claims.Source, claims.TrackID, claims.Quality); ok && strings.HasSuffix(strings.ToLower(cachedPath), ".flac") {
		release := cm.Acquire(cachedPath)
		data, err := os.ReadFile(cachedPath)
		release()
		if err == nil && IsFLACPayload(data) {
			raw = data
		}
	}
	if len(raw) == 0 {
		tmpRawStem := filepath.Join(cm.audioDir, stem+".iosraw")
		tmpRawPath, err := cm.downloadToTempFile(ctx, claims, tmpRawStem)
		if err != nil {
			return "", err
		}
		defer os.Remove(tmpRawPath)
		data, err := os.ReadFile(tmpRawPath)
		if err != nil {
			return "", err
		}
		raw = data
	}

	if !IsFLACPayload(raw) {
		return "", fmt.Errorf("upstream payload is not raw FLAC")
	}
	m4a, err := RemuxFLACToMP4(raw)
	if err != nil {
		return "", err
	}

	partPath := finalPath + ".part"
	defer os.Remove(partPath)
	if err := os.WriteFile(partPath, m4a, 0600); err != nil {
		return "", err
	}
	if err := os.Rename(partPath, finalPath); err != nil {
		return "", err
	}
	cm.EnforceBudget()
	return finalPath, nil
}

func (cm *CacheManager) downloadToTempFile(ctx context.Context, claims CapabilityClaims, targetStem string) (string, error) {
	client := cm.pool.NewClient("app", 0, 20*time.Second, nil)
	partPath := targetStem + ".part"
	defer os.Remove(partPath)

	var totalSize int64
	var etag string
	acceptRanges := false
	if headReq, err := http.NewRequestWithContext(ctx, http.MethodHead, claims.URL, nil); err == nil {
		applyMediaHeaders(headReq, claims)
		if headResp, err := client.Do(headReq); err == nil {
			_, _ = io.Copy(io.Discard, headResp.Body)
			headResp.Body.Close()
			if headResp.StatusCode == http.StatusOK {
				totalSize = headResp.ContentLength
				etag = headResp.Header.Get("ETag")
				acceptRanges = strings.Contains(strings.ToLower(headResp.Header.Get("Accept-Ranges")), "bytes") &&
					headResp.Header.Get("Content-Encoding") == ""
			}
		}
	}
	finalPath := targetStem + ".tmp"
	if totalSize > maxRemuxFLACBytes {
		return "", fmt.Errorf("flac too large for remux: %d", totalSize)
	}
	const parallelThreshold = 8 << 20
	if acceptRanges && totalSize >= parallelThreshold && totalSize <= maxRemuxFLACBytes {
		if err := cm.parallelRangeDownload(ctx, client, claims, totalSize, etag, partPath); err == nil {
			if err := os.Rename(partPath, finalPath); err == nil {
				return finalPath, nil
			}
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, claims.URL, nil)
	if err != nil {
		return "", err
	}
	applyMediaHeaders(req, claims)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download status %d", resp.StatusCode)
	}
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxRemuxFLACBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n > maxRemuxFLACBytes {
		return "", fmt.Errorf("flac payload exceeded limit")
	}
	if err := os.Rename(partPath, finalPath); err != nil {
		return "", err
	}
	return finalPath, nil
}

// Acquire pins a cached path so LRU eviction cannot delete it mid-stream (plus 30s handoff window).
func (cm *CacheManager) Acquire(filePath string) func() {
	cm.mu.Lock()
	cm.inUse[filePath]++
	cm.mu.Unlock()
	return func() {
		cm.mu.Lock()
		cm.inUse[filePath]--
		if cm.inUse[filePath] <= 0 {
			delete(cm.inUse, filePath)
			cm.handoff[filePath] = time.Now().Add(30 * time.Second)
		}
		cm.mu.Unlock()
	}
}

func (cm *CacheManager) isProtected(filePath string) bool {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if cm.inUse[filePath] > 0 {
		return true
	}
	if until, ok := cm.handoff[filePath]; ok {
		if time.Now().Before(until) {
			return true
		}
		delete(cm.handoff, filePath)
	}
	return false
}

// BackgroundCacheAudio downloads an audio stream to local cache using 4-way parallel Range
// download when >= 8 MiB and supported, or single-stream fallback otherwise.
func (cm *CacheManager) BackgroundCacheAudio(ctx context.Context, claims CapabilityClaims) {
	stem := audioCacheStem(claims.Source, claims.TrackID, claims.Quality)
	cm.mu.Lock()
	if _, busy := cm.downloading[stem]; busy {
		cm.mu.Unlock()
		return
	}
	cm.downloading[stem] = struct{}{}
	cm.mu.Unlock()
	defer func() {
		cm.mu.Lock()
		delete(cm.downloading, stem)
		cm.mu.Unlock()
	}()

	if _, ok := cm.LookupAudio(claims.Source, claims.TrackID, claims.Quality); ok {
		return
	}
	dlCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	_ = cm.DownloadToFile(dlCtx, claims, filepath.Join(cm.audioDir, stem))
	cm.EnforceBudget()
}

// DownloadToFile fetches claims.URL into targetStem+<ext> atomically (.part -> rename),
// using 4-way parallel Range requests for large files (>= 8 MiB) when Accept-Ranges: bytes is advertised.
func (cm *CacheManager) DownloadToFile(ctx context.Context, claims CapabilityClaims, targetStem string) error {
	client := cm.pool.NewClient("app", 0, 20*time.Second, nil)

	// Probe headers for size, Accept-Ranges, ETag, and MIME.
	headReq, err := http.NewRequestWithContext(ctx, http.MethodHead, claims.URL, nil)
	if err != nil {
		return err
	}
	applyMediaHeaders(headReq, claims)

	var totalSize int64
	var etag, ct string
	acceptRanges := false
	if headResp, err := client.Do(headReq); err == nil {
		_, _ = io.Copy(io.Discard, headResp.Body)
		headResp.Body.Close()
		if headResp.StatusCode == http.StatusOK {
			totalSize = headResp.ContentLength
			etag = headResp.Header.Get("ETag")
			ct = headResp.Header.Get("Content-Type")
			acceptRanges = strings.Contains(strings.ToLower(headResp.Header.Get("Accept-Ranges")), "bytes") &&
				headResp.Header.Get("Content-Encoding") == ""
		}
	}

	ext := inferExtFromMIME(repairAudioMIME(ct, claims.URL, claims.Filename), claims.URL)
	finalPath := targetStem + ext
	partPath := finalPath + ".part"
	defer os.Remove(partPath)

	const parallelThreshold = 8 << 20 // 8 MiB
	if acceptRanges && totalSize >= parallelThreshold && totalSize <= 512<<20 {
		if err := cm.parallelRangeDownload(ctx, client, claims, totalSize, etag, partPath); err == nil {
			return os.Rename(partPath, finalPath)
		}
	}

	// Single-stream fallback.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, claims.URL, nil)
	if err != nil {
		return err
	}
	applyMediaHeaders(req, claims)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download status %d", resp.StatusCode)
	}
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, io.LimitReader(resp.Body, 512<<20))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(partPath, finalPath)
}

func (cm *CacheManager) parallelRangeDownload(ctx context.Context, client *http.Client, claims CapabilityClaims, totalSize int64, etag, partPath string) error {
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := f.Truncate(totalSize); err != nil {
		f.Close()
		return err
	}
	defer f.Close()

	const chunks = 4
	chunkSize := (totalSize + chunks - 1) / chunks
	var wg sync.WaitGroup
	errCh := make(chan error, chunks)
	pCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	for i := int64(0); i < chunks; i++ {
		start := i * chunkSize
		end := start + chunkSize - 1
		if end >= totalSize {
			end = totalSize - 1
		}
		if start > end {
			break
		}
		wg.Add(1)
		go func(s, e int64) {
			defer wg.Done()
			select {
			case cm.rangeSem <- struct{}{}:
				defer func() { <-cm.rangeSem }()
			case <-pCtx.Done():
				errCh <- pCtx.Err()
				return
			}
			var lastErr error
			for attempt := 0; attempt < 3; attempt++ {
				if pCtx.Err() != nil {
					errCh <- pCtx.Err()
					return
				}
				req, err := http.NewRequestWithContext(pCtx, http.MethodGet, claims.URL, nil)
				if err != nil {
					lastErr = err
					continue
				}
				applyMediaHeaders(req, claims)
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", s, e))
				if etag != "" {
					req.Header.Set("If-Range", etag)
				}
				resp, err := client.Do(req)
				if err != nil {
					lastErr = err
					continue
				}
				if resp.StatusCode != http.StatusPartialContent {
					_, _ = io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
					lastErr = fmt.Errorf("expected 206, got %d", resp.StatusCode)
					cancel()
					errCh <- lastErr
					return
				}
				expected := e - s + 1
				data, readErr := io.ReadAll(io.LimitReader(resp.Body, expected+1))
				resp.Body.Close()
				if readErr != nil || int64(len(data)) != expected {
					lastErr = fmt.Errorf("chunk mismatch got=%d want=%d err=%v", len(data), expected, readErr)
					continue
				}
				if _, wErr := f.WriteAt(data, s); wErr != nil {
					errCh <- wErr
					cancel()
					return
				}
				return
			}
			errCh <- lastErr
			cancel()
		}(start, end)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

func applyMediaHeaders(req *http.Request, claims CapabilityClaims) {
	req.Header.Set("User-Agent", defaultBrowserUA)
	if claims.Referer != "" {
		req.Header.Set("Referer", claims.Referer)
	}
	for k, v := range claims.Headers {
		if !strings.EqualFold(k, "Host") {
			req.Header.Set(k, v)
		}
	}
}

// Stats returns current audio & cover cache footprint.
func (cm *CacheManager) Stats() CacheStats {
	cm.mu.Lock()
	maxB := cm.maxBytes
	cm.mu.Unlock()
	af, ab := dirUsage(cm.audioDir)
	cf, cb := dirUsage(cm.coverDir)
	return CacheStats{
		AudioFiles: af,
		AudioBytes: ab,
		CoverFiles: cf,
		CoverBytes: cb,
		TotalBytes: ab + cb,
		MaxBytes:   maxB,
	}
}

// EnforceBudget evicts oldest unprotected cached files when total size exceeds maxBytes.
func (cm *CacheManager) EnforceBudget() int {
	stats := cm.Stats()
	if stats.TotalBytes <= stats.MaxBytes {
		return 0
	}
	type fileEntry struct {
		path    string
		size    int64
		modTime time.Time
	}
	var all []fileEntry
	for _, dir := range []string{cm.audioDir, cm.coverDir} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() || strings.HasSuffix(e.Name(), ".part") || strings.HasSuffix(e.Name(), ".tmp") {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			all = append(all, fileEntry{path: filepath.Join(dir, e.Name()), size: info.Size(), modTime: info.ModTime()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].modTime.Before(all[j].modTime) })

	removed := 0
	current := stats.TotalBytes
	for _, f := range all {
		if current <= stats.MaxBytes {
			break
		}
		if cm.isProtected(f.path) {
			continue
		}
		// Re-stat before delete to avoid removing a freshly rewritten file.
		if info, err := os.Stat(f.path); err == nil && info.Size() == f.size && info.ModTime().Equal(f.modTime) {
			if os.Remove(f.path) == nil {
				current -= f.size
				removed++
			}
		}
	}
	return removed
}

// Clear removes all unprotected cached files in target ("all", "audio", or "cover").
func (cm *CacheManager) Clear(target string) int {
	var dirs []string
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "audio":
		dirs = []string{cm.audioDir}
	case "cover", "covers":
		dirs = []string{cm.coverDir}
	default:
		dirs = []string{cm.audioDir, cm.coverDir}
	}
	removed := 0
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			p := filepath.Join(dir, e.Name())
			if cm.isProtected(p) {
				continue
			}
			if os.Remove(p) == nil {
				removed++
			}
		}
	}
	return removed
}

func dirUsage(dir string) (int, int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	count := 0
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil {
			count++
			total += info.Size()
		}
	}
	return count, total
}

// FormatBytes renders bytes as human-readable MB/GB.
func FormatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return strconv.FormatFloat(float64(b)/float64(1<<30), 'f', 2, 64) + " GB"
	case b >= 1<<20:
		return strconv.FormatFloat(float64(b)/float64(1<<20), 'f', 2, 64) + " MB"
	case b >= 1<<10:
		return strconv.FormatFloat(float64(b)/float64(1<<10), 'f', 1, 64) + " KB"
	default:
		return strconv.FormatInt(b, 10) + " B"
	}
}
