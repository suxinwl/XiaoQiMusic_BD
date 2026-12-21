package registry

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/httptemplate"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/kugou"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/kuwo"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/lxsandbox"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/lxserver"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/migu"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/qishui"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

// KuwoLoginInput encapsulates Kuwo official web login modes (sms | password | cookie).
type KuwoLoginInput struct {
	Mode            string `json:"mode"` // sms | password | cookie
	Mobile          string `json:"mobile"`
	SMSCode         string `json:"smsCode"`
	TM              string `json:"tm"`
	Username        string `json:"username"`
	Password        string `json:"password"`
	VerifyCodeToken string `json:"verifyCodeToken"`
	VerifyCode      string `json:"verifyCode"`
	Cookie          string `json:"cookie"`
	UserID          string `json:"userId"`
	WebSID          string `json:"webSid"`
}

// MiguLoginInput encapsulates Migu official v5 login modes (sms | password | cookie, sourceid=220029).
type MiguLoginInput struct {
	Mode      string `json:"mode"` // sms | password | cookie
	SessionID string `json:"sessionId"`
	Mobile    string `json:"mobile"`
	SMSCode   string `json:"smsCode"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	Captcha   string `json:"captcha"`
	Cookie    string `json:"cookie"`
	Token     string `json:"token"`
	UserID    string `json:"userId"`
}

// CookieBindInput allows manual Cookie/Token credential binding across all 5 platforms.
type CookieBindInput struct {
	Source    string `json:"source"`
	AccountID string `json:"accountId"`
	Nickname  string `json:"nickname"`
	Cookie    string `json:"cookie"`
	QMKeyst   string `json:"qmKeyst"`
	Token     string `json:"token"`
	WebSID    string `json:"webSid"`
}

// Registry coordinates all 4 security tiers dynamically across all 6 platforms (tx/wy/kw/kg/mg/qs):
// Tier 1: Pure-Go native QQ/NetEase/Kuwo/Kugou/Migu/Soda(Qishui) SDKs & Account Pool (Zero JS)
// Tier 2: Zero-JS declarative HTTP API templates
// Tier 3: Audited pure-Go goja LX scripts (opt-in, default disabled)
// Tier 4: External isolated lxserver REST/Subsonic nodes (metadata_only or metadata_and_playback)
type Registry struct {
	st        *store.Store
	netPool   *media.TransportPool
	accountPool    *accountpool.Pool
	kwClient  *kuwo.Client
	kgClient  *kugou.Client
	mgClient  *migu.Client
	qsClient  *qishui.Client
	kwPool    *extraPoolProvider
	kgPool    *extraPoolProvider
	mgPool    *extraPoolProvider
	qsPool    *extraPoolProvider
	lxSandbox *lxsandbox.Manager

	kgDailyMu         sync.Mutex
	kgDailyClaimedDay map[int64]string
}

func NewRegistry(st *store.Store, netPool *media.TransportPool, accountPool *accountpool.Pool, lxSandbox *lxsandbox.Manager) *Registry {
	reg := &Registry{
		st:                st,
		netPool:           netPool,
		accountPool:            accountPool,
		kwClient:          kuwo.New(netPool),
		kgClient:          kugou.New(netPool),
		mgClient:          migu.New(netPool),
		qsClient:          qishui.New(netPool),
		lxSandbox:         lxSandbox,
		kgDailyClaimedDay: map[int64]string{},
	}
	reg.kwPool = newExtraPoolProvider("kuwo-pool", domain.SourceKW, st, func(ctx context.Context, track domain.Track, quality string, acc store.PoolAccount) (*provider.PlaybackCandidate, bool, bool, error) {
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		return reg.kwClient.ResolvePlaybackWithAccount(ctx, track, quality, uid, acc.Credential.WebSID, acc.Credential.KWToken, acc.Credential.Cookie)
	}, reg.RefreshAccount)
	reg.kgPool = newExtraPoolProvider("kugou-pool", domain.SourceKG, st, func(ctx context.Context, track domain.Track, quality string, acc store.PoolAccount) (*provider.PlaybackCandidate, bool, bool, error) {
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		return reg.kgClient.ResolvePlaybackWithAccountAndApp(ctx, track, quality, acc.Credential.AppID, uid, acc.Credential.Token, acc.Credential.MID, acc.Credential.DFID)
	}, reg.RefreshAccount)
	reg.mgPool = newExtraPoolProvider("migu-pool", domain.SourceMG, st, func(ctx context.Context, track domain.Track, quality string, acc store.PoolAccount) (*provider.PlaybackCandidate, bool, bool, error) {
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		return reg.mgClient.ResolvePlaybackWithAccount(ctx, track, quality, uid, acc.Credential.Cookie, acc.Credential.Token)
	}, reg.RefreshAccount)
	reg.qsPool = newExtraPoolProvider("qishui-pool", domain.SourceQS, st, func(ctx context.Context, track domain.Track, quality string, acc store.PoolAccount) (*provider.PlaybackCandidate, bool, bool, error) {
		rawCred := acc.Credential.Cookie
		if strings.TrimSpace(rawCred) == "" {
			rawCred = acc.Credential.Token
		}
		return reg.qsClient.ResolvePlaybackWithAccount(ctx, track, quality, rawCred)
	}, reg.RefreshAccount)

	if accountPool != nil {
		accountPool.SetExtraAccountRefresher(reg.refreshExtraAccount)
		accountPool.SetPeriodicMaintenanceHook(reg.RunKugouAutoDailyVIP)
	}
	return reg
}

// ClaimKugouDailyVIP invokes Kugou Lite's daily 1-day free listening VIP claim for a single Kugou account,
// records the claim log, and immediately syncs the account's VIP level & expiry timestamp.
func (r *Registry) ClaimKugouDailyVIP(ctx context.Context, accountID int64, triggerMode string) (kugou.YouthVIPClaimResult, store.PoolAccount, error) {
	if accountID <= 0 {
		return kugou.YouthVIPClaimResult{}, store.PoolAccount{}, errors.New("请指定酷狗账号")
	}
	acc, err := r.st.GetPoolAccountByID(ctx, accountID)
	if err != nil {
		return kugou.YouthVIPClaimResult{}, store.PoolAccount{}, fmt.Errorf("账号不存在: %w", err)
	}
	if acc.Source != domain.SourceKG {
		return kugou.YouthVIPClaimResult{}, acc, errors.New("仅酷狗账号支持每日领取 1 天概念版畅听 VIP")
	}
	uid := acc.Credential.UserID
	if uid == "" {
		uid = acc.AccountID
	}
	if !acc.LoginValid || strings.TrimSpace(uid) == "" || strings.TrimSpace(acc.Credential.Token) == "" {
		return kugou.YouthVIPClaimResult{}, acc, errors.New("该酷狗账号登录态无效或缺少 userid/token，请先刷新或重新扫码")
	}
	if strings.TrimSpace(triggerMode) == "" {
		triggerMode = "manual"
	}

	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	now := time.Now().In(loc)
	dayKey := now.Format("2006-01-02")
	claimMonth := now.Format("2006-01")

	res, claimErr := r.kgClient.ClaimDailyYouthVIP(ctx, uid, acc.Credential.Token, acc.Credential.MID, acc.Credential.DFID)
	status := store.QQClaimStatusFailed
	switch {
	case claimErr == nil && res.Claimed:
		status = store.QQClaimStatusClaimed
	case claimErr == nil && res.AlreadyClaimedToday:
		status = store.QQClaimStatusAlreadyClaimed
	}

	if res.VIPStatus.Active || res.Claimed {
		vl := res.VIPStatus.Level
		vlab := res.VIPStatus.Label
		vexp := res.VIPStatus.ExpiresAt
		if vl <= 0 {
			vl = 1
			vlab = "酷狗概念版畅听 VIP"
		}
		if vexp <= 0 && res.Claimed {
			vexp = time.Now().Add(24 * time.Hour).Unix()
		}
		_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", vl, vlab, vexp, true, "")
		if updated, gErr := r.st.GetPoolAccountByID(ctx, acc.ID); gErr == nil {
			acc = updated
		}
	}

	if claimErr == nil ||
		errors.Is(claimErr, kugou.ErrKugouRiskControl) ||
		errors.Is(claimErr, kugou.ErrKugouAppIDMismatch) ||
		errors.Is(claimErr, kugou.ErrKugouLoginInvalid) {
		r.kgDailyMu.Lock()
		r.kgDailyClaimedDay[acc.ID] = dayKey
		r.kgDailyMu.Unlock()
	}

	msg := strings.TrimSpace(res.Message)
	if msg == "" && claimErr != nil {
		msg = claimErr.Error()
	}
	_, _ = r.st.InsertQQExperienceClaim(ctx, store.QQExperienceClaim{
		Source:          domain.SourceKG,
		CardID:          "kg-youth-" + dayKey,
		AccountDBID:     acc.ID,
		AccountUIN:      acc.AccountID,
		AccountNickname: acc.Nickname,
		ClaimMonth:      claimMonth,
		Status:          status,
		TriggerMode:     triggerMode,
		VIPExpiresAt:    acc.VIPExpiresAt,
		ErrorCode:       res.ErrorCode,
		Message:         msg,
		CreatedAt:       time.Now().Unix(),
	})
	return res, acc, claimErr
}

// needsKugouDailyVIP returns true only when a Kugou account has no active VIP or its VIP expires
// within the configured pre-expiry lead window (default 6h), avoiding repeated daily claims on
// accounts that already hold unexpired VIP coverage.
func needsKugouDailyVIP(acc store.PoolAccount, nowUnix int64, leadHours int) bool {
	if !acc.IsVIPActiveAt(nowUnix) {
		return true
	}
	if acc.VIPExpiresAt <= 0 {
		// Active VIP with no finite expiry timestamp: treat as already covered.
		return false
	}
	if leadHours <= 0 {
		leadHours = 6
	}
	if leadHours > 72 {
		leadHours = 72
	}
	return acc.VIPExpiresAt <= nowUnix+int64(leadHours)*3600
}

// RunKugouAutoDailyVIP runs at most once per Asia/Shanghai calendar day per eligible active Kugou
// Lite pool account when settings.KugouAutoDailyVIP is enabled, skipping accounts that already hold
// unexpired VIP past the pre-expiry lead window and deduplicating across restarts/nodes via DB logs.
func (r *Registry) RunKugouAutoDailyVIP(ctx context.Context) {
	cfg, err := r.st.GetSettings(ctx)
	if err != nil || !cfg.KugouAutoDailyVIP {
		return
	}
	accounts, err := r.st.ListActivePoolAccounts(ctx, domain.SourceKG)
	if err != nil || len(accounts) == 0 {
		return
	}
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	now := time.Now()
	nowUnix := now.Unix()
	dayKey := now.In(loc).Format("2006-01-02")
	leadHours := cfg.ExperienceCardLeadHours
	if leadHours <= 0 {
		leadHours = 6
	}
	for _, acc := range accounts {
		if ctx.Err() != nil {
			return
		}
		// Standard Kugou (appid=1005) tokens cannot claim Lite (3116) daily 1-day VIP.
		if strings.TrimSpace(acc.Credential.AppID) == "1005" {
			continue
		}
		// Only claim when the account has no active VIP or is within the pre-expiry lead window.
		if !needsKugouDailyVIP(acc, nowUnix, leadHours) {
			continue
		}
		r.kgDailyMu.Lock()
		already := r.kgDailyClaimedDay[acc.ID] == dayKey
		r.kgDailyMu.Unlock()
		if already {
			continue
		}
		if claimedInDB, dbErr := r.st.HasKugouDailyClaimAttempt(ctx, acc.ID, dayKey); dbErr == nil && claimedInDB {
			r.kgDailyMu.Lock()
			r.kgDailyClaimedDay[acc.ID] = dayKey
			r.kgDailyMu.Unlock()
			continue
		}
		cCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_, _, _ = r.ClaimKugouDailyVIP(cCtx, acc.ID, "auto_daily")
		cancel()
	}
}

func (r *Registry) AccountPool() *accountpool.Pool         { return r.accountPool }
func (r *Registry) Kuwo() *kuwo.Client            { return r.kwClient }
func (r *Registry) Kugou() *kugou.Client          { return r.kgClient }
func (r *Registry) Migu() *migu.Client            { return r.mgClient }
func (r *Registry) Qishui() *qishui.Client        { return r.qsClient }
func (r *Registry) LXSandbox() *lxsandbox.Manager { return r.lxSandbox }

// =============================================================================
// Six-Platform QR Login, SMS/Password Login, Cookie Bind, Health Check & Playlists
// =============================================================================

func (r *Registry) StartQRSession(ctx context.Context, source string) (accountpool.QRSessionView, error) {
	return r.StartQRSessionWithMode(ctx, source, "")
}

// StartQRSessionWithMode initiates a platform QR login session; for Kugou (kg),
// mode="standard" uses standard Kugou (appid=1005) while default/mode="lite" uses Kugou Concept/Lite (appid=3116).
func (r *Registry) StartQRSessionWithMode(ctx context.Context, source, mode string) (accountpool.QRSessionView, error) {
	norm := domain.NormalizeSource(source)
	switch norm {
	case domain.SourceTX, domain.SourceWY:
		if r.accountPool == nil {
			return accountpool.QRSessionView{}, errors.New("账号池服务未初始化")
		}
		return r.accountPool.StartQRSession(ctx, norm)
	case domain.SourceKG:
		lite := !strings.EqualFold(strings.TrimSpace(mode), "standard") && strings.TrimSpace(mode) != "1005"
		sess, err := r.kgClient.StartQRLoginWithMode(ctx, lite)
		if err != nil {
			return accountpool.QRSessionView{}, err
		}
		return accountpool.QRSessionView{
			SessionID: sess.ID, Source: domain.SourceKG, Status: sess.Status,
			Message: sess.Message, QRURL: sess.QRURL, ExpiresAt: sess.ExpiresAt,
		}, nil
	case domain.SourceQS:
		sess, err := r.qsClient.StartQRLogin(ctx)
		if err != nil {
			return accountpool.QRSessionView{}, err
		}
		return accountpool.QRSessionView{
			SessionID: sess.ID, Source: domain.SourceQS, Status: sess.Status,
			Message: sess.Message, QRURL: sess.QRURL, ExpiresAt: sess.ExpiresAt,
		}, nil
	case domain.SourceMG:
		return accountpool.QRSessionView{}, errors.New("咪咕音乐官方 v5 网页端已移除扫码登录，请使用「短信验证码 / 账号密码 / Cookie(pacmtoken)」登录")
	case domain.SourceKW:
		return accountpool.QRSessionView{}, errors.New("酷我音乐官方网页端不提供 App 扫码，请使用「短信验证码 / 账号密码 / Cookie」登录")
	default:
		return accountpool.QRSessionView{}, fmt.Errorf("不支持的平台: %s", source)
	}
}

func (r *Registry) GetQRImage(source, sessionID string) ([]byte, error) {
	norm := domain.NormalizeSource(source)
	switch norm {
	case domain.SourceKG:
		return r.kgClient.GetQRImage(sessionID)
	case domain.SourceQS:
		return r.qsClient.GetQRImage(sessionID)
	case domain.SourceMG:
		return nil, errors.New("咪咕音乐官方已移除扫码登录，请使用短信验证码、账号密码或 Cookie/pacmtoken 登录")
	default:
		return r.accountPool.GetQRImage(norm, sessionID)
	}
}

func (r *Registry) CancelQRSession(source, sessionID string) error {
	norm := domain.NormalizeSource(source)
	switch norm {
	case domain.SourceKG:
		r.kgClient.CancelQRLogin(sessionID)
		return nil
	case domain.SourceQS:
		r.qsClient.CancelQRLogin(sessionID)
		return nil
	case domain.SourceMG:
		return nil
	default:
		return r.accountPool.CancelQRSession(norm, sessionID)
	}
}

func (r *Registry) PollQRSession(ctx context.Context, source, sessionID string, addToPool bool, ownerMemberID int64) (accountpool.QRSessionView, error) {
	norm := domain.NormalizeSource(source)
	switch norm {
	case domain.SourceTX, domain.SourceWY:
		return r.accountPool.PollQRSession(ctx, norm, sessionID, addToPool, ownerMemberID)
	case domain.SourceKG:
		sess, err := r.kgClient.PollQRLogin(ctx, sessionID)
		if err != nil {
			return accountpool.QRSessionView{}, err
		}
		view := accountpool.QRSessionView{
			SessionID: sess.ID, Source: domain.SourceKG, Status: sess.Status,
			Message: sess.Message, QRURL: sess.QRURL, ExpiresAt: sess.ExpiresAt,
		}
		if sess.Status == "completed" && sess.UserID != "" && sess.Token != "" {
			nick := strings.TrimSpace(sess.Nickname)
			if nick == "" {
				nick = "酷狗用户 " + sess.UserID
			}
			vipLvl := 0
			vipLbl := "酷狗已授权"
			vipExp := int64(0)
			if sess.AppID == "3116" {
				vipLbl = "酷狗概念版已授权"
			}
			if uv, uErr := r.kgClient.GetUnionVIPWithApp(ctx, sess.AppID, sess.UserID, sess.Token, sess.MID, "-"); uErr == nil {
				if uv.Active || uv.ExpiresAt > 0 {
					vipLvl, vipLbl, vipExp = uv.Level, uv.Label, uv.ExpiresAt
				}
			}
			saved, rawKey, err := r.st.UpsertPoolAccount(ctx, store.PoolAccount{
				Source: domain.SourceKG, AccountID: sess.UserID, Nickname: nick, AvatarURL: sess.AvatarURL,
				Credential: store.PlatformCredential{
					UserID: sess.UserID,
					Token:  sess.Token,
					AppID:  sess.AppID,
					MID:    sess.MID,
				},
				VIPLevel: vipLvl, VIPLabel: vipLbl, VIPExpiresAt: vipExp, LoginValid: true,
				PoolEnabled: addToPool, OwnerMemberID: ownerMemberID,
				LastCheckedAt: time.Now().Unix(), LastRefreshedAt: time.Now().Unix(),
			}, true)
			if err != nil {
				return accountpool.QRSessionView{}, err
			}
			view.AccountID = saved.AccountID
			view.AccessKey = rawKey
			view.Nickname = saved.Nickname
			view.AvatarURL = saved.AvatarURL
			view.Account = &saved
		}
		return view, nil
	case domain.SourceQS:
		sess, err := r.qsClient.PollQRLogin(ctx, sessionID)
		if err != nil {
			return accountpool.QRSessionView{}, err
		}
		view := accountpool.QRSessionView{
			SessionID: sess.ID, Source: domain.SourceQS, Status: sess.Status,
			Message: sess.Message, QRURL: sess.QRURL, ExpiresAt: sess.ExpiresAt,
		}
		if sess.Status == "completed" && sess.SessionID != "" {
			uid := strings.TrimSpace(sess.UserID)
			if uid == "" {
				uid = "qs_" + sess.SessionID[:8]
			}
			nick := strings.TrimSpace(sess.Nickname)
			if nick == "" {
				nick = "汽水用户 " + uid
			}
			vlab := strings.TrimSpace(sess.VIPLabel)
			if vlab == "" {
				vlab = "汽水已授权"
			}
			saved, rawKey, err := r.st.UpsertPoolAccount(ctx, store.PoolAccount{
				Source: domain.SourceQS, AccountID: uid, Nickname: nick, AvatarURL: sess.AvatarURL,
				Credential: store.PlatformCredential{
					UserID: uid,
					Token:  sess.SessionID,
					Cookie: sess.Cookie,
				},
				VIPLevel: sess.VIPLevel, VIPLabel: vlab, LoginValid: true,
				PoolEnabled: addToPool, OwnerMemberID: ownerMemberID,
				LastCheckedAt: time.Now().Unix(), LastRefreshedAt: time.Now().Unix(),
			}, true)
			if err != nil {
				return accountpool.QRSessionView{}, err
			}
			view.AccountID = saved.AccountID
			view.AccessKey = rawKey
			view.Nickname = saved.Nickname
			view.AvatarURL = saved.AvatarURL
			view.Account = &saved
		}
		return view, nil
	case domain.SourceMG:
		return accountpool.QRSessionView{}, errors.New("咪咕音乐官方已移除扫码登录，请改用短信验证码、账号密码或 Cookie/pacmtoken 登录")
	default:
		return accountpool.QRSessionView{}, fmt.Errorf("平台 %s 不支持扫码登录", source)
	}
}

// LoginKugouSMS authenticates a Kugou Lite (appid=3116) account via mobile + SMS verification code.
func (r *Registry) LoginKugouSMS(ctx context.Context, mobile, smsCode string, addToPool bool, ownerMemberID int64) (store.PoolAccount, string, error) {
	return r.LoginKugouSMSWithMode(ctx, mobile, smsCode, true, addToPool, ownerMemberID)
}

// LoginKugouSMSWithMode authenticates a Kugou account via mobile + SMS code in either Lite (3116) or Standard (1005) mode.
func (r *Registry) LoginKugouSMSWithMode(ctx context.Context, mobile, smsCode string, lite, addToPool bool, ownerMemberID int64) (store.PoolAccount, string, error) {
	res, err := r.kgClient.LoginBySMSWithMode(ctx, mobile, smsCode, lite)
	if err != nil {
		return store.PoolAccount{}, "", err
	}
	vipLvl, vipLbl, vipExp := res.VIPLevel, res.VIPLabel, int64(0)
	if uv, uErr := r.kgClient.GetUnionVIPWithApp(ctx, res.AppID, res.UserID, res.Token, res.MID, res.DFID); uErr == nil {
		if uv.Active || uv.ExpiresAt > 0 {
			vipLvl, vipLbl, vipExp = uv.Level, uv.Label, uv.ExpiresAt
		}
	}
	now := time.Now().Unix()
	return r.st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source: domain.SourceKG, AccountID: res.UserID, Nickname: res.Nickname, AvatarURL: res.AvatarURL,
		Credential: store.PlatformCredential{
			UserID: res.UserID,
			Token:  res.Token,
			AppID:  res.AppID,
			T1:     res.T1,
			DFID:   res.DFID,
			Dev:    res.Dev,
			MID:    res.MID,
		},
		VIPLevel: vipLvl, VIPLabel: vipLbl, VIPExpiresAt: vipExp, LoginValid: true,
		PoolEnabled: addToPool, OwnerMemberID: ownerMemberID,
		LastCheckedAt: now, LastRefreshedAt: now,
	}, true)
}

// LoginNetEaseSMS authenticates a NetEase account via mobile + SMS verification code.
func (r *Registry) LoginNetEaseSMS(ctx context.Context, mobile, smsCode, countryCode string, addToPool bool, ownerMemberID int64) (store.PoolAccount, string, error) {
	if r.accountPool == nil {
		return store.PoolAccount{}, "", errors.New("账号池服务未初始化")
	}
	return r.accountPool.LoginNetEaseSMS(ctx, mobile, smsCode, countryCode, addToPool, ownerMemberID)
}

// LoginKuwo authenticates a Kuwo account via official SMS, password, or Cookie import and persists it encrypted.
func (r *Registry) LoginKuwo(ctx context.Context, req KuwoLoginInput, addToPool bool, ownerMemberID int64) (store.PoolAccount, string, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		if strings.TrimSpace(req.Cookie) != "" || (strings.TrimSpace(req.UserID) != "" && strings.TrimSpace(req.WebSID) != "") {
			mode = "cookie"
		} else if strings.TrimSpace(req.SMSCode) != "" {
			mode = "sms"
		} else {
			mode = "password"
		}
	}
	var res kuwo.LoginResult
	var err error
	switch mode {
	case "sms", "mobile":
		if strings.TrimSpace(req.Mobile) == "" || strings.TrimSpace(req.SMSCode) == "" {
			return store.PoolAccount{}, "", errors.New("请输入手机号与短信验证码")
		}
		res, err = r.kwClient.LoginByMobile(ctx, req.Mobile, req.SMSCode, req.TM)
	case "password":
		username := strings.TrimSpace(req.Username)
		if username == "" {
			username = strings.TrimSpace(req.Mobile)
		}
		if username == "" || strings.TrimSpace(req.Password) == "" {
			return store.PoolAccount{}, "", errors.New("请输入酷我账号与密码")
		}
		res, err = r.kwClient.LoginByPassword(ctx, username, req.Password, req.VerifyCodeToken, req.VerifyCode)
	case "cookie":
		res, err = kuwo.ParseCookieCredential(req.Cookie, req.UserID, req.WebSID)
	default:
		return store.PoolAccount{}, "", fmt.Errorf("不支持的酷我登录模式: %s", mode)
	}
	if err != nil {
		return store.PoolAccount{}, "", err
	}
	vipLevel := 0
	vipLabel := "酷我已授权"
	var vipExpiresAt int64
	if vl, vlab, vexp, ok, vErr := r.kwClient.FetchVIPStatus(ctx, res.UserID, res.WebSID); vErr == nil && ok {
		vipLevel = vl
		vipLabel = vlab
		vipExpiresAt = vexp
	}
	return r.st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source:    domain.SourceKW,
		AccountID: res.UserID,
		Nickname:  res.Nickname,
		AvatarURL: res.AvatarURL,
		Credential: store.PlatformCredential{
			UserID:  res.UserID,
			WebSID:  res.WebSID,
			KWToken: res.KWToken,
			Cookie:  res.Cookie,
		},
		VIPLevel:        vipLevel,
		VIPLabel:        vipLabel,
		VIPExpiresAt:    vipExpiresAt,
		LoginValid:      true,
		PoolEnabled:     addToPool,
		OwnerMemberID:   ownerMemberID,
		LastCheckedAt:   time.Now().Unix(),
		LastRefreshedAt: time.Now().Unix(),
	}, true)
}

// LoginMigu authenticates a Migu v5 account (sourceid=220029) via official SMS, password,
// or Cookie/pacmtoken import and persists it encrypted.
func (r *Registry) LoginMigu(ctx context.Context, req MiguLoginInput, addToPool bool, ownerMemberID int64) (store.PoolAccount, string, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		if strings.TrimSpace(req.Cookie) != "" || strings.TrimSpace(req.Token) != "" {
			mode = "cookie"
		} else if strings.TrimSpace(req.SMSCode) != "" {
			mode = "sms"
		} else {
			mode = "password"
		}
	}
	var res migu.LoginResult
	var err error
	switch mode {
	case "sms", "mobile":
		res, err = r.mgClient.LoginBySMS(ctx, req.SessionID, req.Mobile, req.SMSCode, req.Captcha)
	case "password":
		username := strings.TrimSpace(req.Username)
		if username == "" {
			username = strings.TrimSpace(req.Mobile)
		}
		res, err = r.mgClient.LoginByPassword(ctx, req.SessionID, username, req.Password, req.Captcha)
	case "cookie", "token", "pacmtoken":
		res, err = r.mgClient.ParseCookieOrToken(ctx, req.Cookie, req.UserID, req.Token)
	default:
		return store.PoolAccount{}, "", fmt.Errorf("不支持的咪咕登录模式: %s", mode)
	}
	if err != nil {
		return store.PoolAccount{}, "", err
	}
	now := time.Now().Unix()
	return r.st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source:    domain.SourceMG,
		AccountID: res.UserID,
		Nickname:  res.Nickname,
		AvatarURL: res.AvatarURL,
		Credential: store.PlatformCredential{
			UserID:       res.UserID,
			Token:        res.Token,
			SessionID:    res.USessionID,
			RefreshToken: res.PassportCookie,
			Cookie:       res.Cookie,
		},
		VIPLevel:        res.VIPLevel,
		VIPLabel:        res.VIPLabel,
		LoginValid:      true,
		PoolEnabled:     addToPool,
		OwnerMemberID:   ownerMemberID,
		LastCheckedAt:   now,
		LastRefreshedAt: now,
	}, true)
}

// BindCookieAccount allows manual Cookie / Token login for any of the 5 supported platforms.
func (r *Registry) BindCookieAccount(ctx context.Context, req CookieBindInput, addToPool bool, ownerMemberID int64) (store.PoolAccount, string, error) {
	norm := domain.NormalizeSource(req.Source)
	if !domain.IsValidSource(norm) {
		return store.PoolAccount{}, "", fmt.Errorf("不支持的平台: %s", req.Source)
	}
	now := time.Now().Unix()
	switch norm {
	case domain.SourceKW:
		return r.LoginKuwo(ctx, KuwoLoginInput{
			Mode:   "cookie",
			Cookie: req.Cookie,
			UserID: req.AccountID,
			WebSID: req.WebSID,
		}, addToPool, ownerMemberID)
	case domain.SourceWY:
		if strings.TrimSpace(req.Cookie) == "" {
			return store.PoolAccount{}, "", errors.New("请提供网易云 Cookie (包含 MUSIC_U)")
		}
		uid, nick, av, vl, vlab, vexp, normCK, err := r.accountPool.VerifyNetEaseCookie(ctx, req.Cookie)
		if err != nil {
			return store.PoolAccount{}, "", err
		}
		if strings.TrimSpace(req.Nickname) != "" && nick == "" {
			nick = strings.TrimSpace(req.Nickname)
		}
		return r.st.UpsertPoolAccount(ctx, store.PoolAccount{
			Source: domain.SourceWY, AccountID: uid, Nickname: nick, AvatarURL: av,
			Credential: store.PlatformCredential{Cookie: normCK},
			VIPLevel: vl, VIPLabel: vlab, VIPExpiresAt: vexp,
			LoginValid: true, PoolEnabled: addToPool, OwnerMemberID: ownerMemberID,
			LastCheckedAt: now, LastRefreshedAt: now,
		}, true)
	case domain.SourceTX:
		uin := strings.TrimSpace(req.AccountID)
		qmKeyst := strings.TrimSpace(req.QMKeyst)
		if (uin == "" || qmKeyst == "") && strings.TrimSpace(req.Cookie) != "" {
			for _, part := range strings.Split(req.Cookie, ";") {
				kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
				if len(kv) != 2 {
					continue
				}
				k := strings.ToLower(strings.TrimSpace(kv[0]))
				v := strings.TrimSpace(kv[1])
				if (k == "uin" || k == "wxuin") && uin == "" {
					uin = strings.TrimLeft(v, "o0")
				}
				if (k == "qm_keyst" || k == "qqmusic_key") && qmKeyst == "" {
					qmKeyst = v
				}
			}
		}
		if uin == "" || qmKeyst == "" {
			return store.PoolAccount{}, "", errors.New("请提供 QQ 音乐账号 UIN 与 qm_keyst（或包含两者的 Cookie）")
		}
		nick, av, vl, vlab, vexp, _ := r.accountPool.VerifyQQCredential(ctx, uin, qmKeyst)
		if nick == "" {
			nick = strings.TrimSpace(req.Nickname)
		}
		if nick == "" {
			nick = "QQ用户 " + uin
		}
		return r.st.UpsertPoolAccount(ctx, store.PoolAccount{
			Source: domain.SourceTX, AccountID: uin, Nickname: nick, AvatarURL: av,
			Credential: store.PlatformCredential{UIN: uin, QMKeyst: qmKeyst, Cookie: strings.TrimSpace(req.Cookie)},
			VIPLevel: vl, VIPLabel: vlab, VIPExpiresAt: vexp,
			LoginValid: true, PoolEnabled: addToPool, OwnerMemberID: ownerMemberID,
			LastCheckedAt: now, LastRefreshedAt: now,
		}, true)
	case domain.SourceKG:
		uid := strings.TrimSpace(req.AccountID)
		tok := strings.TrimSpace(req.Token)
		if (uid == "" || tok == "") && strings.TrimSpace(req.Cookie) != "" {
			for _, part := range strings.Split(req.Cookie, ";") {
				kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
				if len(kv) != 2 {
					continue
				}
				k := strings.ToLower(strings.TrimSpace(kv[0]))
				v := strings.TrimSpace(kv[1])
				if (k == "userid" || k == "kugou_userid") && uid == "" {
					uid = v
				}
				if (k == "t" || k == "token") && tok == "" {
					tok = v
				}
			}
		}
		if uid == "" || tok == "" {
			return store.PoolAccount{}, "", errors.New("请提供酷狗 userid 与 token（或包含两者的 Cookie）")
		}
		nick := strings.TrimSpace(req.Nickname)
		if nick == "" {
			nick = "酷狗用户 " + uid
		}
		return r.st.UpsertPoolAccount(ctx, store.PoolAccount{
			Source: domain.SourceKG, AccountID: uid, Nickname: nick,
			Credential: store.PlatformCredential{UserID: uid, Token: tok, Cookie: strings.TrimSpace(req.Cookie)},
			VIPLevel: 1, VIPLabel: "酷狗已绑定", LoginValid: true,
			PoolEnabled: addToPool, OwnerMemberID: ownerMemberID,
			LastCheckedAt: now, LastRefreshedAt: now,
		}, true)
	case domain.SourceMG:
		return r.LoginMigu(ctx, MiguLoginInput{
			Mode:   "cookie",
			Cookie: req.Cookie,
			Token:  req.Token,
			UserID: req.AccountID,
		}, addToPool, ownerMemberID)
	case domain.SourceQS:
		rawCred := strings.TrimSpace(req.Cookie)
		if rawCred == "" {
			rawCred = strings.TrimSpace(req.Token)
		}
		if rawCred == "" {
			return store.PoolAccount{}, "", errors.New("请提供汽水音乐 sessionid 或完整 Cookie")
		}
		profile, vErr := r.qsClient.VerifyAccount(ctx, rawCred)
		if vErr != nil {
			return store.PoolAccount{}, "", vErr
		}
		if strings.TrimSpace(req.Nickname) != "" && profile.Nickname == "" {
			profile.Nickname = strings.TrimSpace(req.Nickname)
		}
		return r.st.UpsertPoolAccount(ctx, store.PoolAccount{
			Source: domain.SourceQS, AccountID: profile.UserID, Nickname: profile.Nickname, AvatarURL: profile.AvatarURL,
			Credential: store.PlatformCredential{
				UserID: profile.UserID,
				Token:  profile.SessionID,
				Cookie: profile.Cookie,
			},
			VIPLevel: profile.VIPLevel, VIPLabel: profile.VIPLabel, LoginValid: true,
			PoolEnabled: addToPool, OwnerMemberID: ownerMemberID,
			LastCheckedAt: now, LastRefreshedAt: now,
		}, true)
	default:
		return store.PoolAccount{}, "", fmt.Errorf("不支持的平台: %s", req.Source)
	}
}

func (r *Registry) refreshExtraAccount(ctx context.Context, id int64) (store.PoolAccount, error) {
	acc, err := r.st.GetPoolAccountByID(ctx, id)
	if err != nil {
		return store.PoolAccount{}, err
	}
	switch acc.Source {
	case domain.SourceKG:
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		// Proactively renew Kugou token via /v5/login_by_token; fall back to VIP/playlist probe on non-auth errors.
		refreshed, authExpired, rErr := r.kgClient.RefreshTokenWithApp(ctx, acc.Credential.AppID, uid, acc.Credential.Token, acc.Credential.T1, acc.Credential.MID, acc.Credential.DFID, acc.Credential.Dev)
		if rErr == nil {
			changed := false
			if refreshed.Token != "" && refreshed.Token != acc.Credential.Token {
				acc.Credential.Token = refreshed.Token
				changed = true
			}
			if refreshed.T1 != "" && refreshed.T1 != acc.Credential.T1 {
				acc.Credential.T1 = refreshed.T1
				changed = true
			}
			if refreshed.MID != "" && refreshed.MID != acc.Credential.MID {
				acc.Credential.MID = refreshed.MID
				changed = true
			}
			if refreshed.DFID != "" && refreshed.DFID != "-" && refreshed.DFID != acc.Credential.DFID {
				acc.Credential.DFID = refreshed.DFID
				changed = true
			}
			if refreshed.Dev != "" && refreshed.Dev != acc.Credential.Dev {
				acc.Credential.Dev = refreshed.Dev
				changed = true
			}
			if changed {
				_ = r.st.UpdatePoolAccountCredential(ctx, acc.ID, acc.Credential)
			} else {
				_ = r.st.TouchPoolAccountRefreshed(ctx, acc.ID)
			}
			nick := refreshed.Nickname
			if nick == "" {
				nick = acc.Nickname
			}
			vl, vlab, vexp := refreshed.VIPLevel, refreshed.VIPLabel, acc.VIPExpiresAt
			if uv, uErr := r.kgClient.GetUnionVIPWithApp(ctx, acc.Credential.AppID, uid, acc.Credential.Token, acc.Credential.MID, acc.Credential.DFID); uErr == nil {
				if uv.Active || uv.ExpiresAt > 0 {
					vl, vlab, vexp = uv.Level, uv.Label, uv.ExpiresAt
				}
			}
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, nick, refreshed.AvatarURL, vl, vlab, vexp, true, "")
			return r.st.GetPoolAccountByID(ctx, id)
		}
		if !authExpired {
			// Fallback verification when login_by_token returned a non-fatal error.
			if nick, av, vl, vlab, valid, vErr := r.kgClient.VerifyAccountWithApp(ctx, acc.Credential.AppID, uid, acc.Credential.Token, acc.Credential.MID, acc.Credential.DFID); valid && vErr == nil {
				_ = r.st.TouchPoolAccountRefreshed(ctx, acc.ID)
				if acc.Nickname != "" && strings.HasPrefix(nick, "酷狗用户 ") {
					nick = acc.Nickname
				}
				vexp := acc.VIPExpiresAt
				if uv, uErr := r.kgClient.GetUnionVIPWithApp(ctx, acc.Credential.AppID, uid, acc.Credential.Token, acc.Credential.MID, acc.Credential.DFID); uErr == nil {
					if uv.Active || uv.ExpiresAt > 0 {
						vl, vlab, vexp = uv.Level, uv.Label, uv.ExpiresAt
					}
				}
				_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, nick, av, vl, vlab, vexp, true, "")
				return r.st.GetPoolAccountByID(ctx, id)
			} else if vErr != nil && !strings.Contains(vErr.Error(), "20010") && !strings.Contains(vErr.Error(), "失效") {
				_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", acc.VIPLevel, acc.VIPLabel, acc.VIPExpiresAt, acc.LoginValid, rErr.Error())
				return r.st.GetPoolAccountByID(ctx, id)
			}
		}
		errMsg := rErr.Error()
		_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", 0, "", 0, false, errMsg)
		if r.accountPool != nil {
			r.accountPool.NotifyAccountExpired(ctx, acc, errMsg)
		}
		return r.st.GetPoolAccountByID(ctx, id)

	case domain.SourceMG:
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		renewed, authExpired, mErr := r.mgClient.RenewSession(ctx, uid, acc.Credential.Cookie, acc.Credential.Token, acc.Credential.SessionID, acc.Credential.RefreshToken)
		if mErr == nil {
			changed := false
			if renewed.Token != "" && renewed.Token != acc.Credential.Token {
				acc.Credential.Token = renewed.Token
				changed = true
			}
			if renewed.Cookie != "" && renewed.Cookie != acc.Credential.Cookie {
				acc.Credential.Cookie = renewed.Cookie
				changed = true
			}
			if renewed.USessionID != "" && renewed.USessionID != acc.Credential.SessionID {
				acc.Credential.SessionID = renewed.USessionID
				changed = true
			}
			if renewed.PassportCookie != "" && renewed.PassportCookie != acc.Credential.RefreshToken {
				acc.Credential.RefreshToken = renewed.PassportCookie
				changed = true
			}
			if changed {
				_ = r.st.UpdatePoolAccountCredential(ctx, acc.ID, acc.Credential)
			} else {
				_ = r.st.TouchPoolAccountRefreshed(ctx, acc.ID)
			}
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, renewed.Nickname, renewed.AvatarURL, renewed.VIPLevel, renewed.VIPLabel, acc.VIPExpiresAt, true, "")
			return r.st.GetPoolAccountByID(ctx, id)
		}
		if authExpired {
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", 0, "", 0, false, mErr.Error())
			if r.accountPool != nil {
				r.accountPool.NotifyAccountExpired(ctx, acc, mErr.Error())
			}
		} else {
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", acc.VIPLevel, acc.VIPLabel, acc.VIPExpiresAt, acc.LoginValid, mErr.Error())
		}
		return r.st.GetPoolAccountByID(ctx, id)

	case domain.SourceKW:
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		st, newSID, newKWTok, newCK, authExpired, vErr := r.kwClient.KeepAliveAndRefresh(ctx, uid, acc.Credential.WebSID, acc.Credential.KWToken, acc.Credential.Cookie, acc.Nickname)
		if vErr == nil && st.Valid {
			changed := false
			if newSID != "" && newSID != acc.Credential.WebSID {
				acc.Credential.WebSID = newSID
				changed = true
			}
			if newKWTok != "" && newKWTok != acc.Credential.KWToken {
				acc.Credential.KWToken = newKWTok
				changed = true
			}
			if newCK != "" && newCK != acc.Credential.Cookie {
				acc.Credential.Cookie = newCK
				changed = true
			}
			if changed {
				_ = r.st.UpdatePoolAccountCredential(ctx, acc.ID, acc.Credential)
			} else {
				_ = r.st.TouchPoolAccountRefreshed(ctx, acc.ID)
			}
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, st.Nickname, acc.AvatarURL, st.VIPLevel, st.VIPLabel, st.VIPExpiresAt, true, "")
			return r.st.GetPoolAccountByID(ctx, id)
		}
		errMsg := "酷我登录态已失效"
		if vErr != nil {
			errMsg = vErr.Error()
		}
		if authExpired {
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", 0, "", 0, false, errMsg)
			if r.accountPool != nil {
				r.accountPool.NotifyAccountExpired(ctx, acc, errMsg)
			}
		} else {
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", acc.VIPLevel, acc.VIPLabel, acc.VIPExpiresAt, acc.LoginValid, errMsg)
		}
		return r.st.GetPoolAccountByID(ctx, id)

	case domain.SourceQS:
		rawCred := acc.Credential.Cookie
		if strings.TrimSpace(rawCred) == "" {
			rawCred = acc.Credential.Token
		}
		profile, authExpired, vErr := r.qsClient.RefreshSession(ctx, rawCred)
		if vErr == nil {
			changed := false
			if profile.Cookie != "" && profile.Cookie != acc.Credential.Cookie {
				acc.Credential.Cookie = profile.Cookie
				changed = true
			}
			if profile.SessionID != "" && profile.SessionID != acc.Credential.Token {
				acc.Credential.Token = profile.SessionID
				changed = true
			}
			if changed {
				_ = r.st.UpdatePoolAccountCredential(ctx, acc.ID, acc.Credential)
			} else {
				_ = r.st.TouchPoolAccountRefreshed(ctx, acc.ID)
			}
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, profile.Nickname, profile.AvatarURL, profile.VIPLevel, profile.VIPLabel, acc.VIPExpiresAt, true, "")
			return r.st.GetPoolAccountByID(ctx, id)
		}
		if authExpired {
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", 0, "", 0, false, vErr.Error())
			if r.accountPool != nil {
				r.accountPool.NotifyAccountExpired(ctx, acc, vErr.Error())
			}
		} else {
			_ = r.st.UpdatePoolAccountStatus(ctx, acc.ID, "", "", acc.VIPLevel, acc.VIPLabel, acc.VIPExpiresAt, acc.LoginValid, vErr.Error())
		}
		return r.st.GetPoolAccountByID(ctx, id)
	default:
		return acc, nil
	}
}

func (r *Registry) RefreshAccount(ctx context.Context, id int64) (store.PoolAccount, error) {
	acc, err := r.st.GetPoolAccountByID(ctx, id)
	if err != nil {
		return store.PoolAccount{}, err
	}
	if acc.Source == domain.SourceTX || acc.Source == domain.SourceWY {
		return r.accountPool.RefreshAccount(ctx, id)
	}
	return r.refreshExtraAccount(ctx, id)
}

func (r *Registry) CheckAllAccounts(ctx context.Context) {
	accounts, err := r.st.ListPoolAccounts(ctx, "")
	if err != nil {
		return
	}
	for _, acc := range accounts {
		if ctx.Err() != nil {
			return
		}
		_, _ = r.RefreshAccount(ctx, acc.ID)
	}
}

// GetUserRemotePlaylists lists personal playlists for an authenticated account on any of the 5 platforms.
func (r *Registry) GetUserRemotePlaylists(ctx context.Context, acc store.PoolAccount) ([]accountpool.RemotePlaylist, error) {
	switch acc.Source {
	case domain.SourceTX, domain.SourceWY:
		return r.accountPool.GetUserRemotePlaylists(ctx, acc)
	case domain.SourceKG:
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		pls, err := r.kgClient.GetUserPlaylistsWithApp(ctx, acc.Credential.AppID, uid, acc.Credential.Token)
		if err != nil {
			return nil, err
		}
		out := make([]accountpool.RemotePlaylist, 0, len(pls))
		for _, pl := range pls {
			out = append(out, accountpool.RemotePlaylist{
				Source: domain.SourceKG, ID: pl.ID, Name: pl.Name,
				CoverURL: pl.CoverURL, SongCount: pl.SongCount, SongIDs: []int64{},
			})
		}
		return out, nil
	case domain.SourceMG:
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		pls, err := r.mgClient.GetUserPlaylists(ctx, uid, acc.Credential.Cookie, acc.Credential.Token)
		if err != nil {
			return nil, err
		}
		out := make([]accountpool.RemotePlaylist, 0, len(pls))
		for _, pl := range pls {
			out = append(out, accountpool.RemotePlaylist{
				Source: domain.SourceMG, ID: pl.ID, Name: pl.Name,
				CoverURL: pl.CoverURL, SongCount: pl.SongCount, SongIDs: []int64{},
			})
		}
		return out, nil
	case domain.SourceKW:
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		pls, err := r.kwClient.GetUserPlaylists(ctx, uid, acc.Credential.WebSID)
		if err != nil {
			return nil, err
		}
		out := make([]accountpool.RemotePlaylist, 0, len(pls))
		for _, pl := range pls {
			out = append(out, accountpool.RemotePlaylist{
				Source: domain.SourceKW, ID: pl.ID, Name: pl.Name,
				CoverURL: pl.CoverURL, SongCount: pl.SongCount, SongIDs: []int64{},
			})
		}
		return out, nil
	case domain.SourceQS:
		rawCred := acc.Credential.Cookie
		if strings.TrimSpace(rawCred) == "" {
			rawCred = acc.Credential.Token
		}
		var xHelios, xMedusa string
		if r.st != nil {
			if cfg, cErr := r.st.GetSettings(ctx); cErr == nil {
				xHelios = cfg.QishuiXHelios
				xMedusa = cfg.QishuiXMedusa
			}
		}
		pls, err := r.qsClient.GetUserPlaylistsWithHeaders(ctx, rawCred, xHelios, xMedusa)
		if err != nil {
			return nil, err
		}
		out := make([]accountpool.RemotePlaylist, 0, len(pls))
		for _, pl := range pls {
			out = append(out, accountpool.RemotePlaylist{
				Source: domain.SourceQS, ID: pl.ID, Name: pl.Name,
				CoverURL: pl.CoverURL, SongCount: pl.SongCount, SongIDs: []int64{},
			})
		}
		return out, nil
	default:
		return nil, fmt.Errorf("暂不支持 %s 歌单读取", acc.Source)
	}
}

// GetRemotePlaylistTracks fetches the tracks inside one remote playlist for an authenticated user account.
func (r *Registry) GetRemotePlaylistTracks(ctx context.Context, acc store.PoolAccount, playlistID string) ([]domain.Track, error) {
	playlistID = strings.TrimSpace(playlistID)
	if playlistID == "" {
		return nil, errors.New("歌单 ID 不能为空")
	}
	switch acc.Source {
	case domain.SourceKG:
		uid := acc.Credential.UserID
		if uid == "" {
			uid = acc.AccountID
		}
		return r.kgClient.GetPlaylistTracks(ctx, playlistID, uid, acc.Credential.Token)
	case domain.SourceKW:
		pl, err := r.kwClient.GetPublicPlaylist(ctx, playlistID)
		if err != nil {
			return nil, err
		}
		return pl.Tracks, nil
	case domain.SourceMG:
		pl, err := r.mgClient.GetPublicPlaylist(ctx, playlistID)
		if err != nil {
			return nil, err
		}
		return pl.Tracks, nil
	case domain.SourceQS:
		rawCred := acc.Credential.Cookie
		if strings.TrimSpace(rawCred) == "" {
			rawCred = acc.Credential.Token
		}
		pl, err := r.qsClient.GetPlaylistDetail(ctx, playlistID, rawCred)
		if err != nil {
			return nil, err
		}
		return pl.Tracks, nil
	case domain.SourceTX, domain.SourceWY:
		_, tracks, err := r.accountPool.GetPublicPlaylist(ctx, acc.Source, playlistID)
		return tracks, err
	default:
		return nil, fmt.Errorf("暂不支持 %s 歌单详情解析", acc.Source)
	}
}

var (
	wyLinkIDRe = regexp.MustCompile(`(?:playlist\?id=|playlist/|id=)(\d{4,})`)
	txLinkIDRe = regexp.MustCompile(`(?:playlist/|id=|disstid=)(\d{5,})`)
)

// ImportPlaylistByLink auto-detects or uses sourceHint to import any public playlist URL, numeric ID, or Kugou code across all 6 platforms.
func (r *Registry) ImportPlaylistByLink(ctx context.Context, sourceHint, rawInput string) (source, name string, tracks []domain.Track, err error) {
	input := strings.TrimSpace(rawInput)
	if input == "" {
		return "", "", nil, errors.New("请粘贴歌单链接、歌单 ID 或酷狗码")
	}
	lower := strings.ToLower(input)
	norm := domain.NormalizeSource(sourceHint)
	// Auto-detect platform from well-known share domains & ID prefixes.
	switch {
	case strings.Contains(lower, "qishui.douyin.com") || strings.Contains(lower, "music.douyin.com") || strings.Contains(lower, "qishui.com"):
		norm = domain.SourceQS
	case strings.Contains(lower, "kuwo.cn"):
		norm = domain.SourceKW
	case strings.Contains(lower, "kugou.com") || strings.Contains(lower, "collection_") || strings.Contains(lower, "gcid_") || strings.Contains(input, "酷狗"):
		norm = domain.SourceKG
	case strings.Contains(lower, "migu.cn"):
		norm = domain.SourceMG
	case strings.Contains(lower, "163.com") || strings.Contains(lower, "163cn.tv"):
		norm = domain.SourceWY
	case strings.Contains(lower, "y.qq.com") || strings.Contains(lower, "qq.com"):
		norm = domain.SourceTX
	}
	if !domain.IsValidSource(norm) {
		// If user pasted a bare numeric Kugou code (e.g. 40532997) under auto-detect, try Kugou command API strictly.
		if pl, kErr := r.kgClient.ImportByKugouCode(ctx, input); kErr == nil && len(pl.Tracks) > 0 {
			return domain.SourceKG, pl.Name, pl.Tracks, nil
		}
		return "", "", nil, errors.New("无法自动识别链接所属平台，请先选择目标平台（QQ / 网易云 / 酷我 / 酷狗 / 咪咕 / 汽水）")
	}

	switch norm {
	case domain.SourceQS:
		pl, pErr := r.qsClient.ResolveShareLink(ctx, input)
		if pErr != nil {
			return norm, "", nil, pErr
		}
		return norm, pl.Name, pl.Tracks, nil
	case domain.SourceKW:
		pl, pErr := r.kwClient.GetPublicPlaylist(ctx, input)
		if pErr != nil {
			return norm, "", nil, pErr
		}
		return norm, pl.Name, pl.Tracks, nil
	case domain.SourceKG:
		pl, pErr := r.kgClient.ImportPublicPlaylist(ctx, input)
		if pErr != nil {
			return norm, "", nil, pErr
		}
		return norm, pl.Name, pl.Tracks, nil
	case domain.SourceMG:
		pl, pErr := r.mgClient.GetPublicPlaylist(ctx, input)
		if pErr != nil {
			return norm, "", nil, pErr
		}
		return norm, pl.Name, pl.Tracks, nil
	case domain.SourceWY:
		pid := input
		if m := wyLinkIDRe.FindStringSubmatch(input); len(m) == 2 {
			pid = m[1]
		}
		title, trs, pErr := r.accountPool.GetPublicPlaylist(ctx, domain.SourceWY, pid)
		return norm, title, trs, pErr
	case domain.SourceTX:
		pid := input
		if m := txLinkIDRe.FindStringSubmatch(input); len(m) == 2 {
			pid = m[1]
		}
		title, trs, pErr := r.accountPool.GetPublicPlaylist(ctx, domain.SourceTX, pid)
		return norm, title, trs, pErr
	default:
		return norm, "", nil, errors.New("不支持的平台")
	}
}

// =============================================================================
// Playback Providers, Search, Lyrics, MV & Discovery
// =============================================================================

// PlaybackProviders returns all currently enabled playback providers across all 6 platforms & Tiers 1-4.
// Exact execution priority is governed by settings.ProviderOrder (default zero_js_first:
// lxserver -> http_template -> account_pool (6-platform VIP-first pool) -> lx_sandbox).
func (r *Registry) PlaybackProviders(ctx context.Context) []provider.PlaybackProvider {
	var out []provider.PlaybackProvider
	if r.accountPool != nil {
		out = append(out, r.accountPool)
	}
	if r.kwPool != nil {
		out = append(out, r.kwPool)
	}
	if r.kgPool != nil {
		out = append(out, r.kgPool)
	}
	if r.mgPool != nil {
		out = append(out, r.mgPool)
	}
	if r.qsPool != nil {
		out = append(out, r.qsPool)
	} else if r.qsClient != nil {
		out = append(out, r.qsClient)
	}
	if nodes, err := r.st.ListSourceNodes(ctx, true); err == nil {
		for _, n := range nodes {
			switch n.Kind {
			case store.SourceKindHTTPTemplate:
				out = append(out, httptemplate.New(n, r.netPool))
			case store.SourceKindLXServerREST, store.SourceKindLXServerSubsonic:
				cli := lxserver.New(n, r.netPool)
				if cli.AllowsPlayback() {
					out = append(out, cli)
				}
			}
		}
	}
	if r.lxSandbox != nil {
		out = append(out, r.lxSandbox.ActiveProviders(ctx)...)
	}
	return out
}

func (r *Registry) lxMetadataClients(ctx context.Context, source string) []*lxserver.Client {
	if r.st == nil {
		return nil
	}
	nodes, err := r.st.ListSourceNodes(ctx, true)
	if err != nil {
		return nil
	}
	var out []*lxserver.Client
	for _, n := range nodes {
		if n.Kind != store.SourceKindLXServerREST && n.Kind != store.SourceKindLXServerSubsonic {
			continue
		}
		cli := lxserver.New(n, r.netPool)
		if cli.AllowsMetadata() && (source == "" || cli.SupportsSource(source)) {
			out = append(out, cli)
		}
	}
	return out
}

// SearchPlatform searches a single platform natively (pure Go zero-JS across all 5 platforms,
// falling back to external lxserver nodes if configured) and automatically expands Simplified/Traditional variants.
func (r *Registry) SearchPlatform(ctx context.Context, source, query string, page, pageSize int) (domain.SearchResult, error) {
	norm := domain.NormalizeSource(source)
	variants := domain.BuildQueryVariants(query)
	if len(variants) == 0 {
		return domain.SearchResult{}, errors.New("search query must not be empty")
	}

	searchOnce := func(q string) (domain.SearchResult, error) {
		if r.accountPool != nil && r.accountPool.SupportsSource(norm) {
			if sr, err := r.accountPool.Search(ctx, norm, q, page, pageSize); err == nil {
				return sr, nil
			}
		}
		switch norm {
		case domain.SourceKW:
			if r.kwClient != nil {
				if sr, err := r.kwClient.Search(ctx, q, page, pageSize); err == nil && len(sr.Items) > 0 {
					return sr, nil
				}
			}
		case domain.SourceKG:
			if r.kgClient != nil {
				if sr, err := r.kgClient.Search(ctx, q, page, pageSize); err == nil && len(sr.Items) > 0 {
					return sr, nil
				}
			}
		case domain.SourceMG:
			if r.mgClient != nil {
				if sr, err := r.mgClient.Search(ctx, q, page, pageSize); err == nil && len(sr.Items) > 0 {
					return sr, nil
				}
			}
		case domain.SourceQS:
			if r.qsClient != nil {
				var cookie, xHelios, xMedusa string
				if r.st != nil {
					if cfg, err := r.st.GetSettings(ctx); err == nil {
						xHelios = cfg.QishuiXHelios
						xMedusa = cfg.QishuiXMedusa
					}
					if acc, ok, err := r.st.SelectBestPoolAccount(ctx, domain.SourceQS); err == nil && ok {
						cookie = acc.Credential.Cookie
						if strings.TrimSpace(cookie) == "" {
							cookie = acc.Credential.Token
						}
					}
				}
				if sr, err := r.qsClient.Search(ctx, q, page, pageSize, cookie, xHelios, xMedusa); err == nil {
					return sr, nil
				}
			}
		}
		for _, lx := range r.lxMetadataClients(ctx, norm) {
			if sr, err := lx.Search(ctx, norm, q, page, pageSize); err == nil {
				return sr, nil
			}
		}
		if r.accountPool != nil && r.accountPool.SupportsSource(norm) {
			return r.accountPool.Search(ctx, norm, q, page, pageSize)
		}
		return domain.SearchResult{}, errors.New("当前平台暂无可用的元数据搜索源，请检查网络或配置 lxserver 元数据节点")
	}

	primary, err := searchOnce(variants[0])
	if err != nil {
		if len(variants) > 1 {
			return searchOnce(variants[1])
		}
		return domain.SearchResult{}, err
	}
	if page == 1 && len(variants) > 1 && len(primary.Items) < 5 {
		if alt, altErr := searchOnce(variants[1]); altErr == nil && len(alt.Items) > 0 {
			seen := map[string]bool{}
			for _, it := range primary.Items {
				seen[it.MediaKey()] = true
			}
			for _, it := range alt.Items {
				if !seen[it.MediaKey()] {
					seen[it.MediaKey()] = true
					primary.Items = append(primary.Items, it)
				}
			}
			if len(primary.Items) > primary.Total {
				primary.Total = len(primary.Items)
			}
		}
	}
	return primary, nil
}

// SearchAll fans out across all 5 platforms concurrently and interleaves results round-robin.
func (r *Registry) SearchAll(ctx context.Context, query string, page, pageSize int) (domain.SearchResult, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = 20
	}
	perSource := 10
	type res struct {
		src   string
		items []domain.Track
	}
	ch := make(chan res, len(domain.AllSources))
	var wg sync.WaitGroup
	for _, src := range domain.AllSources {
		wg.Add(1)
		go func(s string) {
			defer wg.Done()
			if sr, err := r.SearchPlatform(ctx, s, query, page, perSource); err == nil && len(sr.Items) > 0 {
				ch <- res{src: s, items: sr.Items}
			}
		}(src)
	}
	wg.Wait()
	close(ch)

	buckets := map[string][]domain.Track{}
	for item := range ch {
		buckets[item.src] = item.items
	}
	var merged []domain.Track
	seen := map[string]bool{}
	for idx := 0; len(merged) < pageSize; idx++ {
		progressed := false
		for _, src := range domain.AllSources {
			arr := buckets[src]
			if idx < len(arr) {
				progressed = true
				k := arr[idx].MediaKey()
				if !seen[k] {
					seen[k] = true
					merged = append(merged, arr[idx])
					if len(merged) >= pageSize {
						break
					}
				}
			}
		}
		if !progressed {
			break
		}
	}
	return domain.SearchResult{
		Source:   "all",
		Query:    query,
		Page:     page,
		PageSize: pageSize,
		Total:    len(merged),
		HasMore:  len(merged) >= pageSize,
		Items:    merged,
	}, nil
}

func (r *Registry) GetTracks(ctx context.Context, source string, ids []string) ([]domain.Track, error) {
	norm := domain.NormalizeSource(source)
	if r.accountPool != nil && r.accountPool.SupportsSource(norm) {
		return r.accountPool.GetTracks(ctx, norm, ids)
	}
	return []domain.Track{}, nil
}

func firstNonEmptyLyricStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func hasLyricPayload(lyr domain.Lyrics) bool {
	return strings.TrimSpace(lyr.Lyric) != "" || strings.TrimSpace(lyr.WordByWord) != ""
}

func finalizeLyricsMeta(lyr domain.Lyrics, track domain.Track) domain.Lyrics {
	if strings.TrimSpace(lyr.Source) == "" {
		lyr.Source = track.Source
	}
	if strings.TrimSpace(lyr.TrackID) == "" {
		lyr.TrackID = track.ID
	}
	if strings.TrimSpace(lyr.Title) == "" {
		lyr.Title = track.Name
	}
	if strings.TrimSpace(lyr.Artist) == "" {
		lyr.Artist = track.EffectiveArtist()
	}
	if strings.TrimSpace(lyr.Lyric) == "" && strings.TrimSpace(lyr.WordByWord) != "" {
		if plain := domain.ExtractPlainLRCFromWordByWord(lyr.WordByWord); plain != "" {
			lyr.Lyric = plain
		}
	}
	if len(lyr.Lines) == 0 && hasLyricPayload(lyr) {
		lyr.Lines = domain.ParseStructuredLyrics(lyr.Lyric, lyr.Translation, lyr.Romanization, lyr.WordByWord)
	}
	return lyr
}

func (r *Registry) fetchNativeLyricsForSource(ctx context.Context, track domain.Track) (domain.Lyrics, bool) {
	switch track.Source {
	case domain.SourceTX, domain.SourceWY:
		if r.accountPool != nil && r.accountPool.SupportsSource(track.Source) {
			if lyr, err := r.accountPool.GetLyrics(ctx, track); err == nil && hasLyricPayload(lyr) {
				return finalizeLyricsMeta(lyr, track), true
			}
		}
	case domain.SourceKW:
		if r.kwClient != nil {
			rid := firstNonEmptyLyricStr(track.ID, track.Mid)
			if lyr, err := r.kwClient.GetLyrics(ctx, rid); err == nil && hasLyricPayload(lyr) {
				return finalizeLyricsMeta(lyr, track), true
			}
		}
	case domain.SourceKG:
		if r.kgClient != nil {
			if lyr, err := r.kgClient.GetLyrics(ctx, track); err == nil && hasLyricPayload(lyr) {
				return finalizeLyricsMeta(lyr, track), true
			}
		}
	case domain.SourceMG:
		if r.mgClient != nil {
			if lyr, err := r.mgClient.GetLyrics(ctx, track); err == nil && hasLyricPayload(lyr) {
				return finalizeLyricsMeta(lyr, track), true
			}
		}
	case domain.SourceQS:
		if r.qsClient != nil {
			var qsCookie string
			if r.st != nil {
				if acc, ok, err := r.st.SelectBestPoolAccount(ctx, domain.SourceQS); err == nil && ok {
					qsCookie = firstNonEmptyLyricStr(acc.Credential.Cookie, acc.Credential.Token)
				}
			}
			tid := firstNonEmptyLyricStr(track.ID, track.Mid)
			if lyr, err := r.qsClient.GetLyricsWithCookie(ctx, tid, qsCookie); err == nil && hasLyricPayload(lyr) {
				return finalizeLyricsMeta(lyr, track), true
			}
		}
	}
	return domain.Lyrics{}, false
}

// GetLyrics resolves lyrics natively (zero-JS) across all 6 platforms (tx, wy, kw, kg, mg, qs),
// falls back to configured lxserver metadata nodes, and finally attempts a bounded cross-platform
// match when track title metadata is available.
func (r *Registry) GetLyrics(ctx context.Context, track domain.Track) (domain.Lyrics, error) {
	track.EnsureNormalized()
	if lyr, ok := r.fetchNativeLyricsForSource(ctx, track); ok {
		return lyr, nil
	}
	for _, lx := range r.lxMetadataClients(ctx, track.Source) {
		if lyr, err := lx.GetLyrics(ctx, track); err == nil && hasLyricPayload(lyr) {
			return finalizeLyricsMeta(lyr, track), nil
		}
	}
	// Cross-platform zero-JS fallback when native platform has no lyric and track title is known.
	if strings.TrimSpace(track.Name) != "" {
		fbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if track.Source != domain.SourceKG && r.kgClient != nil {
			kwTrack := domain.Track{
				Source:          domain.SourceKG,
				Name:            track.Name,
				Artists:         track.Artists,
				ArtistText:      track.ArtistText,
				DurationSeconds: track.DurationSeconds,
			}
			if lyr, err := r.kgClient.GetLyrics(fbCtx, kwTrack); err == nil && hasLyricPayload(lyr) {
				lyr.Source = track.Source
				lyr.TrackID = track.ID
				lyr.SongMid = track.Mid
				return finalizeLyricsMeta(lyr, track), nil
			}
		}
		query := strings.TrimSpace(track.Name)
		if artist := strings.TrimSpace(track.EffectiveArtist()); artist != "" {
			query = query + " " + artist
		}
		for _, altSrc := range []string{domain.SourceWY, domain.SourceKW, domain.SourceTX} {
			if altSrc == track.Source {
				continue
			}
			sr, err := r.SearchPlatform(fbCtx, altSrc, query, 1, 5)
			if err != nil || len(sr.Items) == 0 {
				continue
			}
			var best domain.Track
			bestScore := 0
			for _, cand := range sr.Items {
				if sc := domain.ScoreSongMatch(track, cand); sc > bestScore {
					bestScore = sc
					best = cand
				}
			}
			if bestScore >= 75 {
				if lyr, ok := r.fetchNativeLyricsForSource(fbCtx, best); ok {
					lyr.Source = track.Source
					lyr.TrackID = track.ID
					lyr.SongMid = track.Mid
					return finalizeLyricsMeta(lyr, track), nil
				}
			}
		}
	}
	return domain.Lyrics{Source: track.Source, TrackID: track.ID, Title: track.Name, Artist: track.EffectiveArtist()}, nil
}

func (r *Registry) GetMV(ctx context.Context, source, trackID, vid string) (domain.MVInfo, error) {
	norm := domain.NormalizeSource(source)
	if r.accountPool != nil && r.accountPool.SupportsSource(norm) {
		return r.accountPool.GetMV(ctx, norm, trackID, vid)
	}
	return domain.MVInfo{Source: norm, TrackID: trackID, VID: vid, Available: false, Reason: "该平台暂不支持 MV"}, nil
}

func (r *Registry) GetHotSearch(ctx context.Context, source string) ([]string, error) {
	norm := domain.NormalizeSource(source)
	if norm == "" || norm == "all" {
		norm = domain.SourceTX
	}
	for _, lx := range r.lxMetadataClients(ctx, norm) {
		if list, err := lx.GetHotSearch(ctx, norm); err == nil && len(list) > 0 {
			return list, nil
		}
	}
	if r.accountPool != nil && norm == domain.SourceTX {
		if list, err := r.accountPool.GetQQHotKeys(ctx); err == nil && len(list) > 0 {
			return list, nil
		}
	}
	return []string{"周杰伦", "陈奕迅", "林俊杰", "邓紫棋", "薛之谦", "黄霄云", "毛不易", "告五人"}, nil
}

func (r *Registry) GetTipSearch(ctx context.Context, source, keyword string) ([]string, error) {
	norm := domain.NormalizeSource(source)
	if norm == "" || norm == "all" {
		norm = domain.SourceTX
	}
	for _, lx := range r.lxMetadataClients(ctx, norm) {
		if list, err := lx.GetTipSearch(ctx, norm, keyword); err == nil {
			return list, nil
		}
	}
	return []string{}, nil
}

func (r *Registry) GetLeaderboards(ctx context.Context, source string) ([]domain.Leaderboard, error) {
	raw := strings.ToLower(strings.TrimSpace(source))
	if raw == "" || raw == "all" {
		return r.nativeLeaderboards(ctx, "all"), nil
	}
	norm := domain.NormalizeSource(raw)
	if list := r.nativeLeaderboards(ctx, norm); len(list) > 0 {
		return list, nil
	}
	for _, lx := range r.lxMetadataClients(ctx, norm) {
		if list, err := lx.GetLeaderboards(ctx, norm); err == nil && len(list) > 0 {
			return list, nil
		}
	}
	return []domain.Leaderboard{}, nil
}

func (r *Registry) GetLeaderboardTracks(ctx context.Context, source, bangID string, page int) (domain.SearchResult, error) {
	norm := domain.NormalizeSource(source)
	if sr, err := r.nativeLeaderboardTracks(ctx, norm, bangID, page); err == nil && len(sr.Items) > 0 {
		return sr, nil
	}
	for _, lx := range r.lxMetadataClients(ctx, norm) {
		if sr, err := lx.GetLeaderboardTracks(ctx, norm, bangID, page); err == nil && len(sr.Items) > 0 {
			return sr, nil
		}
	}
	return r.nativeLeaderboardTracks(ctx, norm, bangID, page)
}

func (r *Registry) GetSongLists(ctx context.Context, source, tagID, sortID string, page int) ([]domain.SongListSummary, error) {
	raw := strings.ToLower(strings.TrimSpace(source))
	if raw == "" || raw == "all" {
		return r.nativeSongLists(ctx, "all", tagID, page), nil
	}
	norm := domain.NormalizeSource(raw)
	if list := r.nativeSongLists(ctx, norm, tagID, page); len(list) > 0 {
		return list, nil
	}
	for _, lx := range r.lxMetadataClients(ctx, norm) {
		if list, err := lx.GetSongLists(ctx, norm, tagID, sortID, page); err == nil && len(list) > 0 {
			return list, nil
		}
	}
	return []domain.SongListSummary{}, nil
}

func (r *Registry) GetSongListDetail(ctx context.Context, source, listID string, page int) (domain.SongListDetail, error) {
	norm := domain.NormalizeSource(source)
	for _, lx := range r.lxMetadataClients(ctx, norm) {
		if detail, err := lx.GetSongListDetail(ctx, norm, listID, page); err == nil && len(detail.Tracks) > 0 {
			return detail, nil
		}
	}
	return r.nativeSongListDetail(ctx, norm, listID, page)
}
