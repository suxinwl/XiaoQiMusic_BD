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

// VIPCardShareResult summarizes an explicit or automatic VIP share/experience-card issuance from a pool VIP account.
type VIPCardShareResult struct {
	Source          string                 `json:"source"` // tx | wy
	AccountDBID     int64                  `json:"accountDbId"`
	MaskedAccountID string                 `json:"maskedAccountId"`
	AccountNickname string                 `json:"accountNickname"`
	Card            store.QQExperienceCard `json:"card"`
	ShareURL        string                 `json:"shareUrl"`
	CreatedNew      bool                   `json:"createdNew"`
	SyncedCount     int                    `json:"syncedCount"`
	Message         string                 `json:"message"`
}

// VIPCardAutoIssueItem records one VIP account's outcome during an AutoIssueVIPExperienceCards scan.
type VIPCardAutoIssueItem struct {
	Source          string `json:"source"`
	AccountDBID     int64  `json:"accountDbId"`
	MaskedAccountID string `json:"maskedAccountId"`
	AccountNickname string `json:"accountNickname"`
	Action          string `json:"action"` // created | synced | skipped | quota_exhausted | failed
	CardID          string `json:"cardId,omitempty"`
	ShareURL        string `json:"shareUrl,omitempty"`
	Message         string `json:"message"`
}

// VIPCardAutoIssueReport summarizes a batch scan that generates/syncs experience cards from existing VIP accounts.
type VIPCardAutoIssueReport struct {
	TriggerMode  string                 `json:"triggerMode"` // manual | auto
	ClaimMonth   string                 `json:"claimMonth"`
	Source       string                 `json:"source"` // "" (all) | tx | wy
	ScannedVIPs  int                    `json:"scannedVips"`
	CreatedCount int                    `json:"createdCount"`
	SyncedCount  int                    `json:"syncedCount"`
	SkippedCount int                    `json:"skippedCount"`
	Items        []VIPCardAutoIssueItem `json:"items"`
	Reason       string                 `json:"reason"`
}

func (p *Pool) isIssueBlocked(accountID int64, claimMonth string, now time.Time) (bool, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.issueBlockedMonth[accountID] == claimMonth {
		return true, fmt.Sprintf("本月(%s)分享额度已用完，已冷却至下月", claimMonth)
	}
	if until, ok := p.issueCooldown[accountID]; ok && now.Before(until) {
		return true, fmt.Sprintf("产卡冷却中（至 %s）", until.In(shanghaiLocation).Format("01-02 15:04"))
	}
	return false, ""
}

func (p *Pool) markIssueBlockedMonth(accountID int64, claimMonth string) {
	p.mu.Lock()
	if p.issueBlockedMonth == nil {
		p.issueBlockedMonth = map[int64]string{}
	}
	p.issueBlockedMonth[accountID] = claimMonth
	p.mu.Unlock()
}

func (p *Pool) markIssueCooldown(accountID int64, d time.Duration) {
	p.mu.Lock()
	if p.issueCooldown == nil {
		p.issueCooldown = map[int64]time.Time{}
	}
	p.issueCooldown[accountID] = p.now().Add(d)
	p.mu.Unlock()
}

// ShareExperienceCardFromAccount generates or syncs an official VIP share/experience card from an
// existing active VIP account (QQ tx or NetEase wy), persists it into the shared card pool so other
// non-VIP accounts can later claim it during rotation relay, and returns the shareable link.
func (p *Pool) ShareExperienceCardFromAccount(ctx context.Context, accountDBID int64, forceCreate bool) (VIPCardShareResult, error) {
	if accountDBID <= 0 {
		return VIPCardShareResult{}, errors.New("请指定要分享体验卡的 VIP 账号")
	}
	acc, err := p.st.GetPoolAccountByID(ctx, accountDBID)
	if err != nil {
		return VIPCardShareResult{}, fmt.Errorf("账号不存在: %w", err)
	}
	now := p.now()
	if !acc.LoginValid {
		return VIPCardShareResult{}, errors.New("该账号登录态已失效，请先刷新或重新登录")
	}
	if !acc.IsVIPActiveAt(now.Unix()) {
		return VIPCardShareResult{}, errors.New("该账号当前不是有效会员，仅活跃 VIP 账号支持生成/分享体验卡")
	}

	p.relayMu.Lock()
	defer p.relayMu.Unlock()

	switch acc.Source {
	case domain.SourceTX:
		return p.shareQQExperienceCardLocked(ctx, acc, forceCreate)
	case domain.SourceWY:
		return p.shareNetEaseExperienceCardLocked(ctx, acc)
	default:
		return VIPCardShareResult{}, fmt.Errorf("平台 %s 暂不支持通过现有 VIP 生成好友体验卡", acc.Source)
	}
}

func (p *Pool) shareQQExperienceCardLocked(ctx context.Context, acc store.PoolAccount, forceCreate bool) (VIPCardShareResult, error) {
	if strings.TrimSpace(acc.Credential.UIN) == "" || strings.TrimSpace(acc.Credential.QMKeyst) == "" {
		return VIPCardShareResult{}, errors.New("该 QQ 账号缺少有效 UIN/qm_keyst 凭据")
	}
	cli, err := p.getQQClient(acc.Credential.UIN, acc.Credential.QMKeyst)
	if err != nil {
		return VIPCardShareResult{}, err
	}
	now := p.now()
	claimMonth := shanghaiClaimMonth(now)

	// Step 1: CheckCurrentCardList to discover already-generated active cards this month without wasting quota.
	var syncedActive []store.QQExperienceCard
	syncedCount := 0
	if currentCards, lErr := cli.ListCurrentExperienceCards(ctx); lErr == nil && len(currentCards) > 0 {
		for _, c := range currentCards {
			cardID := strings.TrimSpace(c.CardID)
			if cardID == "" {
				continue
			}
			shareURL := qqsdk.BuildExperienceCardShareURL(cardID, qqsdk.ExperienceCardSourceDefault)
			status := store.QQCardStatusActive
			if c.Left <= 0 && c.Sum > 0 {
				status = store.QQCardStatusExhausted
			}
			saved, uErr := p.st.UpsertQQExperienceCard(ctx, store.QQExperienceCard{
				CardID:          cardID,
				Source:          domain.SourceTX,
				CardKind:        store.CardKindQQFreeCard,
				IssuerAccountID: acc.ID,
				AutoGenerated:   true,
				RawLink:         shareURL,
				SourceCode:      int(qqsdk.ExperienceCardSourceDefault),
				FromLabel:       "已有 VIP 自动同步",
				Title:           firstNonEmpty(strings.TrimSpace(c.Message.Title), "QQ 绿钻好友体验卡"),
				OwnerUIN:        firstNonEmpty(strings.TrimSpace(c.OwnerUIN), acc.AccountID),
				OwnerNickname:   firstNonEmpty(strings.TrimSpace(c.Owner.Nickname), acc.Nickname),
				TotalQuota:      c.Sum,
				LeftQuota:       c.Left,
				Status:          status,
				Enabled:         true,
				Priority:        90,
				LastCheckedAt:   now.Unix(),
			})
			if uErr == nil {
				syncedCount++
				if saved.Status == store.QQCardStatusActive && saved.LeftQuota != 0 {
					syncedActive = append(syncedActive, saved)
				}
			}
		}
	}

	if len(syncedActive) > 0 && !forceCreate {
		chosen := syncedActive[len(syncedActive)-1]
		return VIPCardShareResult{
			Source:          domain.SourceTX,
			AccountDBID:     acc.ID,
			MaskedAccountID: acc.MaskedAccountID,
			AccountNickname: acc.Nickname,
			Card:            chosen,
			ShareURL:        chosen.RawLink,
			CreatedNew:      false,
			SyncedCount:     syncedCount,
			Message:         fmt.Sprintf("已同步本月既有可用 QQ 体验卡（余量 %d/%d），并自动加入体验卡池", chosen.LeftQuota, chosen.TotalQuota),
		}, nil
	}

	// Step 2: Generate a brand-new card via music.vip.VipFreeCardSvr/CreatCard.
	created, shareURL, cErr := cli.CreateExperienceCard(ctx, qqsdk.ExperienceCardSourceDefault)
	if cErr != nil {
		if errors.Is(cErr, qqsdk.ErrExperienceCardShareQuotaExhausted) {
			p.markIssueBlockedMonth(acc.ID, claimMonth)
			return VIPCardShareResult{}, errors.New("该 QQ 账号当月体验卡赠送资格已用完或当前会员等级暂未享有赠送权益（code=100206）")
		}
		if errors.Is(cErr, qqsdk.ErrExperienceCardLoginRequired) {
			p.markIssueCooldown(acc.ID, 2*time.Hour)
			return VIPCardShareResult{}, errors.New("该 QQ 账号登录态已失效（code=1000），请先刷新或重新扫码")
		}
		p.markIssueCooldown(acc.ID, 6*time.Hour)
		return VIPCardShareResult{}, cErr
	}

	status := store.QQCardStatusActive
	if created.Left == 0 && created.Sum > 0 {
		status = store.QQCardStatusExhausted
	}
	saved, uErr := p.st.UpsertQQExperienceCard(ctx, store.QQExperienceCard{
		CardID:          created.CardID,
		Source:          domain.SourceTX,
		CardKind:        store.CardKindQQFreeCard,
		IssuerAccountID: acc.ID,
		AutoGenerated:   true,
		RawLink:         shareURL,
		SourceCode:      int(qqsdk.ExperienceCardSourceDefault),
		FromLabel:       "已有 VIP 自动生成",
		Title:           firstNonEmpty(strings.TrimSpace(created.Message.Title), "QQ 绿钻好友体验卡"),
		OwnerUIN:        firstNonEmpty(strings.TrimSpace(created.OwnerUIN), acc.AccountID),
		OwnerNickname:   firstNonEmpty(strings.TrimSpace(created.Owner.Nickname), acc.Nickname),
		TotalQuota:      created.Sum,
		LeftQuota:       created.Left,
		Status:          status,
		Enabled:         true,
		Priority:        90,
		LastCheckedAt:   now.Unix(),
	})
	if uErr != nil {
		return VIPCardShareResult{}, uErr
	}
	return VIPCardShareResult{
		Source:          domain.SourceTX,
		AccountDBID:     acc.ID,
		MaskedAccountID: acc.MaskedAccountID,
		AccountNickname: acc.Nickname,
		Card:            saved,
		ShareURL:        shareURL,
		CreatedNew:      true,
		SyncedCount:     syncedCount,
		Message:         fmt.Sprintf("已为该 QQ VIP 生成新体验卡（%s），并自动加入体验卡池供后续轮询使用", saved.CardID),
	}, nil
}

func (p *Pool) shareNetEaseExperienceCardLocked(ctx context.Context, acc store.PoolAccount) (VIPCardShareResult, error) {
	cookie := strings.TrimSpace(acc.Credential.Cookie)
	if cookie == "" && strings.TrimSpace(acc.Credential.MusicU) != "" {
		cookie = "MUSIC_U=" + strings.TrimSpace(acc.Credential.MusicU)
	}
	if cookie == "" {
		return VIPCardShareResult{}, errors.New("该网易云账号缺少有效 Cookie/MUSIC_U 凭据")
	}
	now := p.now()
	res, err := p.neClient.CreateVIPEnvelope(ctx, cookie)
	if err != nil {
		if errors.Is(err, netease.ErrInvitationRisk) {
			p.markIssueCooldown(acc.ID, 24*time.Hour)
			return VIPCardShareResult{}, errors.New("网易云分享体验卡触发风控（12208），已冷却 24 小时；也可从网易云 App「黑胶邀请官」复制链接手动导入卡池")
		}
		if errors.Is(err, netease.ErrUnauthorized) {
			p.markIssueCooldown(acc.ID, 2*time.Hour)
			return VIPCardShareResult{}, errors.New("网易云登录态已失效，请先刷新或重新扫码")
		}
		p.markIssueCooldown(acc.ID, 12*time.Hour)
		return VIPCardShareResult{}, fmt.Errorf("%v（也可从网易云 App「黑胶邀请官」复制分享链接手动导入体验卡池）", err)
	}

	var expUnix int64
	if res.ExpiresAt != nil {
		expUnix = res.ExpiresAt.Unix()
	}
	cardID := "wy:" + res.Token
	if len(cardID) > 128 {
		cardID = res.Token
	}
	saved, uErr := p.st.UpsertQQExperienceCard(ctx, store.QQExperienceCard{
		CardID:          cardID,
		Source:          domain.SourceWY,
		CardKind:        res.Kind,
		IssuerAccountID: acc.ID,
		AutoGenerated:   true,
		ExpiresAt:       expUnix,
		RawLink:         res.ShareURL,
		FromLabel:       "已有黑胶 VIP 自动生成",
		Title:           firstNonEmpty(res.Title, "网易云黑胶 VIP 分享体验卡"),
		OwnerUIN:        acc.AccountID,
		OwnerNickname:   acc.Nickname,
		TotalQuota:      res.Total,
		LeftQuota:       res.Left,
		Status:          store.QQCardStatusActive,
		Enabled:         true,
		Priority:        90,
		LastCheckedAt:   now.Unix(),
	})
	if uErr != nil {
		return VIPCardShareResult{}, uErr
	}
	return VIPCardShareResult{
		Source:          domain.SourceWY,
		AccountDBID:     acc.ID,
		MaskedAccountID: acc.MaskedAccountID,
		AccountNickname: acc.Nickname,
		Card:            saved,
		ShareURL:        res.ShareURL,
		CreatedNew:      true,
		Message:         fmt.Sprintf("已为该网易云黑胶 VIP 生成分享体验卡，并自动加入体验卡池供后续轮询使用"),
	}, nil
}

// AutoIssueVIPExperienceCards scans existing active VIP accounts (tx and/or wy) and automatically
// syncs or creates official share/experience cards into the pool for later rotation relay.
func (p *Pool) AutoIssueVIPExperienceCards(ctx context.Context, source string, triggerMode string) (VIPCardAutoIssueReport, error) {
	now := p.now()
	nowUnix := now.Unix()
	claimMonth := shanghaiClaimMonth(now)
	normSource := strings.TrimSpace(source)
	if normSource != "" {
		normSource = domain.NormalizeSource(normSource)
	}
	if strings.TrimSpace(triggerMode) == "" {
		triggerMode = "manual"
	}
	report := VIPCardAutoIssueReport{
		TriggerMode: triggerMode,
		ClaimMonth:  claimMonth,
		Source:      normSource,
		Items:       make([]VIPCardAutoIssueItem, 0),
	}

	sources := []string{domain.SourceTX, domain.SourceWY}
	if normSource == domain.SourceTX || normSource == domain.SourceWY {
		sources = []string{normSource}
	}

	p.relayMu.Lock()
	defer p.relayMu.Unlock()

	for _, src := range sources {
		accounts, err := p.st.ListPoolAccounts(ctx, src)
		if err != nil {
			continue
		}
		for _, acc := range accounts {
			if ctx.Err() != nil {
				break
			}
			if !acc.LoginValid || !acc.IsVIPActiveAt(nowUnix) {
				continue
			}
			report.ScannedVIPs++

			// Skip if this VIP account already has an active, unexhausted, unexpired card in the pool.
			existingCards, _ := p.st.ListActiveCardsByIssuer(ctx, acc.ID)
			hasUsableCard := false
			for _, c := range existingCards {
				if c.ExpiresAt > 0 && c.ExpiresAt <= nowUnix {
					continue
				}
				if c.LeftQuota != 0 {
					hasUsableCard = true
					break
				}
			}
			if hasUsableCard {
				report.SkippedCount++
				report.Items = append(report.Items, VIPCardAutoIssueItem{
					Source:          acc.Source,
					AccountDBID:     acc.ID,
					MaskedAccountID: acc.MaskedAccountID,
					AccountNickname: acc.Nickname,
					Action:          "skipped",
					CardID:          existingCards[0].CardID,
					ShareURL:        existingCards[0].RawLink,
					Message:         "卡池中已有该 VIP 账号生成的可用体验卡，暂不重复产卡",
				})
				continue
			}

			if blocked, reason := p.isIssueBlocked(acc.ID, claimMonth, now); blocked {
				report.SkippedCount++
				report.Items = append(report.Items, VIPCardAutoIssueItem{
					Source:          acc.Source,
					AccountDBID:     acc.ID,
					MaskedAccountID: acc.MaskedAccountID,
					AccountNickname: acc.Nickname,
					Action:          "skipped",
					Message:         reason,
				})
				continue
			}

			var (
				res VIPCardShareResult
				err error
			)
			switch acc.Source {
			case domain.SourceTX:
				res, err = p.shareQQExperienceCardLocked(ctx, acc, false)
			case domain.SourceWY:
				res, err = p.shareNetEaseExperienceCardLocked(ctx, acc)
			}
			if err != nil {
				action := "failed"
				if strings.Contains(err.Error(), "100206") || strings.Contains(err.Error(), "用完") {
					action = "quota_exhausted"
				}
				report.Items = append(report.Items, VIPCardAutoIssueItem{
					Source:          acc.Source,
					AccountDBID:     acc.ID,
					MaskedAccountID: acc.MaskedAccountID,
					AccountNickname: acc.Nickname,
					Action:          action,
					Message:         err.Error(),
				})
				continue
			}
			if res.CreatedNew {
				report.CreatedCount++
				report.Items = append(report.Items, VIPCardAutoIssueItem{
					Source:          acc.Source,
					AccountDBID:     acc.ID,
					MaskedAccountID: acc.MaskedAccountID,
					AccountNickname: acc.Nickname,
					Action:          "created",
					CardID:          res.Card.CardID,
					ShareURL:        res.ShareURL,
					Message:         res.Message,
				})
			} else {
				report.SyncedCount++
				report.Items = append(report.Items, VIPCardAutoIssueItem{
					Source:          acc.Source,
					AccountDBID:     acc.ID,
					MaskedAccountID: acc.MaskedAccountID,
					AccountNickname: acc.Nickname,
					Action:          "synced",
					CardID:          res.Card.CardID,
					ShareURL:        res.ShareURL,
					Message:         res.Message,
				})
			}
		}
	}

	if report.ScannedVIPs == 0 {
		report.Reason = "号池中暂无可产卡的活跃 QQ/网易云 VIP 账号"
	} else {
		report.Reason = fmt.Sprintf("扫描 %d 个活跃 VIP：新生成 %d 张、同步既有 %d 张、跳过 %d 个",
			report.ScannedVIPs, report.CreatedCount, report.SyncedCount, report.SkippedCount)
	}
	return report, nil
}

func (p *Pool) maybeRunAutoExperienceCardIssue(ctx context.Context) {
	cfg, err := p.st.GetSettings(ctx)
	if err != nil || !cfg.EnableExperienceCard || !cfg.ExperienceCardAutoIssue {
		return
	}
	rCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	rep, err := p.AutoIssueVIPExperienceCards(rCtx, "", "auto")
	if err != nil {
		p.logger.Printf("[xiaoqi-music] auto VIP experience-card issue error: %v", err)
		return
	}
	if rep.CreatedCount > 0 || rep.SyncedCount > 0 {
		p.logger.Printf("[xiaoqi-music] auto VIP experience-card issue: %s", rep.Reason)
	}
}

// =============================================================================
// NetEase (wy) Experience Card Check / Claim / Relay Support
// =============================================================================

func neteaseTokenFromCard(c store.QQExperienceCard) string {
	tok := strings.TrimSpace(c.CardID)
	tok = strings.TrimPrefix(tok, "wy:")
	return strings.TrimSpace(tok)
}

func (p *Pool) pickNetEaseAccountForCardCheck(ctx context.Context, accountDBID int64) (store.PoolAccount, error) {
	if accountDBID > 0 {
		acc, err := p.st.GetPoolAccountByID(ctx, accountDBID)
		if err != nil {
			return store.PoolAccount{}, err
		}
		if acc.Source != domain.SourceWY || !acc.LoginValid || (strings.TrimSpace(acc.Credential.Cookie) == "" && strings.TrimSpace(acc.Credential.MusicU) == "") {
			return store.PoolAccount{}, errors.New("指定的网易云账号不可用")
		}
		return acc, nil
	}
	accounts, err := p.st.ListPoolAccounts(ctx, domain.SourceWY)
	if err != nil {
		return store.PoolAccount{}, err
	}
	for _, acc := range accounts {
		if acc.LoginValid && (strings.TrimSpace(acc.Credential.Cookie) != "" || strings.TrimSpace(acc.Credential.MusicU) != "") {
			return acc, nil
		}
	}
	return store.PoolAccount{}, errors.New("号池中暂无有效的网易云账号，无法探测网易云体验卡状态")
}

func neteaseCookieForAccount(acc store.PoolAccount) string {
	ck := strings.TrimSpace(acc.Credential.Cookie)
	if ck == "" && strings.TrimSpace(acc.Credential.MusicU) != "" {
		ck = "MUSIC_U=" + strings.TrimSpace(acc.Credential.MusicU)
	}
	return ck
}

func (p *Pool) checkNetEaseCardByDBID(ctx context.Context, stored store.QQExperienceCard, accountDBID int64) (store.QQExperienceCard, error) {
	acc, err := p.pickNetEaseAccountForCardCheck(ctx, accountDBID)
	if err != nil {
		return stored, err
	}
	cookie := neteaseCookieForAccount(acc)
	tok := neteaseTokenFromCard(stored)
	channel := firstNonEmpty(stored.FromLabel, "invite-cashier")

	if stored.CardKind == store.CardKindWYEnvelope {
		detail, qErr := p.neClient.QueryVIPEnvelope(ctx, cookie, tok)
		if qErr != nil {
			status := stored.Status
			left := stored.LeftQuota
			if errors.Is(qErr, netease.ErrInvitationExpired) {
				status = store.QQCardStatusInvalid
				left = 0
			}
			_ = p.st.UpdateExperienceCardMetaWithExpiry(ctx, stored.ID, "", "", "", 0, left, stored.ExpiresAt, status, qErr.Error(), false)
			updated, _ := p.st.GetQQExperienceCardByID(ctx, stored.ID)
			return updated, qErr
		}
		var expUnix int64
		if detail.ExpiresAt != nil {
			expUnix = detail.ExpiresAt.Unix()
		}
		nextStatus := store.QQCardStatusActive
		if !stored.Enabled {
			nextStatus = store.QQCardStatusDisabled
		} else if detail.Expired {
			nextStatus = store.QQCardStatusInvalid
		} else if detail.Total > 0 && detail.Left <= 0 {
			nextStatus = store.QQCardStatusExhausted
		}
		_ = p.st.UpdateExperienceCardMetaWithExpiry(ctx, stored.ID, firstNonEmpty(detail.Title, stored.Title), "", "", detail.Total, detail.Left, expUnix, nextStatus, "", false)
		return p.st.GetQQExperienceCardByID(ctx, stored.ID)
	}

	detail, dErr := p.neClient.GetInvitationDetail(ctx, cookie, tok, channel, stored.RawLink)
	if dErr != nil {
		status := stored.Status
		left := stored.LeftQuota
		if errors.Is(dErr, netease.ErrInvitationExpired) {
			status = store.QQCardStatusInvalid
			left = 0
		}
		_ = p.st.UpdateExperienceCardMetaWithExpiry(ctx, stored.ID, "", "", "", 0, left, stored.ExpiresAt, status, dErr.Error(), false)
		updated, _ := p.st.GetQQExperienceCardByID(ctx, stored.ID)
		return updated, dErr
	}
	var expUnix int64
	if detail.TokenExpireTime != nil {
		expUnix = detail.TokenExpireTime.Unix()
	}
	nextStatus := store.QQCardStatusActive
	if !stored.Enabled {
		nextStatus = store.QQCardStatusDisabled
	}
	left := stored.LeftQuota
	if left < 0 {
		left = 1
	}
	_ = p.st.UpdateExperienceCardMetaWithExpiry(ctx, stored.ID, firstNonEmpty(stored.Title, "网易云黑胶邀请体验卡"), "", "", stored.TotalQuota, left, expUnix, nextStatus, "", false)
	return p.st.GetQQExperienceCardByID(ctx, stored.ID)
}

func (p *Pool) claimNetEaseAccountLocked(
	ctx context.Context,
	acc store.PoolAccount,
	storedCard *store.QQExperienceCard,
	link netease.InvitationLink,
	triggerMode string,
) (QQExperienceRelayAttempt, store.PoolAccount, error) {
	now := p.now()
	claimMonth := shanghaiClaimMonth(now)
	var cardDBID int64
	cardID := "wy:" + link.Token
	if storedCard != nil {
		cardDBID = storedCard.ID
		cardID = storedCard.CardID
	}
	attempt := QQExperienceRelayAttempt{
		Source:          domain.SourceWY,
		AccountDBID:     acc.ID,
		MaskedAccountID: acc.MaskedAccountID,
		AccountNickname: acc.Nickname,
		CardDBID:        cardDBID,
		CardID:          cardID,
	}

	cookie := neteaseCookieForAccount(acc)
	if cookie == "" {
		attempt.Status = store.QQClaimStatusFailed
		attempt.Message = "网易云账号缺少 Cookie/MUSIC_U 凭据"
		_, _ = p.st.InsertQQExperienceClaim(ctx, toClaimRow(attempt, acc, claimMonth, triggerMode, now.Unix()))
		return attempt, acc, errors.New(attempt.Message)
	}

	if acc.IsVIPActiveAt(now.Unix()) {
		attempt.Status = store.QQClaimStatusAlreadyMember
		attempt.VIPExpiresAt = acc.VIPExpiresAt
		attempt.Message = "该网易云账号当前已有有效黑胶 VIP，跳过领卡"
		_, _ = p.st.InsertQQExperienceClaim(ctx, toClaimRow(attempt, acc, claimMonth, triggerMode, now.Unix()))
		return attempt, acc, netease.ErrInvitationAlreadyAccepted
	}

	var (
		err error
	)
	if link.Kind == store.CardKindWYEnvelope {
		_, err = p.neClient.ReceiveVIPEnvelope(ctx, cookie, link.Token)
	} else {
		_, err = p.neClient.AcceptInvitation(ctx, cookie, link.Token, link.Channel, link.Referer)
	}

	if err == nil {
		if storedCard != nil {
			nextLeft := storedCard.LeftQuota
			if nextLeft > 0 {
				nextLeft--
			}
			nextStatus := storedCard.Status
			if storedCard.Enabled && nextLeft == 0 {
				nextStatus = store.QQCardStatusExhausted
			}
			_ = p.st.UpdateExperienceCardMetaWithExpiry(ctx, storedCard.ID, "", "", "", storedCard.TotalQuota, nextLeft, storedCard.ExpiresAt, nextStatus, "", true)
		}
		if _, nick, av, vl, vlab, vexp, _, vErr := p.VerifyNetEaseCookie(ctx, cookie); vErr == nil {
			if vl <= 0 {
				vl = 1
				vlab = "黑胶体验会员"
			}
			_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, nick, av, vl, vlab, vexp, true, "")
		} else {
			_ = p.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", 1, "黑胶体验会员", 0, true, "")
		}
		updatedAcc, gErr := p.st.GetPoolAccountByID(ctx, acc.ID)
		if gErr != nil {
			updatedAcc = acc
		}
		attempt.Status = store.QQClaimStatusClaimed
		attempt.VIPExpiresAt = updatedAcc.VIPExpiresAt
		if updatedAcc.VIPExpiresAt > 0 {
			attempt.Message = fmt.Sprintf("网易云体验卡领取成功（%s，到期：%s）", updatedAcc.VIPLabel, time.Unix(updatedAcc.VIPExpiresAt, 0).In(shanghaiLocation).Format("2006-01-02 15:04"))
		} else {
			attempt.Message = fmt.Sprintf("网易云体验卡领取成功（%s）", firstNonEmpty(updatedAcc.VIPLabel, "黑胶体验会员"))
		}
		_, _ = p.st.InsertQQExperienceClaim(ctx, toClaimRow(attempt, updatedAcc, claimMonth, triggerMode, now.Unix()))
		return attempt, updatedAcc, nil
	}

	var apiErr *netease.InvitationAPIError
	if errors.As(err, &apiErr) {
		attempt.ErrorCode = apiErr.Code
	}
	msgLower := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, netease.ErrInvitationExpired):
		attempt.Status = store.QQClaimStatusFailed
		attempt.Message = "网易云体验卡/邀请链接已过期或失效"
		if storedCard != nil {
			_ = p.st.UpdateExperienceCardMetaWithExpiry(ctx, storedCard.ID, "", "", "", 0, 0, storedCard.ExpiresAt, store.QQCardStatusInvalid, err.Error(), false)
		}
	case errors.Is(err, netease.ErrInvitationRisk):
		attempt.Status = store.QQClaimStatusFailed
		attempt.Message = "网易云领取触发风控（12208），请稍后再试或更换账号"
	case errors.Is(err, netease.ErrInvitationAlreadyAccepted) || strings.Contains(msgLower, "本月") || strings.Contains(msgLower, "上限"):
		attempt.Status = store.QQClaimStatusMonthlyLimit
		attempt.Message = "该网易云账号本月已领取过邀请福利，已加入本月冷却"
	case strings.Contains(msgLower, "领完") || strings.Contains(msgLower, "抢光"):
		attempt.Status = store.QQClaimStatusExhausted
		attempt.Message = "该网易云体验卡已被领完"
		if storedCard != nil {
			_ = p.st.UpdateExperienceCardMetaWithExpiry(ctx, storedCard.ID, "", "", "", 0, 0, storedCard.ExpiresAt, store.QQCardStatusExhausted, err.Error(), false)
		}
	default:
		attempt.Status = store.QQClaimStatusFailed
		attempt.Message = err.Error()
	}

	_, _ = p.st.InsertQQExperienceClaim(ctx, toClaimRow(attempt, acc, claimMonth, triggerMode, now.Unix()))
	return attempt, acc, err
}

func (p *Pool) runNetEaseExperienceCardRelayLocked(ctx context.Context, cfg store.PluginSettings, opts QQExperienceRelayOptions, report QQExperienceRelayReport) (QQExperienceRelayReport, error) {
	now := p.now()
	nowUnix := now.Unix()
	claimMonth := report.ClaimMonth

	accounts, err := p.st.ListActivePoolAccounts(ctx, domain.SourceWY)
	if err != nil {
		return report, err
	}
	stats, err := p.st.GetExperienceAccountClaimStats(ctx, domain.SourceWY, claimMonth)
	if err != nil {
		return report, err
	}
	leadUntil := nowUnix + int64(cfg.ExperienceCardLeadHours)*3600
	coveredBefore := 0
	var candidates []store.PoolAccount
	for _, acc := range accounts {
		if neteaseCookieForAccount(acc) == "" {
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
			report.Reason = fmt.Sprintf("号池已有 %d/%d 个有效网易云黑胶 VIP（覆盖未来 %d 小时），无需消耗体验卡", coveredBefore, cfg.ExperienceCardMinActiveVIPs, cfg.ExperienceCardLeadHours)
			return report, nil
		}
		if opts.MaxClaims > 0 && opts.MaxClaims < needed {
			needed = opts.MaxClaims
		}
	}
	if len(candidates) == 0 {
		report.Skipped = true
		report.Reason = fmt.Sprintf("号池暂无符合轮询领卡条件的非 VIP 网易云账号（%s 本月已领/冷却或均已有会员）", claimMonth)
		return report, nil
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		si, sj := stats[candidates[i].ID], stats[candidates[j].ID]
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
		cards, err = p.st.ListExperienceCardsBySource(ctx, domain.SourceWY, true)
		if err != nil {
			return report, err
		}
	}
	if len(cards) == 0 {
		report.Skipped = true
		report.Reason = "体验卡池中暂无可用网易云黑胶分享卡，请点击已有网易云 VIP「分享体验卡」或手动导入链接"
		return report, nil
	}

	accountDone := map[int64]bool{}
	cardDone := map[int64]bool{}
	for cIdx := range cards {
		if report.ClaimedCount >= needed || (!opts.Force && report.CoveredAfter >= cfg.ExperienceCardMinActiveVIPs) || ctx.Err() != nil {
			break
		}
		card := cards[cIdx]
		if cardDone[card.ID] || (card.ExpiresAt > 0 && card.ExpiresAt <= nowUnix) {
			continue
		}
		link := netease.InvitationLink{
			Kind:     card.CardKind,
			Token:    neteaseTokenFromCard(card),
			Channel:  firstNonEmpty(card.FromLabel, "invite-cashier"),
			Referer:  card.RawLink,
			ShareURL: card.RawLink,
		}
		for _, acc := range candidates {
			if report.ClaimedCount >= needed || (!opts.Force && report.CoveredAfter >= cfg.ExperienceCardMinActiveVIPs) || ctx.Err() != nil || cardDone[card.ID] {
				break
			}
			if accountDone[acc.ID] || (card.IssuerAccountID > 0 && card.IssuerAccountID == acc.ID) {
				continue
			}
			attempt, updatedAcc, _ := p.claimNetEaseAccountLocked(ctx, acc, &card, link, report.TriggerMode)
			report.Attempts = append(report.Attempts, attempt)
			switch attempt.Status {
			case store.QQClaimStatusClaimed:
				accountDone[acc.ID] = true
				report.ClaimedCount++
				if updatedAcc.IsVIPActiveAt(nowUnix) || updatedAcc.VIPLevel > 0 {
					report.CoveredAfter++
				}
				if latest, lErr := p.st.GetQQExperienceCardByID(ctx, card.ID); lErr == nil {
					card = latest
					if latest.Status != store.QQCardStatusActive || latest.LeftQuota == 0 {
						cardDone[card.ID] = true
					}
				}
			case store.QQClaimStatusAlreadyMember, store.QQClaimStatusMonthlyLimit:
				accountDone[acc.ID] = true
			case store.QQClaimStatusExhausted:
				cardDone[card.ID] = true
			}
		}
	}

	if report.ClaimedCount > 0 {
		report.Reason = fmt.Sprintf("网易云轮询接力成功：本次为 %d 个账号领取了黑胶体验会员（覆盖 %d -> %d/%d）",
			report.ClaimedCount, report.CoveredBefore, report.CoveredAfter, report.TargetVIPs)
	} else if len(report.Attempts) > 0 {
		last := report.Attempts[len(report.Attempts)-1]
		report.Reason = fmt.Sprintf("网易云本轮尝试 %d 次均未成功，最近结果：%s", len(report.Attempts), last.Message)
	} else {
		report.Reason = "未执行网易云领卡尝试"
	}
	return report, nil
}
