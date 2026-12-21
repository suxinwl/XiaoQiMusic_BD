package resolver

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/httptemplate"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

type fakeProvider struct {
	name    string
	tier    string
	sources map[string]bool
	calls   atomic.Int32
	fn      func(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error)
}

func (f *fakeProvider) Name() string                  { return f.name }
func (f *fakeProvider) Tier() string                  { return f.tier }
func (f *fakeProvider) SupportsSource(s string) bool  { return f.sources[domain.NormalizeSource(s)] }
func (f *fakeProvider) ResolveURL(ctx context.Context, t domain.Track, q string) (*provider.PlaybackCandidate, error) {
	f.calls.Add(1)
	return f.fn(ctx, t, q)
}

type fakeProviderSet struct {
	provs  []provider.PlaybackProvider
	search func(ctx context.Context, source, query string, page, pageSize int) (domain.SearchResult, error)
}

func (s *fakeProviderSet) PlaybackProviders(context.Context) []provider.PlaybackProvider { return s.provs }
func (s *fakeProviderSet) SearchPlatform(ctx context.Context, source, query string, page, pageSize int) (domain.SearchResult, error) {
	if s.search != nil {
		return s.search(ctx, source, query, page, pageSize)
	}
	return domain.SearchResult{}, nil
}

func newTestResolverStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	st := store.New(db, store.DialectSQLite, "suxin_", "resolver-test-secret")
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestTrialFilterFailoverCrossSourceAndSingleflight(t *testing.T) {
	if _, err := ValidateCandidateURL("https://cdn.example.com/musicrep-ts/trial.mp3"); err == nil {
		t.Fatal("expected trial-clip URL to be rejected")
	}

	audioBytes := bytes.Repeat([]byte("ID3AUDIO"), 128)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dead.flac":
			http.Error(w, "gone", http.StatusNotFound)
		case "/html.mp3":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>error</html>"))
		case "/good.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			http.ServeContent(w, r, "good.mp3", time.Unix(1700000000, 0), bytes.NewReader(audioBytes))
		default:
			http.NotFound(w, r)
		}
	}))
	defer cdn.Close()

	// Also spin up a mock Tier 2 declarative HTTP API server.
	tplAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"url":"` + cdn.URL + `/good.mp3"}}`))
	}))
	defer tplAPI.Close()

	pool := media.NewTransportPool(store.ProxyConfig{})
	pool.SetAllowLoopbackForTest(true)

	// Tier 1 fails on QQ with 404 + HTML error; Tier 2 HTTP template succeeds on NetEase cross-source match!
	p1 := &fakeProvider{
		name: "account-pool", tier: "account_pool",
		sources: map[string]bool{"tx": true},
		fn: func(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
			time.Sleep(30 * time.Millisecond)
			if quality == "flac" {
				return &provider.PlaybackCandidate{ProviderName: "account-pool", Source: "tx", Quality: "flac", URL: cdn.URL + "/dead.flac"}, nil
			}
			return &provider.PlaybackCandidate{ProviderName: "account-pool", Source: "tx", Quality: quality, URL: cdn.URL + "/html.mp3"}, nil
		},
	}

	p2 := httptemplate.New(store.SourceNode{
		Name:           "MyCleanHTTP",
		Kind:           store.SourceKindHTTPTemplate,
		Secret:         "secret-key",
		Platforms:      []string{"wy"},
		AllowedDomains: []string{"127.0.0.1"},
		TimeoutMs:      3000,
		Template: &store.HTTPTemplateConfig{
			Method:           "GET",
			URLTemplate:      tplAPI.URL + "/resolve?src={source}&id={id}&br={mappedQuality}",
			Headers:          map[string]string{"X-API-Key": "{apiKey}"},
			QualityMap:       map[string]string{"320k": "320"},
			ResponseCodePath: "code",
			SuccessCode:      "0",
			ResponseURLPath:  "data.url",
		},
	}, pool)

	pset := &fakeProviderSet{
		provs: []provider.PlaybackProvider{p1, p2},
		search: func(ctx context.Context, source, query string, page, pageSize int) (domain.SearchResult, error) {
			if source == "wy" {
				return domain.SearchResult{
					Source: "wy",
					Items: []domain.Track{
						{Source: "wy", ID: "99999", Name: "晴天", Artists: []string{"周杰伦"}, Album: "叶惠美", DurationSeconds: 269},
					},
				}, nil
			}
			return domain.SearchResult{}, nil
		},
	}

	st := newTestResolverStore(t)
	signer := media.NewTokenSigner("resolver-secret")
	res := New(st, pool, signer, nil, pset, "/music")

	req := domain.PlaybackRequest{
		Track:            domain.Track{Source: "tx", ID: "1001", Name: "晴天", Artists: []string{"周杰伦"}, Album: "叶惠美", DurationSeconds: 269},
		Quality:          "flac",
		AllowFallback:    true,
		AllowCrossSource: true,
	}

	// Verify singleflight deduplicates 5 concurrent callers.
	var wg sync.WaitGroup
	results := make([]domain.PlaybackResult, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = res.Resolve(context.Background(), req)
		}(i)
	}
	wg.Wait()

	for i, r := range results {
		if !r.Available || !r.MatchedCrossSource || r.ResolvedSource != "wy" || !strings.HasPrefix(r.ProxyURL, "/music/media/stream/audio.mp3?tk=") {
			t.Fatalf("caller %d got unexpected result: %+v", i, r)
		}
	}
	if p1.calls.Load() > 6 {
		t.Fatalf("singleflight failed to deduplicate concurrent requests: calls=%d", p1.calls.Load())
	}
}

type fakeHydratingProviderSet struct {
	fakeProviderSet
	hydratedCalls atomic.Int32
	hydrateFn     func(ctx context.Context, source string, ids []string) ([]domain.Track, error)
}

func (s *fakeHydratingProviderSet) GetTracks(ctx context.Context, source string, ids []string) ([]domain.Track, error) {
	s.hydratedCalls.Add(1)
	if s.hydrateFn != nil {
		return s.hydrateFn(ctx, source, ids)
	}
	return nil, nil
}

func TestLXFusionOrderHydrationAndTrialFailover(t *testing.T) {
	trialAudio := bytes.Repeat([]byte("T"), 120*1024)   // < 650KB -> trial clip
	fullAudio := bytes.Repeat([]byte("F"), 1024*1024)   // 1MB -> full track

	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		switch r.URL.Path {
		case "/trial.mp3":
			http.ServeContent(w, r, "trial.mp3", time.Unix(1700000000, 0), bytes.NewReader(trialAudio))
		case "/full.mp3":
			http.ServeContent(w, r, "full.mp3", time.Unix(1700000000, 0), bytes.NewReader(fullAudio))
		default:
			http.NotFound(w, r)
		}
	}))
	defer cdn.Close()

	pool := media.NewTransportPool(store.ProxyConfig{})
	pool.SetAllowLoopbackForTest(true)

	var seenMidByLX string
	var order []string
	var lxShouldFail bool
	ooProv := &fakeProvider{
		name: "account-pool", tier: "account_pool",
		sources: map[string]bool{"tx": true, "wy": true, "kw": true, "kg": true, "mg": true, "qs": true},
		fn: func(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
			order = append(order, "account_pool")
			return &provider.PlaybackCandidate{ProviderName: "account-pool", Source: track.Source, Quality: quality, URL: cdn.URL + "/full.mp3"}, nil
		},
	}
	lxProv := &fakeProvider{
		name: "lxserver:demo", tier: store.SourceKindLXServerREST,
		sources: map[string]bool{"tx": true, "wy": true, "kw": true, "kg": true, "mg": true, "qs": true},
		fn: func(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
			order = append(order, "lxserver")
			seenMidByLX = track.Mid + "|" + track.Meta["strMediaMid"]
			if lxShouldFail {
				return &provider.PlaybackCandidate{ProviderName: "lxserver:demo", Source: track.Source, Quality: quality, URL: cdn.URL + "/trial.mp3"}, nil
			}
			return &provider.PlaybackCandidate{ProviderName: "lxserver:demo", Source: track.Source, Quality: quality, URL: cdn.URL + "/full.mp3"}, nil
		},
	}

	pset := &fakeHydratingProviderSet{
		fakeProviderSet: fakeProviderSet{provs: []provider.PlaybackProvider{ooProv, lxProv}},
		hydrateFn: func(ctx context.Context, source string, ids []string) ([]domain.Track, error) {
			return []domain.Track{{
				Source: "tx", ID: "97773", NumericID: 97773, Mid: "0039MnYb0qxYhV",
				Name: "晴天", Artists: []string{"周杰伦"}, DurationSeconds: 269,
				Meta: map[string]string{"strMediaMid": "064YyRNb0gDV4P"},
			}}, nil
		},
	}

	st := newTestResolverStore(t)
	signer := media.NewTokenSigner("resolver-lx-secret")
	res := New(st, pool, signer, nil, pset, "/music")

	// 1. Default policy (zero_js_first): lxserver_rest runs FIRST across all 6 platforms and receives hydrated QQ songmid!
	out := res.Resolve(context.Background(), domain.PlaybackRequest{
		Track:            domain.Track{Source: "tx", ID: "97773", NumericID: 97773},
		Quality:          "320k",
		AllowFallback:    true,
		AllowCrossSource: false,
	})
	if !out.Available || out.ResolvedProvider != "lxserver:demo" || len(order) != 1 || order[0] != "lxserver" {
		t.Fatalf("expected default zero_js_first to resolve via lxserver_rest first without touching pool, got order=%v out=%+v", order, out)
	}
	if seenMidByLX != "0039MnYb0qxYhV|064YyRNb0gDV4P" {
		t.Fatalf("expected hydrated songmid & strMediaMid passed to LX provider, got %q", seenMidByLX)
	}

	// 2. When zero-JS lxserver returns a trial clip / fails, resolver falls back seamlessly to account pool (account_pool) across any of the 6 platforms!
	for _, src := range []string{"tx", "wy", "kw", "kg", "mg", "qs"} {
		order = nil
		lxShouldFail = true
		fbOut := res.Resolve(context.Background(), domain.PlaybackRequest{
			Track:            domain.Track{Source: src, ID: "id-" + src, Mid: "mid-" + src, DurationSeconds: 240},
			Quality:          "320k",
			AllowFallback:    false,
			AllowCrossSource: false,
		})
		if !fbOut.Available || fbOut.ResolvedProvider != "account-pool" || len(order) != 2 || order[0] != "lxserver" || order[1] != "account_pool" {
			t.Fatalf("source %s: expected lxserver -> account_pool fallback, got order=%v out=%+v", src, order, fbOut)
		}
	}

	// 3. Explicit pool_first policy orders account_pool ahead of lxserver_rest.
	lxShouldFail = false
	cfg, _ := st.GetSettings(context.Background())
	cfg.PlaybackPriorityPolicy = "pool_first"
	_ = st.SaveSettings(context.Background(), cfg)
	order = nil
	out2 := res.Resolve(context.Background(), domain.PlaybackRequest{
		Track:            domain.Track{Source: "tx", ID: "97773", NumericID: 97773, Mid: "0039MnYb0qxYhV", DurationSeconds: 269, Meta: map[string]string{"strMediaMid": "064YyRNb0gDV4P"}},
		Quality:          "320k",
		AllowFallback:    false,
		AllowCrossSource: false,
	})
	if !out2.Available || len(order) == 0 || order[0] != "account_pool" {
		t.Fatalf("expected pool_first policy to call account_pool first, got order=%v out=%+v", order, out2)
	}

	// 4. ExcludeProviders: ["lxserver"] must exclude lxserver_rest.
	ordered := res.orderedProviders(context.Background(), cfg.ProviderOrder, map[string]bool{"lxserver": true})
	for _, p := range ordered {
		if p.Name() == "lxserver:demo" {
			t.Fatalf("expected lxserver exclusion to filter out lxserver_rest")
		}
	}
}

func TestShortTTLURLCacheAndHTTPProviderCircuitBreaker(t *testing.T) {
	fullAudio := bytes.Repeat([]byte("A"), 800*1024)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		http.ServeContent(w, r, "song.mp3", time.Unix(1700000000, 0), bytes.NewReader(fullAudio))
	}))
	defer cdn.Close()

	pool := media.NewTransportPool(store.ProxyConfig{})
	pool.SetAllowLoopbackForTest(true)

	deadProv := &fakeProvider{
		name: "http:dead-node", tier: store.SourceKindHTTPTemplate,
		sources: map[string]bool{"wy": true},
		fn: func(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
			return nil, context.DeadlineExceeded
		},
	}
	goodProv := &fakeProvider{
		name: "account-pool", tier: "account_pool",
		sources: map[string]bool{"wy": true},
		fn: func(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
			return &provider.PlaybackCandidate{
				ProviderName: "account-pool", Source: "wy", Quality: quality, URL: cdn.URL + "/song.mp3",
			}, nil
		},
	}

	st := newTestResolverStore(t)
	cfg, _ := st.GetSettings(context.Background())
	cfg.ProviderOrder = []string{store.SourceKindHTTPTemplate, "account_pool"}
	_ = st.SaveSettings(context.Background(), cfg)

	pset := &fakeProviderSet{provs: []provider.PlaybackProvider{deadProv, goodProv}}
	res := New(st, pool, media.NewTokenSigner("cache-cb-secret"), nil, pset, "/music")

	// 1. Repeat play of the same track with PreferCache=true must hit short-TTL URL cache without re-calling providers.
	req1 := domain.PlaybackRequest{
		Track:       domain.Track{Source: "wy", ID: "186016", NumericID: 186016, Name: "晴天", DurationSeconds: 269},
		Quality:     "320k",
		PreferCache: true,
	}
	first := res.Resolve(context.Background(), req1)
	if !first.Available || first.FromCache || first.ResolvedProvider != "account-pool" {
		t.Fatalf("unexpected first resolve result: %+v", first)
	}
	goodCallsAfterFirst := goodProv.calls.Load()

	second := res.Resolve(context.Background(), req1)
	if !second.Available || !second.FromCache || second.ProxyURL == "" {
		t.Fatalf("expected second resolve to hit in-memory URL cache with fresh proxyUrl, got %+v", second)
	}
	if goodProv.calls.Load() != goodCallsAfterFirst {
		t.Fatalf("expected cache hit to skip provider invocation: before=%d after=%d", goodCallsAfterFirst, goodProv.calls.Load())
	}

	// 2. Drive dead HTTP template provider past circuitFailThreshold (4 consecutive failures) across distinct tracks,
	// then verify the next track skips deadProv completely (0 additional calls).
	for i := 0; i < 4; i++ {
		_ = res.Resolve(context.Background(), domain.PlaybackRequest{
			Track:   domain.Track{Source: "wy", ID: "9000" + string(rune('1'+i)), DurationSeconds: 200},
			Quality: "128k",
		})
	}
	deadCallsTripped := deadProv.calls.Load()
	afterTrip := res.Resolve(context.Background(), domain.PlaybackRequest{
		Track:   domain.Track{Source: "wy", ID: "999999", DurationSeconds: 200},
		Quality: "128k",
	})
	if !afterTrip.Available || afterTrip.ResolvedProvider != "account-pool" {
		t.Fatalf("expected healthy pool fallback after circuit trip, got %+v", afterTrip)
	}
	if deadProv.calls.Load() != deadCallsTripped {
		t.Fatalf("expected circuit-open dead provider to be skipped, calls before=%d after=%d", deadCallsTripped, deadProv.calls.Load())
	}
}

func TestKuwoNoticeURLAndUnknownDurationSmallClipFailover(t *testing.T) {
	if _, err := ValidateCandidateURL("https://kw-bj.kuwo.cn/21b5b352/6b0ec31a/nf/resource/n1/69/32/588957081.mp3"); err == nil {
		t.Fatal("expected Kuwo 588957081.mp3 spoken notice URL to be hard-rejected")
	}

	smallNotice := bytes.Repeat([]byte("N"), 181521) // 181 KB Kuwo spoken notice size
	fullFlac := bytes.Repeat([]byte("F"), 1500*1024) // 1.5 MB full audio
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/notice-clip.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			http.ServeContent(w, r, "notice-clip.mp3", time.Unix(1700000000, 0), bytes.NewReader(smallNotice))
		case "/full.flac":
			w.Header().Set("Content-Type", "audio/x-flac")
			http.ServeContent(w, r, "full.flac", time.Unix(1700000000, 0), bytes.NewReader(fullFlac))
		default:
			http.NotFound(w, r)
		}
	}))
	defer cdn.Close()

	pool := media.NewTransportPool(store.ProxyConfig{})
	pool.SetAllowLoopbackForTest(true)

	pBad := &fakeProvider{
		name: "kuwo-pool", tier: "account_pool",
		sources: map[string]bool{"kw": true},
		fn: func(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
			return &provider.PlaybackCandidate{
				ProviderName: "kuwo-pool", Source: "kw", Quality: quality, URL: cdn.URL + "/notice-clip.mp3",
			}, nil
		},
	}
	pGood := &fakeProvider{
		name: "http:wwwweb", tier: store.SourceKindHTTPTemplate,
		sources: map[string]bool{"kw": true},
		fn: func(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
			return &provider.PlaybackCandidate{
				ProviderName: "http:wwwweb", Source: "kw", Quality: quality, URL: cdn.URL + "/full.flac",
			}, nil
		},
	}

	st := newTestResolverStore(t)
	cfg, _ := st.GetSettings(context.Background())
	cfg.PlaybackPriorityPolicy = "pool_first"
	cfg.ProviderOrder = []string{"account_pool", store.SourceKindHTTPTemplate}
	_ = st.SaveSettings(context.Background(), cfg)

	pset := &fakeProviderSet{provs: []provider.PlaybackProvider{pBad, pGood}}
	res := New(st, pool, media.NewTokenSigner("kw-notice-secret"), nil, pset, "/music")

	// DurationSeconds == 0 mirrors Flutter /api/playback requests that omit track duration.
	out := res.Resolve(context.Background(), domain.PlaybackRequest{
		Track:   domain.Track{Source: "kw", ID: "666789566", Name: "烂奇迹", DurationSeconds: 0},
		Quality: "flac",
	})
	if !out.Available || out.ResolvedProvider != "http:wwwweb" {
		t.Fatalf("expected 181KB small clip on duration=0 flac to fail over to http:wwwweb, got %+v", out)
	}
}
