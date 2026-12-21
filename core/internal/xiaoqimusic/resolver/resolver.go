package resolver

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

// ProviderSet supplies live active providers dynamically on each resolution call
// (reflecting hot-edited admin configs without restarting the plugin worker).
type ProviderSet interface {
	PlaybackProviders(ctx context.Context) []provider.PlaybackProvider
	SearchPlatform(ctx context.Context, source, query string, page, pageSize int) (domain.SearchResult, error)
}

// TrackHydrator is optionally implemented by ProviderSet to enrich numeric-only track requests
// (e.g., QQ numeric song ID -> songmid + strMediaMid + duration) once before all tiers run,
// ensuring Tier 1 (account_pool) and Tier 2/3/4 (HTTP template / LX sandbox / lxserver) receive
// complete metadata.
type TrackHydrator interface {
	GetTracks(ctx context.Context, source string, ids []string) ([]domain.Track, error)
}

const (
	resolvedURLCacheTTL      = 5 * time.Minute
	resolvedURLCacheMaxItems = 2048
	circuitFailThreshold     = 4
	circuitCooldownDuration  = 3 * time.Minute
)

type cachedResolution struct {
	url                string
	referer            string
	headers            map[string]string
	quality            string
	resolvedSource     string
	resolvedProvider   string
	matchedCrossSource bool
	contentLength      int64
	expiresAt          time.Time
}

type providerCircuitState struct {
	consecutiveFails int
	openUntil        time.Time
}

// Resolver orchestrates multi-tier playback URL resolution:
// singleflight deduplication -> 8s deadline budget -> local cache -> short-TTL URL cache ->
// ordered providers with runtime circuit breaker -> cross-platform scored matching ->
// quality fallback -> 3-state Range: 0-0 probe -> HMAC proxy URL.
type Resolver struct {
	st         *store.Store
	pool       *media.TransportPool
	signer     *media.TokenSigner
	cache      *media.CacheManager
	providers  ProviderSet
	pluginBase string

	sf singleflight.Group

	cacheMu  sync.RWMutex
	urlCache map[string]cachedResolution

	cbMu     sync.Mutex
	circuits map[string]*providerCircuitState
}

func New(st *store.Store, pool *media.TransportPool, signer *media.TokenSigner, cache *media.CacheManager, providers ProviderSet, pluginBase string) *Resolver {
	if strings.TrimSpace(pluginBase) == "" {
		pluginBase = "/music"
	}
	return &Resolver{
		st:         st,
		pool:       pool,
		signer:     signer,
		cache:      cache,
		providers:  providers,
		pluginBase: strings.TrimRight(pluginBase, "/"),
		urlCache:   map[string]cachedResolution{},
		circuits:   map[string]*providerCircuitState{},
	}
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// isSuspiciousSmallClip detects VIP preview clips or spoken restriction audio notices even when
// callers (such as /api/playback) omit track duration (durationSeconds == 0).
func isSuspiciousSmallClip(contentLength int64, durationSeconds int, quality string) bool {
	if contentLength <= 0 {
		return false
	}
	if durationSeconds >= 90 {
		return contentLength < 650*1024
	}
	if durationSeconds > 0 {
		return false
	}
	switch domain.NormalizeQuality(quality) {
	case "master", "flac24bit", "flac":
		return contentLength < 1024*1024
	default:
		return contentLength < 400*1024
	}
}

func isCircuitProtectedTier(tier string) bool {
	t := strings.ToLower(strings.TrimSpace(tier))
	return t == store.SourceKindHTTPTemplate || t == store.SourceKindLXServerREST || t == store.SourceKindLXServerSubsonic
}

func (r *Resolver) isCircuitOpen(providerName string, now time.Time) bool {
	r.cbMu.Lock()
	defer r.cbMu.Unlock()
	st, ok := r.circuits[providerName]
	if !ok || st.openUntil.IsZero() {
		return false
	}
	if !now.Before(st.openUntil) {
		st.openUntil = time.Time{}
		st.consecutiveFails = 0
		return false
	}
	return true
}

func (r *Resolver) recordProviderOutcome(prov provider.PlaybackProvider, ok bool) {
	if prov == nil || !isCircuitProtectedTier(prov.Tier()) {
		return
	}
	name := prov.Name()
	r.cbMu.Lock()
	defer r.cbMu.Unlock()
	st := r.circuits[name]
	if st == nil {
		st = &providerCircuitState{}
		r.circuits[name] = st
	}
	if ok {
		st.consecutiveFails = 0
		st.openUntil = time.Time{}
		return
	}
	st.consecutiveFails++
	if st.consecutiveFails >= circuitFailThreshold {
		st.openUntil = time.Now().Add(circuitCooldownDuration)
	}
}

func (r *Resolver) lookupURLCache(key string) (cachedResolution, bool) {
	now := time.Now()
	r.cacheMu.RLock()
	entry, ok := r.urlCache[key]
	r.cacheMu.RUnlock()
	if !ok {
		return cachedResolution{}, false
	}
	if now.After(entry.expiresAt) {
		r.cacheMu.Lock()
		if cur, exists := r.urlCache[key]; exists && now.After(cur.expiresAt) {
			delete(r.urlCache, key)
		}
		r.cacheMu.Unlock()
		return cachedResolution{}, false
	}
	return entry, true
}

func (r *Resolver) storeURLCache(key string, entry cachedResolution) {
	if strings.TrimSpace(entry.url) == "" {
		return
	}
	now := time.Now()
	entry.expiresAt = now.Add(resolvedURLCacheTTL)
	entry.headers = cloneStringMap(entry.headers)
	r.cacheMu.Lock()
	defer r.cacheMu.Unlock()
	if len(r.urlCache) >= resolvedURLCacheMaxItems {
		for k, v := range r.urlCache {
			if now.After(v.expiresAt) {
				delete(r.urlCache, k)
			}
		}
		if len(r.urlCache) >= resolvedURLCacheMaxItems {
			// Evict oldest quarter to stay strictly bounded.
			removed := 0
			target := resolvedURLCacheMaxItems / 4
			for k := range r.urlCache {
				delete(r.urlCache, k)
				removed++
				if removed >= target {
					break
				}
			}
		}
	}
	r.urlCache[key] = entry
}

// Resolve executes the deduplicated, deadline-bounded playback resolution pipeline.
func (r *Resolver) Resolve(ctx context.Context, req domain.PlaybackRequest) domain.PlaybackResult {
	req.Track.EnsureNormalized()
	req.Quality = domain.NormalizeQuality(req.Quality)

	sfKey := fmt.Sprintf("%s:%s:%s:%t:%t:%d:%s",
		req.Track.Source, req.Track.ID, req.Quality,
		req.AllowFallback, req.AllowCrossSource, req.MaxBitrateKbps,
		strings.Join(req.ExcludeProviders, ","),
	)
	val, _, _ := r.sf.Do(sfKey, func() (any, error) {
		return r.resolveUncached(ctx, req, sfKey), nil
	})
	return val.(domain.PlaybackResult)
}

func (r *Resolver) resolveUncached(ctx context.Context, req domain.PlaybackRequest, cacheKey string) domain.PlaybackResult {
	started := time.Now()
	cfg, err := r.st.GetSettings(ctx)
	if err != nil {
		cfg = store.DefaultSettings()
	}

	budget := time.Duration(cfg.ResolveBudgetMs) * time.Millisecond
	if budget <= 0 {
		budget = 8 * time.Second
	}
	probeTimeout := time.Duration(cfg.ProbeTimeoutMs) * time.Millisecond
	if probeTimeout <= 0 {
		probeTimeout = 2500 * time.Millisecond
	}

	rCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	res := domain.PlaybackResult{
		Source:  req.Track.Source,
		TrackID: req.Track.ID,
	}

	allowFallback := req.AllowFallback
	qualities := domain.QualityFallbackChain(req.Quality, allowFallback)
	if req.MaxBitrateKbps > 0 {
		filtered := make([]string, 0, len(qualities))
		for _, q := range qualities {
			if domain.QualityBitrateKbps(q) <= req.MaxBitrateKbps {
				filtered = append(filtered, q)
			}
		}
		if len(filtered) > 0 {
			qualities = filtered
		}
	}

	// Stage 0: Local file cache hit (instant playback).
	if req.PreferCache && r.cache != nil {
		for _, q := range qualities {
			if _, ok := r.cache.LookupAudio(req.Track.Source, req.Track.ID, q); ok {
				res.Available = true
				res.Quality = q
				res.ResolvedSource = req.Track.Source
				res.ResolvedProvider = "local-cache"
				res.FromCache = true
				res.ProbeState = string(ProbeOK)
				res.LatencyMs = time.Since(started).Milliseconds()
				r.attachProxyURLs(&res, req.Track, "https://cache.local/audio", "", nil, cfg, req.PreferAppleFLACMP4)
				r.recordLog(ctx, req, res)
				return res
			}
		}
	}

	// Stage 0b: Short-TTL in-memory resolved URL cache hit (re-signs fresh proxy URL tokens).
	if req.PreferCache && cacheKey != "" {
		if hit, ok := r.lookupURLCache(cacheKey); ok {
			res.Available = true
			res.URL = hit.url
			res.Quality = hit.quality
			res.ResolvedSource = hit.resolvedSource
			res.ResolvedProvider = hit.resolvedProvider
			res.MatchedCrossSource = hit.matchedCrossSource
			res.FromCache = true
			res.ProbeState = string(ProbeOK)
			res.ContentLength = hit.contentLength
			res.Headers = cloneStringMap(hit.headers)
			res.LatencyMs = time.Since(started).Milliseconds()
			r.attachProxyURLs(&res, req.Track, hit.url, hit.referer, hit.headers, cfg, req.PreferAppleFLACMP4)
			r.recordLog(ctx, req, res)
			return res
		}
	}

	excluded := make(map[string]bool, len(req.ExcludeProviders))
	for _, ex := range req.ExcludeProviders {
		excluded[strings.ToLower(strings.TrimSpace(ex))] = true
	}

	allProviders := r.orderedProviders(ctx, cfg.ProviderOrder, excluded)
	req.Track = r.hydrateTrackIfNeeded(rCtx, req.Track)
	var timeoutFallback *struct {
		cand       *provider.PlaybackCandidate
		crossMatch bool
	}

	tryTrack := func(stageCtx context.Context, target domain.Track, stage string, crossMatch bool) bool {
		provFails := map[string]int{}
		now := time.Now()
		// Check whether at least one non-tripped provider exists for target.Source;
		// if all providers are tripped, still allow trying them as a degraded safety net.
		hasHealthyForSource := false
		for _, p := range allProviders {
			if p.SupportsSource(target.Source) && (!isCircuitProtectedTier(p.Tier()) || !r.isCircuitOpen(p.Name(), now)) {
				hasHealthyForSource = true
				break
			}
		}
		for _, q := range qualities {
			if stageCtx.Err() != nil {
				return false
			}
			for _, prov := range allProviders {
				if stageCtx.Err() != nil {
					return false
				}
				if !prov.SupportsSource(target.Source) {
					continue
				}
				if hasHealthyForSource && isCircuitProtectedTier(prov.Tier()) && r.isCircuitOpen(prov.Name(), now) {
					if provFails[prov.Name()] == 0 {
						provFails[prov.Name()] = 2
						res.Attempts = append(res.Attempts, domain.PlaybackAttempt{
							Provider: prov.Name(), Source: target.Source, Quality: q,
							Stage: stage, Status: "skipped", Reason: "circuit-open-cooldown", CrossMatch: crossMatch,
						})
					}
					continue
				}
				// After 2 failed quality attempts for the same track on the same provider
				// (e.g., copyright-removed track failing both flac and 320k), skip lower
				// redundant qualities so cross-source failover happens promptly.
				if provFails[prov.Name()] >= 2 {
					continue
				}
				t0 := time.Now()
				cand, err := prov.ResolveURL(stageCtx, target, q)
				lat := time.Since(t0).Milliseconds()
				if err != nil || cand == nil || strings.TrimSpace(cand.URL) == "" {
					provFails[prov.Name()]++
					reason := "empty-url"
					if err != nil {
						reason = err.Error()
						if strings.Contains(reason, "invalid netease numeric song ID") {
							provFails[prov.Name()] = 2
						}
					}
					if stageCtx.Err() == nil {
						r.recordProviderOutcome(prov, false)
					}
					res.Attempts = append(res.Attempts, domain.PlaybackAttempt{
						Provider: prov.Name(), Source: target.Source, Quality: q,
						Stage: stage, Status: "failed", Reason: reason, LatencyMs: lat, CrossMatch: crossMatch,
					})
					continue
				}
				probe := ProbeAudioURL(stageCtx, r.pool, cand.URL, cand.Referer, cand.Headers, probeTimeout)
				// Reject likely VIP preview/trial clips or spoken restriction notices when full-length
				// providers are available; retain only as last-resort degraded fallback.
				if probe.State == ProbeOK && isSuspiciousSmallClip(probe.ContentLength, target.DurationSeconds, cand.Quality) {
					provFails[prov.Name()]++
					res.Attempts = append(res.Attempts, domain.PlaybackAttempt{
						Provider: prov.Name(), Source: target.Source, Quality: cand.Quality,
						Stage: stage, Status: "trial-clip", Reason: fmt.Sprintf("trial-clip-too-small(%dB)", probe.ContentLength),
						LatencyMs: time.Since(t0).Milliseconds(), CrossMatch: crossMatch,
					})
					if timeoutFallback == nil {
						cCopy := *cand
						timeoutFallback = &struct {
							cand       *provider.PlaybackCandidate
							crossMatch bool
						}{cand: &cCopy, crossMatch: crossMatch}
					}
					continue
				}
				res.Attempts = append(res.Attempts, domain.PlaybackAttempt{
					Provider: prov.Name(), Source: target.Source, Quality: cand.Quality,
					Stage: stage, Status: string(probe.State), Reason: probe.Reason,
					LatencyMs: time.Since(t0).Milliseconds(), CrossMatch: crossMatch,
				})
				switch probe.State {
				case ProbeOK:
					r.recordProviderOutcome(prov, true)
					res.Available = true
					res.URL = cand.URL
					res.Quality = cand.Quality
					res.ResolvedSource = target.Source
					res.ResolvedProvider = prov.Name()
					res.MatchedCrossSource = crossMatch
					res.ProbeState = string(ProbeOK)
					res.ContentLength = probe.ContentLength
					res.Headers = cand.Headers
					res.LatencyMs = time.Since(started).Milliseconds()
					r.attachProxyURLs(&res, req.Track, cand.URL, cand.Referer, cand.Headers, cfg, req.PreferAppleFLACMP4)
					if cacheKey != "" {
						r.storeURLCache(cacheKey, cachedResolution{
							url:                cand.URL,
							referer:            cand.Referer,
							headers:            cand.Headers,
							quality:            cand.Quality,
							resolvedSource:     target.Source,
							resolvedProvider:   prov.Name(),
							matchedCrossSource: crossMatch,
							contentLength:      probe.ContentLength,
						})
					}
					return true
				case ProbeTimeout:
					if timeoutFallback == nil {
						cCopy := *cand
						timeoutFallback = &struct {
							cand       *provider.PlaybackCandidate
							crossMatch bool
						}{cand: &cCopy, crossMatch: crossMatch}
					}
				default:
					r.recordProviderOutcome(prov, false)
					provFails[prov.Name()]++
				}
			}
		}
		return false
	}

	// Stage 1: Direct resolution on original platform.
	// When cross-source matching is enabled, cap Stage 1 to 55% of total budget so Stage 2 always has time to run.
	canCross := req.AllowCrossSource && cfg.AllowCrossSourceMatch && strings.TrimSpace(req.Track.Name) != ""
	stage1Ctx := rCtx
	var stage1Cancel context.CancelFunc
	if canCross {
		stage1Ctx, stage1Cancel = context.WithTimeout(rCtx, budget*55/100)
	}
	stage1OK := tryTrack(stage1Ctx, req.Track, "primary", false)
	if stage1Cancel != nil {
		stage1Cancel()
	}
	if stage1OK {
		r.recordLog(ctx, req, res)
		return res
	}

	// Stage 2: Cross-platform scored matching when enabled and song title is known.
	if canCross && rCtx.Err() == nil {
		matches := r.findCrossSourceMatches(rCtx, req.Track, cfg.CrossSourceOrder)
		for _, m := range matches {
			if tryTrack(rCtx, m, "cross-source", true) {
				r.recordLog(ctx, req, res)
				return res
			}
		}
	}

	// Stage 3: Degraded fallback to a timed-out (unconfirmed but non-404) candidate if budget expired.
	if timeoutFallback != nil {
		cand := timeoutFallback.cand
		res.Available = true
		res.URL = cand.URL
		res.Quality = cand.Quality
		res.ResolvedSource = cand.Source
		res.ResolvedProvider = cand.ProviderName
		res.MatchedCrossSource = timeoutFallback.crossMatch
		res.ProbeState = string(ProbeTimeout)
		res.Headers = cand.Headers
		res.LatencyMs = time.Since(started).Milliseconds()
		r.attachProxyURLs(&res, req.Track, cand.URL, cand.Referer, cand.Headers, cfg, req.PreferAppleFLACMP4)
		r.recordLog(ctx, req, res)
		return res
	}

	res.Available = false
	res.LatencyMs = time.Since(started).Milliseconds()
	if rCtx.Err() != nil {
		res.Reason = "解析超时（超过全局预算）"
	} else if len(allProviders) == 0 {
		res.Reason = "当前未配置可用的播放音源或账号池"
	} else {
		res.Reason = "所有已配置音源及音质均未能解析出有效可播链接"
	}
	r.recordLog(ctx, req, res)
	return res
}

func (r *Resolver) hydrateTrackIfNeeded(ctx context.Context, track domain.Track) domain.Track {
	if track.Source != domain.SourceTX || track.NumericID <= 0 {
		return track
	}
	needMid := strings.TrimSpace(track.Mid) == ""
	needMediaMid := track.Meta == nil || strings.TrimSpace(track.Meta["strMediaMid"]) == ""
	needDuration := track.DurationSeconds <= 0
	if !needMid && !needMediaMid && !needDuration {
		return track
	}
	hydrator, ok := r.providers.(TrackHydrator)
	if !ok {
		return track
	}
	hCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	list, err := hydrator.GetTracks(hCtx, domain.SourceTX, []string{fmt.Sprintf("%d", track.NumericID)})
	if err != nil || len(list) == 0 {
		return track
	}
	rich := list[0]
	if needMid && strings.TrimSpace(rich.Mid) != "" {
		track.Mid = rich.Mid
	}
	if strings.TrimSpace(track.Name) == "" && strings.TrimSpace(rich.Name) != "" {
		track.Name = rich.Name
	}
	if len(track.Artists) == 0 && len(rich.Artists) > 0 {
		track.Artists = rich.Artists
	}
	if strings.TrimSpace(track.Album) == "" && strings.TrimSpace(rich.Album) != "" {
		track.Album = rich.Album
	}
	if strings.TrimSpace(track.AlbumMid) == "" && strings.TrimSpace(rich.AlbumMid) != "" {
		track.AlbumMid = rich.AlbumMid
	}
	if needDuration && rich.DurationSeconds > 0 {
		track.DurationSeconds = rich.DurationSeconds
	}
	if needMediaMid && rich.Meta != nil && strings.TrimSpace(rich.Meta["strMediaMid"]) != "" {
		if track.Meta == nil {
			track.Meta = map[string]string{}
		}
		track.Meta["strMediaMid"] = rich.Meta["strMediaMid"]
	}
	track.EnsureNormalized()
	return track
}

func isTierExcluded(tier string, excluded map[string]bool) bool {
	t := strings.ToLower(strings.TrimSpace(tier))
	if excluded[t] {
		return true
	}
	if t == store.SourceKindLXServerREST || t == store.SourceKindLXServerSubsonic {
		return excluded["lxserver"]
	}
	return false
}

func tierOrderRank(tier string, rank map[string]int) int {
	t := strings.ToLower(strings.TrimSpace(tier))
	if r, ok := rank[t]; ok {
		return r
	}
	if t == store.SourceKindLXServerREST || t == store.SourceKindLXServerSubsonic {
		if r, ok := rank["lxserver"]; ok {
			return r
		}
	}
	return 999
}

func (r *Resolver) orderedProviders(ctx context.Context, tierOrder []string, excluded map[string]bool) []provider.PlaybackProvider {
	raw := r.providers.PlaybackProviders(ctx)
	rank := map[string]int{}
	for i, tier := range tierOrder {
		rank[strings.ToLower(strings.TrimSpace(tier))] = i
	}
	out := make([]provider.PlaybackProvider, 0, len(raw))
	for _, p := range raw {
		if excluded[strings.ToLower(p.Name())] || isTierExcluded(p.Tier(), excluded) {
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return tierOrderRank(out[i].Tier(), rank) < tierOrderRank(out[j].Tier(), rank)
	})
	return out
}

func (r *Resolver) findCrossSourceMatches(ctx context.Context, target domain.Track, order []string) []domain.Track {
	query := strings.TrimSpace(target.Name)
	if artist := target.EffectiveArtist(); artist != "" {
		query += " " + artist
	}
	type scored struct {
		track domain.Track
		score int
	}
	var all []scored
	for _, src := range order {
		src = domain.NormalizeSource(src)
		if src == target.Source || !domain.IsValidSource(src) {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		sr, err := r.providers.SearchPlatform(ctx, src, query, 1, 8)
		if err != nil {
			continue
		}
		for _, cand := range sr.Items {
			sc := domain.ScoreSongMatch(target, cand)
			if sc >= 60 {
				all = append(all, scored{track: cand, score: sc})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })
	limit := 3
	if len(all) < limit {
		limit = len(all)
	}
	out := make([]domain.Track, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, all[i].track)
	}
	return out
}

func (r *Resolver) attachProxyURLs(res *domain.PlaybackResult, track domain.Track, rawURL, referer string, headers map[string]string, cfg store.PluginSettings, preferAppleFLACMP4 bool) {
	if r.signer == nil || !cfg.EnableStreamProxy {
		return
	}
	ttl := time.Duration(cfg.StreamTokenTTLMinutes) * time.Minute
	filename := strings.TrimSpace(track.EffectiveArtist() + " - " + track.Name)
	if filename == "-" {
		filename = track.ID
	}
	var decryptKey string
	cleanHeaders := map[string]string{}
	for k, v := range headers {
		if strings.EqualFold(k, "X-Suxin-Decrypt-Key") {
			decryptKey = strings.TrimSpace(v)
			continue
		}
		cleanHeaders[k] = v
	}
	if len(cleanHeaders) == 0 {
		cleanHeaders = nil
	}
	ext := media.InferAudioExtension(rawURL, res.Quality)
	if decryptKey != "" {
		ext = ".m4a"
	}
	appleFLACToM4A := preferAppleFLACMP4 && decryptKey == "" && ext == ".flac"
	streamExt := ext
	if appleFLACToM4A {
		streamExt = ".m4a"
	}
	if tk, err := r.signer.Sign(media.CapabilityClaims{
		Kind:           "stream",
		URL:            rawURL,
		Source:         res.ResolvedSource,
		TrackID:        track.ID,
		Quality:        res.Quality,
		Filename:       filename,
		Referer:        referer,
		Headers:        cleanHeaders,
		DecryptKeyHex:  decryptKey,
		AppleFLACToM4A: appleFLACToM4A,
	}, ttl); err == nil {
		res.ProxyURL = r.pluginBase + "/media/stream/audio" + streamExt + "?tk=" + url.QueryEscape(tk)
	}
	if dtk, err := r.signer.Sign(media.CapabilityClaims{
		Kind:          "download",
		URL:           rawURL,
		Source:        res.ResolvedSource,
		TrackID:       track.ID,
		Quality:       res.Quality,
		Filename:      filename,
		Referer:       referer,
		Headers:       cleanHeaders,
		DecryptKeyHex: decryptKey,
	}, ttl); err == nil {
		res.DownloadURL = r.pluginBase + "/media/download?tk=" + url.QueryEscape(dtk)
	}
}

func (r *Resolver) recordLog(ctx context.Context, req domain.PlaybackRequest, res domain.PlaybackResult) {
	if r.st == nil {
		return
	}
	_ = r.st.InsertResolveLog(context.Background(), store.ResolveLog{
		Source:             req.Track.Source,
		TrackID:            req.Track.ID,
		TrackName:          req.Track.Name,
		RequestedQuality:   req.Quality,
		ResolvedProvider:   res.ResolvedProvider,
		ResolvedSource:     res.ResolvedSource,
		ResolvedQuality:    res.Quality,
		MatchedCrossSource: res.MatchedCrossSource,
		FromCache:          res.FromCache,
		Success:            res.Available,
		LatencyMs:          res.LatencyMs,
		Reason:             res.Reason,
		Attempts:           res.Attempts,
	})
}
