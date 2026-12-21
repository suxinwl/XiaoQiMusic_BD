package accountpool

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool/netease"
	qqsdk "github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool/qqsdk"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

var shanghaiLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func shanghaiClaimMonth(t time.Time) string {
	return t.In(shanghaiLocation).Format("2006-01")
}

// QQAccountExperienceState summarizes one QQ account's eligibility for experience-card relay.
type QQAccountExperienceState struct {
	AccountDBID    int64  `json:"accountDbId"`
	VIPActive      bool   `json:"vipActive"`
	VIPCovered     bool   `json:"vipCovered"`     // Active past lead window
	MonthlyBlocked bool   `json:"monthlyBlocked"` // Claimed or hit 100205 this month
	Eligible       bool   `json:"eligible"`       // Ready to claim next card in relay
	LastClaimedAt  int64  `json:"lastClaimedAt"`
	ClaimCount     int    `json:"claimCount"`
	Reason         string `json:"reason"`
}

// QQExperienceCardSummary powers the admin console multi-platform (QQ tx + NetEase wy) VIP experience-card relay dashboard.
type QQExperienceCardSummary struct {
	Enabled                bool                               `json:"enabled"`
	AutoIssue              bool                               `json:"autoIssue"`
	AutoRelay              bool                               `json:"autoRelay"`
	KugouAutoDailyVIP      bool                               `json:"kugouAutoDailyVip"`
	MinActiveVIPs          int                                `json:"minActiveVips"`
	LeadHours              int                                `json:"leadHours"`
	ClaimMonth             string                             `json:"claimMonth"`
	TotalQQPoolAccounts    int                                `json:"totalQqPoolAccounts"`
	ValidQQPoolAccounts    int                                `json:"validQqPoolAccounts"`
	ActiveVIPCount         int                                `json:"activeVipCount"`
	CoveredVIPCount        int                                `json:"coveredVipCount"`
	EligibleCandidateCount int                                `json:"eligibleCandidateCount"`
	MonthlyCooldownCount   int                                `json:"monthlyCooldownCount"`
	ActiveCardCount        int                                `json:"activeCardCount"`
	KnownRemainingQuota    int                                `json:"knownRemainingQuota"`
	NextCandidateID        int64                              `json:"nextCandidateId,omitempty"`
	NextCandidateMasked    string                             `json:"nextCandidateMasked,omitempty"`
	NextCandidateNickname  string                             `json:"nextCandidateNickname,omitempty"`
	WYValidPoolAccounts    int                                `json:"wyValidPoolAccounts"`
	WYActiveVIPCount       int                                `json:"wyActiveVipCount"`
	WYCoveredVIPCount      int                                `json:"wyCoveredVipCount"`
	WYEligibleCount        int                                `json:"wyEligibleCandidateCount"`
	WYMonthlyCooldownCount int                                `json:"wyMonthlyCooldownCount"`
	WYActiveCardCount      int                                `json:"wyActiveCardCount"`
	WYKnownRemainingQuota  int                                `json:"wyKnownRemainingQuota"`
	WYNextCandidateID      int64                              `json:"wyNextCandidateId,omitempty"`
	WYNextCandidateMasked  string                             `json:"wyNextCandidateMasked,omitempty"`
	WYNextCandidateNick    string                             `json:"wyNextCandidateNickname,omitempty"`
	AccountStates          map[int64]QQAccountExperienceState `json:"accountStates"`
}

// QQExperienceRelayOptions configures a manual or background experience-card relay run.
type QQExperienceRelayOptions struct {
	Source      string `json:"source"`      // "" or "tx" (default) | "wy"
	TriggerMode string `json:"triggerMode"` // manual_relay | auto_relay
	CardDBID    int64  `json:"cardDbId"`    // Optional: target one card; 0 = iterate enabled active cards
	Force       bool   `json:"force"`       // Bypass MinActiveVIPs coverage check and claim immediately
	MaxClaims   int    `json:"maxClaims"`   // Optional cap on number of accounts to claim in one run
}

// QQExperienceRelayAttempt records a single (account, card) claim attempt inside a relay or manual claim.
type QQExperienceRelayAttempt struct {
	Source          string `json:"source"` // tx | wy
	AccountDBID     int64  `json:"accountDbId"`
	MaskedAccountID string `json:"maskedAccountId"`
	AccountNickname string `json:"accountNickname"`
	CardDBID        int64  `json:"cardDbId"`
	CardID          string `json:"cardId"`
	Status          string `json:"status"`
	ErrorCode       int    `json:"errorCode,omitempty"`
	Message         string `json:"message"`
	VIPExpiresAt    int64  `json:"vipExpiresAt,omitempty"`
}

// QQExperienceRelayReport summarizes a completed relay pass.
type QQExperienceRelayReport struct {
	Source        string                     `json:"source"` // tx | wy
	TriggerMode   string                     `json:"triggerMode"`
	ClaimMonth    string                     `json:"claimMonth"`
	Skipped       bool                       `json:"skipped"`
	Reason        string                     `json:"reason"`
	TargetVIPs    int                        `json:"targetVips"`
	CoveredBefore int                        `json:"coveredBefore"`
	CoveredAfter  int                        `json:"coveredAfter"`
	ClaimedCount  int                        `json:"claimedCount"`
	Attempts      []QQExperienceRelayAttempt `json:"attempts"`
}

// AddQQExperienceCardLinks parses one or more official QQ or NetEase experience/share card links,
// saves them to the card pool, and optionally probes each card (read-only).
func (p *Pool) AddQQExperienceCardLinks(ctx context.Context, rawLinks []string, checkNow bool) ([]store.QQExperienceCard, []string, error) {
	return p.AddExperienceCardLinks(ctx, rawLinks, "", checkNow)
}

// AddExperienceCardLinks parses QQ (y.qq.com / cardid) or NetEase (vip-invite-cashier / 163cn.tv / vipenvelope) links.
func (p *Pool) AddExperienceCardLinks(ctx context.Context, rawLinks []string, defaultSource string, checkNow bool) ([]store.QQExperienceCard, []string, error) {
	defaultSource = strings.TrimSpace(defaultSource)
	if defaultSource != "" {
		defaultSource = domain.NormalizeSource(defaultSource)
	}
	seen := map[string]bool{}
	saved := make([]store.QQExperienceCard, 0, len(rawLinks))
	var parseErrs []string

	httpCli := p.netPool.NewClient("music", 10*time.Second, 10*time.Second, nil)

	for _, raw := range rawLinks {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}

		isWY := defaultSource == domain.SourceWY || netease.IsLikelyNetEaseLink(raw)
		if isWY {
			parsed, err := netease.ParseInvitationLink(ctx, httpCli, raw)
			if err != nil {
				parseErrs = append(parseErrs, fmt.Sprintf("%s: %v", raw, err))
				continue
			}
			cardID := "wy:" + parsed.Token
			if len(cardID) > 128 {
				cardID = parsed.Token
			}
			if seen[cardID] {
				continue
			}
			seen[cardID] = true
			title := "网易云黑胶邀请体验卡"
			if parsed.Kind == store.CardKindWYEnvelope {
				title = "网易云黑胶好友红包"
			}
			card, err := p.st.UpsertQQExperienceCard(ctx, store.QQExperienceCard{
				CardID:    cardID,
				Source:    domain.SourceWY,
				CardKind:  parsed.Kind,
				RawLink:   parsed.ShareURL,
				FromLabel: parsed.Channel,
				Title:     title,
				Status:    store.QQCardStatusActive,
				Enabled:   true,
				LeftQuota: -1,
				Priority:  100,
			})
			if err != nil {
				parseErrs = append(parseErrs, fmt.Sprintf("%s: %v", cardID, err))
				continue
			}
			if checkNow {
				if checked, _, cErr := p.CheckQQExperienceCardByDBID(ctx, card.ID, 0); cErr == nil {
					card = checked
				}
			}
			saved = append(saved, card)
			continue
		}

		// QQ link or bare cardid (also extract URL if embedded in share copy-text).
		qqRaw := raw
		if extracted := netease.ExtractFirstURL(raw); strings.Contains(extracted, "://") {
			qqRaw = extracted
		}
		req, err := qqsdk.ParseExperienceCardLink(qqRaw)
		if err != nil {
			parseErrs = append(parseErrs, fmt.Sprintf("%s: %v", raw, err))
			continue
		}
		if seen[req.CardID] {
			continue
		}
		seen[req.CardID] = true
		card, err := p.st.UpsertQQExperienceCard(ctx, store.QQExperienceCard{
			CardID:     req.CardID,
			Source:     domain.SourceTX,
			CardKind:   store.CardKindQQFreeCard,
			RawLink:    qqRaw,
			SourceCode: int(req.Source),
			FromLabel:  req.From,
			Status:     store.QQCardStatusActive,
			Enabled:    true,
			LeftQuota:  -1,
			Priority:   100,
		})
		if err != nil {
			parseErrs = append(parseErrs, fmt.Sprintf("%s: %v", req.CardID, err))
			continue
		}
		if checkNow {
			if checked, _, cErr := p.CheckQQExperienceCardByDBID(ctx, card.ID, 0); cErr == nil {
				card = checked
			}
		}
		saved = append(saved, card)
	}
	if len(saved) == 0 && len(parseErrs) > 0 {
		return nil, parseErrs, errors.New(strings.Join(parseErrs, "; "))
	}
	return saved, parseErrs, nil
}

// CheckQQExperienceCardByDBID probes a QQ or NetEase experience card (read-only) and updates stored quota/title/expiry.
func (p *Pool) CheckQQExperienceCardByDBID(ctx context.Context, cardDBID, accountDBID int64) (store.QQExperienceCard, *qqsdk.ExperienceCard, error) {
	stored, err := p.st.GetQQExperienceCardByID(ctx, cardDBID)
	if err != nil {
		return store.QQExperienceCard{}, nil, err
	}
	if stored.Source == domain.SourceWY {
		updated, cErr := p.checkNetEaseCardByDBID(ctx, stored, accountDBID)
		return updated, nil, cErr
	}
	acc, err := p.pickQQAccountForCardCheck(ctx, accountDBID)
	if err != nil {
		return stored, nil, err
	}
	cli, err := p.getQQClient(acc.Credential.UIN, acc.Credential.QMKeyst)
	if err != nil {
		return stored, nil, err
	}
	req := qqsdk.ExperienceCardRequest{
		CardID: stored.CardID,
		Source: qqsdk.ExperienceCardSource(stored.SourceCode),
		From:   stored.FromLabel,
	}
	card, err := cli.CheckExperienceCard(ctx, req)
	if err != nil {
		status := stored.Status
		left := stored.LeftQuota
		if errors.Is(err, qqsdk.ErrExperienceCardNotFound) {
			status = store.QQCardStatusInvalid
			left = 0
		}
		_ = p.st.UpdateQQExperienceCardMeta(ctx, stored.ID, "", "", "", 0, left, status, err.Error(), false)
		updated, _ := p.st.GetQQExperienceCardByID(ctx, stored.ID)
		return updated, nil, err
	}
	nextStatus := store.QQCardStatusActive
	if !stored.Enabled {
		nextStatus = store.QQCardStatusDisabled
	} else if card.Left <= 0 {
		nextStatus = store.QQCardStatusExhausted
	}
	_ = p.st.UpdateQQExperienceCardMeta(
		ctx, stored.ID,
		strings.TrimSpace(card.Message.Title),
		strings.TrimSpace(card.OwnerUIN),
		strings.TrimSpace(card.Owner.Nickname),
		card.Sum, card.Left, nextStatus, "", false,
	)
	updated, err := p.st.GetQQExperienceCardByID(ctx, stored.ID)
	return updated, card, err
}

// ClaimQQExperienceCardForAccount executes an explicit single-account experience-card claim (supports both QQ tx and NetEase wy).
func (p *Pool) ClaimQQExperienceCardForAccount(ctx context.Context, cardDBID int64, rawLink string, accountDBID int64, triggerMode string) (QQExperienceRelayAttempt, store.PoolAccount, error) {
	cfg, err := p.st.GetSettings(ctx)
	if err != nil {
		return QQExperienceRelayAttempt{}, store.PoolAccount{}, err
	}
	if !cfg.EnableExperienceCard {
		return QQExperienceRelayAttempt{}, store.PoolAccount{}, errors.New("会员体验卡领取总开关未开启，请先在体验卡面板中开启「启用会员体验卡领取」")
	}
	if accountDBID <= 0 {
		return QQExperienceRelayAttempt{}, store.PoolAccount{}, errors.New("请指定要领取体验卡的账号")
	}
	acc, err := p.st.GetPoolAccountByID(ctx, accountDBID)
	if err != nil {
		return QQExperienceRelayAttempt{}, store.PoolAccount{}, fmt.Errorf("账号不存在: %w", err)
	}
	if strings.TrimSpace(triggerMode) == "" {
		triggerMode = "manual"
	}

	// NetEase (wy) explicit single-account claim path.
	if acc.Source == domain.SourceWY {
		if !acc.LoginValid || neteaseCookieForAccount(acc) == "" {
			return QQExperienceRelayAttempt{}, acc, errors.New("该网易云账号登录态无效或缺少 Cookie/MUSIC_U，请先刷新或重新扫码")
		}
		var (
			storedCard *store.QQExperienceCard
			link       netease.InvitationLink
		)
		if cardDBID > 0 {
			c, cErr := p.st.GetQQExperienceCardByID(ctx, cardDBID)
			if cErr != nil {
				return QQExperienceRelayAttempt{}, acc, fmt.Errorf("体验卡不存在: %w", cErr)
			}
			if c.Source != domain.SourceWY {
				return QQExperienceRelayAttempt{}, acc, errors.New("所选体验卡不属于网易云平台")
			}
			storedCard = &c
			link = netease.InvitationLink{
				Kind:     c.CardKind,
				Token:    neteaseTokenFromCard(c),
				Channel:  firstNonEmpty(c.FromLabel, "invite-cashier"),
				Referer:  c.RawLink,
				ShareURL: c.RawLink,
			}
		} else if strings.TrimSpace(rawLink) != "" {
			httpCli := p.netPool.NewClient("music", 10*time.Second, 10*time.Second, nil)
			parsed, pErr := netease.ParseInvitationLink(ctx, httpCli, rawLink)
			if pErr != nil {
				return QQExperienceRelayAttempt{}, acc, pErr
			}
			link = parsed
			if existing, eErr := p.st.GetQQExperienceCardByCardID(ctx, "wy:"+parsed.Token); eErr == nil {
				storedCard = &existing
			}
		} else {
			cards, lErr := p.st.ListExperienceCardsBySource(ctx, domain.SourceWY, true)
			if lErr != nil {
				return QQExperienceRelayAttempt{}, acc, lErr
			}
			if len(cards) == 0 {
				return QQExperienceRelayAttempt{}, acc, errors.New("体验卡池中暂无可用网易云分享卡，请先从已有网易云 VIP 分享或手动导入链接")
			}
			c := cards[0]
			storedCard = &c
			link = netease.InvitationLink{
				Kind:     c.CardKind,
				Token:    neteaseTokenFromCard(c),
				Channel:  firstNonEmpty(c.FromLabel, "invite-cashier"),
				Referer:  c.RawLink,
				ShareURL: c.RawLink,
			}
		}
		p.relayMu.Lock()
		defer p.relayMu.Unlock()
		return p.claimNetEaseAccountLocked(ctx, acc, storedCard, link, triggerMode)
	}

	if acc.Source != domain.SourceTX {
		return QQExperienceRelayAttempt{}, store.PoolAccount{}, errors.New("仅支持为 QQ 音乐或网易云账号领取体验卡（酷狗请使用每日领 1 天概念版 VIP）")
	}
	if !acc.LoginValid || strings.TrimSpace(acc.Credential.UIN) == "" || strings.TrimSpace(acc.Credential.QMKeyst) == "" {
		return QQExperienceRelayAttempt{}, store.PoolAccount{}, errors.New("该 QQ 账号登录态无效或缺少凭据，请先刷新或重新扫码")
	}

	var (
		storedCard *store.QQExperienceCard
		req        qqsdk.ExperienceCardRequest
	)
	if cardDBID > 0 {
		c, cErr := p.st.GetQQExperienceCardByID(ctx, cardDBID)
		if cErr != nil {
			return QQExperienceRelayAttempt{}, acc, fmt.Errorf("体验卡不存在: %w", cErr)
		}
		if c.Source != "" && c.Source != domain.SourceTX {
			return QQExperienceRelayAttempt{}, acc, errors.New("所选体验卡不属于 QQ 音乐平台")
		}
		storedCard = &c
		req = qqsdk.ExperienceCardRequest{
			CardID: c.CardID,
			Source: qqsdk.ExperienceCardSource(c.SourceCode),
			From:   c.FromLabel,
		}
	} else if strings.TrimSpace(rawLink) != "" {
		qqRaw := rawLink
		if extracted := netease.ExtractFirstURL(rawLink); strings.Contains(extracted, "://") {
			qqRaw = extracted
		}
		parsed, pErr := qqsdk.ParseExperienceCardLink(qqRaw)
		if pErr != nil {
			return QQExperienceRelayAttempt{}, acc, pErr
		}
		req = parsed
		if existing, eErr := p.st.GetQQExperienceCardByCardID(ctx, req.CardID); eErr == nil {
			storedCard = &existing
		}
	} else {
		// Pick the highest-priority active enabled QQ card from the pool.
		cards, lErr := p.st.ListExperienceCardsBySource(ctx, domain.SourceTX, true)
		if lErr != nil {
			return QQExperienceRelayAttempt{}, acc, lErr
		}
		if len(cards) == 0 {
			return QQExperienceRelayAttempt{}, acc, errors.New("体验卡池中暂无可用 QQ 体验卡，请先从已有 QQ VIP 生成或导入官方链接")
		}
		c := cards[0]
		storedCard = &c
		req = qqsdk.ExperienceCardRequest{
			CardID: c.CardID,
			Source: qqsdk.ExperienceCardSource(c.SourceCode),
			From:   c.FromLabel,
		}
	}

	p.relayMu.Lock()
	defer p.relayMu.Unlock()

	attempt, updatedAcc, claimErr := p.claimOneAccountLocked(ctx, acc, storedCard, req, triggerMode)
	return attempt, updatedAcc, claimErr
}

// RunQQExperienceCardRelay inspects current VIP coverage in the pool (for QQ tx by default, or NetEase wy when opts.Source=="wy")
// and rotates through eligible non-VIP accounts to claim available cards until coverage is restored.
func (p *Pool) RunQQExperienceCardRelay(ctx context.Context, opts QQExperienceRelayOptions) (QQExperienceRelayReport, error) {
	triggerMode := strings.TrimSpace(opts.TriggerMode)
	if triggerMode == "" {
		triggerMode = "manual_relay"
	}
	targetSource := domain.NormalizeSource(opts.Source)
	if targetSource == "" {
		targetSource = domain.SourceTX
	}
	now := p.now()
	nowUnix := now.Unix()
	claimMonth := shanghaiClaimMonth(now)
	report := QQExperienceRelayReport{
		Source:      targetSource,
		TriggerMode: triggerMode,
		ClaimMonth:  claimMonth,
		Attempts:    make([]QQExperienceRelayAttempt, 0),
	}

	cfg, err := p.st.GetSettings(ctx)
	if err != nil {
		return report, err
	}
	report.TargetVIPs = cfg.ExperienceCardMinActiveVIPs
	if !cfg.EnableExperienceCard {
		report.Skipped = true
		report.Reason = "会员体验卡领取开关未开启"
		if triggerMode != "auto_relay" {
			return report, errors.New(report.Reason)
		}
		return report, nil
	}

	p.relayMu.Lock()
	defer p.relayMu.Unlock()

	if targetSource == domain.SourceWY {
		return p.runNetEaseExperienceCardRelayLocked(ctx, cfg, opts, report)
	}

	accounts, err := p.st.ListActivePoolAccounts(ctx, domain.SourceTX)
	if err != nil {
		return report, err
	}
	stats, err := p.st.GetQQExperienceAccountClaimStats(ctx, claimMonth)
	if err != nil {
		return report, err
	}

	leadUntil := nowUnix + int64(cfg.ExperienceCardLeadHours)*3600
	coveredBefore := 0
	var candidates []store.PoolAccount
	for _, acc := range accounts {
		if strings.TrimSpace(acc.Credential.UIN) == "" || strings.TrimSpace(acc.Credential.QMKeyst) == "" {
			continue
		}
		if acc.IsVIPActiveAt(nowUnix) {
			if acc.VIPExpiresAt == 0 || acc.VIPExpiresAt > leadUntil {
				coveredBefore++
			}
			continue
		}
		if st, ok := stats[acc.ID]; ok && st.MonthlyBlocked {
			continue
		}
		candidates = append(candidates, acc)
	}
	report.CoveredBefore = coveredBefore
	report.CoveredAfter = coveredBefore

	needed := cfg.ExperienceCardMinActiveVIPs - coveredBefore
	if opts.Force {
		needed = opts.MaxClaims
		if needed <= 0 {
			needed = 1
		}
	} else {
		if needed <= 0 {
			report.Skipped = true
			report.Reason = fmt.Sprintf("号池已有 %d/%d 个有效 QQ VIP（覆盖未来 %d 小时），无需消耗体验卡", coveredBefore, cfg.ExperienceCardMinActiveVIPs, cfg.ExperienceCardLeadHours)
			return report, nil
		}
		if opts.MaxClaims > 0 && opts.MaxClaims < needed {
			needed = opts.MaxClaims
		}
	}

	if len(candidates) == 0 {
		report.Skipped = true
		report.Reason = fmt.Sprintf("号池暂无符合轮询领卡条件的非 VIP QQ 账号（%s 本月已领/冷却或均已有会员）", claimMonth)
		return report, nil
	}

	// Fair round-robin order: accounts that have never claimed or claimed longest ago go first.
	sort.SliceStable(candidates, func(i, j int) bool {
		si := stats[candidates[i].ID]
		sj := stats[candidates[j].ID]
		if si.LastClaimedAt != sj.LastClaimedAt {
			return si.LastClaimedAt < sj.LastClaimedAt
		}
		if si.ClaimCount != sj.ClaimCount {
			return si.ClaimCount < sj.ClaimCount
		}
		return candidates[i].ID < candidates[j].ID
	})

	var cards []store.QQExperienceCard
	if opts.CardDBID > 0 {
		c, cErr := p.st.GetQQExperienceCardByID(ctx, opts.CardDBID)
		if cErr != nil {
			return report, fmt.Errorf("指定体验卡不存在: %w", cErr)
		}
		cards = []store.QQExperienceCard{c}
	} else {
		cards, err = p.st.ListExperienceCardsBySource(ctx, domain.SourceTX, true)
		if err != nil {
			return report, err
		}
	}
	if len(cards) == 0 {
		report.Skipped = true
		report.Reason = "体验卡池暂无可用卡片，请先添加官方体验卡链接"
		return report, nil
	}

	accountDone := map[int64]bool{}
	cardDone := map[int64]bool{}

	for cIdx := range cards {
		if report.ClaimedCount >= needed || (!opts.Force && report.CoveredAfter >= cfg.ExperienceCardMinActiveVIPs) || ctx.Err() != nil {
			break
		}
		card := cards[cIdx]
		if cardDone[card.ID] {
			continue
		}
		req := qqsdk.ExperienceCardRequest{
			CardID: card.CardID,
			Source: qqsdk.ExperienceCardSource(card.SourceCode),
			From:   card.FromLabel,
		}
		for _, acc := range candidates {
			if report.ClaimedCount >= needed || (!opts.Force && report.CoveredAfter >= cfg.ExperienceCardMinActiveVIPs) || ctx.Err() != nil || cardDone[card.ID] {
				break
			}
			if accountDone[acc.ID] {
				continue
			}

			attempt, updatedAcc, _ := p.claimOneAccountLocked(ctx, acc, &card, req, triggerMode)
			report.Attempts = append(report.Attempts, attempt)

			switch attempt.Status {
			case store.QQClaimStatusClaimed:
				accountDone[acc.ID] = true
				report.ClaimedCount++
				if updatedAcc.IsVIPActiveAt(nowUnix) && (updatedAcc.VIPExpiresAt == 0 || updatedAcc.VIPExpiresAt > leadUntil) {
					report.CoveredAfter++
				} else if updatedAcc.VIPLevel > 0 {
					report.CoveredAfter++
				}
				// Re-read card to check if quota just hit 0.
				if latestCard, lErr := p.st.GetQQExperienceCardByID(ctx, card.ID); lErr == nil {
					card = latestCard
					if latestCard.Status != store.QQCardStatusActive || latestCard.LeftQuota == 0 {
						cardDone[card.ID] = true
					}
				}
			case store.QQClaimStatusAlreadyMember:
				// Synced live VIP status from Tencent; count it toward coverage so we avoid wasting cards.
				accountDone[acc.ID] = true
				if updatedAcc.IsVIPActiveAt(nowUnix) && (updatedAcc.VIPExpiresAt == 0 || updatedAcc.VIPExpiresAt > leadUntil) {
					report.CoveredAfter++
				}
			case store.QQClaimStatusMonthlyLimit:
				// This account cannot claim any card this month; move to next candidate account.
				accountDone[acc.ID] = true
			case store.QQClaimStatusAlreadyClaimed:
				// Already claimed this specific card; keep account eligible for other cards.
			case store.QQClaimStatusExhausted:
				// Card has no quota left; move to next card.
				cardDone[card.ID] = true
			default:
				if attempt.ErrorCode == 1000 {
					accountDone[acc.ID] = true
				}
			}
		}
	}

	if report.ClaimedCount > 0 {
		report.Reason = fmt.Sprintf("轮询接力成功：本次为 %d 个 QQ 账号领取了体验卡会员（覆盖 %d -> %d/%d）",
			report.ClaimedCount, report.CoveredBefore, report.CoveredAfter, report.TargetVIPs)
	} else if !opts.Force && report.CoveredAfter >= cfg.ExperienceCardMinActiveVIPs {
		report.Skipped = true
		report.Reason = fmt.Sprintf("同步实时会员状态后，号池已具备 %d/%d 个有效 QQ VIP，无需额外消耗体验卡",
			report.CoveredAfter, cfg.ExperienceCardMinActiveVIPs)
	} else if len(report.Attempts) > 0 {
		last := report.Attempts[len(report.Attempts)-1]
		report.Reason = fmt.Sprintf("本轮尝试 %d 次均未成功，最近结果：%s", len(report.Attempts), last.Message)
	} else {
		report.Reason = "未执行领卡尝试"
	}
	return report, nil
}

// GetQQExperienceCardSummary computes current QQ & NetEase VIP pool coverage, per-account relay eligibility,
// and next-up candidate preview for the admin dashboard.
func (p *Pool) GetQQExperienceCardSummary(ctx context.Context) (QQExperienceCardSummary, error) {
	now := p.now()
	nowUnix := now.Unix()
	claimMonth := shanghaiClaimMonth(now)
	cfg, err := p.st.GetSettings(ctx)
	if err != nil {
		cfg = store.DefaultSettings()
	}
	allQQ, err := p.st.ListPoolAccounts(ctx, domain.SourceTX)
	if err != nil {
		return QQExperienceCardSummary{}, err
	}
	allWY, _ := p.st.ListPoolAccounts(ctx, domain.SourceWY)
	qqStats, err := p.st.GetExperienceAccountClaimStats(ctx, domain.SourceTX, claimMonth)
	if err != nil {
		return QQExperienceCardSummary{}, err
	}
	wyStats, _ := p.st.GetExperienceAccountClaimStats(ctx, domain.SourceWY, claimMonth)
	cards, err := p.st.ListQQExperienceCards(ctx, false)
	if err != nil {
		return QQExperienceCardSummary{}, err
	}

	summary := QQExperienceCardSummary{
		Enabled:           cfg.EnableExperienceCard,
		AutoIssue:         cfg.ExperienceCardAutoIssue,
		AutoRelay:         cfg.ExperienceCardAutoRelay,
		KugouAutoDailyVIP: cfg.KugouAutoDailyVIP,
		MinActiveVIPs:     cfg.ExperienceCardMinActiveVIPs,
		LeadHours:         cfg.ExperienceCardLeadHours,
		ClaimMonth:        claimMonth,
		AccountStates:     make(map[int64]QQAccountExperienceState, len(allQQ)+len(allWY)),
	}
	for _, c := range cards {
		if !c.Enabled || c.Status != store.QQCardStatusActive {
			continue
		}
		if c.ExpiresAt > 0 && c.ExpiresAt <= nowUnix {
			continue
		}
		if c.Source == domain.SourceWY {
			summary.WYActiveCardCount++
			if c.LeftQuota > 0 {
				summary.WYKnownRemainingQuota += c.LeftQuota
			}
		} else {
			summary.ActiveCardCount++
			if c.LeftQuota > 0 {
				summary.KnownRemainingQuota += c.LeftQuota
			}
		}
	}

	leadUntil := nowUnix + int64(cfg.ExperienceCardLeadHours)*3600
	var qqCandidates []store.PoolAccount
	for _, acc := range allQQ {
		st := qqStats[acc.ID]
		vipActive := acc.IsVIPActiveAt(nowUnix)
		vipCovered := vipActive && (acc.VIPExpiresAt == 0 || acc.VIPExpiresAt > leadUntil)
		state := QQAccountExperienceState{
			AccountDBID:    acc.ID,
			VIPActive:      vipActive,
			VIPCovered:     vipCovered,
			MonthlyBlocked: st.MonthlyBlocked,
			LastClaimedAt:  st.LastClaimedAt,
			ClaimCount:     st.ClaimCount,
		}
		if acc.PoolEnabled {
			summary.TotalQQPoolAccounts++
			if acc.LoginValid && acc.Credential.UIN != "" && acc.Credential.QMKeyst != "" {
				summary.ValidQQPoolAccounts++
				if vipActive {
					summary.ActiveVIPCount++
					if vipCovered {
						summary.CoveredVIPCount++
						state.Reason = "有效VIP（已覆盖）"
					} else {
						state.Reason = "VIP即将到期（待接力）"
					}
				} else if st.MonthlyBlocked {
					summary.MonthlyCooldownCount++
					state.Reason = "本月已领/月限冷却"
				} else {
					state.Eligible = true
					state.Reason = "待轮询领卡"
					qqCandidates = append(qqCandidates, acc)
				}
			} else {
				state.Reason = "登录态失效"
			}
		} else {
			state.Reason = "未加入号池"
		}
		summary.AccountStates[acc.ID] = state
	}

	sort.SliceStable(qqCandidates, func(i, j int) bool {
		si := qqStats[qqCandidates[i].ID]
		sj := qqStats[qqCandidates[j].ID]
		if si.LastClaimedAt != sj.LastClaimedAt {
			return si.LastClaimedAt < sj.LastClaimedAt
		}
		if si.ClaimCount != sj.ClaimCount {
			return si.ClaimCount < sj.ClaimCount
		}
		return qqCandidates[i].ID < qqCandidates[j].ID
	})
	summary.EligibleCandidateCount = len(qqCandidates)
	if len(qqCandidates) > 0 {
		summary.NextCandidateID = qqCandidates[0].ID
		summary.NextCandidateMasked = qqCandidates[0].MaskedAccountID
		summary.NextCandidateNickname = qqCandidates[0].Nickname
	}

	var wyCandidates []store.PoolAccount
	for _, acc := range allWY {
		st := wyStats[acc.ID]
		vipActive := acc.IsVIPActiveAt(nowUnix)
		vipCovered := vipActive && (acc.VIPExpiresAt == 0 || acc.VIPExpiresAt > leadUntil)
		state := QQAccountExperienceState{
			AccountDBID:    acc.ID,
			VIPActive:      vipActive,
			VIPCovered:     vipCovered,
			MonthlyBlocked: st.MonthlyBlocked,
			LastClaimedAt:  st.LastClaimedAt,
			ClaimCount:     st.ClaimCount,
		}
		if acc.PoolEnabled {
			if acc.LoginValid && neteaseCookieForAccount(acc) != "" {
				summary.WYValidPoolAccounts++
				if vipActive {
					summary.WYActiveVIPCount++
					if vipCovered {
						summary.WYCoveredVIPCount++
						state.Reason = "有效黑胶VIP（已覆盖）"
					} else {
						state.Reason = "黑胶VIP即将到期（待接力）"
					}
				} else if st.MonthlyBlocked {
					summary.WYMonthlyCooldownCount++
					state.Reason = "本月已领/冷却"
				} else {
					state.Eligible = true
					state.Reason = "待轮询领卡"
					wyCandidates = append(wyCandidates, acc)
				}
			} else {
				state.Reason = "登录态失效"
			}
		} else {
			state.Reason = "未加入号池"
		}
		summary.AccountStates[acc.ID] = state
	}
	sort.SliceStable(wyCandidates, func(i, j int) bool {
		si, sj := wyStats[wyCandidates[i].ID], wyStats[wyCandidates[j].ID]
		if si.LastClaimedAt != sj.LastClaimedAt {
			return si.LastClaimedAt < sj.LastClaimedAt
		}
		if si.ClaimCount != sj.ClaimCount {
			return si.ClaimCount < sj.ClaimCount
		}
		return wyCandidates[i].ID < wyCandidates[j].ID
	})
	summary.WYEligibleCount = len(wyCandidates)
	if len(wyCandidates) > 0 {
		summary.WYNextCandidateID = wyCandidates[0].ID
		summary.WYNextCandidateMasked = wyCandidates[0].MaskedAccountID
		summary.WYNextCandidateNick = wyCandidates[0].Nickname
	}
	return summary, nil
}

func (p *Pool) maybeRunAutoExperienceCardRelay(ctx context.Context) {
	cfg, err := p.st.GetSettings(ctx)
	if err != nil || !cfg.EnableExperienceCard || !cfg.ExperienceCardAutoRelay {
		return
	}
	for _, src := range []string{domain.SourceTX, domain.SourceWY} {
		rCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		rep, rErr := p.RunQQExperienceCardRelay(rCtx, QQExperienceRelayOptions{
			Source:      src,
			TriggerMode: "auto_relay",
			Force:       false,
		})
		cancel()
		if rErr != nil {
			p.logger.Printf("[xiaoqi-music] auto %s experience-card relay error: %v", src, rErr)
			continue
		}
		if !rep.Skipped || rep.ClaimedCount > 0 {
			p.logger.Printf("[xiaoqi-music] auto %s experience-card relay: claimed=%d covered=%d->%d/%d reason=%s",
				src, rep.ClaimedCount, rep.CoveredBefore, rep.CoveredAfter, rep.TargetVIPs, rep.Reason)
		}
	}
}

func (p *Pool) pickQQAccountForCardCheck(ctx context.Context, accountDBID int64) (store.PoolAccount, error) {
	if accountDBID > 0 {
		acc, err := p.st.GetPoolAccountByID(ctx, accountDBID)
		if err != nil {
			return store.PoolAccount{}, err
		}
		if acc.Source != domain.SourceTX || !acc.LoginValid || acc.Credential.UIN == "" || acc.Credential.QMKeyst == "" {
			return store.PoolAccount{}, errors.New("指定的 QQ 账号不可用")
		}
		return acc, nil
	}
	accounts, err := p.st.ListActivePoolAccounts(ctx, domain.SourceTX)
	if err != nil {
		return store.PoolAccount{}, err
	}
	for _, acc := range accounts {
		if strings.TrimSpace(acc.Credential.UIN) != "" && strings.TrimSpace(acc.Credential.QMKeyst) != "" {
			return acc, nil
		}
	}
	return store.PoolAccount{}, errors.New("号池中暂无有效的 QQ 账号，无法调用体验卡查询接口")
}

func (p *Pool) claimOneAccountLocked(
	ctx context.Context,
	acc store.PoolAccount,
	storedCard *store.QQExperienceCard,
	req qqsdk.ExperienceCardRequest,
	triggerMode string,
) (QQExperienceRelayAttempt, store.PoolAccount, error) {
	now := p.now()
	claimMonth := shanghaiClaimMonth(now)
	var cardDBID int64
	if storedCard != nil {
		cardDBID = storedCard.ID
	}
	attempt := QQExperienceRelayAttempt{
		Source:          domain.SourceTX,
		AccountDBID:     acc.ID,
		MaskedAccountID: acc.MaskedAccountID,
		AccountNickname: acc.Nickname,
		CardDBID:        cardDBID,
		CardID:          req.CardID,
	}

	cli, err := p.getQQClient(acc.Credential.UIN, acc.Credential.QMKeyst)
	if err != nil {
		attempt.Status = store.QQClaimStatusFailed
		attempt.Message = err.Error()
		_, _ = p.st.InsertQQExperienceClaim(ctx, toClaimRow(attempt, acc, claimMonth, triggerMode, now.Unix()))
		return attempt, acc, err
	}

	res, err := cli.ClaimExperienceCard(ctx, req)
	if err == nil {
		// Claim succeeded! Update card quota first.
		if storedCard != nil && res != nil && res.Card != nil {
			nextStatus := store.QQCardStatusActive
			if !storedCard.Enabled {
				nextStatus = store.QQCardStatusDisabled
			} else if res.Card.Left <= 0 {
				nextStatus = store.QQCardStatusExhausted
			}
			_ = p.st.UpdateQQExperienceCardMeta(
				ctx, storedCard.ID,
				strings.TrimSpace(res.Card.Message.Title),
				strings.TrimSpace(res.Card.OwnerUIN),
				strings.TrimSpace(res.Card.Owner.Nickname),
				res.Card.Sum, res.Card.Left, nextStatus, "", true,
			)
		}

		// Immediately refresh live VIP level & expiry timestamp from SRFVipQuery_V2.
		nick, avatar, vipLevel, vipLabel, vipExp, _, vErr := p.verifyQQAccount(ctx, acc.Credential.UIN, acc.Credential.QMKeyst)
		if vErr == nil {
			if vipLevel <= 0 {
				// Account just claimed an experience card; if upstream hasn't propagated yet, mark active Lv1 until next poll.
				vipLevel = 1
				vipLabel = "绿钻体验卡"
			}
			_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, nick, avatar, vipLevel, vipLabel, vipExp, true, "")
		} else {
			_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", 1, "绿钻体验卡", 0, true, "")
		}
		p.clearQQCooldown(acc.ID)
		updatedAcc, gErr := p.st.GetPoolAccountByID(ctx, acc.ID)
		if gErr != nil {
			updatedAcc = acc
		}

		attempt.Status = store.QQClaimStatusClaimed
		attempt.VIPExpiresAt = updatedAcc.VIPExpiresAt
		if updatedAcc.VIPExpiresAt > 0 {
			attempt.Message = fmt.Sprintf("领取成功（%s，到期：%s）", updatedAcc.VIPLabel, time.Unix(updatedAcc.VIPExpiresAt, 0).In(shanghaiLocation).Format("2006-01-02 15:04"))
		} else {
			attempt.Message = fmt.Sprintf("领取成功（%s）", firstNonEmpty(updatedAcc.VIPLabel, "绿钻体验卡"))
		}
		_, _ = p.st.InsertQQExperienceClaim(ctx, toClaimRow(attempt, updatedAcc, claimMonth, triggerMode, now.Unix()))
		return attempt, updatedAcc, nil
	}

	// Map known experience card failure classifications cleanly.
	var apiErr *qqsdk.ExperienceCardAPIError
	if errors.As(err, &apiErr) {
		attempt.ErrorCode = apiErr.Code
	}
	switch {
	case errors.Is(err, qqsdk.ErrExperienceCardMonthlyLimit):
		attempt.Status = store.QQClaimStatusMonthlyLimit
		attempt.Message = "该 QQ 账号本月已领过体验卡（100205 月限），已加入本月冷却"
	case errors.Is(err, qqsdk.ErrExperienceCardAlreadyMember):
		attempt.Status = store.QQClaimStatusAlreadyMember
		attempt.Message = "该 QQ 账号当前已有有效会员，跳过领卡并同步最新 VIP 状态"
		// Sync actual VIP level/expiry to DB so future passes know it is already active VIP.
		if nick, avatar, vl, vlab, vexp, expired, vErr := p.verifyQQAccount(ctx, acc.Credential.UIN, acc.Credential.QMKeyst); vErr == nil && !expired {
			_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, nick, avatar, vl, vlab, vexp, true, "")
			if u, gErr := p.st.GetPoolAccountByID(ctx, acc.ID); gErr == nil {
				acc = u
				attempt.VIPExpiresAt = u.VIPExpiresAt
			}
		}
	case errors.Is(err, qqsdk.ErrExperienceCardAlreadyClaimed):
		attempt.Status = store.QQClaimStatusAlreadyClaimed
		attempt.Message = "该 QQ 账号已领过此张体验卡"
	case errors.Is(err, qqsdk.ErrExperienceCardExhausted):
		attempt.Status = store.QQClaimStatusExhausted
		attempt.Message = "该体验卡剩余份数为 0，已自动标记为已领完"
		if storedCard != nil {
			_ = p.st.UpdateQQExperienceCardMeta(ctx, storedCard.ID, "", "", "", 0, 0, store.QQCardStatusExhausted, "体验卡已领完", false)
		}
	case errors.Is(err, qqsdk.ErrExperienceCardNotFound):
		attempt.Status = store.QQClaimStatusFailed
		attempt.Message = "体验卡不存在或已失效"
		if storedCard != nil {
			_ = p.st.UpdateQQExperienceCardMeta(ctx, storedCard.ID, "", "", "", 0, 0, store.QQCardStatusInvalid, err.Error(), false)
		}
	case errors.Is(err, qqsdk.ErrExperienceCardLoginRequired):
		attempt.Status = store.QQClaimStatusFailed
		attempt.ErrorCode = 1000
		attempt.Message = "QQ 登录态失效 (code=1000)，请刷新或重新扫码"
		p.markQQCooldown(acc.ID, 5*time.Minute)
	default:
		attempt.Status = store.QQClaimStatusFailed
		attempt.Message = err.Error()
	}

	_, _ = p.st.InsertQQExperienceClaim(ctx, toClaimRow(attempt, acc, claimMonth, triggerMode, now.Unix()))
	return attempt, acc, err
}

func toClaimRow(a QQExperienceRelayAttempt, acc store.PoolAccount, claimMonth, triggerMode string, createdAt int64) store.QQExperienceClaim {
	src := a.Source
	if strings.TrimSpace(src) == "" {
		src = acc.Source
	}
	return store.QQExperienceClaim{
		Source:          src,
		CardDBID:        a.CardDBID,
		CardID:          a.CardID,
		AccountDBID:     acc.ID,
		AccountUIN:      acc.AccountID,
		AccountNickname: acc.Nickname,
		ClaimMonth:      claimMonth,
		Status:          a.Status,
		TriggerMode:     triggerMode,
		VIPExpiresAt:    a.VIPExpiresAt,
		ErrorCode:       a.ErrorCode,
		Message:         a.Message,
		CreatedAt:       createdAt,
	}
}
