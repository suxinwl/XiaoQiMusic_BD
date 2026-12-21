package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/migu"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/registry"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

// registerClientAPI mounts 100% compatible endpoints for the XiaoQiMusic Flutter client
// (macOS / Windows / Android) at /healthz and /api/*.
// Per XiaoQiMusic client security invariants, /api/health and /api/account/status intentionally stay 404.
func (a *API) registerClientAPI(group *RouterGroup) {
	group.GET("/healthz", func(r *Request) {
		writeRawJSON(r, http.StatusOK, map[string]string{"status": "ok"})
	})

	api := group.Group("/api")
	// Policy-controlled media APIs (checked against settings.PublicAPIRequireAuth).
	api.GET("/search", a.clientHandleSearch)
	api.GET("/tracks", a.clientHandleTracks)
	api.GET("/playback", a.clientHandlePlayback)
	api.GET("/lyrics", a.clientHandleLyrics)
	api.GET("/mv", a.clientHandleMV)

	// Always client-authenticated endpoints (X-XiaoQi-Music-Source/Account-ID/Access-Key).
	api.GET("/client/account", a.clientHandleClientAccount)
	api.GET("/client/playlists", a.clientHandleClientPlaylists)
	api.GET("/client/playlists/:id/tracks", a.clientHandleClientPlaylistTracks)
	api.POST("/client/playlists/import-link", a.clientHandleImportPlaylistLink)

	// Public client 6-platform QR login, Kuwo/Migu/Kugou/NetEase SMS/password login, Cookie bind & app update delivery.
	api.POST("/client/login/sessions", a.clientHandleStartQR)
	api.GET("/client/login/sessions/:id/image", a.clientHandleQRImage)
	api.GET("/client/login/sessions/:id", a.clientHandlePollQR)
	api.DELETE("/client/login/sessions/:id", a.clientHandleCancelQR)
	api.GET("/client/login/qishui-verify-assets/:file", a.clientHandleQishuiVerifyAsset)
	api.GET("/client/login/sessions/:id/qishui-verify", a.clientHandleQishuiVerifyPage)
	api.POST("/client/login/sessions/:id/qishui-verify/start", a.clientHandleQishuiVerifyStart)
	api.POST("/client/login/sessions/:id/qishui-verify/request", a.clientHandleQishuiVerifyRequest)
	api.POST("/client/login/sessions/:id/qishui-verify/complete", a.clientHandleQishuiVerifyComplete)
	api.GET("/client/login/kuwo/captcha", a.clientHandleKuwoCaptcha)
	api.POST("/client/login/kuwo/sms", a.clientHandleKuwoSMS)
	api.POST("/client/login/kuwo/submit", a.clientHandleKuwoSubmit)
	api.GET("/client/login/migu/captcha", a.clientHandleMiguCaptcha)
	api.POST("/client/login/migu/sms", a.clientHandleMiguSMS)
	api.POST("/client/login/migu/submit", a.clientHandleMiguSubmit)
	api.POST("/client/login/kugou/sms", a.clientHandleKugouSMS)
	api.POST("/client/login/kugou/submit", a.clientHandleKugouSubmit)
	api.POST("/client/login/netease/sms", a.clientHandleNetEaseSMS)
	api.POST("/client/login/netease/submit", a.clientHandleNetEaseSubmit)
	api.POST("/client/login/cookie", a.clientHandleCookieLogin)
	api.GET("/client/app-update", a.clientHandleAppUpdate)
}

func clientHeader(r *Request, name string) string {
	return strings.TrimSpace(r.Header.Get(name))
}

func (a *API) clientSourceFromRequest(r *Request) string {
	src := strings.TrimSpace(r.Get("source").String())
	if src == "" {
		src = clientHeader(r, "X-XiaoQi-Music-Source")
	}
	if src == "" {
		src = "qq"
	}
	return domain.NormalizeSource(src)
}

func (a *API) authenticateClient(r *Request, required bool) (store.PoolAccount, bool) {
	cfg, err := a.st.GetSettings(r.Context())
	if err != nil {
		writeClientError(r, http.StatusServiceUnavailable, "authorization_policy_unavailable", "无法读取接口鉴权策略")
		return store.PoolAccount{}, false
	}
	mustAuth := required || cfg.PublicAPIRequireAuth
	src := a.clientSourceFromRequest(r)
	accID := clientHeader(r, "X-XiaoQi-Music-Account-ID")
	accessKey := clientHeader(r, "X-XiaoQi-Music-Access-Key")

	// 1. Verify platform-account AccessKey when provided.
	if accID != "" && accessKey != "" {
		authSrc := src
		if !required {
			if headerAuthSrc := clientHeader(r, "X-XiaoQi-Music-Auth-Source"); headerAuthSrc != "" {
				authSrc = domain.NormalizeSource(headerAuthSrc)
			} else if headerSrc := clientHeader(r, "X-XiaoQi-Music-Source"); headerSrc != "" {
				authSrc = domain.NormalizeSource(headerSrc)
			}
		}
		acc, ok, err := a.st.VerifyClientAccessKey(r.Context(), authSrc, accID, accessKey)
		if err != nil {
			writeClientError(r, http.StatusServiceUnavailable, "authorization_policy_unavailable", "鉴权校验失败")
			return store.PoolAccount{}, false
		}
		// For policy-controlled media endpoints (required==false), binding ANY
		// platform account grants access even for aggregate search (?source=all)
		// or cross-platform playback.
		if !ok && !required {
			acc, ok, err = a.st.VerifyAnySourceClientAccessKey(r.Context(), accID, accessKey)
			if err != nil {
				writeClientError(r, http.StatusServiceUnavailable, "authorization_policy_unavailable", "鉴权校验失败")
				return store.PoolAccount{}, false
			}
		}
		if ok {
			return acc, true
		}
		if required {
			writeClientError(r, http.StatusUnauthorized, "client_unauthorized", "客户端授权已失效，请重新扫码登录")
			return store.PoolAccount{}, false
		}
	}

	// 2. For policy-controlled media endpoints (required==false), also accept:
	//    a) Fallback platform-account gate headers (X-XiaoQi-Music-Auth-Source/Account-ID/Access-Key)
	//       when a client bound one platform (e.g. Qishui/QQ) and plays another platform's track;
	//    b) Logged-in GoSuxin member session (X-Music-Token);
	//    c) Verified player passcode (X-Music-Passcode).
	if !required {
		fbAccID := clientHeader(r, "X-XiaoQi-Music-Auth-Account-ID")
		fbAccessKey := clientHeader(r, "X-XiaoQi-Music-Auth-Access-Key")
		if fbAccID != "" && fbAccessKey != "" {
			fbSrc := clientHeader(r, "X-XiaoQi-Music-Auth-Source")
			var ok bool
			var verifyErr error
			if fbSrc != "" {
				_, ok, verifyErr = a.st.VerifyClientAccessKey(r.Context(), domain.NormalizeSource(fbSrc), fbAccID, fbAccessKey)
			}
			if verifyErr == nil && !ok {
				_, ok, verifyErr = a.st.VerifyAnySourceClientAccessKey(r.Context(), fbAccID, fbAccessKey)
			}
			if verifyErr == nil && ok {
				return store.PoolAccount{}, true
			}
		}
		if token := strings.TrimSpace(r.Header.Get("X-Music-Token")); token != "" {
			if _, validMember, err := a.st.VerifyMemberToken(r.Context(), token); err == nil && validMember {
				return store.PoolAccount{}, true
			}
		}
		if cfg.PlayerAuthMode == "passcode" && cfg.PlayerPasscodeHash != "" {
			if got := strings.TrimSpace(r.Header.Get("X-Music-Passcode")); got != "" {
				rawHash := store.HashToken(got)
				if subtle.ConstantTimeCompare([]byte(got), []byte(cfg.PlayerPasscodeHash)) == 1 ||
					subtle.ConstantTimeCompare([]byte(rawHash), []byte(cfg.PlayerPasscodeHash)) == 1 {
					return store.PoolAccount{}, true
				}
			}
		}
	}

	if mustAuth {
		if accID != "" && accessKey != "" {
			writeClientError(r, http.StatusUnauthorized, "client_unauthorized", "客户端授权已失效，请重新登录")
		} else {
			writeClientError(r, http.StatusUnauthorized, "client_unauthorized", "请先登录个人账号或绑定任意音乐平台账号后再访问")
		}
		return store.PoolAccount{}, false
	}
	return store.PoolAccount{}, true
}

type clientSongDTO struct {
	Source             string   `json:"source"`
	ID                 any      `json:"id"` // int64 for qq/netease compat, string for kw/kg/mg
	Mid                string   `json:"mid,omitempty"`
	Name               string   `json:"name"`
	Artists            []string `json:"artists"`
	Album              string   `json:"album"`
	AlbumMid           string   `json:"albumMid,omitempty"`
	CoverURL           string   `json:"coverUrl"`
	DurationSeconds    int      `json:"durationSeconds"`
	HasMV              bool     `json:"hasMv"`
	MvVID              string   `json:"mvVid,omitempty"`
	AvailableQualities []string `json:"availableQualities"`
}

func toClientSongDTO(t domain.Track) clientSongDTO {
	t.EnsureNormalized()
	var idVal any = t.ID
	if t.NumericID > 0 && (t.Source == domain.SourceTX || t.Source == domain.SourceWY) {
		idVal = t.NumericID
	}
	qs := make([]string, 0, len(t.AvailableQualities))
	for _, q := range t.AvailableQualities {
		qs = append(qs, domain.ToClientQuality(q))
	}
	return clientSongDTO{
		Source:             domain.ToClientSource(t.Source),
		ID:                 idVal,
		Mid:                t.Mid,
		Name:               t.Name,
		Artists:            t.Artists,
		Album:              t.Album,
		AlbumMid:           t.AlbumMid,
		CoverURL:           t.CoverURL,
		DurationSeconds:    t.DurationSeconds,
		HasMV:              t.HasMV,
		MvVID:              t.MvID,
		AvailableQualities: qs,
	}
}

func (a *API) clientHandleSearch(r *Request) {
	if _, ok := a.authenticateClient(r, false); !ok {
		return
	}
	rawSrc := strings.ToLower(strings.TrimSpace(r.Get("source").String()))
	q := strings.TrimSpace(r.Get("q").String())
	if q == "" {
		writeClientError(r, http.StatusBadRequest, "invalid_query", "搜索关键词不能为空")
		return
	}
	page := r.Get("page", 1).Int()
	pageSize := r.Get("page_size", 20).Int()
	var (
		sr         domain.SearchResult
		err        error
		respSource string
	)
	if rawSrc == "all" {
		sr, err = a.registry.SearchAll(r.Context(), q, page, pageSize)
		respSource = "all"
	} else {
		src := a.clientSourceFromRequest(r)
		sr, err = a.registry.SearchPlatform(r.Context(), src, q, page, pageSize)
		respSource = domain.ToClientSource(src)
	}
	if err != nil {
		writeClientError(r, http.StatusBadGateway, "search_failed", err.Error())
		return
	}
	items := make([]clientSongDTO, 0, len(sr.Items))
	for _, it := range sr.Items {
		items = append(items, toClientSongDTO(it))
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":   respSource,
		"query":    q,
		"page":     sr.Page,
		"pageSize": sr.PageSize,
		"items":    items,
	})
}

func (a *API) clientHandleTracks(r *Request) {
	if _, ok := a.authenticateClient(r, false); !ok {
		return
	}
	src := a.clientSourceFromRequest(r)
	rawIDs := strings.TrimSpace(r.Get("ids").String())
	if rawIDs == "" {
		writeClientError(r, http.StatusBadRequest, "invalid_ids", "ids 参数不能为空")
		return
	}
	parts := strings.Split(rawIDs, ",")
	tracks, err := a.registry.GetTracks(r.Context(), src, parts)
	if err != nil {
		writeClientError(r, http.StatusBadGateway, "tracks_failed", err.Error())
		return
	}
	items := make([]clientSongDTO, 0, len(tracks))
	for _, t := range tracks {
		items = append(items, toClientSongDTO(t))
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source": domain.ToClientSource(src),
		"items":  items,
	})
}

func (a *API) clientHandlePlayback(r *Request) {
	if _, ok := a.authenticateClient(r, false); !ok {
		return
	}
	src := a.clientSourceFromRequest(r)
	songIDStr := strings.TrimSpace(r.Get("song_id").String())
	if songIDStr == "" {
		writeClientError(r, http.StatusBadRequest, "invalid_song_id", "song_id 不能为空")
		return
	}
	cfg, _ := a.st.GetSettings(r.Context())
	defaultQuality := strings.TrimSpace(cfg.DefaultQuality)
	if defaultQuality == "" {
		defaultQuality = "flac"
	}
	quality := strings.TrimSpace(r.Get("quality").String())
	if quality == "" {
		quality = defaultQuality
	}
	allowFallback := strings.ToLower(strings.TrimSpace(r.Get("allow_fallback", "true").String())) != "false"

	track := domain.Track{
		Source:     src,
		ID:         songIDStr,
		Mid:        strings.TrimSpace(r.Get("mid").String()),
		Name:       strings.TrimSpace(r.Get("name").String()),
		ArtistText: strings.TrimSpace(r.Get("artist").String()),
	}
	if n, err := strconv.ParseInt(songIDStr, 10, 64); err == nil && n > 0 {
		track.NumericID = n
	}
	// Hydrate title/artist/mid when missing so cross-source lxserver fallback works seamlessly for Flutter clients too!
	if track.Name == "" && track.NumericID > 0 {
		if list, err := a.registry.GetTracks(r.Context(), src, []string{songIDStr}); err == nil && len(list) > 0 {
			track = list[0]
		}
	}

	res := a.res.Resolve(r.Context(), domain.PlaybackRequest{
		Track:              track,
		Quality:            quality,
		AllowFallback:      allowFallback,
		AllowCrossSource:   allowFallback && cfg.AllowCrossSourceMatch,
		PreferCache:        true,
		PreferAppleFLACMP4: media.IsAppleAudioClient(r.Request),
	})

	var songIDOut any = songIDStr
	if track.NumericID > 0 {
		songIDOut = track.NumericID
	}
	attempts := make([]map[string]string, 0, len(res.Attempts))
	for _, att := range res.Attempts {
		attempts = append(attempts, map[string]string{
			"quality": domain.ToClientQuality(att.Quality),
			"reason":  att.Provider + ":" + att.Status + ":" + att.Reason,
		})
	}
	r.Response.Header().Set("Cache-Control", "no-store")
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":           domain.ToClientSource(src),
		"songId":           songIDOut,
		"available":        res.Available,
		"url":              res.URL,
		"proxyUrl":         res.ProxyURL,
		"quality":          domain.ToClientQuality(res.Quality),
		"resolvedProvider": res.ResolvedProvider,
		"reason":           res.Reason,
		"attempts":         attempts,
	})
}

func (a *API) clientHandleLyrics(r *Request) {
	if _, ok := a.authenticateClient(r, false); !ok {
		return
	}
	src := a.clientSourceFromRequest(r)
	songIDStr := strings.TrimSpace(r.Get("song_id").String())
	mid := strings.TrimSpace(r.Get("mid").String())
	name := strings.TrimSpace(r.Get("name").String())
	if name == "" {
		name = strings.TrimSpace(r.Get("title").String())
	}
	artist := strings.TrimSpace(r.Get("artist").String())
	t := domain.Track{Source: src, ID: songIDStr, Mid: mid, Name: name, ArtistText: artist}
	t.EnsureNormalized()
	lyr, err := a.registry.GetLyrics(r.Context(), t)
	if err != nil {
		writeClientError(r, http.StatusBadGateway, "lyrics_failed", err.Error())
		return
	}
	var songIDOut any = songIDStr
	if t.NumericID > 0 {
		songIDOut = t.NumericID
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":       domain.ToClientSource(src),
		"songId":       songIDOut,
		"songMid":      lyr.SongMid,
		"title":        lyr.Title,
		"artist":       lyr.Artist,
		"lyric":        lyr.Lyric,
		"translation":  lyr.Translation,
		"romanization": lyr.Romanization,
	})
}

func (a *API) clientHandleMV(r *Request) {
	if _, ok := a.authenticateClient(r, false); !ok {
		return
	}
	src := a.clientSourceFromRequest(r)
	songIDStr := strings.TrimSpace(r.Get("song_id").String())
	vid := strings.TrimSpace(r.Get("vid").String())
	if vid == "" {
		vid = strings.TrimSpace(r.Get("mv_id").String())
	}
	mv, err := a.registry.GetMV(r.Context(), src, songIDStr, vid)
	if err != nil {
		writeClientError(r, http.StatusBadGateway, "mv_failed", err.Error())
		return
	}
	var songIDOut any
	if n, err := strconv.ParseInt(songIDStr, 10, 64); err == nil && n > 0 {
		songIDOut = n
	}
	r.Response.Header().Set("Cache-Control", "no-store")
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":          domain.ToClientSource(src),
		"songId":          songIDOut,
		"vid":             mv.VID,
		"available":       mv.Available,
		"url":             mv.URL,
		"name":            mv.Name,
		"description":     mv.Description,
		"coverUrl":        mv.CoverURL,
		"durationSeconds": mv.DurationSeconds,
		"fileType":        mv.FileType,
		"bitrate":         mv.Bitrate,
		"fileSize":        mv.FileSize,
		"reason":          mv.Reason,
	})
}

func (a *API) clientHandleClientAccount(r *Request) {
	acc, ok := a.authenticateClient(r, true)
	if !ok {
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":    domain.ToClientSource(acc.Source),
		"accountId": acc.AccountID,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) clientHandleClientPlaylists(r *Request) {
	acc, ok := a.authenticateClient(r, true)
	if !ok {
		return
	}
	pls, err := a.registry.GetUserRemotePlaylists(r.Context(), acc)
	if err != nil {
		writeClientError(r, http.StatusBadGateway, "playlists_failed", err.Error())
		return
	}
	for i := range pls {
		pls[i].Source = domain.ToClientSource(pls[i].Source)
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":    domain.ToClientSource(acc.Source),
		"playlists": pls,
	})
}

func (a *API) clientHandleClientPlaylistTracks(r *Request) {
	acc, ok := a.authenticateClient(r, true)
	if !ok {
		return
	}
	tracks, err := a.registry.GetRemotePlaylistTracks(r.Context(), acc, r.Get("id").String())
	if err != nil {
		writeClientError(r, http.StatusBadGateway, "playlist_tracks_failed", err.Error())
		return
	}
	items := make([]clientSongDTO, 0, len(tracks))
	for _, t := range tracks {
		items = append(items, toClientSongDTO(t))
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source": domain.ToClientSource(acc.Source),
		"items":  items,
	})
}

func (a *API) clientHandleImportPlaylistLink(r *Request) {
	if _, ok := a.authenticateClient(r, false); !ok {
		return
	}
	var req struct {
		Source string `json:"source"`
		Input  string `json:"input"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	src, name, tracks, err := a.registry.ImportPlaylistByLink(r.Context(), req.Source, req.Input)
	if err != nil {
		writeClientError(r, http.StatusBadRequest, "import_link_failed", err.Error())
		return
	}
	items := make([]clientSongDTO, 0, len(tracks))
	for _, t := range tracks {
		items = append(items, toClientSongDTO(t))
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source": domain.ToClientSource(src),
		"name":   name,
		"items":  items,
	})
}

func parseKugouLiteMode(raw string) bool {
	m := strings.ToLower(strings.TrimSpace(raw))
	return m != "standard" && m != "std" && m != "1005"
}

func (a *API) clientHandleStartQR(r *Request) {
	src := a.clientSourceFromRequest(r)
	ip := clientIPFromRequest(r)
	limit := 15
	scope := "qr_start"
	if src == domain.SourceQS {
		limit = 6
		scope = "qr_start_qs"
	}
	if !a.loginLimiter.Allow(scope, ip, limit, time.Minute) {
		writeClientError(r, http.StatusTooManyRequests, "rate_limited", "请求过于频繁，请 1 分钟后再试")
		return
	}
	mode := strings.TrimSpace(r.Get("mode").String())
	if mode == "" && len(r.GetBody()) > 0 {
		var bodyReq struct {
			Mode string `json:"mode"`
		}
		if json.Unmarshal(r.GetBody(), &bodyReq) == nil {
			mode = strings.TrimSpace(bodyReq.Mode)
		}
	}
	view, err := a.registry.StartQRSessionWithMode(r.Context(), src, mode)
	if err != nil {
		writeClientError(r, http.StatusBadGateway, "qr_start_failed", err.Error())
		return
	}
	ooSrc := domain.ToClientSource(src)
	resp := map[string]any{
		"sessionId": view.SessionID,
		"source":    ooSrc,
		"status":    view.Status,
		"message":   view.Message,
		"expiresAt": view.ExpiresAt,
		"imageUrl":  "/api/client/login/sessions/" + view.SessionID + "/image?source=" + ooSrc,
	}
	if strings.TrimSpace(view.QRURL) != "" {
		resp["qrUrl"] = view.QRURL
	}
	writeRawJSON(r, http.StatusCreated, resp)
}

func (a *API) clientHandleQRImage(r *Request) {
	src := a.clientSourceFromRequest(r)
	id := r.Get("id").String()
	img, err := a.registry.GetQRImage(src, id)
	if err != nil {
		writeClientError(r, http.StatusNotFound, "session_not_found", err.Error())
		return
	}
	r.Response.Header().Set("Content-Type", "image/png")
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Write(img)
}

func (a *API) clientHandlePollQR(r *Request) {
	src := a.clientSourceFromRequest(r)
	id := r.Get("id").String()
	// Client login binds personal account (pool_enabled=false unless admin adds to shared pool).
	view, err := a.registry.PollQRSession(r.Context(), src, id, false, 0)
	if err != nil {
		writeClientError(r, http.StatusNotFound, "session_not_found", err.Error())
		return
	}
	ooSrc := domain.ToClientSource(src)
	resp := map[string]any{
		"sessionId": view.SessionID,
		"source":    ooSrc,
		"status":    view.Status,
		"message":   view.Message,
		"expiresAt": view.ExpiresAt,
		"imageUrl":  "/api/client/login/sessions/" + view.SessionID + "/image?source=" + ooSrc,
	}
	if strings.TrimSpace(view.QRURL) != "" {
		resp["qrUrl"] = view.QRURL
	}
	if view.Status == "second_verify" && src == domain.SourceQS {
		resp["verifyUrl"] = strings.TrimRight(a.pluginBase, "/") + "/api/client/login/sessions/" + url.PathEscape(view.SessionID) + "/qishui-verify"
	}
	if view.AccountID != "" {
		resp["accountId"] = view.AccountID
		resp["accessKey"] = view.AccessKey
		resp["nickname"] = view.Nickname
		resp["avatarUrl"] = view.AvatarURL
	}
	writeRawJSON(r, http.StatusOK, resp)
}

func (a *API) clientHandleCancelQR(r *Request) {
	src := a.clientSourceFromRequest(r)
	_ = a.registry.CancelQRSession(src, r.Get("id").String())
	r.Response.WriteHeader(http.StatusNoContent)
}

func (a *API) clientHandleKuwoCaptcha(r *Request) {
	info, err := a.registry.Kuwo().GetCaptcha(r.Context())
	if err != nil {
		writeClientError(r, http.StatusBadGateway, "kuwo_captcha_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, info)
}

func (a *API) clientHandleKuwoSMS(r *Request) {
	if !a.loginLimiter.Allow("sms_send", clientIPFromRequest(r), 6, time.Minute) {
		writeClientError(r, http.StatusTooManyRequests, "rate_limited", "短信发送过于频繁，请稍后再试")
		return
	}
	var req struct {
		Mobile          string `json:"mobile"`
		VerifyCodeToken string `json:"verifyCodeToken"`
		VerifyCode      string `json:"verifyCode"`
		CaptchaToken    string `json:"captchaToken"`
		CaptchaCode     string `json:"captchaCode"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	token := firstNonEmptyStr(req.VerifyCodeToken, req.CaptchaToken)
	code := firstNonEmptyStr(req.VerifyCode, req.CaptchaCode)
	tm, err := a.registry.Kuwo().SendSMS(r.Context(), req.Mobile, token, code)
	if err != nil {
		writeClientError(r, http.StatusBadRequest, "kuwo_sms_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]string{"tm": tm})
}

func (a *API) clientHandleKuwoSubmit(r *Request) {
	var req registry.KuwoLoginInput
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	acc, rawKey, err := a.registry.LoginKuwo(r.Context(), req, false, 0)
	if err != nil {
		writeClientError(r, http.StatusBadRequest, "kuwo_login_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":    domain.ToClientSource(acc.Source),
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) clientHandleMiguCaptcha(r *Request) {
	sessionID := strings.TrimSpace(r.Get("sessionId").String())
	mode := strings.TrimSpace(r.Get("mode", "sms").String())
	showType := r.Get("showType", 0).Int()
	info, err := a.registry.Migu().GetCaptcha(r.Context(), sessionID, mode, showType)
	if err != nil {
		writeClientError(r, http.StatusBadGateway, "migu_captcha_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, info)
}

func (a *API) clientHandleMiguSMS(r *Request) {
	if !a.loginLimiter.Allow("sms_send", clientIPFromRequest(r), 6, time.Minute) {
		writeClientError(r, http.StatusTooManyRequests, "rate_limited", "短信发送过于频繁，请稍后再试")
		return
	}
	var req struct {
		SessionID string `json:"sessionId"`
		Mobile    string `json:"mobile"`
		Captcha   string `json:"captcha"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	res, err := a.registry.Migu().SendSMS(r.Context(), req.SessionID, req.Mobile, req.Captcha)
	if err != nil {
		var capErr *migu.CaptchaRequiredError
		if errors.As(err, &capErr) {
			writeRawJSON(r, http.StatusBadRequest, map[string]any{
				"error": map[string]string{
					"code":    "migu_captcha_required",
					"message": capErr.Error(),
				},
				"needCaptcha":     true,
				"sessionId":       capErr.SessionID,
				"captchaImageUrl": capErr.CaptchaImageURL,
				"status":          capErr.Status,
			})
			return
		}
		writeClientError(r, http.StatusBadRequest, "migu_sms_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, res)
}

func (a *API) clientHandleMiguSubmit(r *Request) {
	var req registry.MiguLoginInput
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	acc, rawKey, err := a.registry.LoginMigu(r.Context(), req, false, 0)
	if err != nil {
		var capErr *migu.CaptchaRequiredError
		if errors.As(err, &capErr) {
			writeRawJSON(r, http.StatusBadRequest, map[string]any{
				"error": map[string]string{
					"code":    "migu_captcha_required",
					"message": capErr.Error(),
				},
				"needCaptcha":     true,
				"sessionId":       capErr.SessionID,
				"captchaImageUrl": capErr.CaptchaImageURL,
				"status":          capErr.Status,
			})
			return
		}
		writeClientError(r, http.StatusBadRequest, "migu_login_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":    domain.ToClientSource(acc.Source),
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) clientHandleKugouSMS(r *Request) {
	if !a.loginLimiter.Allow("sms_send", clientIPFromRequest(r), 6, time.Minute) {
		writeClientError(r, http.StatusTooManyRequests, "rate_limited", "短信发送过于频繁，请稍后再试")
		return
	}
	var req struct {
		Mobile string `json:"mobile"`
		Mode   string `json:"mode"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	lite := parseKugouLiteMode(req.Mode)
	if err := a.registry.Kugou().SendSMSCodeWithMode(r.Context(), req.Mobile, lite); err != nil {
		writeClientError(r, http.StatusBadRequest, "kugou_sms_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]any{"sent": true})
}

func (a *API) clientHandleKugouSubmit(r *Request) {
	var req struct {
		Mobile  string `json:"mobile"`
		SMSCode string `json:"smsCode"`
		Code    string `json:"code"`
		Mode    string `json:"mode"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	lite := parseKugouLiteMode(req.Mode)
	acc, rawKey, err := a.registry.LoginKugouSMSWithMode(r.Context(), req.Mobile, firstNonEmptyStr(req.SMSCode, req.Code), lite, false, 0)
	if err != nil {
		writeClientError(r, http.StatusBadRequest, "kugou_login_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":    domain.ToClientSource(acc.Source),
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) clientHandleNetEaseSMS(r *Request) {
	if !a.loginLimiter.Allow("sms_send", clientIPFromRequest(r), 6, time.Minute) {
		writeClientError(r, http.StatusTooManyRequests, "rate_limited", "短信发送过于频繁，请稍后再试")
		return
	}
	var req struct {
		Mobile      string `json:"mobile"`
		CountryCode string `json:"countryCode"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	if err := a.registry.AccountPool().SendNetEaseSMS(r.Context(), req.Mobile, req.CountryCode); err != nil {
		writeClientError(r, http.StatusBadRequest, "netease_sms_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]any{"sent": true})
}

func (a *API) clientHandleNetEaseSubmit(r *Request) {
	var req struct {
		Mobile      string `json:"mobile"`
		SMSCode     string `json:"smsCode"`
		Code        string `json:"code"`
		CountryCode string `json:"countryCode"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	acc, rawKey, err := a.registry.LoginNetEaseSMS(r.Context(), req.Mobile, firstNonEmptyStr(req.SMSCode, req.Code), req.CountryCode, false, 0)
	if err != nil {
		writeClientError(r, http.StatusBadRequest, "netease_login_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":    domain.ToClientSource(acc.Source),
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) clientHandleCookieLogin(r *Request) {
	var req registry.CookieBindInput
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeClientError(r, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	if req.Source == "" {
		req.Source = a.clientSourceFromRequest(r)
	}
	acc, rawKey, err := a.registry.BindCookieAccount(r.Context(), req, false, 0)
	if err != nil {
		writeClientError(r, http.StatusBadRequest, "cookie_login_failed", err.Error())
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"source":    domain.ToClientSource(acc.Source),
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) clientHandleAppUpdate(r *Request) {
	platform := strings.ToLower(strings.TrimSpace(r.Get("platform").String()))
	build := r.Get("build", 0).Int()
	if platform == "" {
		writeClientError(r, http.StatusBadRequest, "invalid_platform", "platform 不能为空")
		return
	}
	rel, ok, err := a.st.LatestAppRelease(r.Context(), platform, build)
	if err != nil {
		writeClientError(r, http.StatusInternalServerError, "update_check_failed", err.Error())
		return
	}
	if !ok {
		writeRawJSON(r, http.StatusOK, map[string]any{"available": false})
		return
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"available":   true,
		"version":     rel.Version,
		"buildNumber": rel.BuildNumber,
		"notes":       rel.Notes,
		"urls":        rel.URLs,
		"publishedAt": rel.PublishedAt,
	})
}

func writeClientError(r *Request, status int, code, message string) {
	writeRawJSON(r, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

func writeRawJSON(r *Request, status int, payload any) {
	b, _ := json.Marshal(payload)
	r.Response.Header().Set("Content-Type", "application/json; charset=utf-8")
	r.Response.WriteHeader(status)
	r.Response.Write(b)
}
