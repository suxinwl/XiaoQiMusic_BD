package registry

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func openRegistryTestStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	st := store.New(db, store.DialectSQLite, "suxin_", "registry-test-secret-0123456789")
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestRegistryCoversAllSixPlatformsInPoolFallback(t *testing.T) {
	st := openRegistryTestStore(t)
	netPool := media.NewTransportPool(store.ProxyConfig{})
	accountPool, err := accountpool.NewPool(st, netPool, nil)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(st, netPool, accountPool, nil)
	provs := reg.PlaybackProviders(context.Background())

	for _, src := range []string{"tx", "wy", "kw", "kg", "mg", "qs"} {
		found := false
		for _, p := range provs {
			if p.Tier() == "account_pool" && p.SupportsSource(src) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected pool fallback PlaybackProvider (tier=account_pool) for platform %s", src)
		}
	}
}

func TestExtraPoolProviderVIPFirstRoundRobinAndTrialFailover(t *testing.T) {
	st := openRegistryTestStore(t)
	ctx := context.Background()
	now := time.Now()

	// Seed 1 ordinary account, 1 expired VIP account, and 2 active unexpired VIP accounts for Kugou (kg).
	_, _, _ = st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source: "kg", AccountID: "free1", Credential: store.PlatformCredential{UserID: "free1", Token: "t_free"},
		VIPLevel: 0, LoginValid: true, PoolEnabled: true,
	}, true)
	_, _, _ = st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source: "kg", AccountID: "exp1", Credential: store.PlatformCredential{UserID: "exp1", Token: "t_exp"},
		VIPLevel: 2, VIPExpiresAt: now.Add(-2 * time.Hour).Unix(), LoginValid: true, PoolEnabled: true,
	}, true)
	_, _, _ = st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source: "kg", AccountID: "vip1", Credential: store.PlatformCredential{UserID: "vip1", Token: "t_vip1"},
		VIPLevel: 2, VIPExpiresAt: now.Add(48 * time.Hour).Unix(), LoginValid: true, PoolEnabled: true,
	}, true)
	_, _, _ = st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source: "kg", AccountID: "vip2", Credential: store.PlatformCredential{UserID: "vip2", Token: "t_vip2"},
		VIPLevel: 2, VIPExpiresAt: now.Add(48 * time.Hour).Unix(), LoginValid: true, PoolEnabled: true,
	}, true)

	var (
		mu       sync.Mutex
		tried    []string
		failVIP1 = true
	)
	p := newExtraPoolProvider("kugou-pool", domain.SourceKG, st, func(ctx context.Context, track domain.Track, quality string, acc store.PoolAccount) (*provider.PlaybackCandidate, bool, bool, error) {
		mu.Lock()
		tried = append(tried, acc.AccountID)
		trialMode := failVIP1
		mu.Unlock()
		if acc.AccountID == "vip1" && trialMode {
			// Simulate trial clip on VIP1 -> must skip to VIP2 without ever touching free1/exp1!
			return &provider.PlaybackCandidate{Source: "kg", Quality: quality, URL: "https://cdn.example.com/trial.mp3"}, true, false, nil
		}
		if acc.AccountID == "vip1" || acc.AccountID == "vip2" {
			return &provider.PlaybackCandidate{Source: "kg", Quality: quality, URL: "https://cdn.example.com/full-" + acc.AccountID + ".flac"}, false, false, nil
		}
		return nil, false, false, errors.New("non-vip account should not be called when active VIPs exist")
	}, nil)

	track := domain.Track{Source: "kg", ID: "abc", Meta: map[string]string{"hash": "abc"}}
	cand, err := p.ResolveURL(ctx, track, "flac")
	if err != nil || cand == nil || cand.URL != "https://cdn.example.com/full-vip2.flac" {
		t.Fatalf("expected failover from vip1 trial to vip2 full track, got cand=%+v err=%v tried=%v", cand, err, tried)
	}
	for _, u := range tried {
		if u == "free1" || u == "exp1" {
			t.Fatalf("ordinary or expired VIP account %s must not be selected ahead of active VIPs: %v", u, tried)
		}
	}

	// Clear cooldown and verify round-robin distributes across both vip1 and vip2.
	p.mu.Lock()
	p.cooldown = map[int64]time.Time{}
	p.mu.Unlock()
	mu.Lock()
	failVIP1 = false
	tried = nil
	mu.Unlock()

	seen := map[string]bool{}
	for i := 0; i < 4; i++ {
		c, err := p.ResolveURL(ctx, track, "flac")
		if err != nil || c == nil {
			t.Fatalf("rr call %d failed: %v", i, err)
		}
		if c.URL == "https://cdn.example.com/full-vip1.flac" {
			seen["vip1"] = true
		}
		if c.URL == "https://cdn.example.com/full-vip2.flac" {
			seen["vip2"] = true
		}
	}
	if !seen["vip1"] || !seen["vip2"] {
		t.Fatalf("expected round-robin across both active VIP accounts, got %v", seen)
	}
}

func TestKugouDailyVIPEligibilityAndDBDeduplication(t *testing.T) {
	now := time.Now().Unix()

	// 1. Long-term active VIP (> 6h remaining) must NOT auto-claim.
	longVIP := store.PoolAccount{
		LoginValid:   true,
		VIPLevel:     3,
		VIPExpiresAt: now + 90*86400,
	}
	if needsKugouDailyVIP(longVIP, now, 6) {
		t.Fatal("active long-term VIP must not trigger auto daily VIP claim")
	}

	// 2. Active VIP with unknown/unbounded expiry must NOT auto-claim.
	unboundedVIP := store.PoolAccount{LoginValid: true, VIPLevel: 1, VIPExpiresAt: 0}
	if needsKugouDailyVIP(unboundedVIP, now, 6) {
		t.Fatal("active VIP without finite expiry must not trigger auto daily VIP claim")
	}

	// 3. Expiring VIP within lead window (3h left <= 6h lead) SHOULD auto-claim.
	expiringVIP := store.PoolAccount{
		LoginValid:   true,
		VIPLevel:     1,
		VIPExpiresAt: now + 3*3600,
	}
	if !needsKugouDailyVIP(expiringVIP, now, 6) {
		t.Fatal("VIP expiring within lead window should be eligible for auto daily VIP claim")
	}

	// 4. Expired VIP or non-VIP SHOULD auto-claim.
	expiredVIP := store.PoolAccount{LoginValid: true, VIPLevel: 1, VIPExpiresAt: now - 300}
	if !needsKugouDailyVIP(expiredVIP, now, 6) {
		t.Fatal("expired VIP should be eligible for auto daily VIP claim")
	}
	freeUser := store.PoolAccount{LoginValid: true, VIPLevel: 0, VIPExpiresAt: 0}
	if !needsKugouDailyVIP(freeUser, now, 6) {
		t.Fatal("non-VIP account should be eligible for auto daily VIP claim")
	}

	// 5. DB-backed deduplication prevents duplicate claims on the same day across restarts/nodes.
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()

	st := store.New(db, store.DialectSQLite, "suxin_", "kg-dedup-secret")
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	hasBefore, err := st.HasKugouDailyClaimAttempt(ctx, 20, "2026-12-01")
	if err != nil || hasBefore {
		t.Fatalf("expected no claim attempt before insert, got has=%v err=%v", hasBefore, err)
	}
	_, err = st.InsertQQExperienceClaim(ctx, store.QQExperienceClaim{
		Source:      domain.SourceKG,
		CardID:      "kg-youth-2026-12-01",
		AccountDBID: 20,
		AccountUIN:  "2634732885",
		ClaimMonth:  "2026-12",
		Status:      store.QQClaimStatusClaimed,
		TriggerMode: "auto_daily",
		CreatedAt:   now,
	})
	if err != nil {
		t.Fatal(err)
	}
	hasToday, err := st.HasKugouDailyClaimAttempt(ctx, 20, "2026-12-01")
	if err != nil || !hasToday {
		t.Fatalf("expected DB dedup hit for today, got has=%v err=%v", hasToday, err)
	}
	hasTomorrow, err := st.HasKugouDailyClaimAttempt(ctx, 20, "2026-12-02")
	if err != nil || hasTomorrow {
		t.Fatalf("expected no DB dedup hit for next day, got has=%v err=%v", hasTomorrow, err)
	}
}
