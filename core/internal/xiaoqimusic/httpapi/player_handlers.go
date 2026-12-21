package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/migu"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/registry"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

// registerPlayerV1 mounts the Web Music Player PWA & dual-track member API under /api/v1/*.
// Uses custom X-Music-Token / X-Music-Passcode headers so GoSuxin's Authorization/Cookie stripping
// never interferes with end-user listening sessions.
func (a *API) registerPlayerV1(group *RouterGroup) {
	v1 := group.Group("/api/v1")

	// Public bootstrap config, read-only source health summary, dynamic client routing & releases.
	v1.GET("/config", a.playerConfig)
	v1.GET("/sources/status", a.playerSourcesStatus)
	v1.GET("/releases", a.playerListReleases)
	v1.GET("/client/routing", a.playerClientRouting)

	// Dual-track end-user authentication (Passcode + GoSuxin suxin_member).
	v1.POST("/auth/passcode", a.playerVerifyPasscode)
	v1.POST("/auth/register", a.playerRegister)
	v1.POST("/auth/login", a.playerLogin)
	v1.POST("/auth/logout", a.playerLogout)
	v1.GET("/auth/me", a.playerMe)
	v1.PATCH("/auth/profile", a.playerUpdateProfile)
	v1.POST("/auth/password", a.playerChangePassword)

	// Media & Discovery (protected by PlayerAuthMode policy).
	v1.GET("/search", a.playerSearch)
	v1.GET("/discover/hot", a.playerHotSearch)
	v1.GET("/discover/suggest", a.playerTipSearch)
	v1.GET("/discover/leaderboards", a.playerLeaderboards)
	v1.GET("/discover/leaderboards/:source/:bangId", a.playerLeaderboardTracks)
	v1.GET("/discover/songlists", a.playerSongLists)
	v1.GET("/discover/songlists/:source/:listId", a.playerSongListDetail)
	v1.POST("/playback/resolve", a.playerResolvePlayback)
	v1.POST("/lyrics", a.playerLyrics)
	v1.GET("/mv", a.playerMV)

	// Cloud Mixed-Source Library (playlists, favorites, recent plays, 5-platform import & public link import).
	v1.GET("/library/playlists", a.playerListPlaylists)
	v1.POST("/library/playlists", a.playerCreatePlaylist)
	v1.PATCH("/library/playlists/:id", a.playerRenamePlaylist)
	v1.DELETE("/library/playlists/:id", a.playerDeletePlaylist)
	v1.GET("/library/playlists/:id/tracks", a.playerGetPlaylistTracks)
	v1.POST("/library/playlists/:id/tracks", a.playerAddTracks)
	v1.DELETE("/library/playlists/:id/tracks", a.playerRemoveTrack)
	v1.POST("/library/playlists/:id/reorder", a.playerReorderTracks)
	v1.POST("/library/recent", a.playerRecordRecent)
	v1.POST("/library/favorite/toggle", a.playerToggleFavorite)
	v1.POST("/library/import-remote", a.playerImportRemote)
	v1.POST("/library/import-link", a.playerImportLink)

	// Six-platform personal remote auth for playlist sync (poolEnabled=false).
	v1.GET("/remote-auth/kuwo/captcha", a.playerKuwoCaptcha)
	v1.POST("/remote-auth/kuwo/sms", a.playerKuwoSMS)
	v1.POST("/remote-auth/kuwo/login", a.playerKuwoLogin)
	v1.GET("/remote-auth/migu/captcha", a.playerMiguCaptcha)
	v1.POST("/remote-auth/migu/sms", a.playerMiguSMS)
	v1.POST("/remote-auth/migu/login", a.playerMiguLogin)
	v1.POST("/remote-auth/kugou/sms", a.playerKugouSMS)
	v1.POST("/remote-auth/kugou/login", a.playerKugouLogin)
	v1.POST("/remote-auth/netease/sms", a.playerNetEaseSMS)
	v1.POST("/remote-auth/netease/login", a.playerNetEaseLogin)
	v1.POST("/remote-auth/cookie", a.playerCookieLogin)
}

func (a *API) playerConfig(r *Request) {
	cfg, _ := a.st.GetSettings(r.Context())
	passcodeRequired := cfg.PlayerAuthMode == "passcode" && cfg.PlayerPasscodeHash != ""
	memberRequired := cfg.PlayerAuthMode == "member"
	accessUnlocked := true
	if _, validMember, _ := a.st.VerifyMemberToken(r.Context(), r.Header.Get("X-Music-Token")); validMember {
		accessUnlocked = true
	} else if memberRequired {
		accessUnlocked = false
	} else if passcodeRequired {
		got := strings.TrimSpace(r.Header.Get("X-Music-Passcode"))
		rawHash := store.HashToken(got)
		accessUnlocked = subtle.ConstantTimeCompare([]byte(got), []byte(cfg.PlayerPasscodeHash)) == 1 ||
			subtle.ConstantTimeCompare([]byte(rawHash), []byte(cfg.PlayerPasscodeHash)) == 1
	}
	writeAdminOK(r, map[string]any{
		"siteTitle":           cfg.SiteTitle,
		"defaultTheme":        cfg.DefaultTheme,
		"defaultAppearance":   cfg.DefaultAppearance,
		"enableWebPlayer":     cfg.EnableWebPlayer,
		"enableStandalone":    cfg.EnableStandalone,
		"playerAuthMode":      cfg.PlayerAuthMode,
		"hasPasscode":         cfg.PlayerPasscodeHash != "",
		"passcodeRequired":    passcodeRequired,
		"memberRequired":      memberRequired,
		"accessUnlocked":      accessUnlocked,
		"allowMemberRegister": cfg.AllowMemberRegister,
		"defaultQuality":      cfg.DefaultQuality,
		"enableSubsonic":      cfg.EnableSubsonic,
		"pluginBase":          a.pluginBase,
		"platforms": []map[string]string{
			{"id": "all", "name": "聚合"},
			{"id": "wy", "name": "网易云"},
			{"id": "tx", "name": "QQ音乐"},
			{"id": "kg", "name": "酷狗"},
			{"id": "kw", "name": "酷我"},
			{"id": "mg", "name": "咪咕"},
			{"id": "qs", "name": "汽水"},
		},
	})
}

func (a *API) playerClientRouting(r *Request) {
	scheme := "http"
	if r.Request != nil && (r.Request.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
		scheme = "https"
	}
	host := ""
	if r.Request != nil {
		host = strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
		if host == "" {
			host = strings.TrimSpace(r.Request.Host)
		}
	}
	origin := ""
	if host != "" {
		origin = scheme + "://" + host
	}
	writeRawJSON(r, http.StatusOK, map[string]any{
		"revision":           1,
		"updatedAt":          a.startedAt.UTC().Format(time.RFC3339),
		"musicApiPrefix":     a.pluginBase,
		"defaultRoutingMode": "failover",
		"hedgeDelayMs":       1200,
		"allowClientOverride": true,
		"syncToClients":      true,
		"services": map[string]any{
			"music": map[string]any{
				"apiPrefix": a.pluginBase,
			},
		},
		"primary": map[string]any{
			"origin":  origin,
			"enabled": origin != "",
			"label":   "当前服务节点",
		},
	})
}

func (a *API) playerVerifyPasscode(r *Request) {
	cfg, _ := a.st.GetSettings(r.Context())
	var req struct {
		Passcode string `json:"passcode"`
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	if cfg.PlayerPasscodeHash == "" {
		writeAdminOK(r, map[string]any{"valid": true})
		return
	}
	got := store.HashToken(strings.TrimSpace(req.Passcode))
	if subtle.ConstantTimeCompare([]byte(got), []byte(cfg.PlayerPasscodeHash)) != 1 {
		writeAdminErr(r, http.StatusUnauthorized, "播放器访问口令错误")
		return
	}
	writeAdminOK(r, map[string]any{"valid": true, "passcodeToken": got})
}

func (a *API) playerRegister(r *Request) {
	cfg, _ := a.st.GetSettings(r.Context())
	if !cfg.AllowMemberRegister {
		writeAdminErr(r, http.StatusForbidden, "管理员已关闭自助注册")
		return
	}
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
	member, err := a.st.RegisterMember(r.Context(), req.Username, req.Password, req.Nickname, req.Email)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	_, token, err := a.st.AuthenticateMember(r.Context(), req.Username, req.Password, r.GetClientIp())
	if err != nil {
		writeAdminOK(r, map[string]any{"member": member})
		return
	}
	writeAdminOK(r, map[string]any{"member": member, "token": token})
}

func (a *API) playerLogin(r *Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	member, token, err := a.st.AuthenticateMember(r.Context(), req.Username, req.Password, r.GetClientIp())
	if err != nil {
		writeAdminErr(r, http.StatusUnauthorized, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{"member": member, "token": token})
}

func (a *API) playerLogout(r *Request) {
	_ = a.st.RevokeMemberToken(r.Context(), r.Header.Get("X-Music-Token"))
	writeAdminOK(r, map[string]bool{"ok": true})
}

func (a *API) playerMe(r *Request) {
	m, ok, _ := a.st.VerifyMemberToken(r.Context(), r.Header.Get("X-Music-Token"))
	if !ok {
		writeAdminOK(r, map[string]any{"loggedIn": false})
		return
	}
	writeAdminOK(r, map[string]any{"loggedIn": true, "member": m})
}

func (a *API) playerUpdateProfile(r *Request) {
	m, ok, _ := a.st.VerifyMemberToken(r.Context(), r.Header.Get("X-Music-Token"))
	if !ok {
		writeAdminErr(r, http.StatusUnauthorized, "请先登录个人账号")
		return
	}
	var req struct {
		Nickname string `json:"nickname"`
		Email    string `json:"email"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	updated, err := a.st.UpdateMemberProfile(r.Context(), m.ID, req.Nickname, req.Email)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{"member": updated})
}

func (a *API) playerChangePassword(r *Request) {
	m, ok, _ := a.st.VerifyMemberToken(r.Context(), r.Header.Get("X-Music-Token"))
	if !ok {
		writeAdminErr(r, http.StatusUnauthorized, "请先登录个人账号")
		return
	}
	var req struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	if err := a.st.ChangeMemberPassword(r.Context(), m.ID, req.OldPassword, req.NewPassword); err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"ok": true})
}

// resolvePlayerIdentity enforces settings.PlayerAuthMode (open / passcode / member)
// and resolves the playlist owner key ("member:<id>" or "guest:<workspace>").
func (a *API) resolvePlayerIdentity(r *Request) (ownerType, ownerID string, member *store.Member, ok bool) {
	cfg, _ := a.st.GetSettings(r.Context())
	if m, valid, _ := a.st.VerifyMemberToken(r.Context(), r.Header.Get("X-Music-Token")); valid {
		return "member", strconv.FormatInt(m.ID, 10), &m, true
	}

	switch cfg.PlayerAuthMode {
	case "member":
		writeAdminErr(r, http.StatusUnauthorized, "请登录会员账号后访问")
		return "", "", nil, false
	case "passcode":
		if cfg.PlayerPasscodeHash != "" {
			got := strings.TrimSpace(r.Header.Get("X-Music-Passcode"))
			// Accept either raw passcode or its pre-verified hash.
			rawHash := store.HashToken(got)
			if subtle.ConstantTimeCompare([]byte(got), []byte(cfg.PlayerPasscodeHash)) != 1 &&
				subtle.ConstantTimeCompare([]byte(rawHash), []byte(cfg.PlayerPasscodeHash)) != 1 {
				writeAdminErr(r, http.StatusUnauthorized, "需要验证播放器访问口令")
				return "", "", nil, false
			}
		}
	}

	guestID := strings.TrimSpace(r.Header.Get("X-Music-Guest-ID"))
	if guestID == "" {
		guestID = "default"
	}
	return "guest", guestID, nil, true
}

func (a *API) playerSearch(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	q := strings.TrimSpace(r.Get("q").String())
	if q == "" {
		writeAdminErr(r, http.StatusBadRequest, "请输入搜索关键词")
		return
	}
	src := strings.ToLower(strings.TrimSpace(r.Get("source", "all").String()))
	page := r.Get("page", 1).Int()
	pageSize := r.Get("pageSize", 20).Int()

	var sr domain.SearchResult
	var err error
	if src == "" || src == "all" {
		sr, err = a.registry.SearchAll(r.Context(), q, page, pageSize)
	} else {
		sr, err = a.registry.SearchPlatform(r.Context(), src, q, page, pageSize)
	}
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, sr)
}

func (a *API) playerHotSearch(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	list, _ := a.registry.GetHotSearch(r.Context(), r.Get("source", "tx").String())
	writeAdminOK(r, list)
}

func (a *API) playerTipSearch(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	list, _ := a.registry.GetTipSearch(r.Context(), r.Get("source", "tx").String(), r.Get("q").String())
	writeAdminOK(r, list)
}

func (a *API) playerLeaderboards(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	list, _ := a.registry.GetLeaderboards(r.Context(), r.Get("source", "all").String())
	writeAdminOK(r, list)
}

func (a *API) playerLeaderboardTracks(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	sr, err := a.registry.GetLeaderboardTracks(r.Context(), r.Get("source").String(), r.Get("bangId").String(), r.Get("page", 1).Int())
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, sr)
}

func (a *API) playerSongLists(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	list, _ := a.registry.GetSongLists(r.Context(), r.Get("source", "wy").String(), r.Get("tagId").String(), r.Get("sortId").String(), r.Get("page", 1).Int())
	writeAdminOK(r, list)
}

func (a *API) playerSongListDetail(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	detail, err := a.registry.GetSongListDetail(r.Context(), r.Get("source").String(), r.Get("listId").String(), r.Get("page", 1).Int())
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, detail)
}

func (a *API) playerResolvePlayback(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	var req domain.PlaybackRequest
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "播放请求参数无效")
		return
	}
	cfg, _ := a.st.GetSettings(r.Context())
	if req.Quality == "" {
		req.Quality = cfg.DefaultQuality
	}
	req.PreferCache = true
	req.PreferAppleFLACMP4 = media.IsAppleAudioClient(r.Request)
	res := a.res.Resolve(r.Context(), req)
	r.Response.Header().Set("Cache-Control", "no-store")
	writeAdminOK(r, res)
}

func (a *API) playerLyrics(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	var track domain.Track
	if err := json.Unmarshal(r.GetBody(), &track); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "歌词请求参数无效")
		return
	}
	lyr, err := a.registry.GetLyrics(r.Context(), track)
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, lyr)
}

func (a *API) playerMV(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	mv, err := a.registry.GetMV(r.Context(), r.Get("source").String(), r.Get("trackId").String(), r.Get("vid").String())
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, mv)
}

// --- Cloud Mixed-Source Library ---

func (a *API) playerListPlaylists(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	pls, err := a.st.ListPlaylists(r.Context(), ownerType, ownerID)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, pls)
}

func (a *API) playerCreatePlaylist(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	pl, err := a.st.CreatePlaylist(r.Context(), ownerType, ownerID, req.Name, store.PlaylistKindCustom, 10)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, pl)
}

func (a *API) playerRenamePlaylist(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	var req struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	if err := a.st.RenamePlaylist(r.Context(), id, ownerType, ownerID, req.Name); err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"ok": true})
}

func (a *API) playerDeletePlaylist(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if err := a.st.DeletePlaylist(r.Context(), id, ownerType, ownerID); err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"deleted": true})
}

func (a *API) playerGetPlaylistTracks(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	pl, err := a.st.GetPlaylist(r.Context(), id, ownerType, ownerID)
	if err != nil {
		writeAdminErr(r, http.StatusNotFound, "歌单不存在")
		return
	}
	tracks, err := a.st.GetPlaylistTracks(r.Context(), pl.ID, pl.Kind == store.PlaylistKindRecent)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{"playlist": pl, "tracks": tracks})
}

func (a *API) playerAddTracks(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if _, err := a.st.GetPlaylist(r.Context(), id, ownerType, ownerID); err != nil {
		writeAdminErr(r, http.StatusNotFound, "歌单不存在")
		return
	}
	var req struct {
		Tracks []domain.Track `json:"tracks"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	added, skipped, err := a.st.AddTracksToPlaylist(r.Context(), id, req.Tracks)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]int{"added": added, "skipped": skipped})
}

func (a *API) playerRemoveTrack(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if _, err := a.st.GetPlaylist(r.Context(), id, ownerType, ownerID); err != nil {
		writeAdminErr(r, http.StatusNotFound, "歌单不存在")
		return
	}
	source := r.Get("source").String()
	trackID := r.Get("trackId").String()
	if err := a.st.RemoveTrackFromPlaylist(r.Context(), id, source, trackID); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"removed": true})
}

func (a *API) playerReorderTracks(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.Get("id").String(), 10, 64)
	if _, err := a.st.GetPlaylist(r.Context(), id, ownerType, ownerID); err != nil {
		writeAdminErr(r, http.StatusNotFound, "歌单不存在")
		return
	}
	var req struct {
		MediaKeys []string `json:"mediaKeys"`
	}
	_ = json.Unmarshal(r.GetBody(), &req)
	_ = a.st.ReorderPlaylistItems(r.Context(), id, req.MediaKeys)
	writeAdminOK(r, map[string]bool{"ok": true})
}

func (a *API) playerRecordRecent(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	var t domain.Track
	if err := json.Unmarshal(r.GetBody(), &t); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	if err := a.st.RecordRecentPlay(r.Context(), ownerType, ownerID, t); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]bool{"ok": true})
}

func (a *API) playerToggleFavorite(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	var t domain.Track
	if err := json.Unmarshal(r.GetBody(), &t); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	fav, _, err := a.st.EnsureBuiltInPlaylists(r.Context(), ownerType, ownerID)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	tracks, _ := a.st.GetPlaylistTracks(r.Context(), fav.ID, false)
	t.EnsureNormalized()
	exists := false
	for _, item := range tracks {
		if item.MediaKey() == t.MediaKey() {
			exists = true
			break
		}
	}
	if exists {
		_ = a.st.RemoveTrackFromPlaylist(r.Context(), fav.ID, t.Source, t.ID)
		writeAdminOK(r, map[string]bool{"favorited": false})
		return
	}
	_, _, _ = a.st.AddTracksToPlaylist(r.Context(), fav.ID, []domain.Track{t})
	writeAdminOK(r, map[string]bool{"favorited": true})
}

func (a *API) playerImportRemote(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	acc, ok := a.authenticateClient(r, true)
	if !ok {
		return
	}
	var req struct {
		TargetPlaylistID int64          `json:"targetPlaylistId"`
		NewPlaylistName  string         `json:"newPlaylistName"`
		PlaylistID       string         `json:"playlistId"`
		SongIDs          []int64        `json:"songIds"`
		Tracks           []domain.Track `json:"tracks"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数格式无效")
		return
	}
	if len(req.SongIDs) == 0 && len(req.Tracks) == 0 && strings.TrimSpace(req.PlaylistID) == "" {
		writeAdminErr(r, http.StatusBadRequest, "缺少待导入的歌单 ID 或歌曲列表")
		return
	}

	var allTracks []domain.Track
	switch {
	case len(req.Tracks) > 0:
		allTracks = req.Tracks
	case len(req.SongIDs) > 0:
		// Hydrate remote numeric song IDs in batches of 50 (tx / wy).
		for i := 0; i < len(req.SongIDs); i += 50 {
			end := i + 50
			if end > len(req.SongIDs) {
				end = len(req.SongIDs)
			}
			idStrs := make([]string, 0, end-i)
			for _, id := range req.SongIDs[i:end] {
				idStrs = append(idStrs, strconv.FormatInt(id, 10))
			}
			if batch, err := a.registry.GetTracks(r.Context(), acc.Source, idStrs); err == nil {
				allTracks = append(allTracks, batch...)
			}
		}
	default:
		// Fetch tracks directly from the user's remote playlist (kw / kg / mg / tx / wy).
		fetched, err := a.registry.GetRemotePlaylistTracks(r.Context(), acc, req.PlaylistID)
		if err != nil {
			writeAdminErr(r, http.StatusBadGateway, "读取远端歌单曲目失败: "+err.Error())
			return
		}
		allTracks = fetched
	}
	if len(allTracks) == 0 {
		writeAdminErr(r, http.StatusBadRequest, "该歌单未获取到可导入的歌曲")
		return
	}

	plID := req.TargetPlaylistID
	if plID <= 0 {
		name := strings.TrimSpace(req.NewPlaylistName)
		if name == "" {
			name = "导入的歌单"
		}
		pl, err := a.st.CreatePlaylist(r.Context(), ownerType, ownerID, name, store.PlaylistKindCustom, 20)
		if err != nil {
			writeAdminErr(r, http.StatusBadRequest, err.Error())
			return
		}
		plID = pl.ID
	} else if _, err := a.st.GetPlaylist(r.Context(), plID, ownerType, ownerID); err != nil {
		writeAdminErr(r, http.StatusNotFound, "目标歌单不存在")
		return
	}

	added, skipped, err := a.st.AddTracksToPlaylist(r.Context(), plID, allTracks)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{"playlistId": plID, "added": added, "skipped": skipped})
}

func (a *API) playerImportLink(r *Request) {
	ownerType, ownerID, _, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	var req struct {
		Source           string `json:"source"`
		Input            string `json:"input"`
		TargetPlaylistID int64  `json:"targetPlaylistId"`
		NewPlaylistName  string `json:"newPlaylistName"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数格式无效")
		return
	}
	src, detectedName, tracks, err := a.registry.ImportPlaylistByLink(r.Context(), req.Source, req.Input)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	if len(tracks) == 0 {
		writeAdminErr(r, http.StatusBadRequest, "未从该链接/歌单 ID 解析到任何曲目")
		return
	}
	plID := req.TargetPlaylistID
	name := strings.TrimSpace(req.NewPlaylistName)
	if name == "" {
		name = detectedName
	}
	if name == "" {
		name = domain.SourceDisplayName(src) + "导入歌单"
	}
	if plID <= 0 {
		pl, err := a.st.CreatePlaylist(r.Context(), ownerType, ownerID, name, store.PlaylistKindCustom, 20)
		if err != nil {
			writeAdminErr(r, http.StatusBadRequest, err.Error())
			return
		}
		plID = pl.ID
	} else if _, err := a.st.GetPlaylist(r.Context(), plID, ownerType, ownerID); err != nil {
		writeAdminErr(r, http.StatusNotFound, "目标歌单不存在")
		return
	}
	added, skipped, err := a.st.AddTracksToPlaylist(r.Context(), plID, tracks)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"source":     src,
		"name":       name,
		"playlistId": plID,
		"total":      len(tracks),
		"added":      added,
		"skipped":    skipped,
	})
}

func (a *API) playerKuwoCaptcha(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	info, err := a.registry.Kuwo().GetCaptcha(r.Context())
	if err != nil {
		writeAdminErr(r, http.StatusBadGateway, err.Error())
		return
	}
	writeAdminOK(r, info)
}

func (a *API) playerKuwoSMS(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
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
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	token := firstNonEmptyStr(req.VerifyCodeToken, req.CaptchaToken)
	code := firstNonEmptyStr(req.VerifyCode, req.CaptchaCode)
	tm, err := a.registry.Kuwo().SendSMS(r.Context(), req.Mobile, token, code)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]string{"tm": tm})
}

func (a *API) playerKuwoLogin(r *Request) {
	_, _, member, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	var req registry.KuwoLoginInput
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	var memberID int64
	if member != nil {
		memberID = member.ID
	}
	acc, rawKey, err := a.registry.LoginKuwo(r.Context(), req, false, memberID)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"source":    acc.Source,
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) playerMiguCaptcha(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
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

func (a *API) playerMiguSMS(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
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

func (a *API) playerMiguLogin(r *Request) {
	_, _, member, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	var req registry.MiguLoginInput
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	var memberID int64
	if member != nil {
		memberID = member.ID
	}
	acc, rawKey, err := a.registry.LoginMigu(r.Context(), req, false, memberID)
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
	writeAdminOK(r, map[string]any{
		"source":    acc.Source,
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) playerKugouSMS(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
	var req struct {
		Mobile string `json:"mobile"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	if err := a.registry.Kugou().SendSMSCode(r.Context(), req.Mobile); err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{"sent": true})
}

func (a *API) playerKugouLogin(r *Request) {
	_, _, member, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	var req struct {
		Mobile  string `json:"mobile"`
		SMSCode string `json:"smsCode"`
		Code    string `json:"code"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	var memberID int64
	if member != nil {
		memberID = member.ID
	}
	acc, rawKey, err := a.registry.LoginKugouSMS(r.Context(), req.Mobile, firstNonEmptyStr(req.SMSCode, req.Code), false, memberID)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"source":    acc.Source,
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) playerNetEaseSMS(r *Request) {
	if _, _, _, ok := a.resolvePlayerIdentity(r); !ok {
		return
	}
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

func (a *API) playerNetEaseLogin(r *Request) {
	_, _, member, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	var req struct {
		Mobile      string `json:"mobile"`
		SMSCode     string `json:"smsCode"`
		Code        string `json:"code"`
		CountryCode string `json:"countryCode"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	var memberID int64
	if member != nil {
		memberID = member.ID
	}
	acc, rawKey, err := a.registry.LoginNetEaseSMS(r.Context(), req.Mobile, firstNonEmptyStr(req.SMSCode, req.Code), req.CountryCode, false, memberID)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"source":    acc.Source,
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) playerCookieLogin(r *Request) {
	_, _, member, ok := a.resolvePlayerIdentity(r)
	if !ok {
		return
	}
	var req registry.CookieBindInput
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数无效")
		return
	}
	var memberID int64
	if member != nil {
		memberID = member.ID
	}
	acc, rawKey, err := a.registry.BindCookieAccount(r.Context(), req, false, memberID)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"source":    acc.Source,
		"accountId": acc.AccountID,
		"accessKey": rawKey,
		"nickname":  acc.Nickname,
		"avatarUrl": acc.AvatarURL,
	})
}

func (a *API) playerListReleases(r *Request) {
	list, err := a.st.ListAppReleases(r.Context(), "")
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	latestByPlatform := map[string]store.AppRelease{}
	for _, rel := range list {
		prev, exists := latestByPlatform[rel.Platform]
		if !exists || rel.BuildNumber > prev.BuildNumber || (rel.BuildNumber == prev.BuildNumber && rel.ID > prev.ID) {
			latestByPlatform[rel.Platform] = rel
		}
	}
	for platform, rel := range latestByPlatform {
		if public, ok := rel.ForDownload(); ok {
			latestByPlatform[platform] = public
		} else {
			delete(latestByPlatform, platform)
		}
	}
	// Client download page only exposes the single latest version per platform in a stable order.
	platformOrder := []string{"android", "android-custom", "ios", "ios-custom", "macos", "windows"}
	seen := map[string]bool{}
	latestItems := make([]store.AppRelease, 0, len(latestByPlatform))
	for _, p := range platformOrder {
		if rel, ok := latestByPlatform[p]; ok {
			latestItems = append(latestItems, rel)
			seen[p] = true
		}
	}
	for _, rel := range list {
		if public, ok := latestByPlatform[rel.Platform]; ok && !seen[rel.Platform] {
			latestItems = append(latestItems, public)
			seen[rel.Platform] = true
		}
	}
	writeAdminOK(r, map[string]any{
		"ipaSourceUrl": "https://ipa.suxinwl.com/Suxin5320/source.json",
		"latest":       latestByPlatform,
		"items":        latestItems,
	})
}

// playerSourcesStatus returns a read-only, non-secret summary of enabled zero-JS sources
// and Tier 1 shared pool status for the Web Player & Flutter Engine Settings page.
func (a *API) playerSourcesStatus(r *Request) {
	ctx := r.Context()
	cfg, _ := a.st.GetSettings(ctx)
	sources, _ := a.st.ListSourceNodes(ctx, false)
	accounts, _ := a.st.ListPoolAccounts(ctx, "")

	type publicSourceItem struct {
		ID           int64    `json:"id"`
		Name         string   `json:"name"`
		Kind         string   `json:"kind"`
		Platforms    []string `json:"platforms"`
		Enabled      bool     `json:"enabled"`
		HealthStatus string   `json:"healthStatus"`
		LatencyMs    int      `json:"latencyMs"`
	}
	items := make([]publicSourceItem, 0, len(sources))
	enabledCount, healthyCount := 0, 0
	for _, s := range sources {
		if !s.Enabled {
			continue
		}
		enabledCount++
		if s.HealthStatus == "healthy" {
			healthyCount++
		}
		plats := s.Platforms
		if len(plats) == 0 {
			plats = []string{"wy", "tx", "kg", "kw", "mg", "qs"}
		}
		items = append(items, publicSourceItem{
			ID:           s.ID,
			Name:         s.Name,
			Kind:         s.Kind,
			Platforms:    plats,
			Enabled:      s.Enabled,
			HealthStatus: s.HealthStatus,
			LatencyMs:    s.LastLatencyMs,
		})
	}

	nowUnix := time.Now().Unix()
	poolBySource := map[string]map[string]int{}
	validTotal, vipTotal := 0, 0
	for _, acc := range accounts {
		if !acc.PoolEnabled {
			continue
		}
		m, exists := poolBySource[acc.Source]
		if !exists {
			m = map[string]int{"total": 0, "valid": 0, "vip": 0}
			poolBySource[acc.Source] = m
		}
		m["total"]++
		if acc.LoginValid {
			m["valid"]++
			validTotal++
			if acc.IsVIPActiveAt(nowUnix) {
				m["vip"]++
				vipTotal++
			}
		}
	}

	writeAdminOK(r, map[string]any{
		"version":      "1.4.5",
		"zeroJsSafe":   !cfg.EnableLXSandbox,
		"enabledCount": enabledCount,
		"healthyCount": healthyCount,
		"pool": map[string]any{
			"valid":      validTotal,
			"vip":        vipTotal,
			"byPlatform": poolBySource,
		},
		"items": items,
	})
}
