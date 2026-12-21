package registry

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

const (
	maxPoolVIPAttemptsPerResolve = 3
	maxPoolResolveBudget         = 3200 * time.Millisecond
	perPoolAttemptTimeout        = 2400 * time.Millisecond
)

type accountPlaybackFunc func(ctx context.Context, track domain.Track, quality string, acc store.PoolAccount) (cand *provider.PlaybackCandidate, isTrial bool, authExpired bool, err error)

// extraPoolProvider adapts a single platform client (kw / kg / mg / qs) into a Tier 1
// VIP-first account-pool PlaybackProvider (Tier() == "account_pool"), mirroring QQ/NetEase pool
// behavior across all 6 platforms: active unexpired VIP round-robin -> trial skip -> failover.
type extraPoolProvider struct {
	name      string
	source    string
	st        *store.Store
	resolveFn accountPlaybackFunc
	refreshFn func(ctx context.Context, id int64) (store.PoolAccount, error)

	mu       sync.Mutex
	cooldown map[int64]time.Time
	rr       atomic.Uint64
}

func newExtraPoolProvider(
	name, source string,
	st *store.Store,
	resolveFn accountPlaybackFunc,
	refreshFn func(ctx context.Context, id int64) (store.PoolAccount, error),
) *extraPoolProvider {
	return &extraPoolProvider{
		name:      name,
		source:    domain.NormalizeSource(source),
		st:        st,
		resolveFn: resolveFn,
		refreshFn: refreshFn,
		cooldown:  map[int64]time.Time{},
	}
}

func (p *extraPoolProvider) Name() string { return p.name }
func (p *extraPoolProvider) Tier() string { return "account_pool" }

func (p *extraPoolProvider) SupportsSource(source string) bool {
	return domain.NormalizeSource(source) == p.source
}

func (p *extraPoolProvider) markCooldown(accountID int64, d time.Duration) {
	if accountID <= 0 || d <= 0 {
		return
	}
	p.mu.Lock()
	p.cooldown[accountID] = time.Now().Add(d)
	p.mu.Unlock()
}

func (p *extraPoolProvider) clearCooldown(accountID int64) {
	if accountID <= 0 {
		return
	}
	p.mu.Lock()
	delete(p.cooldown, accountID)
	p.mu.Unlock()
}

func (p *extraPoolProvider) isCooledDown(accountID int64, now time.Time) bool {
	if accountID <= 0 {
		return false
	}
	p.mu.Lock()
	until, ok := p.cooldown[accountID]
	if ok && !until.After(now) {
		delete(p.cooldown, accountID)
		ok = false
	}
	p.mu.Unlock()
	return ok
}

func hasPlatformPlaybackCred(source string, cred store.PlatformCredential) bool {
	switch source {
	case domain.SourceKW:
		return (strings.TrimSpace(cred.UserID) != "" && strings.TrimSpace(cred.WebSID) != "") || strings.TrimSpace(cred.Cookie) != ""
	case domain.SourceKG:
		return strings.TrimSpace(cred.UserID) != "" && strings.TrimSpace(cred.Token) != ""
	case domain.SourceMG:
		return strings.TrimSpace(cred.Token) != "" || strings.TrimSpace(cred.Cookie) != ""
	case domain.SourceQS:
		return strings.TrimSpace(cred.Cookie) != "" || strings.TrimSpace(cred.Token) != ""
	default:
		return false
	}
}

func rotatePoolAccounts(accounts []store.PoolAccount, offset uint64) []store.PoolAccount {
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

func (p *extraPoolProvider) selectCandidates(ctx context.Context) []store.PoolAccount {
	if p.st == nil {
		return nil
	}
	accounts, err := p.st.ListActivePoolAccounts(ctx, p.source)
	if err != nil || len(accounts) == 0 {
		return nil
	}
	now := time.Now()
	nowUnix := now.Unix()
	var vipReady, vipCooled, freeReady, freeCooled []store.PoolAccount
	for _, acc := range accounts {
		if !hasPlatformPlaybackCred(p.source, acc.Credential) {
			continue
		}
		cooled := p.isCooledDown(acc.ID, now)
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
	rr := p.rr.Add(1) - 1
	if len(vipReady) > 0 || len(vipCooled) > 0 {
		rotated := rotatePoolAccounts(vipReady, rr)
		if len(rotated) == 0 {
			rotated = rotatePoolAccounts(vipCooled, rr)
			if len(rotated) > 1 {
				rotated = rotated[:1]
			}
		} else if len(rotated) > maxPoolVIPAttemptsPerResolve {
			rotated = rotated[:maxPoolVIPAttemptsPerResolve]
		}
		return rotated
	}
	if len(freeReady) > 0 {
		return rotatePoolAccounts(freeReady, rr)[:1]
	}
	if len(freeCooled) > 0 {
		return rotatePoolAccounts(freeCooled, rr)[:1]
	}
	return nil
}

func (p *extraPoolProvider) ResolveURL(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
	if domain.NormalizeSource(track.Source) != p.source {
		return nil, fmt.Errorf("%s does not support source %s", p.name, track.Source)
	}
	candidates := p.selectCandidates(ctx)
	if len(candidates) == 0 {
		// Anonymous fallback (supports free tracks on kw / kg / mg / qs even when no account is bound).
		candidates = []store.PoolAccount{{}}
	}

	poolStart := time.Now()
	nowUnix := poolStart.Unix()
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
			if time.Since(poolStart) >= maxPoolResolveBudget {
				reasons = append(reasons, p.source+"-pool-budget-cap")
				break
			}
			if dl, ok := ctx.Deadline(); ok && time.Until(dl) < 900*time.Millisecond {
				reasons = append(reasons, "preserve-budget-for-next-tier")
				break
			}
		}

		attemptTimeout := perPoolAttemptTimeout
		if !hasParentDeadline {
			attemptTimeout = 5 * time.Second
		}
		attemptCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		cand, isTrial, authExpired, err := p.resolveFn(attemptCtx, track, quality, acc)
		cancel()

		if authExpired && acc.ID > 0 {
			p.markCooldown(acc.ID, 5*time.Minute)
			if p.refreshFn != nil {
				go func(id int64) {
					rCtx, rCancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer rCancel()
					_, _ = p.refreshFn(rCtx, id)
				}(acc.ID)
			}
		}

		if err != nil || cand == nil || strings.TrimSpace(cand.URL) == "" {
			if err != nil {
				if acc.ID > 0 && !authExpired {
					p.markCooldown(acc.ID, 45*time.Second)
				}
				reasons = append(reasons, err.Error())
			} else {
				reasons = append(reasons, "empty-url")
			}
			continue
		}

		cand.ProviderName = p.name
		if isTrial {
			if bestTrial == nil {
				bestTrial = cand
			}
			if acc.ID > 0 && acc.IsVIPActiveAt(nowUnix) {
				p.markCooldown(acc.ID, 2*time.Minute)
			}
			reasons = append(reasons, "trial-clip")
			continue
		}

		p.clearCooldown(acc.ID)
		return cand, nil
	}

	if bestTrial != nil {
		return bestTrial, nil
	}
	if len(reasons) == 0 {
		return nil, errors.New(p.name + " returned empty URL")
	}
	if len(reasons) == 1 {
		return nil, errors.New(reasons[0])
	}
	return nil, fmt.Errorf("%s tried %d accounts: %s", p.name, len(reasons), strings.Join(reasons, "; "))
}
