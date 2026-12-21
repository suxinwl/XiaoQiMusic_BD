package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/httptemplate"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/kuwo"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/lxsandbox"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/lxserver"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/migu"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/registry"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

// registerAdmin mounts all GoSuxin-host-protected management routes under /admin/xiaoqimusic/*.
// Host middleware already verified login and RBAC via sx.VerifyAdminRequest.
func (a *API) registerAdmin(admin *RouterGroup) {
	admin.Use(func(c *gin.Context) {
		if c.GetInt64("uid") <= 0 && c.Request.Context().Value("uid") == nil {
			writeAdminErr(wrapGin(c), http.StatusUnauthorized, "未获取到宿主管理员身份，请重新登录 GoSuxin 后台")
			c.Abort()
			return
		}
		c.Next()
	})

	// Dashboard Overview
	admin.GET("/overview", a.adminOverview)

	// Settings & Proxy Test
	admin.GET("/settings", a.adminGetSettings)
	admin.PUT("/settings", a.adminSaveSettings)
	admin.POST("/settings/test-proxy", a.adminTestProxy)

	// Tier 1: Six-Platform Account Pool, QR Login (tx/wy/kg/qs) & SMS/Password/Cookie Login (kw/mg/kg/wy)
	admin.GET("/accounts", a.adminListAccounts)
	admin.POST("/accounts", a.adminUpsertAccount)
	admin.PATCH("/accounts/:id/credential", a.adminUpdateCredential)
	admin.PATCH("/accounts/:id/pool", a.adminToggleAccountPool)
	admin.POST("/accounts/:id/refresh", a.adminRefreshAccount)
	admin.POST("/accounts/:id/share-vip", a.adminShareAccountVIP)
	admin.POST("/accounts/:id/kugou-daily-vip", a.adminClaimKugouDailyVIP)
	admin.POST("/accounts/check-all", a.adminCheckAllAccounts)
	admin.DELETE("/accounts/:id", a.adminDeleteAccount)
	admin.POST("/qr-sessions", a.adminStartQR)
	admin.GET("/qr-sessions/:id/image", a.adminQRImage)
	admin.GET("/qr-sessions/:id", a.adminPollQR)
	admin.DELETE("/qr-sessions/:id", a.adminCancelQR)
	admin.GET("/login/kuwo/captcha", a.adminKuwoCaptcha)
	admin.POST("/login/kuwo/sms", a.adminKuwoSMS)
	admin.POST("/login/kuwo/submit", a.adminKuwoSubmit)
	admin.GET("/login/migu/captcha", a.adminMiguCaptcha)
	admin.POST("/login/migu/sms", a.adminMiguSMS)
	admin.POST("/login/migu/submit", a.adminMiguSubmit)
	admin.POST("/login/kugou/sms", a.adminKugouSMS)
	admin.POST("/login/kugou/submit", a.adminKugouSubmit)
	admin.POST("/login/netease/sms", a.adminNetEaseSMS)
	admin.POST("/login/netease/submit", a.adminNetEaseSubmit)

	// Multi-Platform VIP Experience Card Pool (QQ tx + NetEase wy), Auto-Issue & Account Rotation Relay
	admin.GET("/qq-experience-cards", a.adminListQQExperienceCards)
	admin.POST("/qq-experience-cards", a.adminAddQQExperienceCards)
	admin.POST("/qq-experience-cards/:id/check", a.adminCheckQQExperienceCard)
	admin.PATCH("/qq-experience-cards/:id", a.adminUpdateQQExperienceCard)
	admin.DELETE("/qq-experience-cards/:id", a.adminDeleteQQExperienceCard)
	admin.POST("/qq-experience-cards/claim", a.adminClaimQQExperienceCard)
	admin.POST("/qq-experience-cards/relay", a.adminRelayQQExperienceCards)
	admin.POST("/qq-experience-cards/auto-issue", a.adminAutoIssueExperienceCards)

	// Tier 2 (Zero-JS HTTP Templates) & Tier 4 (External Isolated lxserver Nodes)
	admin.GET("/sources", a.adminListSources)
	admin.POST("/sources", a.adminSaveSource)
	admin.PUT("/sources/:id", a.adminSaveSource)
	admin.DELETE("/sources/:id", a.adminDeleteSource)
	admin.POST("/sources/reorder", a.adminReorderSources)
	admin.POST("/sources/:id/test", a.adminTestSource)
	admin.GET("/sources/remote-sync/config", a.adminGetZeroJSSyncConfig)
	admin.PUT("/sources/remote-sync/config", a.adminSaveZeroJSSyncConfig)
	admin.POST("/sources/remote-sync/pull", a.adminPullZeroJSSources)
	admin.GET("/sources/export-zerojs", a.adminExportZeroJSSources)

	// Tier 3: Audited Pure-Go goja LX Scripts (Opt-In, Zero-Node)
	admin.GET("/lx-scripts", a.adminListLXScripts)
	admin.POST("/lx-scripts/audit", a.adminAuditLXScript)
	admin.POST("/lx-scripts/import", a.adminImportLXScript)
	admin.PUT("/lx-scripts/:id", a.adminUpdateLXScript)
	admin.DELETE("/lx-scripts/:id", a.adminDeleteLXScript)

	// Diagnostic Playground: Test live playback resolution cascade & inspect attempts
	admin.POST("/diagnostic/resolve", a.adminDiagnosticResolve)

	// Members (GoSuxin suxin_member listeners)
	admin.GET("/members", a.adminListMembers)
	admin.POST("/members", a.adminCreateMember)
	admin.PATCH("/members/:id/status", a.adminSetMemberStatus)

	// XiaoQiMusic Flutter Client Releases
	admin.GET("/app-releases", a.adminListReleases)
	admin.POST("/app-releases", a.adminCreateRelease)
	admin.DELETE("/app-releases/:id", a.adminDeleteRelease)

	// Cache & Telemetry
	admin.GET("/cache/stats", a.adminCacheStats)
	admin.POST("/cache/clear", a.adminCacheClear)
	admin.GET("/resolve-logs", a.adminResolveLogs)
}

func (a *API) adminOverview(r *Request) {
	ctx := r.Context()
	cfg, _ := a.st.GetSettings(ctx)
	accounts, _ := a.st.ListPoolAccounts(ctx, "")
	sources, _ := a.st.ListSourceNodes(ctx, false)
	scripts, _ := a.st.ListLXScripts(ctx, false)
	members, _ := a.st.ListMembers(ctx, 200)
	resolveOv, _ := a.st.GetResolveOverview(ctx)

	nowUnix := time.Now().Unix()
	validAccounts, vipAccounts, poolEnabledAccounts, poolValidAccounts, poolVipAccounts := 0, 0, 0, 0, 0
	for _, acc := range accounts {
		if acc.PoolEnabled {
			poolEnabledAccounts++
		}
		if acc.LoginValid {
			validAccounts++
			if acc.PoolEnabled {
				poolValidAccounts++
			}
			if acc.IsVIPActiveAt(nowUnix) {
				vipAccounts++
				if acc.PoolEnabled {
					poolVipAccounts++
				}
			}
		}
	}
	enabledSources, healthySources := 0, 0
	for _, s := range sources {
		if s.Enabled {
			enabledSources++
		}
		if s.HealthStatus == "healthy" {
			healthySources++
		}
	}
	enabledScripts := 0
	for _, sc := range scripts {
		if sc.Enabled {
			enabledScripts++
		}
	}

	var cacheStats media.CacheStats
	if a.cache != nil {
		cacheStats = a.cache.Stats()
	}
	writeAdminOK(r, map[string]any{
		"version":     "1.4.5",
		"pluginBase":  a.pluginBase,
		"playerUrl":   a.pluginBase + "/",
		"subsonicUrl": a.pluginBase + "/rest",
		"dbDialect":   a.st.Dialect(),
		"uptimeSec":   int64(time.Since(a.startedAt).Seconds()),
		"accounts": map[string]int{
			"total":       len(accounts),
			"valid":       validAccounts,
			"vip":         vipAccounts,
			"poolEnabled": poolEnabledAccounts,
			"poolValid":   poolValidAccounts,
			"poolVip":     poolVipAccounts,
		},
		"sources": map[string]int{
			"total":   len(sources),
			"enabled": enabledSources,
			"healthy": healthySources,
		},
		"lxScripts": map[string]any{
			"sandboxEnabled": cfg.EnableLXSandbox,
			"total":          len(scripts),
			"enabled":        enabledScripts,
		},
		"members":  map[string]int{"total": len(members)},
		"cache":    cacheStats,
		"resolve":  resolveOv,
		"settings": map[string]any{
			"siteTitle":            cfg.SiteTitle,
			"defaultTheme":         cfg.DefaultTheme,
			"defaultAppearance":    cfg.DefaultAppearance,
			"enableStandalone":     cfg.EnableStandalone,
			"enableWebPlayer":      cfg.EnableWebPlayer,
			"enableSubsonic":       cfg.EnableSubsonic,
			"publicApiRequireAuth": cfg.PublicAPIRequireAuth,
			"playerAuthMode":       cfg.PlayerAuthMode,
		},
	})
}

func (a *API) adminGetSettings(r *Request) {
	cfg, err := a.st.GetSettings(r.Context())
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	hasPasscode := cfg.PlayerPasscodeHash != ""
	cfg.PlayerPasscodeHash = ""
	writeAdminOK(r, map[string]any{
		"settings":    cfg,
		"hasPasscode": hasPasscode,
	})
}

func (a *API) adminSaveSettings(r *Request) {
	existing, err := a.st.GetSettings(r.Context())
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		store.PluginSettings
		NewPasscode   string `json:"newPasscode"`
		ClearPasscode bool   `json:"clearPasscode"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数格式无效: "+err.Error())
		return
	}
	next := req.PluginSettings
	next.PlayerPasscodeHash = existing.PlayerPasscodeHash
	if req.ClearPasscode {
		next.PlayerPasscodeHash = ""
	} else if strings.TrimSpace(req.NewPasscode) != "" {
		next.PlayerPasscodeHash = store.HashToken(strings.TrimSpace(req.NewPasscode))
	}
	next.Sanitize()
	if err := a.st.SaveSettings(r.Context(), next); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	a.netPool.UpdateConfig(next.Proxies)
	if a.cache != nil {
		a.cache.SetMaxSizeMB(next.CacheMaxSizeMB)
	}
	_ = a.registry.LXSandbox().Reload(r.Context())
	next.PlayerPasscodeHash = ""
	writeAdminOK(r, next)
}

func (a *API) adminTestProxy(r *Request) {
	var req struct {
		Category string `json:"category"`
		TestURL  string `json:"testUrl"`
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	if req.TestURL == "" {
		req.TestURL = "https://u6.y.qq.com"
	}
	t0 := time.Now()
	cli := a.netPool.NewClient(req.Category, 5*time.Second, 5*time.Second, nil)
	resp, err := cli.Head(req.TestURL)
	lat := time.Since(t0).Milliseconds()
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	resp.Body.Close()
	writeAdminOK(r, map[string]any{"statusCode": resp.StatusCode, "latencyMs": lat})
}

func (a *API) adminListAccounts(r *Request) {
	list, err := a.st.ListPoolAccounts(r.Context(), r.Get("source").String())
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, list)
}

func (a *API) adminUpsertAccount(r *Request) {
	var req struct {
		Source       string `json:"source"`
		AccountID    string `json:"accountId"`
		Nickname     string `json:"nickname"`
		QMKeyst      string `json:"qmKeyst"`
		OpenID       string `json:"openId"`
		RefreshToken string `json:"refreshToken"`
		Cookie       string `json:"cookie"`
		UserID       string `json:"userId"`
		Token        string `json:"token"`
		WebSID       string `json:"webSid"`
		KWToken      string `json:"kwToken"`
		PoolEnabled  *bool  `json:"poolEnabled"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数解析失败")
		return
	}
	poolEnabled := true
	if req.PoolEnabled != nil {
		poolEnabled = *req.PoolEnabled
	}
	norm := domain.NormalizeSource(req.Source)
	if norm == domain.SourceKW && strings.TrimSpace(req.Cookie) != "" {
		acc, _, err := a.registry.LoginKuwo(r.Context(), registry.KuwoLoginInput{
			Mode:   "cookie",
			Cookie: req.Cookie,
			UserID: firstNonEmptyStr(req.AccountID, req.UserID),
			WebSID: req.WebSID,
		}, poolEnabled, 0)
		if err != nil {
			writeAdminErr(r, http.StatusBadRequest, err.Error())
			return
		}
		writeAdminOK(r, acc)
		return
	}
	if (norm == domain.SourceQS || norm == domain.SourceMG) && (strings.TrimSpace(req.Cookie) != "" || strings.TrimSpace(req.Token) != "") {
		acc, _, err := a.registry.BindCookieAccount(r.Context(), registry.CookieBindInput{
			Source:    norm,
			AccountID: firstNonEmptyStr(req.AccountID, req.UserID),
			Nickname:  req.Nickname,
			Cookie:    req.Cookie,
			Token:     req.Token,
		}, poolEnabled, 0)
		if err != nil {
			writeAdminErr(r, http.StatusBadRequest, err.Error())
			return
		}
		writeAdminOK(r, acc)
		return
	}
	accID := firstNonEmptyStr(req.AccountID, req.UserID)
	cred := store.PlatformCredential{
		UIN:          accID,
		QMKeyst:      strings.TrimSpace(req.QMKeyst),
		OpenID:       strings.TrimSpace(req.OpenID),
		RefreshToken: strings.TrimSpace(req.RefreshToken),
		Cookie:       strings.TrimSpace(req.Cookie),
		UserID:       accID,
		Token:        strings.TrimSpace(req.Token),
		WebSID:       strings.TrimSpace(req.WebSID),
		KWToken:      strings.TrimSpace(req.KWToken),
	}
	acc, _, err := a.st.UpsertPoolAccount(r.Context(), store.PoolAccount{
		Source:      norm,
		AccountID:   accID,
		Nickname:    req.Nickname,
		PoolEnabled: poolEnabled,
		LoginValid:  true,
		Credential:  cred,
	}, true)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, acc)
}

func (a *API) adminUpdateCredential(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	acc, err := a.st.GetPoolAccountByID(r.Context(), id)
	if err != nil {
		writeAdminErr(r, http.StatusNotFound, "账号不存在")
		return
	}
	var req struct {
		QMKeyst      string `json:"qmKeyst"`
		RefreshToken string `json:"refreshToken"`
		OpenID       string `json:"openId"`
		Cookie       string `json:"cookie"`
		Token        string `json:"token"`
		WebSID       string `json:"webSid"`
		KWToken      string `json:"kwToken"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	if strings.TrimSpace(req.QMKeyst) != "" {
		acc.Credential.QMKeyst = strings.TrimSpace(req.QMKeyst)
	}
	if strings.TrimSpace(req.RefreshToken) != "" {
		acc.Credential.RefreshToken = strings.TrimSpace(req.RefreshToken)
	}
	if strings.TrimSpace(req.OpenID) != "" {
		acc.Credential.OpenID = strings.TrimSpace(req.OpenID)
	}
	if strings.TrimSpace(req.Token) != "" {
		acc.Credential.Token = strings.TrimSpace(req.Token)
	}
	if strings.TrimSpace(req.WebSID) != "" {
		acc.Credential.WebSID = strings.TrimSpace(req.WebSID)
	}
	if strings.TrimSpace(req.KWToken) != "" {
		acc.Credential.KWToken = strings.TrimSpace(req.KWToken)
	}
	if strings.TrimSpace(req.Cookie) != "" {
		acc.Credential.Cookie = strings.TrimSpace(req.Cookie)
		if acc.Source == domain.SourceKW {
			if parsed, pErr := kuwo.ParseCookieCredential(req.Cookie, acc.AccountID, acc.Credential.WebSID); pErr == nil {
				acc.Credential.UserID = parsed.UserID
				acc.Credential.WebSID = parsed.WebSID
				if parsed.KWToken != "" {
					acc.Credential.KWToken = parsed.KWToken
				}
			}
		}
	}
	if err := a.st.UpdatePoolAccountCredential(r.Context(), id, acc.Credential); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	refreshed, _ := a.registry.RefreshAccount(r.Context(), id)
	writeAdminOK(r, refreshed)
}

func (a *API) adminToggleAccountPool(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if id <= 0 {
		writeAdminErr(r, http.StatusBadRequest, "账号 ID 无效")
		return
	}
	var req struct {
		PoolEnabled *bool `json:"poolEnabled"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil || req.PoolEnabled == nil {
		writeAdminErr(r, http.StatusBadRequest, "请提供 poolEnabled (true/false)")
		return
	}
	updated, err := a.st.SetPoolAccountEnabled(r.Context(), id, *req.PoolEnabled)
	if err != nil {
		writeAdminErr(r, http.StatusNotFound, err.Error())
		return
	}
	writeAdminOK(r, updated)
}

func (a *API) adminShareAccountVIP(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if id <= 0 {
		writeAdminErr(r, http.StatusBadRequest, "账号 ID 无效")
		return
	}
	var req struct {
		ForceCreate bool `json:"forceCreate"`
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	res, err := a.registry.AccountPool().ShareExperienceCardFromAccount(r.Context(), id, req.ForceCreate)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, res)
}

func (a *API) adminClaimKugouDailyVIP(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if id <= 0 {
		writeAdminErr(r, http.StatusBadRequest, "账号 ID 无效")
		return
	}
	res, acc, err := a.registry.ClaimKugouDailyVIP(r.Context(), id, "manual")
	if err != nil {
		writeAdminErrWithData(r, http.StatusBadRequest, err.Error(), map[string]any{
			"result":  res,
			"account": acc,
		})
		return
	}
	writeAdminOK(r, map[string]any{
		"result":  res,
		"account": acc,
	})
}

func (a *API) adminRefreshAccount(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	acc, err := a.registry.RefreshAccount(r.Context(), id)
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, acc)
}

func (a *API) adminCheckAllAccounts(r *Request) {
	a.registry.CheckAllAccounts(r.Context())
	list, _ := a.st.ListPoolAccounts(r.Context(), "")
	writeAdminOK(r, list)
}

func (a *API) adminDeleteAccount(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if err := a.st.DeletePoolAccount(r.Context(), id); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"deleted": true})
}

func (a *API) adminStartQR(r *Request) {
	src := r.Get("type", r.Get("source", "tx").String()).String()
	mode := strings.TrimSpace(r.Get("mode").String())
	view, err := a.registry.StartQRSessionWithMode(r.Context(), src, mode)
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	imageURL := "/admin/xiaoqimusic/qr-sessions/" + view.SessionID + "/image?source=" + view.Source
	if img, imgErr := a.registry.GetQRImage(view.Source, view.SessionID); imgErr == nil && len(img) > 0 {
		imageURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
	}
	resp := map[string]any{
		"sessionId": view.SessionID,
		"source":    view.Source,
		"status":    view.Status,
		"message":   view.Message,
		"expiresAt": view.ExpiresAt,
		"imageUrl":  imageURL,
	}
	if view.Source == domain.SourceKG {
		if strings.EqualFold(mode, "standard") || mode == "1005" {
			resp["mode"] = "standard"
		} else {
			resp["mode"] = "lite"
		}
	}
	if strings.TrimSpace(view.QRURL) != "" {
		resp["qrUrl"] = view.QRURL
	}
	writeAdminOK(r, resp)
}

func (a *API) adminQRImage(r *Request) {
	src := r.Get("source", r.Get("type", "tx").String()).String()
	img, err := a.registry.GetQRImage(src, r.Get("id").String())
	if err != nil {
		r.Response.WriteStatus(http.StatusNotFound)
		return
	}
	r.Response.Header().Set("Content-Type", "image/png")
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Write(img)
}

func (a *API) adminPollQR(r *Request) {
	src := r.Get("source", r.Get("type", "tx").String()).String()
	addToPool := true
	if raw := strings.TrimSpace(r.Get("poolEnabled").String()); raw != "" {
		if parsed, pErr := strconv.ParseBool(raw); pErr == nil {
			addToPool = parsed
		}
	}
	view, err := a.registry.PollQRSession(r.Context(), src, r.Get("id").String(), addToPool, 0)
	if err != nil {
		writeAdminErr(r, http.StatusNotFound, err.Error())
		return
	}
	if view.Status == "second_verify" && domain.NormalizeSource(src) == domain.SourceQS {
		view.VerifyURL = strings.TrimRight(a.pluginBase, "/") + "/api/client/login/sessions/" + url.PathEscape(view.SessionID) + "/qishui-verify"
	}
	view.AccessKey = "" // Never expose client accessKey to admin poll response.
	writeAdminOK(r, view)
}

func (a *API) adminCancelQR(r *Request) {
	src := r.Get("source", r.Get("type", "tx").String()).String()
	_ = a.registry.CancelQRSession(src, r.Get("id").String())
	writeAdminOK(r, map[string]bool{"canceled": true})
}

func (a *API) adminKuwoCaptcha(r *Request) {
	info, err := a.registry.Kuwo().GetCaptcha(r.Context())
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, info)
}

func (a *API) adminKuwoSMS(r *Request) {
	var req struct {
		Mobile          string `json:"mobile"`
		VerifyCodeToken string `json:"verifyCodeToken"`
		VerifyCode      string `json:"verifyCode"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	tm, err := a.registry.Kuwo().SendSMS(r.Context(), req.Mobile, req.VerifyCodeToken, req.VerifyCode)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]string{"tm": tm})
}

func (a *API) adminKuwoSubmit(r *Request) {
	var req struct {
		registry.KuwoLoginInput
		PoolEnabled *bool `json:"poolEnabled"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	addToPool := req.PoolEnabled == nil || *req.PoolEnabled
	acc, _, err := a.registry.LoginKuwo(r.Context(), req.KuwoLoginInput, addToPool, 0)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, acc)
}

func (a *API) adminMiguCaptcha(r *Request) {
	sessionID := strings.TrimSpace(r.Get("sessionId").String())
	mode := strings.TrimSpace(r.Get("mode", "sms").String())
	showType := r.Get("showType", 0).Int()
	info, err := a.registry.Migu().GetCaptcha(r.Context(), sessionID, mode, showType)
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, info)
}

func (a *API) adminMiguSMS(r *Request) {
	var req struct {
		SessionID string `json:"sessionId"`
		Mobile    string `json:"mobile"`
		Captcha   string `json:"captcha"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	res, err := a.registry.Migu().SendSMS(r.Context(), req.SessionID, req.Mobile, req.Captcha)
	if err != nil {
		var capErr *migu.CaptchaRequiredError
		if errors.As(err, &capErr) {
			writeAdminErrWithData(r, http.StatusBadRequest, capErr.Error(), map[string]any{
				"needCaptcha":     true,
				"sessionId":       capErr.SessionID,
				"captchaImageUrl": capErr.CaptchaImageURL,
				"status":          capErr.Status,
			})
			return
		}
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, res)
}

func (a *API) adminMiguSubmit(r *Request) {
	var req struct {
		registry.MiguLoginInput
		PoolEnabled *bool `json:"poolEnabled"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	addToPool := req.PoolEnabled == nil || *req.PoolEnabled
	acc, _, err := a.registry.LoginMigu(r.Context(), req.MiguLoginInput, addToPool, 0)
	if err != nil {
		var capErr *migu.CaptchaRequiredError
		if errors.As(err, &capErr) {
			writeAdminErrWithData(r, http.StatusBadRequest, capErr.Error(), map[string]any{
				"needCaptcha":     true,
				"sessionId":       capErr.SessionID,
				"captchaImageUrl": capErr.CaptchaImageURL,
				"status":          capErr.Status,
			})
			return
		}
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, acc)
}

func (a *API) adminKugouSMS(r *Request) {
	var req struct {
		Mobile string `json:"mobile"`
		Lite   *bool  `json:"lite"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	lite := req.Lite == nil || *req.Lite
	if err := a.registry.Kugou().SendSMSCodeWithMode(r.Context(), req.Mobile, lite); err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{"sent": true, "lite": lite})
}

func (a *API) adminKugouSubmit(r *Request) {
	var req struct {
		Mobile      string `json:"mobile"`
		SMSCode     string `json:"smsCode"`
		Code        string `json:"code"`
		Lite        *bool  `json:"lite"`
		PoolEnabled *bool  `json:"poolEnabled"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	addToPool := req.PoolEnabled == nil || *req.PoolEnabled
	lite := req.Lite == nil || *req.Lite
	acc, _, err := a.registry.LoginKugouSMSWithMode(r.Context(), req.Mobile, firstNonEmptyStr(req.SMSCode, req.Code), lite, addToPool, 0)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, acc)
}

func (a *API) adminNetEaseSMS(r *Request) {
	var req struct {
		Mobile      string `json:"mobile"`
		CountryCode string `json:"countryCode"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	if err := a.registry.AccountPool().SendNetEaseSMS(r.Context(), req.Mobile, req.CountryCode); err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{"sent": true})
}

func (a *API) adminNetEaseSubmit(r *Request) {
	var req struct {
		Mobile      string `json:"mobile"`
		SMSCode     string `json:"smsCode"`
		Code        string `json:"code"`
		CountryCode string `json:"countryCode"`
		PoolEnabled *bool  `json:"poolEnabled"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	addToPool := req.PoolEnabled == nil || *req.PoolEnabled
	acc, _, err := a.registry.LoginNetEaseSMS(r.Context(), req.Mobile, firstNonEmptyStr(req.SMSCode, req.Code), req.CountryCode, addToPool, 0)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, acc)
}

// --- QQ Music Experience Card Pool & Account Rotation Relay ---

func (a *API) adminListQQExperienceCards(r *Request) {
	ctx := r.Context()
	cards, err := a.st.ListQQExperienceCards(ctx, false)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	limit := r.Get("limit", 40).Int()
	claims, err := a.st.ListQQExperienceClaims(ctx, limit)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	summary, err := a.registry.AccountPool().GetQQExperienceCardSummary(ctx)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"summary": summary,
		"cards":   cards,
		"claims":  claims,
	})
}

func (a *API) adminAddQQExperienceCards(r *Request) {
	var req struct {
		Source   string   `json:"source"` // "" (auto-detect) | tx | wy
		Links    []string `json:"links"`
		RawText  string   `json:"rawText"`
		Link     string   `json:"link"`
		CheckNow *bool    `json:"checkNow"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数格式无效")
		return
	}
	allLinks := make([]string, 0, len(req.Links)+4)
	allLinks = append(allLinks, req.Links...)
	if strings.TrimSpace(req.Link) != "" {
		allLinks = append(allLinks, req.Link)
	}
	if strings.TrimSpace(req.RawText) != "" {
		for _, ln := range strings.Split(req.RawText, "\n") {
			if strings.TrimSpace(ln) != "" {
				allLinks = append(allLinks, ln)
			}
		}
	}
	if len(allLinks) == 0 {
		writeAdminErr(r, http.StatusBadRequest, "请粘贴至少一条 QQ / 网易云官方体验卡链接或 cardid / token")
		return
	}
	checkNow := true
	if req.CheckNow != nil {
		checkNow = *req.CheckNow
	}
	saved, parseErrs, err := a.registry.AccountPool().AddExperienceCardLinks(r.Context(), allLinks, req.Source, checkNow)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"cards":  saved,
		"errors": parseErrs,
	})
}

func (a *API) adminCheckQQExperienceCard(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	var req struct {
		AccountID int64 `json:"accountId"`
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	card, live, err := a.registry.AccountPool().CheckQQExperienceCardByDBID(r.Context(), id, req.AccountID)
	if err != nil {
		writeAdminErrWithData(r, http.StatusBadGateway, err.Error(), map[string]any{"card": card})
		return
	}
	recipients := 0
	if live != nil {
		recipients = len(live.Recipients)
	}
	writeAdminOK(r, map[string]any{
		"card":           card,
		"recipientCount": recipients,
	})
}

func (a *API) adminUpdateQQExperienceCard(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	var req struct {
		Enabled  *bool `json:"enabled"`
		Priority *int  `json:"priority"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	updated, err := a.st.UpdateQQExperienceCardPolicy(r.Context(), id, req.Enabled, req.Priority)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, updated)
}

func (a *API) adminDeleteQQExperienceCard(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if err := a.st.DeleteQQExperienceCard(r.Context(), id); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"deleted": true})
}

func (a *API) adminClaimQQExperienceCard(r *Request) {
	var req struct {
		AccountID int64  `json:"accountId"`
		CardDBID  int64  `json:"cardDbId"`
		Link      string `json:"link"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	attempt, acc, err := a.registry.AccountPool().ClaimQQExperienceCardForAccount(r.Context(), req.CardDBID, req.Link, req.AccountID, "manual")
	if err != nil {
		writeAdminErrWithData(r, http.StatusBadRequest, firstNonEmptyStr(attempt.Message, err.Error()), map[string]any{
			"attempt": attempt,
			"account": acc,
		})
		return
	}
	writeAdminOK(r, map[string]any{
		"attempt": attempt,
		"account": acc,
	})
}

func (a *API) adminRelayQQExperienceCards(r *Request) {
	var req struct {
		Source    string `json:"source"` // "" | tx | wy
		CardDBID  int64  `json:"cardDbId"`
		Force     bool   `json:"force"`
		MaxClaims int    `json:"maxClaims"`
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	rep, err := a.registry.AccountPool().RunQQExperienceCardRelay(r.Context(), accountpool.QQExperienceRelayOptions{
		Source:      req.Source,
		TriggerMode: "manual_relay",
		CardDBID:    req.CardDBID,
		Force:       req.Force,
		MaxClaims:   req.MaxClaims,
	})
	if err != nil {
		writeAdminErrWithData(r, http.StatusBadRequest, err.Error(), rep)
		return
	}
	writeAdminOK(r, rep)
}

func (a *API) adminAutoIssueExperienceCards(r *Request) {
	var req struct {
		Source string `json:"source"` // "" (tx+wy) | tx | wy
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	rep, err := a.registry.AccountPool().AutoIssueVIPExperienceCards(r.Context(), req.Source, "manual")
	if err != nil {
		writeAdminErrWithData(r, http.StatusBadRequest, err.Error(), rep)
		return
	}
	writeAdminOK(r, rep)
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// --- Tier 2 & Tier 4 Source Nodes ---

func (a *API) adminListSources(r *Request) {
	list, err := a.st.ListSourceNodes(r.Context(), false)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, list)
}

func (a *API) adminSaveSource(r *Request) {
	var req struct {
		store.SourceNode
		Secret        string `json:"secret"`
		ReplaceSecret bool   `json:"replaceSecret"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数解析失败: "+err.Error())
		return
	}
	if idParam, err := strconv.ParseInt(r.Get("id").String(), 10, 64); err == nil && idParam > 0 {
		req.SourceNode.ID = idParam
	}
	if req.Kind == store.SourceKindHTTPTemplate && len(req.AllowedDomains) == 0 {
		writeAdminErr(r, http.StatusBadRequest, "声明式 HTTP 音源必须配置至少一个允许访问的域名白名单（防 SSRF）")
		return
	}
	node := req.SourceNode
	node.Secret = req.Secret
	saved, err := a.st.SaveSourceNode(r.Context(), node, req.ReplaceSecret || node.ID == 0 || req.Secret != "")
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, saved)
}

func (a *API) adminDeleteSource(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if err := a.st.DeleteSourceNode(r.Context(), id); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"deleted": true})
}

func (a *API) adminReorderSources(r *Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	if err := a.st.ReorderSourceNodes(r.Context(), req.IDs); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"ok": true})
}

func (a *API) adminTestSource(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	node, err := a.st.GetSourceNodeByID(r.Context(), id)
	if err != nil {
		writeAdminErr(r, http.StatusNotFound, "音源节点不存在")
		return
	}
	if node.Kind == store.SourceKindLXServerREST || node.Kind == store.SourceKindLXServerSubsonic {
		cli := lxserver.New(node, a.netPool)
		status, lat, detail, hErr := cli.CheckHealth(r.Context())
		errMsg := ""
		if hErr != nil {
			errMsg = hErr.Error()
		}
		_ = a.st.UpdateSourceNodeHealth(r.Context(), id, status, lat, errMsg)
		writeAdminOK(r, map[string]any{"status": status, "latencyMs": lat, "detail": detail, "error": errMsg})
		return
	}
	// For Tier 2 declarative HTTP template, execute a live lightweight probe against the first supported platform.
	if node.Template == nil || node.Template.URLTemplate == "" {
		writeAdminErr(r, http.StatusBadRequest, "模板 URL 未配置")
		return
	}
	probeTrack := sampleProbeTrackForPlatforms(node.Platforms)
	probeCtx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	t0 := time.Now()
	tplProv := httptemplate.New(node, a.netPool)
	cand, pErr := tplProv.ResolveURL(probeCtx, probeTrack, "128k")
	lat := int(time.Since(t0).Milliseconds())
	if pErr != nil || cand == nil || strings.TrimSpace(cand.URL) == "" {
		errMsg := "未返回有效音频直链"
		if pErr != nil {
			errMsg = pErr.Error()
		}
		_ = a.st.UpdateSourceNodeHealth(r.Context(), id, "unhealthy", lat, errMsg)
		writeAdminOK(r, map[string]any{"status": "unhealthy", "latencyMs": lat, "error": errMsg})
		return
	}
	_ = a.st.UpdateSourceNodeHealth(r.Context(), id, "healthy", lat, "")
	writeAdminOK(r, map[string]any{"status": "healthy", "latencyMs": lat, "detail": "实时探测通过（返回有效音频直链）"})
}

func sampleProbeTrackForPlatforms(platforms []string) domain.Track {
	first := domain.SourceWY
	if len(platforms) > 0 {
		first = domain.NormalizeSource(platforms[0])
	}
	switch first {
	case domain.SourceTX:
		return domain.Track{Source: domain.SourceTX, ID: "97773", NumericID: 97773, Mid: "0039MnYb0qxYhV", Name: "晴天", Artists: []string{"周杰伦"}}
	case domain.SourceKW:
		return domain.Track{Source: domain.SourceKW, ID: "228908", Name: "晴天", Artists: []string{"周杰伦"}}
	case domain.SourceKG:
		return domain.Track{Source: domain.SourceKG, ID: "936BFC076EA0E42E62EA66B8377110D4", Name: "孤勇者 (DJ Bo版)", Meta: map[string]string{"hash": "936BFC076EA0E42E62EA66B8377110D4"}}
	case domain.SourceMG:
		return domain.Track{Source: domain.SourceMG, ID: "13557600749", Name: "孤勇者", Meta: map[string]string{"copyrightId": "13557600749", "contentId": "600930000008487572"}}
	case domain.SourceQS:
		return domain.Track{Source: domain.SourceQS, ID: "7079108541549643812", Name: "汽水探活样例"}
	default:
		return domain.Track{Source: domain.SourceWY, ID: "1363948882", NumericID: 1363948882, Name: "世间美好与你环环相扣", Artists: []string{"柏松"}}
	}
}

// --- Tier 3: Audited Pure-Go LX Scripts ---

func (a *API) adminListLXScripts(r *Request) {
	list, err := a.st.ListLXScripts(r.Context(), false)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, list)
}

func (a *API) adminAuditLXScript(r *Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	rep := lxsandbox.AuditScript(req.Code)
	meta := lxsandbox.ExtractMetadata(req.Code)
	writeAdminOK(r, map[string]any{"audit": rep, "metadata": meta})
}

func (a *API) adminImportLXScript(r *Request) {
	var req struct {
		Filename       string   `json:"filename"`
		Code           string   `json:"code"`
		AllowedDomains []string `json:"allowedDomains"`
		EnableNow      bool     `json:"enableNow"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	sc, err := a.registry.LXSandbox().ImportScript(r.Context(), req.Filename, req.Code, req.AllowedDomains, req.EnableNow)
	if err != nil {
		writeRawJSON(r, http.StatusBadRequest, map[string]any{"code": 1, "message": err.Error(), "data": sc})
		return
	}
	writeAdminOK(r, sc)
}

func (a *API) adminUpdateLXScript(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	sc, err := a.st.GetLXScriptByID(r.Context(), id)
	if err != nil {
		writeAdminErr(r, http.StatusNotFound, "脚本不存在")
		return
	}
	var req struct {
		Enabled           *bool    `json:"enabled"`
		Priority          *int     `json:"priority"`
		AllowedDomains    []string `json:"allowedDomains"`
		DisabledPlatforms []string `json:"disabledPlatforms"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	if req.AllowedDomains != nil {
		sc.AllowedDomains = req.AllowedDomains
	}
	if req.DisabledPlatforms != nil {
		sc.DisabledPlatforms = req.DisabledPlatforms
	}
	if req.Priority != nil {
		sc.Priority = *req.Priority
	}
	if req.Enabled != nil {
		if *req.Enabled {
			cfg, _ := a.st.GetSettings(r.Context())
			if !cfg.EnableLXSandbox {
				writeAdminErr(r, http.StatusBadRequest, "请先在系统安全设置中开启「纯 Go LX 受限沙箱」总开关")
				return
			}
			if sc.AuditStatus == "blocked" {
				writeAdminErr(r, http.StatusForbidden, "高危拦截脚本禁止启用")
				return
			}
			if len(sc.AllowedDomains) == 0 {
				writeAdminErr(r, http.StatusBadRequest, "启用脚本前必须配置允许访问的域名白名单")
				return
			}
		}
		sc.Enabled = *req.Enabled
	}
	saved, err := a.st.SaveLXScript(r.Context(), sc)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = a.registry.LXSandbox().Reload(r.Context())
	writeAdminOK(r, saved)
}

func (a *API) adminDeleteLXScript(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if err := a.registry.LXSandbox().Delete(r.Context(), id); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"deleted": true})
}

func (a *API) adminDiagnosticResolve(r *Request) {
	var req struct {
		Source           string `json:"source"`
		TrackID          string `json:"trackId"`
		Mid              string `json:"mid"`
		Name             string `json:"name"`
		Artist           string `json:"artist"`
		Quality          string `json:"quality"`
		AllowFallback    bool   `json:"allowFallback"`
		AllowCrossSource bool   `json:"allowCrossSource"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	t := domain.Track{
		Source:     req.Source,
		ID:         req.TrackID,
		Mid:        req.Mid,
		Name:       req.Name,
		ArtistText: req.Artist,
	}
	t.EnsureNormalized()
	res := a.res.Resolve(r.Context(), domain.PlaybackRequest{
		Track:            t,
		Quality:          req.Quality,
		AllowFallback:    req.AllowFallback,
		AllowCrossSource: req.AllowCrossSource,
		PreferCache:      false,
	})
	writeAdminOK(r, res)
}

// --- Members, Releases, Cache, Logs ---

func (a *API) adminListMembers(r *Request) {
	list, err := a.st.ListMembers(r.Context(), 200)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, list)
}

func (a *API) adminCreateMember(r *Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Nickname string `json:"nickname"`
		Email    string `json:"email"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	m, err := a.st.RegisterMember(r.Context(), req.Username, req.Password, req.Nickname, req.Email)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, m)
}

func (a *API) adminSetMemberStatus(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	var req struct {
		Status int `json:"status"`
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	if err := a.st.SetMemberStatus(r.Context(), id, req.Status); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"ok": true})
}

func (a *API) adminListReleases(r *Request) {
	list, err := a.st.ListAppReleases(r.Context(), r.Get("platform").String())
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, list)
}

func (a *API) adminCreateRelease(r *Request) {
	var rel store.AppRelease
	if err := json.Unmarshal(r.GetBody(), &rel); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	saved, err := a.st.CreateAppRelease(r.Context(), rel)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, saved)
}

func (a *API) adminDeleteRelease(r *Request) {
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if err := a.st.DeleteAppRelease(r.Context(), id); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"deleted": true})
}

func (a *API) adminCacheStats(r *Request) {
	if a.cache == nil {
		writeAdminOK(r, media.CacheStats{})
		return
	}
	writeAdminOK(r, a.cache.Stats())
}

func (a *API) adminCacheClear(r *Request) {
	var req struct {
		Target string `json:"target"` // all | audio | cover
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	removed := 0
	if a.cache != nil {
		removed = a.cache.Clear(req.Target)
	}
	writeAdminOK(r, map[string]any{"removed": removed, "stats": a.cache.Stats()})
}

func (a *API) adminResolveLogs(r *Request) {
	limit := r.Get("limit", 50).Int()
	logs, err := a.st.ListResolveLogs(r.Context(), limit)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, logs)
}

func writeAdminOK(r *Request, data any) {
	writeRawJSON(r, http.StatusOK, map[string]any{"code": 0, "message": "ok", "data": data})
}

func writeAdminErr(r *Request, status int, msg string) {
	writeRawJSON(r, status, map[string]any{"code": 1, "message": msg})
}

func writeAdminErrWithData(r *Request, status int, msg string, data any) {
	writeRawJSON(r, status, map[string]any{"code": 1, "message": msg, "data": data})
}
