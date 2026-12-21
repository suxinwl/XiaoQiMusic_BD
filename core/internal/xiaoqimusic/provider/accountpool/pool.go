package accountpool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool/netease"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool/qqlogin"
	qqsdk "github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool/qqsdk"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

const (
	maxQQVIPAccountsPerResolve = 3
	maxQQPoolResolveBudget     = 3200 * time.Millisecond
	perQQAttemptTimeout        = 2200 * time.Millisecond
	qqTrialClipMinBytes        = 650 * 1024
	qqTrialClipMinDuration     = 90
)

var qqTrialOrBadURLRe = regexp.MustCompile(`(?i)(jd-musicrep-ts|/musicrep-ts/|[^a-z0-9]-ts/|trialinfo|freetrial|/404\b|status=404|error\.html)`)

// Pool hosts Tier 1 (XiaoQiMusic native pure-Go QQ Music + NetEase Cloud Music SDKs),
// VIP account pool selection with multi-account round-robin/failover, Client instance caching,
// QR login services, proactive 15m QQ refresh_token renewal, QQ experience-card relay,
// and daily login health checks with GoSuxin SMTP alerting.
type Pool struct {
	st      *store.Store
	netPool *media.TransportPool
	logger  *log.Logger

	mu             sync.Mutex
	qqClients      map[string]*qqsdk.Client // key: "uin|qm_keyst" (or "anon")
	qqCooldown     map[int64]time.Time      // accountDBID -> temporary failure cooldown deadline
	qqEndpoint      string // optional endpoint override for unit tests
	qqLyricFallback string // optional c.y.qq.com fallback base URL for unit tests
	neClient       *netease.Client
	qqLoginSvc     *qqlogin.Service
	neQRSvc        *netease.QRService
	refreshLock    map[int64]*sync.Mutex
	extraRefresher func(ctx context.Context, id int64) (store.PoolAccount, error)
	periodicHook   func(ctx context.Context)
	nowFn          func() time.Time

	issueBlockedMonth map[int64]string
	issueCooldown     map[int64]time.Time

	qqRR    atomic.Uint64
	wyRR    atomic.Uint64
	relayMu sync.Mutex
}

func (p *Pool) SetExtraAccountRefresher(fn func(ctx context.Context, id int64) (store.PoolAccount, error)) {
	p.mu.Lock()
	p.extraRefresher = fn
	p.mu.Unlock()
}

// SetPeriodicMaintenanceHook registers an optional callback executed after each 15-minute auto-renew pass
// (e.g. Kugou daily Lite VIP auto-claim).
func (p *Pool) SetPeriodicMaintenanceHook(fn func(ctx context.Context)) {
	p.mu.Lock()
	p.periodicHook = fn
	p.mu.Unlock()
}

// SetNetEaseBaseURLsForTest overrides NetEase WeAPI & App API base URLs in unit tests.
func (p *Pool) SetNetEaseBaseURLsForTest(baseURL, appBaseURL string) error {
	var opts []netease.Option
	if strings.TrimSpace(baseURL) != "" {
		opts = append(opts, netease.WithBaseURL(baseURL))
	}
	if strings.TrimSpace(appBaseURL) != "" {
		opts = append(opts, netease.WithAppBaseURL(appBaseURL))
	}
	cli, err := netease.NewClient(opts...)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.neClient = cli
	p.mu.Unlock()
	return nil
}

// SetQQEndpointForTest overrides the QQ Music API endpoint for unit/integration tests.
func (p *Pool) SetQQEndpointForTest(endpoint string) {
	p.mu.Lock()
	p.qqEndpoint = strings.TrimSpace(endpoint)
	p.qqClients = map[string]*qqsdk.Client{}
	p.mu.Unlock()
}

func (p *Pool) now() time.Time {
	if p != nil && p.nowFn != nil {
		return p.nowFn()
	}
	return time.Now()
}

func NewPool(st *store.Store, netPool *media.TransportPool, logger *log.Logger) (*Pool, error) {
	if logger == nil {
		logger = log.Default()
	}
	httpClient := netPool.NewClient("music", 20*time.Second, 15*time.Second, nil)
	neCli, err := netease.NewClient(netease.WithHTTPClient(httpClient))
	if err != nil {
		return nil, err
	}
	qqLogin, err := qqlogin.NewService(logger, qqlogin.WithHTTPClient(httpClient))
	if err != nil {
		return nil, err
	}
	neQR, err := netease.NewQRService(neCli, logger)
	if err != nil {
		return nil, err
	}
	return &Pool{
		st:                st,
		netPool:           netPool,
		logger:            logger,
		qqClients:         map[string]*qqsdk.Client{},
		qqCooldown:        map[int64]time.Time{},
		issueBlockedMonth: map[int64]string{},
		issueCooldown:     map[int64]time.Time{},
		neClient:          neCli,
		qqLoginSvc:        qqLogin,
		neQRSvc:     neQR,
		refreshLock: map[int64]*sync.Mutex{},
		nowFn:       time.Now,
	}, nil
}

func (p *Pool) Name() string { return "account-pool" }
func (p *Pool) Tier() string { return "account_pool" }

func (p *Pool) SupportsSource(source string) bool {
	norm := domain.NormalizeSource(source)
	return norm == domain.SourceTX || norm == domain.SourceWY
}

// StartBackgroundLoops starts the 15-minute 6-platform automatic renewal / keep-alive loop
// and the daily full login health-check loop.
func (p *Pool) StartBackgroundLoops(ctx context.Context) {
	go p.runAutoRenewLoop(ctx)
	go p.runDailyHealthLoop(ctx)
}

func (p *Pool) getQQClient(uin, qmKeyst string) (*qqsdk.Client, error) {
	uin = strings.TrimSpace(uin)
	qmKeyst = strings.TrimSpace(qmKeyst)
	cacheKey := "anon"
	if uin != "" && qmKeyst != "" {
		cacheKey = uin + "|" + qmKeyst
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if cli, ok := p.qqClients[cacheKey]; ok {
		return cli, nil
	}
	httpClient := p.netPool.NewClient("music", 20*time.Second, 15*time.Second, nil)
	opts := []qqsdk.Option{qqsdk.WithHTTPClient(httpClient)}
	if p.qqEndpoint != "" {
		opts = append(opts, qqsdk.WithEndpoint(p.qqEndpoint))
	}
	if uin != "" && qmKeyst != "" {
		opts = append(opts, qqsdk.WithCredentials(uin, qmKeyst))
	}
	cli, err := qqsdk.NewClient(opts...)
	if err != nil {
		return nil, err
	}
	if len(p.qqClients) > 32 {
		// Evict cached credentials safely when pool rotates.
		p.qqClients = map[string]*qqsdk.Client{}
	}
	p.qqClients[cacheKey] = cli
	return cli, nil
}

func (p *Pool) markQQCooldown(accountID int64, d time.Duration) {
	if accountID <= 0 || d <= 0 {
		return
	}
	p.mu.Lock()
	if p.qqCooldown == nil {
		p.qqCooldown = map[int64]time.Time{}
	}
	p.qqCooldown[accountID] = p.now().Add(d)
	p.mu.Unlock()
}

func (p *Pool) clearQQCooldown(accountID int64) {
	if accountID <= 0 {
		return
	}
	p.mu.Lock()
	delete(p.qqCooldown, accountID)
	p.mu.Unlock()
}

func (p *Pool) isQQCooledDown(accountID int64, now time.Time) bool {
	if accountID <= 0 {
		return false
	}
	p.mu.Lock()
	until, ok := p.qqCooldown[accountID]
	if ok && !until.After(now) {
		delete(p.qqCooldown, accountID)
		ok = false
	}
	p.mu.Unlock()
	return ok
}

func rotateAccounts(accounts []store.PoolAccount, offset uint64) []store.PoolAccount {
	n := len(accounts)
	if n <= 1 {
		return append([]store.PoolAccount(nil), accounts...)
	}
	start := int(offset % uint64(n))
	out := make([]store.PoolAccount, 0, n)
	out = append(out, accounts[start:]...)
	out = append(out, accounts[:start]...)
	return out
}

// selectQQPlaybackCandidates builds an ordered list of QQ pool accounts for a single playback request:
//   - Active unexpired VIP accounts are round-robin rotated first (up to maxQQVIPAccountsPerResolve),
//     skipping temporarily cooled-down accounts unless no healthy VIP account remains.
//   - When no active VIP exists in the pool, at most 1 non-VIP account is returned so VIP-locked songs
//     fail fast and leave ample budget for Tier 2/3/4 LX music sources.
func (p *Pool) selectQQPlaybackCandidates(ctx context.Context) []store.PoolAccount {
	accounts, err := p.st.ListActivePoolAccounts(ctx, domain.SourceTX)
	if err != nil || len(accounts) == 0 {
		return nil
	}
	nowTime := p.now()
	nowUnix := nowTime.Unix()
	var vipReady, vipCooled, freeReady, freeCooled []store.PoolAccount
	for _, acc := range accounts {
		if strings.TrimSpace(acc.Credential.UIN) == "" || strings.TrimSpace(acc.Credential.QMKeyst) == "" {
			continue
		}
		cooled := p.isQQCooledDown(acc.ID, nowTime)
		if acc.IsVIPActiveAt(nowUnix) {
			if cooled {
				vipCooled = append(vipCooled, acc)
			} else {
				vipReady = append(vipReady, acc)
			}
		} else {
			if cooled {
				freeCooled = append(freeCooled, acc)
			} else {
				freeReady = append(freeReady, acc)
			}
		}
	}

	rr := p.qqRR.Add(1) - 1
	if len(vipReady) > 0 || len(vipCooled) > 0 {
		rotated := rotateAccounts(vipReady, rr)
		if len(rotated) == 0 {
			rotated = rotateAccounts(vipCooled, rr)
			if len(rotated) > 1 {
				rotated = rotated[:1]
			}
		} else if len(rotated) > maxQQVIPAccountsPerResolve {
			rotated = rotated[:maxQQVIPAccountsPerResolve]
		}
		return rotated
	}
	if len(freeReady) > 0 {
		rotated := rotateAccounts(freeReady, rr)
		return rotated[:1]
	}
	if len(freeCooled) > 0 {
		rotated := rotateAccounts(freeCooled, rr)
		return rotated[:1]
	}
	return nil
}

func (p *Pool) mediaQQClient(ctx context.Context) (*qqsdk.Client, error) {
	if cands := p.selectQQPlaybackCandidates(ctx); len(cands) > 0 {
		return p.getQQClient(cands[0].Credential.UIN, cands[0].Credential.QMKeyst)
	}
	return p.getQQClient("", "")
}

// selectNetEasePlaybackCandidates builds an ordered list of NetEase pool accounts:
// active unexpired VIP accounts are round-robin rotated first (up to maxQQVIPAccountsPerResolve);
// when no active VIP exists, at most 1 non-VIP account is tried before failing fast.
func (p *Pool) selectNetEasePlaybackCandidates(ctx context.Context) []store.PoolAccount {
	accounts, err := p.st.ListActivePoolAccounts(ctx, domain.SourceWY)
	if err != nil || len(accounts) == 0 {
		return nil
	}
	nowTime := p.now()
	nowUnix := nowTime.Unix()
	var vipReady, vipCooled, freeReady, freeCooled []store.PoolAccount
	for _, acc := range accounts {
		if strings.TrimSpace(acc.Credential.Cookie) == "" {
			continue
		}
		cooled := p.isQQCooledDown(acc.ID, nowTime)
		if acc.IsVIPActiveAt(nowUnix) {
			if cooled {
				vipCooled = append(vipCooled, acc)
			} else {
				vipReady = append(vipReady, acc)
			}
		} else {
			if cooled {
				freeCooled = append(freeCooled, acc)
			} else {
				freeReady = append(freeReady, acc)
			}
		}
	}
	rr := p.wyRR.Add(1) - 1
	if len(vipReady) > 0 || len(vipCooled) > 0 {
		rotated := rotateAccounts(vipReady, rr)
		if len(rotated) == 0 {
			rotated = rotateAccounts(vipCooled, rr)
			if len(rotated) > 1 {
				rotated = rotated[:1]
			}
		} else if len(rotated) > maxQQVIPAccountsPerResolve {
			rotated = rotated[:maxQQVIPAccountsPerResolve]
		}
		return rotated
	}
	if len(freeReady) > 0 {
		return rotateAccounts(freeReady, rr)[:1]
	}
	if len(freeCooled) > 0 {
		return rotateAccounts(freeCooled, rr)[:1]
	}
	return nil
}

func (p *Pool) mediaNetEaseCookie(ctx context.Context) string {
	if cands := p.selectNetEasePlaybackCandidates(ctx); len(cands) > 0 {
		return cands[0].Credential.Cookie
	}
	return ""
}

// =============================================================================
// Search, Track Details, Playback, Lyrics, MV, HotSearch
// =============================================================================

func (p *Pool) Search(ctx context.Context, source, query string, page, pageSize int) (domain.SearchResult, error) {
	norm := domain.NormalizeSource(source)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = 20
	}
	if norm == domain.SourceWY {
		sr, err := p.neClient.SearchSongs(ctx, p.mediaNetEaseCookie(ctx), query, page, pageSize)
		if err != nil {
			return domain.SearchResult{}, err
		}
		items := make([]domain.Track, 0, len(sr.Songs))
		for _, s := range sr.Songs {
			items = append(items, convertNetEaseSong(s))
		}
		return domain.SearchResult{
			Source: domain.SourceWY, Query: query, Page: page, PageSize: pageSize,
			Total: sr.Total, HasMore: page*pageSize < sr.Total, Items: items,
		}, nil
	}

	if norm != domain.SourceTX {
		return domain.SearchResult{}, fmt.Errorf("account pool does not support source %s", source)
	}
	cli, err := p.mediaQQClient(ctx)
	if err != nil {
		return domain.SearchResult{}, err
	}
	res, err := cli.SearchSongs(ctx, query, page, pageSize)
	if err != nil {
		return domain.SearchResult{}, err
	}
	items, total := parseQQSearchSongs(res.Data)
	return domain.SearchResult{
		Source: domain.SourceTX, Query: query, Page: page, PageSize: pageSize,
		Total: total, HasMore: page*pageSize < total, Items: items,
	}, nil
}

func (p *Pool) GetTracks(ctx context.Context, source string, ids []string) ([]domain.Track, error) {
	norm := domain.NormalizeSource(source)
	numIDs := make([]int64, 0, len(ids))
	for _, raw := range ids {
		if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && n > 0 {
			numIDs = append(numIDs, n)
		}
	}
	if len(numIDs) == 0 {
		return []domain.Track{}, nil
	}
	if len(numIDs) > 50 {
		numIDs = numIDs[:50]
	}

	if norm == domain.SourceWY {
		songs, err := p.neClient.GetSongs(ctx, p.mediaNetEaseCookie(ctx), numIDs)
		if err != nil {
			return nil, err
		}
		out := make([]domain.Track, 0, len(songs))
		for _, s := range songs {
			out = append(out, convertNetEaseSong(s))
		}
		return out, nil
	}

	cli, err := p.mediaQQClient(ctx)
	if err != nil {
		return nil, err
	}
	res, err := cli.GetTrackInfo(ctx, qqsdk.TrackInfoOptions{IDs: numIDs})
	if err != nil {
		return nil, err
	}
	return parseQQTrackInfo(res.Data), nil
}

// ResolveURL resolves playback audio stream using the shared VIP account pool.
func (p *Pool) ResolveURL(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
	norm := domain.NormalizeSource(track.Source)
	q := domain.NormalizeQuality(quality)

	if norm == domain.SourceWY {
		return p.resolveNetEasePlayback(ctx, track, q)
	}

	if norm != domain.SourceTX {
		return nil, fmt.Errorf("account_pool does not support source %s", track.Source)
	}
	return p.resolveQQPlayback(ctx, track, q)
}

func (p *Pool) resolveNetEasePlayback(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
	songID := track.NumericID
	if songID <= 0 {
		songID, _ = strconv.ParseInt(track.ID, 10, 64)
	}
	if songID <= 0 {
		return nil, errors.New("invalid netease numeric song ID")
	}
	candidates := p.selectNetEasePlaybackCandidates(ctx)
	if len(candidates) == 0 {
		candidates = []store.PoolAccount{{}}
	}

	poolStart := time.Now()
	nowUnix := p.now().Unix()
	_, hasParentDeadline := ctx.Deadline()
	var (
		bestTrial *provider.PlaybackCandidate
		reasons   []string
	)

	for idx, acc := range candidates {
		if ctx.Err() != nil {
			break
		}
		if idx > 0 && hasParentDeadline {
			if time.Since(poolStart) >= maxQQPoolResolveBudget {
				reasons = append(reasons, "wy-pool-budget-cap")
				break
			}
			if dl, ok := ctx.Deadline(); ok && time.Until(dl) < 900*time.Millisecond {
				reasons = append(reasons, "preserve-budget-for-next-tier")
				break
			}
		}

		attemptTimeout := perQQAttemptTimeout
		if !hasParentDeadline {
			attemptTimeout = 5 * time.Second
		}
		attemptCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		res, err := p.neClient.ResolveSongURL(attemptCtx, acc.Credential.Cookie, songID, domain.ToClientQuality(quality), false)
		cancel()

		if err != nil {
			if acc.ID > 0 {
				if errors.Is(err, netease.ErrUnauthorized) {
					p.markQQCooldown(acc.ID, 5*time.Minute)
					go func(id int64) {
						rCtx, rCancel := context.WithTimeout(context.Background(), 15*time.Second)
						defer rCancel()
						_, _ = p.RefreshAccount(rCtx, id)
					}(acc.ID)
				} else {
					p.markQQCooldown(acc.ID, 45*time.Second)
				}
			}
			reasons = append(reasons, err.Error())
			continue
		}
		if strings.TrimSpace(res.URL) == "" {
			if res.Reason != "" {
				reasons = append(reasons, res.Reason)
			} else {
				reasons = append(reasons, "netease returned empty URL")
			}
			continue
		}

		cand := &provider.PlaybackCandidate{
			ProviderName: p.Name(),
			Source:       domain.SourceWY,
			Quality:      domain.NormalizeQuality(res.Quality),
			URL:          res.URL,
			Referer:      "https://music.163.com/",
			Size:         res.Size,
		}
		isTrial := res.FreeTrial || qqTrialOrBadURLRe.MatchString(res.URL) ||
			(res.Size > 0 && res.Size < qqTrialClipMinBytes && track.DurationSeconds >= qqTrialClipMinDuration)
		if isTrial {
			if bestTrial == nil {
				bestTrial = cand
			}
			if acc.ID > 0 && acc.IsVIPActiveAt(nowUnix) {
				p.markQQCooldown(acc.ID, 2*time.Minute)
			}
			reasons = append(reasons, "netease-trial-clip")
			continue
		}
		p.clearQQCooldown(acc.ID)
		return cand, nil
	}

	if bestTrial != nil {
		return bestTrial, nil
	}
	if len(reasons) == 0 {
		return nil, errors.New("netease returned empty URL")
	}
	if len(reasons) == 1 {
		return nil, errors.New(reasons[0])
	}
	return nil, fmt.Errorf("netease pool tried %d accounts: %s", len(reasons), strings.Join(reasons, "; "))
}

// resolveQQPlayback resolves a QQ Music playback URL using multi-account VIP round-robin + failover.
// It caps attempts & elapsed budget so Tier 2/3/4 LX sources still have ample deadline budget if
// QQ pool accounts cannot unlock a copyrighted/digital-album track.
func (p *Pool) resolveQQPlayback(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
	candidates := p.selectQQPlaybackCandidates(ctx)
	if len(candidates) == 0 {
		// Anonymous fallback (useful for free songs when no QQ pool account is bound).
		candidates = []store.PoolAccount{{}}
	}

	songMID := strings.TrimSpace(track.Mid)
	vsFirst := strings.TrimSpace(track.Meta["strMediaMid"])
	durationSec := track.DurationSeconds
	qqQ := mapQualityToQQ(quality)

	// Hydrate songMID / strMediaMid / duration once so multi-account failover avoids repeated GetTrackInfo calls.
	if track.NumericID > 0 && (songMID == "" || vsFirst == "") {
		if firstCli, err := p.getQQClient(candidates[0].Credential.UIN, candidates[0].Credential.QMKeyst); err == nil {
			lookupCtx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
			if res, lErr := firstCli.GetTrackInfo(lookupCtx, qqsdk.TrackInfoOptions{IDs: []int64{track.NumericID}}); lErr == nil {
				if parsed := parseQQTrackInfo(res.Data); len(parsed) > 0 {
					if songMID == "" {
						songMID = strings.TrimSpace(parsed[0].Mid)
					}
					if vsFirst == "" {
						vsFirst = strings.TrimSpace(parsed[0].Meta["strMediaMid"])
					}
					if durationSec <= 0 {
						durationSec = parsed[0].DurationSeconds
					}
				}
			}
			cancel()
		}
	}

	poolStart := time.Now()
	nowUnix := p.now().Unix()
	_, hasParentDeadline := ctx.Deadline()
	var (
		bestTrial *provider.PlaybackCandidate
		reasons   []string
	)

	for idx, acc := range candidates {
		if ctx.Err() != nil {
			break
		}
		if idx > 0 && hasParentDeadline {
			// Guard total QQ pool budget under Resolver's deadline so LX sources (Tier 2/3/4) are never starved.
			if time.Since(poolStart) >= maxQQPoolResolveBudget {
				reasons = append(reasons, "qq-pool-budget-cap")
				break
			}
			if dl, ok := ctx.Deadline(); ok && time.Until(dl) < 900*time.Millisecond {
				reasons = append(reasons, "preserve-budget-for-next-tier")
				break
			}
		}

		cli, err := p.getQQClient(acc.Credential.UIN, acc.Credential.QMKeyst)
		if err != nil {
			reasons = append(reasons, err.Error())
			continue
		}

		attemptTimeout := perQQAttemptTimeout
		if !hasParentDeadline {
			attemptTimeout = 5 * time.Second
		}
		attemptCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		songIDParam := track.NumericID
		if songMID != "" && vsFirst != "" {
			// Metadata already hydrated; call GetEVkey/GetUrl directly without redundant GetTrackInfo round-trips.
			songIDParam = 0
		}
		res, err := cli.ResolvePlayableBySong(attemptCtx, qqsdk.ResolvePlayableBySongOptions{
			SongID:          songIDParam,
			SongMID:         songMID,
			VSFirst:         vsFirst,
			PreferQualities: []qqsdk.Quality{qqQ},
		})
		cancel()

		if err != nil {
			if acc.ID > 0 {
				if strings.Contains(err.Error(), "code 1000") || strings.Contains(err.Error(), "1000") {
					p.markQQCooldown(acc.ID, 5*time.Minute)
					go func(id int64) {
						rCtx, rCancel := context.WithTimeout(context.Background(), 15*time.Second)
						defer rCancel()
						_, _ = p.RefreshAccount(rCtx, id)
					}(acc.ID)
				} else {
					p.markQQCooldown(acc.ID, 45*time.Second)
				}
			}
			reasons = append(reasons, err.Error())
			continue
		}

		if strings.TrimSpace(res.URL) == "" {
			reason := res.Reason
			if reason == "" && len(res.Tried) > 0 {
				reason = res.Tried[0].Reason
			}
			if reason == "" {
				reason = "empty-purl"
			}
			if res.Code == 1000 && acc.ID > 0 {
				p.markQQCooldown(acc.ID, 5*time.Minute)
				go func(id int64) {
					rCtx, rCancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer rCancel()
					_, _ = p.RefreshAccount(rCtx, id)
				}(acc.ID)
			}
			reasons = append(reasons, reason)
			continue
		}

		cand := &provider.PlaybackCandidate{
			ProviderName: p.Name(),
			Source:       domain.SourceTX,
			Quality:      domain.NormalizeQuality(string(res.Quality)),
			URL:          res.URL,
			Referer:      "https://y.qq.com/",
		}

		// If a QQ account returns a trial clip (<650KB for a >=90s track or trial URL),
		// keep it only as fallback and immediately try the next VIP account in the pool.
		isTrial := qqTrialOrBadURLRe.MatchString(res.URL) ||
			(res.ContentLength > 0 && res.ContentLength < qqTrialClipMinBytes && durationSec >= qqTrialClipMinDuration)
		if isTrial {
			if bestTrial == nil {
				bestTrial = cand
			}
			if acc.ID > 0 && acc.IsVIPActiveAt(nowUnix) {
				p.markQQCooldown(acc.ID, 2*time.Minute)
			}
			reasons = append(reasons, fmt.Sprintf("trial-clip(%dB)", res.ContentLength))
			continue
		}

		p.clearQQCooldown(acc.ID)
		return cand, nil
	}

	// Preserve degraded trial-clip fallback behavior: resolver.go will record it as last-resort
	// timeoutFallback and immediately continue to Tier 2/3/4 LX sources for a full track.
	if bestTrial != nil {
		return bestTrial, nil
	}
	if len(reasons) == 0 {
		return nil, errors.New("empty-purl")
	}
	if len(reasons) == 1 {
		return nil, errors.New(reasons[0])
	}
	return nil, fmt.Errorf("qq pool tried %d accounts: %s", len(reasons), strings.Join(reasons, "; "))
}

func (p *Pool) fetchQQPublicLyricFallback(ctx context.Context, mid string) (lyric, trans string, err error) {
	base := strings.TrimRight(strings.TrimSpace(p.qqLyricFallback), "/")
	if base == "" {
		base = "https://c.y.qq.com"
	}
	u := base + "/lyric/fcgi-bin/fcg_query_lyric_new.fcg?songmid=" + url.QueryEscape(mid) + "&format=json&nobase64=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://y.qq.com/")
	var cli *http.Client
	if p.netPool != nil && p.qqLyricFallback == "" {
		cli = p.netPool.NewClient("music", 6*time.Second, 6*time.Second, []string{"c.y.qq.com"})
	} else {
		cli = &http.Client{Timeout: 6 * time.Second}
	}
	resp, err := cli.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", err
	}
	var parsed struct {
		Lyric string `json:"lyric"`
		Trans string `json:"trans"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", "", err
	}
	return strings.TrimSpace(html.UnescapeString(parsed.Lyric)), strings.TrimSpace(html.UnescapeString(parsed.Trans)), nil
}

func (p *Pool) GetLyrics(ctx context.Context, track domain.Track) (domain.Lyrics, error) {
	norm := domain.NormalizeSource(track.Source)
	if norm == domain.SourceWY {
		id := track.NumericID
		if id <= 0 {
			id, _ = strconv.ParseInt(track.ID, 10, 64)
		}
		if id <= 0 {
			return domain.Lyrics{}, errors.New("invalid netease track ID")
		}
		cookie := p.mediaNetEaseCookie(ctx)
		res, err := p.neClient.GetLyric(ctx, cookie, id)
		if (err != nil || strings.TrimSpace(res.Lyric) == "") && strings.TrimSpace(cookie) != "" {
			if anonRes, anonErr := p.neClient.GetLyric(ctx, "", id); anonErr == nil && strings.TrimSpace(anonRes.Lyric) != "" {
				res, err = anonRes, nil
			}
		}
		if err != nil {
			return domain.Lyrics{}, err
		}
		plainLRC := strings.TrimSpace(res.Lyric)
		if res.WordByWord != "" && (plainLRC == "" || plainLRC == res.WordByWord) {
			if extracted := domain.ExtractPlainLRCFromWordByWord(res.WordByWord); extracted != "" {
				plainLRC = extracted
			}
		}
		lyr := domain.Lyrics{
			Source: domain.SourceWY, TrackID: track.ID, Title: track.Name, Artist: track.EffectiveArtist(),
			Lyric: plainLRC, Translation: res.Translation, Romanization: res.Romanization, WordByWord: res.WordByWord,
		}
		lyr.Lines = domain.ParseStructuredLyrics(lyr.Lyric, lyr.Translation, lyr.Romanization, lyr.WordByWord)
		return lyr, nil
	}

	mid := strings.TrimSpace(track.Mid)
	if mid == "" && track.NumericID > 0 {
		if tracks, err := p.GetTracks(ctx, domain.SourceTX, []string{strconv.FormatInt(track.NumericID, 10)}); err == nil && len(tracks) > 0 {
			mid = strings.TrimSpace(tracks[0].Mid)
		}
	}
	if mid == "" && track.ID != "" && track.NumericID == 0 {
		mid = strings.TrimSpace(track.ID)
	}
	if mid == "" {
		return domain.Lyrics{}, errors.New("missing QQ song mid for lyrics")
	}

	var res *qqsdk.LyricResult
	var lastErr error
	if cli, err := p.mediaQQClient(ctx); err == nil {
		if r, gErr := cli.GetLyric(ctx, qqsdk.LyricOptions{SongMID: mid, SongID: track.NumericID}); gErr == nil && strings.TrimSpace(r.Lyric) != "" {
			res = r
		} else {
			lastErr = gErr
		}
	} else {
		lastErr = err
	}
	// If pool account client failed or returned empty, retry anonymously via qqsdk.
	if res == nil {
		if anonCli, err := p.getQQClient("", ""); err == nil {
			if r, gErr := anonCli.GetLyric(ctx, qqsdk.LyricOptions{SongMID: mid, SongID: track.NumericID}); gErr == nil && strings.TrimSpace(r.Lyric) != "" {
				res = r
				lastErr = nil
			} else if gErr != nil {
				lastErr = gErr
			}
		}
	}
	// Final zero-JS fallback: official public c.y.qq.com lyric endpoint.
	if res == nil {
		if lrc, trans, fErr := p.fetchQQPublicLyricFallback(ctx, mid); fErr == nil && strings.TrimSpace(lrc) != "" {
			lyr := domain.Lyrics{
				Source: domain.SourceTX, TrackID: track.ID, SongMid: mid,
				Title: track.Name, Artist: track.EffectiveArtist(),
				Lyric: lrc, Translation: trans,
			}
			lyr.Lines = domain.ParseStructuredLyrics(lyr.Lyric, lyr.Translation, "", "")
			return lyr, nil
		}
		if lastErr != nil {
			return domain.Lyrics{}, lastErr
		}
		return domain.Lyrics{Source: domain.SourceTX, TrackID: track.ID, SongMid: mid, Title: track.Name, Artist: track.EffectiveArtist()}, nil
	}

	lyr := domain.Lyrics{
		Source: domain.SourceTX, TrackID: track.ID, SongMid: mid,
		Title: firstNonEmpty(res.SongName, track.Name), Artist: firstNonEmpty(res.SingerName, track.EffectiveArtist()),
		Lyric: res.Lyric, Translation: res.Trans, Romanization: res.Roma,
	}
	lyr.Lines = domain.ParseStructuredLyrics(lyr.Lyric, lyr.Translation, lyr.Romanization, "")
	return lyr, nil
}

func (p *Pool) GetMV(ctx context.Context, source, trackID, vid string) (domain.MVInfo, error) {
	norm := domain.NormalizeSource(source)
	if norm == domain.SourceWY {
		mvID, _ := strconv.ParseInt(strings.TrimSpace(vid), 10, 64)
		if mvID <= 0 && trackID != "" {
			if tracks, err := p.GetTracks(ctx, domain.SourceWY, []string{trackID}); err == nil && len(tracks) > 0 {
				mvID, _ = strconv.ParseInt(tracks[0].MvID, 10, 64)
			}
		}
		if mvID <= 0 {
			return domain.MVInfo{Source: domain.SourceWY, TrackID: trackID, Available: false, Reason: "该歌曲暂无 MV"}, nil
		}
		mv, err := p.neClient.GetMV(ctx, p.mediaNetEaseCookie(ctx), mvID)
		if err != nil {
			return domain.MVInfo{}, err
		}
		return domain.MVInfo{
			Source: domain.SourceWY, TrackID: trackID, VID: strconv.FormatInt(mv.ID, 10),
			Available: mv.URL != "", URL: mv.URL, Name: mv.Name, Description: mv.Description,
			CoverURL: mv.CoverURL, DurationSeconds: mv.DurationSeconds, Bitrate: mv.Bitrate,
			FileSize: mv.FileSize, Reason: mv.Reason,
		}, nil
	}

	cli, err := p.mediaQQClient(ctx)
	if err != nil {
		return domain.MVInfo{}, err
	}
	vid = strings.TrimSpace(vid)
	if vid == "" && trackID != "" {
		if tracks, err := p.GetTracks(ctx, domain.SourceTX, []string{trackID}); err == nil && len(tracks) > 0 {
			vid = tracks[0].MvID
		}
	}
	if vid == "" {
		return domain.MVInfo{Source: domain.SourceTX, TrackID: trackID, Available: false, Reason: "该歌曲暂无 MV"}, nil
	}
	return fetchQQMV(ctx, cli, trackID, vid)
}

func (p *Pool) GetQQHotKeys(ctx context.Context) ([]string, error) {
	cli, err := p.mediaQQClient(ctx)
	if err != nil {
		return nil, err
	}
	res, err := cli.GetHotKeys(ctx)
	if err != nil {
		return nil, err
	}
	var payload struct {
		VecHotkey []struct {
			Query string `json:"query"`
			Title string `json:"title"`
		} `json:"vec_hotkey"`
	}
	if err := json.Unmarshal(res.Data, &payload); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(payload.VecHotkey))
	for _, h := range payload.VecHotkey {
		if kw := firstNonEmpty(h.Query, h.Title); kw != "" {
			out = append(out, kw)
		}
	}
	return out, nil
}

// =============================================================================
// QR Login Sessions (Shared by Admin Console & XiaoQiMusic Flutter Client)
// =============================================================================

type QRSessionView struct {
	SessionID string             `json:"sessionId"`
	Source    string             `json:"source"`
	Status    string             `json:"status"`
	Message   string             `json:"message"`
	ExpiresAt time.Time          `json:"expiresAt"`
	QRURL     string             `json:"qrUrl,omitempty"`
	VerifyURL string             `json:"verifyUrl,omitempty"`
	AccountID string             `json:"accountId,omitempty"`
	AccessKey string             `json:"accessKey,omitempty"`
	Nickname  string             `json:"nickname,omitempty"`
	AvatarURL string             `json:"avatarUrl,omitempty"`
	Account   *store.PoolAccount `json:"account,omitempty"`
}

func (p *Pool) StartQRSession(ctx context.Context, source string) (QRSessionView, error) {
	norm := domain.NormalizeSource(source)
	if norm == domain.SourceWY {
		res, err := p.neQRSvc.Start(ctx)
		if err != nil {
			return QRSessionView{}, err
		}
		return QRSessionView{SessionID: res.ID, Source: norm, Status: string(res.Status), Message: res.Message, QRURL: res.QRURL, ExpiresAt: res.ExpiresAt}, nil
	}
	if norm == domain.SourceTX {
		res, err := p.qqLoginSvc.Start(ctx)
		if err != nil {
			return QRSessionView{}, err
		}
		return QRSessionView{SessionID: res.ID, Source: norm, Status: string(res.Status), Message: res.Message, ExpiresAt: res.ExpiresAt}, nil
	}
	return QRSessionView{}, fmt.Errorf("扫码登录仅支持 QQ 音乐或网易云音乐")
}

// SendNetEaseSMS sends an official NetEase Cloud Music SMS captcha code.
func (p *Pool) SendNetEaseSMS(ctx context.Context, mobile, countryCode string) error {
	return p.neClient.SendSMSCode(ctx, mobile, countryCode)
}

// LoginNetEaseSMS authenticates a NetEase account via mobile + SMS code and persists it encrypted.
func (p *Pool) LoginNetEaseSMS(ctx context.Context, mobile, captcha, countryCode string, addToPool bool, ownerMemberID int64) (store.PoolAccount, string, error) {
	state, err := p.neClient.LoginBySMS(ctx, mobile, captcha, countryCode)
	if err != nil {
		return store.PoolAccount{}, "", err
	}
	uidStr := strconv.FormatInt(state.UID, 10)
	vipLevel, vipLabel, vipExp := p.queryNetEaseVIP(ctx, state.Cookie, uidStr)
	return p.st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source:        domain.SourceWY,
		AccountID:     uidStr,
		Nickname:      state.Nickname,
		AvatarURL:     state.AvatarURL,
		Credential:    store.PlatformCredential{Cookie: state.Cookie},
		VIPLevel:      vipLevel,
		VIPLabel:      vipLabel,
		VIPExpiresAt:  vipExp,
		LoginValid:    true,
		PoolEnabled:   addToPool,
		OwnerMemberID: ownerMemberID,
		LastCheckedAt: time.Now().Unix(), LastRefreshedAt: time.Now().Unix(),
	}, true)
}

func (p *Pool) GetQRImage(source, sessionID string) ([]byte, error) {
	if domain.NormalizeSource(source) == domain.SourceWY {
		return p.neQRSvc.Image(sessionID)
	}
	return p.qqLoginSvc.Image(sessionID)
}

func (p *Pool) CancelQRSession(source, sessionID string) error {
	if domain.NormalizeSource(source) == domain.SourceWY {
		return p.neQRSvc.Cancel(sessionID)
	}
	return p.qqLoginSvc.Cancel(sessionID)
}

// PollQRSession checks scan state; when completed, persists encrypted credential into gf_music_pool_accounts
// and returns an opaque accessKey (never returning raw qm_keyst or Cookie).
func (p *Pool) PollQRSession(ctx context.Context, source, sessionID string, addToPool bool, ownerMemberID int64) (QRSessionView, error) {
	norm := domain.NormalizeSource(source)
	if norm == domain.SourceWY {
		res, err := p.neQRSvc.Poll(ctx, sessionID)
		if err != nil {
			return QRSessionView{}, err
		}
		view := QRSessionView{SessionID: res.ID, Source: norm, Status: string(res.Status), Message: res.Message, ExpiresAt: res.ExpiresAt}
		if res.Status == netease.QRStatusCompleted && res.Cookie != "" {
			uidStr := strconv.FormatInt(res.UID, 10)
			vipLevel, vipLabel, vipExp := p.queryNetEaseVIP(ctx, res.Cookie, uidStr)
			saved, rawKey, err := p.st.UpsertPoolAccount(ctx, store.PoolAccount{
				Source: domain.SourceWY, AccountID: uidStr, Nickname: res.Nickname, AvatarURL: res.AvatarURL,
				Credential:    store.PlatformCredential{Cookie: res.Cookie},
				VIPLevel:      vipLevel, VIPLabel: vipLabel, VIPExpiresAt: vipExp,
				LoginValid:    true, PoolEnabled: addToPool, OwnerMemberID: ownerMemberID,
				LastCheckedAt: time.Now().Unix(), LastRefreshedAt: time.Now().Unix(),
			}, true)
			if err != nil {
				return QRSessionView{}, err
			}
			view.AccountID = saved.AccountID
			view.AccessKey = rawKey
			view.Nickname = saved.Nickname
			view.AvatarURL = saved.AvatarURL
			view.Account = &saved
		}
		return view, nil
	}

	res, err := p.qqLoginSvc.Poll(ctx, sessionID)
	if err != nil {
		return QRSessionView{}, err
	}
	view := QRSessionView{SessionID: res.ID, Source: domain.SourceTX, Status: string(res.Status), Message: res.Message, ExpiresAt: res.ExpiresAt}
	if res.Status == qqlogin.StatusCompleted && res.UIN != "" && res.QMKeyst != "" {
		nick, avatar, vipLevel, vipLabel, vipExp := p.queryQQProfileAndVIP(ctx, res.UIN, res.QMKeyst)
		saved, rawKey, err := p.st.UpsertPoolAccount(ctx, store.PoolAccount{
			Source: domain.SourceTX, AccountID: res.UIN, Nickname: nick, AvatarURL: avatar,
			Credential: store.PlatformCredential{
				UIN:          res.UIN,
				QMKeyst:      res.QMKeyst,
				OpenID:       res.Credential.OpenID,
				RefreshToken: res.Credential.RefreshToken,
			},
			VIPLevel:      vipLevel, VIPLabel: vipLabel, VIPExpiresAt: vipExp,
			LoginValid:    true, PoolEnabled: addToPool, OwnerMemberID: ownerMemberID,
			LastCheckedAt: time.Now().Unix(), LastRefreshedAt: time.Now().Unix(),
		}, true)
		if err != nil {
			return QRSessionView{}, err
		}
		view.AccountID = saved.AccountID
		view.AccessKey = rawKey
		view.Nickname = saved.Nickname
		view.AvatarURL = saved.AvatarURL
		view.Account = &saved
	}
	return view, nil
}

// =============================================================================
// User Remote Playlists (Read-only, Scoped strictly to Client's Own Account)
// =============================================================================

type RemotePlaylist struct {
	Source    string         `json:"source"`
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	CoverURL  string         `json:"coverUrl"`
	SongCount int            `json:"songCount"`
	SongIDs   []int64        `json:"songIds"`
	Tracks    []domain.Track `json:"tracks,omitempty"`
}

// GetPublicPlaylist resolves a public QQ or NetEase playlist ID into a title and canonical Track slice.
func (p *Pool) GetPublicPlaylist(ctx context.Context, source, playlistID string) (string, []domain.Track, error) {
	norm := domain.NormalizeSource(source)
	pid := strings.TrimSpace(playlistID)
	if pid == "" {
		return "", nil, errors.New("歌单 ID 不能为空")
	}
	if norm == domain.SourceWY {
		idNum, err := strconv.ParseInt(pid, 10, 64)
		if err != nil || idNum <= 0 {
			return "", nil, errors.New("无效的网易云歌单 ID")
		}
		name, songIDs, embedded, err := p.neClient.GetPublicPlaylist(ctx, p.mediaNetEaseCookie(ctx), idNum)
		if err != nil {
			return "", nil, err
		}
		if len(embedded) > 0 && len(embedded) >= len(songIDs) {
			out := make([]domain.Track, 0, len(embedded))
			for _, s := range embedded {
				out = append(out, convertNetEaseSong(s))
			}
			if name == "" {
				name = "网易云歌单 #" + pid
			}
			return name, out, nil
		}
		limit := len(songIDs)
		if limit > 300 {
			limit = 300
		}
		var out []domain.Track
		for i := 0; i < limit; i += 50 {
			end := i + 50
			if end > limit {
				end = limit
			}
			strIDs := make([]string, 0, end-i)
			for _, sid := range songIDs[i:end] {
				strIDs = append(strIDs, strconv.FormatInt(sid, 10))
			}
			if batch, bErr := p.GetTracks(ctx, domain.SourceWY, strIDs); bErr == nil {
				out = append(out, batch...)
			}
		}
		if name == "" {
			name = "网易云歌单 #" + pid
		}
		return name, out, nil
	}
	if norm == domain.SourceTX {
		cli, err := p.mediaQQClient(ctx)
		if err != nil {
			return "", nil, err
		}
		res, err := cli.GetPlaylistDetail(ctx, qqsdk.PlaylistOptions{DisstID: pid, Offset: 0, Limit: 200})
		if err != nil {
			return "", nil, err
		}
		var doc struct {
			DirInfo struct {
				Title string `json:"title"`
			} `json:"dirinfo"`
			DissName string      `json:"dissname"`
			SongList []qqSongRaw `json:"songlist"`
		}
		if err := json.Unmarshal(res.Data, &doc); err != nil {
			return "", nil, err
		}
		name := firstNonEmpty(doc.DirInfo.Title, doc.DissName, "QQ音乐歌单 #"+pid)
		out := make([]domain.Track, 0, len(doc.SongList))
		for _, s := range doc.SongList {
			if s.ID > 0 || s.Mid != "" {
				out = append(out, convertQQSong(s))
			}
		}
		return name, out, nil
	}
	return "", nil, fmt.Errorf("不支持的平台: %s", source)
}

// VerifyNetEaseCookie validates a NetEase Cookie and returns account profile & VIP metadata.
func (p *Pool) VerifyNetEaseCookie(ctx context.Context, cookie string) (uid, nickname, avatar string, vipLevel int, vipLabel string, vipExp int64, normalizedCookie string, err error) {
	state, err := p.neClient.Check(ctx, cookie, "")
	if err != nil {
		return "", "", "", 0, "", 0, "", err
	}
	uidStr := strconv.FormatInt(state.UID, 10)
	ck := firstNonEmpty(state.Cookie, cookie)
	vipLevel, vipLabel, vipExp = p.queryNetEaseVIP(ctx, ck, uidStr)
	return uidStr, state.Nickname, state.AvatarURL, vipLevel, vipLabel, vipExp, ck, nil
}

// VerifyQQCredential validates a QQ UIN + qm_keyst credential pair.
func (p *Pool) VerifyQQCredential(ctx context.Context, uin, qmKeyst string) (nickname, avatar string, vipLevel int, vipLabel string, vipExp int64, err error) {
	nick, av, vl, vlab, vexp, expired, vErr := p.verifyQQAccount(ctx, uin, qmKeyst)
	if expired || vErr != nil {
		if vErr == nil {
			vErr = errors.New("QQ 音乐登录态已失效")
		}
		return "", "", 0, "", 0, vErr
	}
	return nick, av, vl, vlab, vexp, nil
}

// NotifyAccountExpired exposes GoSuxin SMTP expiry alerting for kg/mg/kw accounts as well.
func (p *Pool) NotifyAccountExpired(ctx context.Context, acc store.PoolAccount, reason string) {
	p.notifyExpired(ctx, acc, reason)
}

func (p *Pool) GetUserRemotePlaylists(ctx context.Context, acc store.PoolAccount) ([]RemotePlaylist, error) {
	if acc.Source == domain.SourceWY {
		pls, err := p.neClient.GetUserPlaylists(ctx, acc.Credential.Cookie, acc.AccountID)
		if err != nil {
			return nil, err
		}
		out := make([]RemotePlaylist, 0, len(pls))
		for _, pl := range pls {
			out = append(out, RemotePlaylist{
				Source: domain.SourceWY, ID: pl.ID, Name: pl.Name, CoverURL: pl.CoverURL,
				SongCount: pl.SongCount, SongIDs: pl.SongIDs,
			})
		}
		return out, nil
	}

	cli, err := p.getQQClient(acc.Credential.UIN, acc.Credential.QMKeyst)
	if err != nil {
		return nil, err
	}
	pls, err := cli.GetUserCreatedPlaylists(ctx, acc.AccountID)
	if err != nil {
		return nil, err
	}
	out := make([]RemotePlaylist, 0, len(pls))
	for _, pl := range pls {
		out = append(out, RemotePlaylist{
			Source: domain.SourceTX, ID: pl.ID, Name: pl.Name, CoverURL: pl.CoverURL,
			SongCount: pl.SongCount, SongIDs: pl.SongIDs,
		})
	}
	return out, nil
}

// =============================================================================
// Account Health Check, Proactive Refresh & GoSuxin email.yaml SMTP Alerting
// =============================================================================

// RefreshAccount checks (and refreshes if renewable) a single bound account.
func (p *Pool) RefreshAccount(ctx context.Context, id int64) (store.PoolAccount, error) {
	acc, err := p.st.GetPoolAccountByID(ctx, id)
	if err != nil {
		return store.PoolAccount{}, err
	}
	lock := p.accountLock(id)
	lock.Lock()
	defer lock.Unlock()

	if acc.Source != domain.SourceTX && acc.Source != domain.SourceWY {
		p.mu.Lock()
		extra := p.extraRefresher
		p.mu.Unlock()
		if extra != nil {
			return extra(ctx, id)
		}
		return acc, nil
	}

	if acc.Source == domain.SourceWY {
		// Proactively call NetEase /api/login/token/refresh to extend MUSIC_U TTL, falling back to Check.
		state, err := p.neClient.Refresh(ctx, acc.Credential.Cookie, acc.AccountID)
		if err != nil && !errors.Is(err, netease.ErrUnauthorized) {
			if fallback, fbErr := p.neClient.Check(ctx, acc.Credential.Cookie, acc.AccountID); fbErr == nil {
				state, err = fallback, nil
			}
		}
		if err != nil {
			if errors.Is(err, netease.ErrUnauthorized) {
				_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", 0, "", 0, false, err.Error())
				p.notifyExpired(ctx, acc, err.Error())
			} else {
				_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", acc.VIPLevel, acc.VIPLabel, acc.VIPExpiresAt, acc.LoginValid, err.Error())
			}
			return p.st.GetPoolAccountByID(ctx, id)
		}
		if state.Cookie != "" && state.Cookie != acc.Credential.Cookie {
			acc.Credential.Cookie = state.Cookie
			_ = p.st.UpdatePoolAccountCredential(ctx, acc.ID, acc.Credential)
		} else {
			_ = p.st.TouchPoolAccountRefreshed(ctx, acc.ID)
		}
		vipLevel, vipLabel, vipExp := p.queryNetEaseVIP(ctx, acc.Credential.Cookie, acc.AccountID)
		_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, state.Nickname, state.AvatarURL, vipLevel, vipLabel, vipExp, true, "")
		return p.st.GetPoolAccountByID(ctx, id)
	}

	// QQ account: try proactive refresh_token renewal first when available.
	if acc.Credential.OpenID != "" && acc.Credential.RefreshToken != "" {
		refreshed, rErr := p.qqLoginSvc.RefreshQQCredential(ctx, qqlogin.SessionCredential{
			UIN:          acc.Credential.UIN,
			MusicKey:     acc.Credential.QMKeyst,
			OpenID:       acc.Credential.OpenID,
			RefreshToken: acc.Credential.RefreshToken,
		})
		if rErr == nil && refreshed.MusicKey != "" {
			acc.Credential.QMKeyst = refreshed.MusicKey
			if refreshed.RefreshToken != "" {
				acc.Credential.RefreshToken = refreshed.RefreshToken
			}
			_ = p.st.UpdatePoolAccountCredential(ctx, acc.ID, acc.Credential)
		}
	}

	// Verify active qm_keyst against QQ user info + VIP query.
	nick, avatar, vipLevel, vipLabel, vipExp, authExpired, checkErr := p.verifyQQAccount(ctx, acc.Credential.UIN, acc.Credential.QMKeyst)
	if authExpired {
		_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", 0, "", 0, false, checkErr.Error())
		p.notifyExpired(ctx, acc, checkErr.Error())
	} else if checkErr != nil {
		_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", acc.VIPLevel, acc.VIPLabel, acc.VIPExpiresAt, acc.LoginValid, checkErr.Error())
	} else {
		_ = p.st.TouchPoolAccountRefreshed(ctx, acc.ID)
		_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, nick, avatar, vipLevel, vipLabel, vipExp, true, "")
	}
	return p.st.GetPoolAccountByID(ctx, id)
}

func (p *Pool) CheckAllAccounts(ctx context.Context) {
	accounts, err := p.st.ListPoolAccounts(ctx, "")
	if err != nil {
		return
	}
	for _, acc := range accounts {
		if ctx.Err() != nil {
			return
		}
		_, _ = p.RefreshAccount(ctx, acc.ID)
	}
}

func autoRenewIntervalFor(acc store.PoolAccount) time.Duration {
	switch acc.Source {
	case domain.SourceMG:
		// Migu pacmtoken has a short sliding idle TTL (~2-4h); keep alive every 30 min.
		return 30 * time.Minute
	case domain.SourceKW, domain.SourceQS:
		return 2 * time.Hour
	case domain.SourceWY, domain.SourceKG:
		return 6 * time.Hour
	case domain.SourceTX:
		if acc.Credential.RefreshToken != "" && acc.Credential.OpenID != "" {
			return 12 * time.Hour
		}
		return 6 * time.Hour
	default:
		return 6 * time.Hour
	}
}

func (p *Pool) runAutoRenewLoop(ctx context.Context) {
	// Initial warm-up pass 30s after startup so short-TTL tokens (e.g. Migu) renew immediately after restart.
	initTimer := time.NewTimer(30 * time.Second)
	ticker := time.NewTicker(15 * time.Minute)
	defer initTimer.Stop()
	defer ticker.Stop()

	runPass := func() {
		accounts, err := p.st.ListPoolAccounts(ctx, "")
		if err != nil {
			return
		}
		for _, acc := range accounts {
			if ctx.Err() != nil {
				return
			}
			interval := autoRenewIntervalFor(acc)
			lastRef := acc.LastRefreshedAt
			if lastRef <= 0 {
				lastRef = acc.LastCheckedAt
			}
			// Skip permanently expired accounts without a renewable refresh token/session, unless retry window (6h) elapsed.
			if !acc.LoginValid {
				hasRenewable := (acc.Source == domain.SourceTX && acc.Credential.RefreshToken != "" && acc.Credential.OpenID != "") ||
					(acc.Source == domain.SourceMG && (acc.Credential.SessionID != "" || acc.Credential.RefreshToken != "")) ||
					(acc.Source == domain.SourceKG && acc.Credential.Token != "")
				if !hasRenewable {
					continue
				}
				if time.Since(time.Unix(acc.LastCheckedAt, 0)) < 6*time.Hour {
					continue
				}
			} else if lastRef > 0 && time.Since(time.Unix(lastRef, 0)) < interval {
				continue
			}
			_, _ = p.RefreshAccount(ctx, acc.ID)
		}
		p.maybeRunAutoExperienceCardIssue(ctx)
		p.maybeRunAutoExperienceCardRelay(ctx)
		p.mu.Lock()
		hook := p.periodicHook
		p.mu.Unlock()
		if hook != nil {
			hook(ctx)
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-initTimer.C:
			runPass()
		case <-ticker.C:
			runPass()
		}
	}
}

func (p *Pool) runDailyHealthLoop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	lastRunDay := ""
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			cfg, err := p.st.GetSettings(ctx)
			if err != nil {
				continue
			}
			today := now.Format("2006-01-02")
			if now.Hour() == cfg.DailyCheckHour && lastRunDay != today {
				lastRunDay = today
				p.CheckAllAccounts(ctx)
				if err := p.st.PruneOldResolveLogs(ctx); err != nil {
					p.logger.Printf("[xiaoqi-music] prune old resolve logs failed: %v", err)
				}
			}
		}
	}
}

func (p *Pool) notifyExpired(ctx context.Context, acc store.PoolAccount, reason string) {
	_ = ctx
	if p.logger != nil {
		p.logger.Printf("[xiaoqi-music-local] account %s (%s) expired: %s", acc.MaskedAccountID, acc.Source, reason)
	}
}

func (p *Pool) accountLock(id int64) *sync.Mutex {
	p.mu.Lock()
	defer p.mu.Unlock()
	if l, ok := p.refreshLock[id]; ok {
		return l
	}
	l := &sync.Mutex{}
	p.refreshLock[id] = l
	return l
}

// =============================================================================
// Internal Parsing & Mapping Helpers
// =============================================================================

func (p *Pool) queryNetEaseVIP(ctx context.Context, cookie, uid string) (int, string, int64) {
	st, err := p.neClient.GetVIPStatus(ctx, cookie, uid)
	if err != nil || !st.Active {
		return 0, "普通用户", 0
	}
	exp := int64(0)
	if st.ExpiresAt != nil {
		exp = st.ExpiresAt.Unix()
	}
	label := fmt.Sprintf("黑胶VIP Lv.%d", st.RedVipLevel)
	lvl := st.Level
	if lvl <= 0 {
		lvl = 1
	}
	return lvl, label, exp
}

func (p *Pool) queryQQProfileAndVIP(ctx context.Context, uin, qmKeyst string) (nick, avatar string, vipLevel int, vipLabel string, vipExp int64) {
	nick, avatar, vipLevel, vipLabel, vipExp, _, _ = p.verifyQQAccount(ctx, uin, qmKeyst)
	return
}

func (p *Pool) verifyQQAccount(ctx context.Context, uin, qmKeyst string) (nick, avatar string, vipLevel int, vipLabel string, vipExp int64, authExpired bool, err error) {
	cli, err := p.getQQClient(uin, qmKeyst)
	if err != nil {
		return "", "", 0, "", 0, false, err
	}
	vipRes, err := cli.GetVipStatus(ctx, uin)
	if err != nil {
		return "", "", 0, "", 0, false, err
	}
	if vipRes.Code == 1000 {
		return "", "", 0, "", 0, true, errors.New("QQ 音乐登录态失效 (code=1000)")
	}
	if infoRes, iErr := cli.GetUserBaseInfo(ctx, uin); iErr == nil && infoRes != nil && infoRes.Code == 0 {
		var udoc struct {
			MapLogin map[string]struct {
				Nick    string `json:"nick"`
				HeadURL string `json:"headurl"`
			} `json:"map_login"`
		}
		if json.Unmarshal(infoRes.Data, &udoc) == nil {
			for _, u := range udoc.MapLogin {
				nick = u.Nick
				avatar = normalizeHTTPSToSecure(u.HeadURL)
				break
			}
		}
	}
	vipLevel, vipLabel, vipExp = parseQQVIPStatus(vipRes.Data, uin, p.now())
	return nick, avatar, vipLevel, vipLabel, vipExp, false, nil
}

func parseQQVIPStatus(raw json.RawMessage, uin string, now time.Time) (int, string, int64) {
	st, err := qqsdk.ParseVIPStatus(raw, uin, now)
	if err != nil {
		return 0, "普通用户", 0
	}
	return st.Level, st.Label, st.ExpiresAt
}

func convertNetEaseSong(s netease.Song) domain.Track {
	qualities := make([]string, 0, len(s.AvailableQualities))
	for _, q := range s.AvailableQualities {
		qualities = append(qualities, domain.NormalizeQuality(q))
	}
	t := domain.Track{
		Source:             domain.SourceWY,
		ID:                 strconv.FormatInt(s.ID, 10),
		NumericID:          s.ID,
		Mid:                strconv.FormatInt(s.ID, 10),
		Name:               s.Name,
		Artists:            s.Artists,
		Album:              s.Album,
		AlbumID:            strconv.FormatInt(s.AlbumID, 10),
		CoverURL:           normalizeHTTPSToSecure(s.CoverURL),
		DurationSeconds:    s.DurationSeconds,
		HasMV:              s.MV > 0,
		MvID:               strconv.FormatInt(s.MV, 10),
		AvailableQualities: qualities,
	}
	if !t.HasMV {
		t.MvID = ""
	}
	t.EnsureNormalized()
	return t
}

type qqSongRaw struct {
	ID       int64  `json:"id"`
	Mid      string `json:"mid"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Interval int    `json:"interval"`
	Singer   []struct {
		Name string `json:"name"`
	} `json:"singer"`
	Album struct {
		ID   int64  `json:"id"`
		Mid  string `json:"mid"`
		Name string `json:"name"`
	} `json:"album"`
	MV struct {
		ID  int64  `json:"id"`
		VID string `json:"vid"`
	} `json:"mv"`
	File struct {
		MediaMid   string `json:"media_mid"`
		SizeFLAC   int64  `json:"size_flac"`
		Size320MP3 int64  `json:"size_320mp3"`
		Size128MP3 int64  `json:"size_128mp3"`
		Size96AAC  int64  `json:"size_96aac"`
	} `json:"file"`
	VS []string `json:"vs"`
}

func parseQQSearchSongs(raw json.RawMessage) ([]domain.Track, int) {
	var doc struct {
		Body struct {
			Song struct {
				List []qqSongRaw `json:"list"`
			} `json:"song"`
		} `json:"body"`
		Meta struct {
			Sum int `json:"sum"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, 0
	}
	out := make([]domain.Track, 0, len(doc.Body.Song.List))
	for _, s := range doc.Body.Song.List {
		out = append(out, convertQQSong(s))
	}
	return out, doc.Meta.Sum
}

func parseQQTrackInfo(raw json.RawMessage) []domain.Track {
	var doc struct {
		Tracks []qqSongRaw `json:"tracks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	out := make([]domain.Track, 0, len(doc.Tracks))
	for _, s := range doc.Tracks {
		out = append(out, convertQQSong(s))
	}
	return out
}

func convertQQSong(s qqSongRaw) domain.Track {
	artists := make([]string, 0, len(s.Singer))
	for _, sg := range s.Singer {
		if strings.TrimSpace(sg.Name) != "" {
			artists = append(artists, strings.TrimSpace(sg.Name))
		}
	}
	cover := ""
	if s.Album.Mid != "" {
		cover = "https://y.gtimg.cn/music/photo_new/T002R300x300M000" + s.Album.Mid + ".jpg"
	}
	var qs []string
	if s.File.SizeFLAC > 0 {
		qs = append(qs, "flac")
	}
	if s.File.Size320MP3 > 0 {
		qs = append(qs, "320k")
	}
	if s.File.Size128MP3 > 0 {
		qs = append(qs, "128k")
	}
	if s.File.Size96AAC > 0 {
		qs = append(qs, "96aac")
	}
	meta := map[string]string{}
	if len(s.VS) > 0 && s.VS[0] != "" {
		meta["strMediaMid"] = s.VS[0]
	} else if s.File.MediaMid != "" {
		meta["strMediaMid"] = s.File.MediaMid
	}
	if s.Album.Mid != "" {
		meta["albumMid"] = s.Album.Mid
	}
	t := domain.Track{
		Source:             domain.SourceTX,
		ID:                 strconv.FormatInt(s.ID, 10),
		NumericID:          s.ID,
		Mid:                s.Mid,
		Name:               firstNonEmpty(s.Name, s.Title),
		Artists:            artists,
		Album:              s.Album.Name,
		AlbumID:            strconv.FormatInt(s.Album.ID, 10),
		AlbumMid:           s.Album.Mid,
		CoverURL:           cover,
		DurationSeconds:    s.Interval,
		HasMV:              strings.TrimSpace(s.MV.VID) != "",
		MvID:               strings.TrimSpace(s.MV.VID),
		AvailableQualities: qs,
		Meta:               meta,
	}
	t.EnsureNormalized()
	return t
}

func fetchQQMV(ctx context.Context, client *qqsdk.Client, trackID, vid string) (domain.MVInfo, error) {
	infoRes, err := client.CallQQ(ctx, "music.video.VideoData", "get_video_info_batch", map[string]any{
		"vidlist":  []string{vid},
		"required": []string{"vid", "cover_pic", "duration", "name", "desc"},
	})
	if err != nil {
		return domain.MVInfo{}, err
	}
	type qqMVInfo struct {
		VID      string `json:"vid"`
		Name     string `json:"name"`
		Desc     string `json:"desc"`
		CoverPic string `json:"cover_pic"`
		Duration int    `json:"duration"`
	}
	var infos map[string]qqMVInfo
	_ = json.Unmarshal(infoRes.Data, &infos)
	info := infos[vid]

	urlRes, err := client.CallQQ(ctx, "music.stream.MvUrlProxy", "GetMvUrls", map[string]any{
		"vids": []string{vid}, "request_type": 10003, "addrtype": 3, "format": 264, "maxFiletype": 60,
	})
	if err != nil {
		return domain.MVInfo{}, err
	}
	type mvStream struct {
		Code        int      `json:"code"`
		FileType    int      `json:"filetype"`
		FileSize    int64    `json:"fileSize"`
		FreeflowURL []string `json:"freeflow_url"`
		CommURL     []string `json:"comm_url"`
		URL         []string `json:"url"`
		M3U8        string   `json:"m3u8"`
	}
	type mvURLData struct {
		MP4 []mvStream `json:"mp4"`
		HLS []mvStream `json:"hls"`
	}
	var urls map[string]mvURLData
	_ = json.Unmarshal(urlRes.Data, &urls)
	data := urls[vid]
	streams := append(append([]mvStream(nil), data.MP4...), data.HLS...)
	sort.SliceStable(streams, func(i, j int) bool {
		if streams[i].FileType != streams[j].FileType {
			return streams[i].FileType > streams[j].FileType
		}
		return streams[i].FileSize > streams[j].FileSize
	})
	playURL := ""
	var chosen mvStream
	for _, st := range streams {
		if st.Code != 0 {
			continue
		}
		for _, arr := range [][]string{st.FreeflowURL, st.CommURL, st.URL} {
			for _, u := range arr {
				if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
					playURL = u
					chosen = st
					break
				}
			}
			if playURL != "" {
				break
			}
		}
		if playURL == "" && st.M3U8 != "" {
			playURL = st.M3U8
			chosen = st
		}
		if playURL != "" {
			break
		}
	}
	return domain.MVInfo{
		Source: domain.SourceTX, TrackID: trackID, VID: vid, Available: playURL != "",
		URL: normalizeHTTPSToSecure(playURL), Name: info.Name, Description: info.Desc,
		CoverURL: normalizeHTTPSToSecure(info.CoverPic), DurationSeconds: info.Duration,
		FileType: strconv.Itoa(chosen.FileType), FileSize: chosen.FileSize,
	}, nil
}

func mapQualityToQQ(q string) qqsdk.Quality {
	switch domain.NormalizeQuality(q) {
	case "master", "atmos_plus", "atmos", "hires":
		return qqsdk.QualityMaster
	case "flac24bit", "flac":
		return qqsdk.QualityFLAC
	case "320k":
		return qqsdk.QualityMP3320
	case "96aac":
		return qqsdk.QualityAAC96
	default:
		return qqsdk.QualityMP3128
	}
}

func normalizeHTTPSToSecure(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "http://") {
		return "https://" + strings.TrimPrefix(raw, "http://")
	}
	return raw
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
