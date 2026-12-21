package kugou

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
)

const (
	webSignSalt     = "NVPh5oo715z5DIWAeQlhMDsWXXQV4hwt"
	androidSignSalt = "OIlwieks28dk2k092lksi2UIkp"
	kgAppID         = "1005"
	kgQRAppID       = "1001"
	kgSrcAppID      = "2919"
	kgClientVer     = "20489"
)

var allowedDomains = []string{
	"login-user.kugou.com",
	"login.user.kugou.com",
	"loginserviceretry.kugou.com",
	"gateway.kugou.com",
	"kugouvip.kugou.com",
	"userservice.kugou.com",
	"complexsearch.kugou.com",
	"wwwapi.kugou.com",
	"www.kugou.com",
	"m.kugou.com",
	"m3ws.kugou.com",
	"t.kugou.com",
	"t1.kugou.com",
	"t2.kugou.com",
	"t3.kugou.com",
	"t4.kugou.com",
	"mobilecdn.kugou.com",
	"krcs.kugou.com",
	"lyrics.kugou.com",
}

// QRSession tracks an active Kugou QR login session (standard appid=1005 or Lite appid=3116).
type QRSession struct {
	ID        string
	QRKey     string
	QRURL     string
	AppID     string
	ClientVer string
	MID       string
	UUID      string
	PNG       []byte
	Status    string // pending | scanned | completed | expired | failed
	Message   string
	ExpiresAt time.Time
	UserID    string
	Token     string
	Nickname  string
	AvatarURL string
}

// RemotePlaylist represents a Kugou user or public playlist.
type RemotePlaylist struct {
	ID        string
	GlobalID  string
	Name      string
	CoverURL  string
	SongCount int
	Tracks    []domain.Track
}

// Client implements pure-Go Kugou QR login, account verification, user playlists,
// public playlist/Kugou-code import, and metadata search (zero JS).
type Client struct {
	pool           *media.TransportPool
	gatewayBaseURL string // optional test override (default https://gateway.kugou.com)
	vipBaseURL     string // optional test override (default https://kugouvip.kugou.com)
	webPlayBaseURL string // optional test override (default https://wwwapi.kugou.com)
	loginBaseURL     string // optional test override for SMS/token login endpoints
	commandBaseURL   string // optional test override for Kugou code endpoint (default https://t.kugou.com)
	krcSearchBaseURL string // optional test override for lyric candidate search (default https://krcs.kugou.com)
	lyricDownBaseURL string // optional test override for lyric download (default https://lyrics.kugou.com)
	testClient       *http.Client

	mu          sync.Mutex
	sessions    map[string]*QRSession
	smsSessions map[string]smsDeviceCtx
}

func New(pool *media.TransportPool) *Client {
	return &Client{
		pool:        pool,
		sessions:    map[string]*QRSession{},
		smsSessions: map[string]smsDeviceCtx{},
	}
}

// SignWebParams computes Kugou's web MD5 request signature.
func SignWebParams(params map[string]string, body string) string {
	pairs := make([]string, 0, len(params))
	for k, v := range params {
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	sum := md5.Sum([]byte(webSignSalt + strings.Join(pairs, "") + body + webSignSalt))
	return hex.EncodeToString(sum[:])
}

func normalizeKugouApp(appID string) (useAppID, useClientVer, useSalt string, isLite bool) {
	v := strings.ToLower(strings.TrimSpace(appID))
	if v == kgYouthAppID || v == "lite" || v == "concept" || v == "youth" {
		return kgYouthAppID, kgYouthClientVer, kgYouthSignSalt, true
	}
	return kgAppID, kgClientVer, androidSignSalt, false
}

// SignAndroidParamsForApp computes Kugou's Android gateway MD5 signature using either standard (1005) or Lite (3116) salt.
func SignAndroidParamsForApp(appID string, params map[string]string, body string) string {
	_, _, salt, _ := normalizeKugouApp(appID)
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "signature" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	sb.WriteString(salt)
	for _, k := range keys {
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(params[k])
	}
	sb.WriteString(body)
	sb.WriteString(salt)
	sum := md5.Sum([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

// SignAndroidParams computes Kugou's standard Android gateway MD5 signature.
func SignAndroidParams(params map[string]string, body string) string {
	return SignAndroidParamsForApp(kgAppID, params, body)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Client) httpClient(timeout time.Duration) *http.Client {
	if c.testClient != nil {
		return c.testClient
	}
	return c.pool.NewClient("music", timeout, timeout, allowedDomains)
}

// StartQRLogin initializes a Kugou Lite (appid=3116) QR login session by default so daily VIP claim works out of the box.
func (c *Client) StartQRLogin(ctx context.Context) (*QRSession, error) {
	return c.StartQRLoginWithMode(ctx, true)
}

// StartQRLoginWithMode initializes a real Kugou QR login session for either Lite (appid=3116) or Standard (appid=1005).
func (c *Client) StartQRLoginWithMode(ctx context.Context, lite bool) (*QRSession, error) {
	appID, clientVer := kgAppID, kgClientVer
	prompt := "请使用「酷狗音乐 App」扫描二维码登录（标准版凭据不支持领概念版每日 VIP）"
	if lite {
		appID, clientVer = kgYouthAppID, kgYouthClientVer
		prompt = "请使用「酷狗概念版 App」扫描二维码登录（支持每日领 1 天畅听 VIP）"
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	mid := randomHex(16)
	uuid := randomHex(16)
	params := map[string]string{
		"appid":      kgQRAppID,
		"clienttime": ts,
		"clientver":  clientVer,
		"dfid":       "-",
		"mid":        mid,
		"plat":       "4",
		"qrcode_txt": "https://h5.kugou.com/apps/loginQRCode/html/index.html?appid=" + appID + "&",
		"srcappid":   kgSrcAppID,
		"type":       "1",
		"uuid":       uuid,
	}
	params["signature"] = SignWebParams(params, "")

	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	endpoint := "https://login-user.kugou.com/v2/qrcode?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Status    int `json:"status"`
		ErrorCode int `json:"error_code"`
		Data      struct {
			QRCode    string `json:"qrcode"`
			QRCodeImg string `json:"qrcode_img"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("kugou qrcode parse failed: %w", err)
	}
	if strings.TrimSpace(parsed.Data.QRCode) == "" {
		return nil, fmt.Errorf("kugou qrcode returned empty key (error_code=%d)", parsed.ErrorCode)
	}

	qrURL := "https://h5.kugou.com/apps/loginQRCode/html/index.html?appid=" + appID + "&qrcode=" + url.QueryEscape(parsed.Data.QRCode)
	var pngBytes []byte
	if idx := strings.Index(parsed.Data.QRCodeImg, ","); idx > 0 {
		if dec, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(parsed.Data.QRCodeImg[idx+1:])); decErr == nil && len(dec) > 64 {
			pngBytes = dec
		}
	}
	if len(pngBytes) == 0 {
		pngBytes, err = qrcode.Encode(qrURL, qrcode.Medium, 280)
		if err != nil {
			return nil, err
		}
	}

	sess := &QRSession{
		ID:        "kg_" + randomHex(12),
		QRKey:     parsed.Data.QRCode,
		QRURL:     qrURL,
		AppID:     appID,
		ClientVer: clientVer,
		MID:       mid,
		UUID:      uuid,
		PNG:       pngBytes,
		Status:    "pending",
		Message:   prompt,
		ExpiresAt: time.Now().Add(5 * time.Minute),
	}
	c.mu.Lock()
	c.cleanupExpiredLocked()
	c.sessions[sess.ID] = sess
	c.mu.Unlock()
	return sess, nil
}

func (c *Client) GetQRImage(sessionID string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	sess, ok := c.sessions[sessionID]
	if !ok || len(sess.PNG) == 0 {
		return nil, errors.New("酷狗二维码会话不存在或已过期")
	}
	return sess.PNG, nil
}

func (c *Client) CancelQRLogin(sessionID string) {
	c.mu.Lock()
	delete(c.sessions, sessionID)
	c.mu.Unlock()
}

// PollQRLogin checks Kugou QR authorization status via login-user.kugou.com/v2/get_userinfo_qrcode.
func (c *Client) PollQRLogin(ctx context.Context, sessionID string) (*QRSession, error) {
	c.mu.Lock()
	sess, ok := c.sessions[sessionID]
	if !ok {
		c.mu.Unlock()
		return nil, errors.New("酷狗扫码会话不存在或已失效")
	}
	if time.Now().After(sess.ExpiresAt) {
		sess.Status = "expired"
		sess.Message = "二维码已过期，请重新获取"
		cp := *sess
		c.mu.Unlock()
		return &cp, nil
	}
	if sess.Status == "completed" {
		cp := *sess
		c.mu.Unlock()
		return &cp, nil
	}
	qrKey, mid, uuid := sess.QRKey, sess.MID, sess.UUID
	appID, clientVer, _, _ := normalizeKugouApp(sess.AppID)
	c.mu.Unlock()

	params := map[string]string{
		"appid":      appID,
		"clienttime": strconv.FormatInt(time.Now().UnixMilli(), 10),
		"clientver":  clientVer,
		"dfid":       "-",
		"mid":        mid,
		"plat":       "4",
		"qrcode":     qrKey,
		"srcappid":   kgSrcAppID,
		"uuid":       uuid,
	}
	params["signature"] = SignWebParams(params, "")
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://login-user.kugou.com/v2/get_userinfo_qrcode?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Status int `json:"status"`
		Data   struct {
			Status   int    `json:"status"`
			Token    string `json:"token"`
			UserID   any    `json:"userid"`
			Nickname string `json:"nickname"`
			Pic      string `json:"pic"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	sess, ok = c.sessions[sessionID]
	if !ok {
		return nil, errors.New("酷狗扫码会话已取消")
	}
	switch parsed.Data.Status {
	case 0:
		sess.Status = "expired"
		sess.Message = "二维码已过期，请刷新重试"
	case 1:
		sess.Status = "pending"
		sess.Message = "等待酷狗音乐 App 扫码"
	case 2:
		sess.Status = "scanned"
		sess.Message = "已扫码，请在手机端点击确认登录"
	case 4:
		uid := strings.TrimSpace(fmt.Sprint(parsed.Data.UserID))
		if f, ok := parsed.Data.UserID.(float64); ok {
			uid = strconv.FormatInt(int64(f), 10)
		}
		sess.Status = "completed"
		sess.Message = "酷狗登录成功"
		sess.UserID = uid
		sess.Token = strings.TrimSpace(parsed.Data.Token)
		sess.Nickname = strings.TrimSpace(parsed.Data.Nickname)
		sess.AvatarURL = strings.TrimSpace(parsed.Data.Pic)
	default:
		sess.Status = "pending"
		sess.Message = "等待扫码确认"
	}
	cp := *sess
	return &cp, nil
}

func (c *Client) cleanupExpiredLocked() {
	now := time.Now()
	for k, v := range c.sessions {
		if now.After(v.ExpiresAt.Add(2 * time.Minute)) {
			delete(c.sessions, k)
		}
	}
}

// VerifyAccount verifies a Kugou userid/token pair against gateway.kugou.com (defaulting to standard appid=1005).
func (c *Client) VerifyAccount(ctx context.Context, userID, token string) (nickname, avatar string, vipLevel int, vipLabel string, valid bool, err error) {
	return c.VerifyAccountWithApp(ctx, kgAppID, userID, token, "", "")
}

// VerifyAccountWithApp verifies a Kugou userid/token pair for either Lite (3116) or Standard (1005) appid.
func (c *Client) VerifyAccountWithApp(ctx context.Context, appID, userID, token, mid, dfid string) (nickname, avatar string, vipLevel int, vipLabel string, valid bool, err error) {
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	if userID == "" || token == "" {
		return "", "", 0, "", false, errors.New("酷狗凭据缺少 userid 或 token")
	}
	useApp, _, _, isLite := normalizeKugouApp(appID)
	if uv, uErr := c.GetUnionVIPWithApp(ctx, useApp, userID, token, mid, dfid); uErr == nil {
		label := uv.Label
		if label == "" {
			if isLite {
				label = "酷狗概念版已认证"
			} else {
				label = "酷狗已认证"
			}
		}
		return "酷狗用户 " + userID, "", uv.Level, label, true, nil
	}
	pls, pErr := c.GetUserPlaylistsWithApp(ctx, useApp, userID, token)
	if pErr != nil {
		return "", "", 0, "", false, pErr
	}
	_ = pls
	if isLite {
		return "酷狗用户 " + userID, "", 0, "酷狗概念版已认证", true, nil
	}
	return "酷狗用户 " + userID, "", 0, "酷狗已认证", true, nil
}

// GetUserPlaylists fetches a user's created and collected playlists via gateway.kugou.com/v7/get_all_list.
func (c *Client) GetUserPlaylists(ctx context.Context, userID, token string) ([]RemotePlaylist, error) {
	return c.GetUserPlaylistsWithApp(ctx, kgAppID, userID, token)
}

// GetUserPlaylistsWithApp fetches a user's playlists using the matching appid (1005 standard or 3116 Lite).
func (c *Client) GetUserPlaylistsWithApp(ctx context.Context, appID, userID, token string) ([]RemotePlaylist, error) {
	uidNum, _ := strconv.ParseInt(strings.TrimSpace(userID), 10, 64)
	if uidNum <= 0 || strings.TrimSpace(token) == "" {
		return nil, errors.New("酷狗账号凭据不完整")
	}
	useApp, useVer, _, _ := normalizeKugouApp(appID)
	mid := randomHex(16)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	payload := map[string]any{
		"userid":    uidNum,
		"token":     token,
		"total_ver": 979,
		"type":      2,
		"page":      1,
		"pagesize":  50,
	}
	bodyBytes, _ := json.Marshal(payload)
	bodyStr := string(bodyBytes)

	params := map[string]string{
		"appid":      useApp,
		"clienttime": ts,
		"clientver":  useVer,
		"dfid":       "-",
		"mid":        mid,
		"plat":       "1",
		"token":      token,
		"userid":     strconv.FormatInt(uidNum, 10),
	}
	params["signature"] = SignAndroidParamsForApp(useApp, params, bodyStr)
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://gateway.kugou.com/v7/get_all_list?"+q.Encode(), bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Android14-1070-11440-130-0-NetMusic-wifi")
	req.Header.Set("x-router", "cloudlist.service.kugou.com")

	resp, err := c.httpClient(12 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Status  int    `json:"status"`
		ErrCode int    `json:"err_code"`
		Error   string `json:"error"`
		Data    struct {
			Info []struct {
				ListID             int64  `json:"listid"`
				GlobalCollectionID string `json:"global_collection_id"`
				Name               string `json:"name"`
				Pic                string `json:"pic"`
				Count              int    `json:"count"`
			} `json:"info"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if parsed.Status != 1 && parsed.ErrCode != 0 {
		return nil, fmt.Errorf("酷狗歌单接口返回错误 (%d): %s", parsed.ErrCode, parsed.Error)
	}

	out := make([]RemotePlaylist, 0, len(parsed.Data.Info))
	for _, it := range parsed.Data.Info {
		gid := strings.TrimSpace(it.GlobalCollectionID)
		id := gid
		if id == "" {
			id = strconv.FormatInt(it.ListID, 10)
		}
		if id == "" || id == "0" {
			continue
		}
		cover := strings.ReplaceAll(strings.TrimSpace(it.Pic), "{size}", "400")
		out = append(out, RemotePlaylist{
			ID:        id,
			GlobalID:  gid,
			Name:      strings.TrimSpace(it.Name),
			CoverURL:  cover,
			SongCount: it.Count,
		})
	}
	return out, nil
}

type kgPlaylistSongItem struct {
	Hash      string `json:"hash"`
	Name      string `json:"name"`
	AlbumID   string `json:"album_id"`
	AlbumInfo struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"albuminfo"`
	Timelen    int    `json:"timelen"`
	Cover      string `json:"cover"`
	TransParam struct {
		UnionCover string `json:"union_cover"`
	} `json:"trans_param"`
	RelateGoods []struct {
		Hash    string `json:"hash"`
		Bitrate int    `json:"bitrate"`
		Level   int    `json:"level"`
	} `json:"relate_goods"`
	SingerInfo []struct {
		Name string `json:"name"`
	} `json:"singerinfo"`
}

func convertKugouPlaylistSongs(items []kgPlaylistSongItem, seen map[string]struct{}) []domain.Track {
	if seen == nil {
		seen = map[string]struct{}{}
	}
	tracks := make([]domain.Track, 0, len(items))
	for _, s := range items {
		h := strings.TrimSpace(s.Hash)
		if h == "" {
			continue
		}
		key := strings.ToUpper(h)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		name := strings.TrimSpace(s.Name)
		artists := make([]string, 0, len(s.SingerInfo))
		for _, si := range s.SingerInfo {
			if n := strings.TrimSpace(si.Name); n != "" {
				artists = append(artists, n)
			}
		}
		if idx := strings.Index(name, " - "); idx > 0 {
			if len(artists) == 0 {
				artists = domain.SplitSingers(name[:idx])
			}
			name = strings.TrimSpace(name[idx+3:])
		}
		dur := s.Timelen
		if dur > 10000 {
			dur = dur / 1000
		}
		albumID := strings.TrimSpace(s.AlbumID)
		if albumID == "" && s.AlbumInfo.ID > 0 {
			albumID = strconv.FormatInt(s.AlbumInfo.ID, 10)
		}
		cover := strings.TrimSpace(s.Cover)
		if cover == "" {
			cover = strings.TrimSpace(s.TransParam.UnionCover)
		}
		cover = strings.ReplaceAll(cover, "{size}", "400")

		var hqHash, sqHash string
		for _, rg := range s.RelateGoods {
			rh := strings.TrimSpace(rg.Hash)
			if rh == "" {
				continue
			}
			if hqHash == "" && (rg.Level == 4 || rg.Bitrate == 320) {
				hqHash = rh
			}
			if sqHash == "" && (rg.Level == 5 || (rg.Bitrate > 320 && rg.Bitrate < 1500)) {
				sqHash = rh
			}
		}
		meta := map[string]string{"hash": h, "albumId": albumID}
		if hqHash != "" {
			meta["hqHash"] = hqHash
		}
		if sqHash != "" {
			meta["sqHash"] = sqHash
		}

		tr := domain.Track{
			Source:             domain.SourceKG,
			ID:                 h,
			Mid:                h,
			Name:               name,
			Artists:            artists,
			ArtistText:         strings.Join(artists, " / "),
			Album:              strings.TrimSpace(s.AlbumInfo.Name),
			AlbumID:            albumID,
			CoverURL:           cover,
			DurationSeconds:    dur,
			AvailableQualities: []string{"flac", "320k", "128k"},
			Meta:               meta,
		}
		tr.EnsureNormalized()
		tracks = append(tracks, tr)
	}
	return tracks
}

// GetPlaylistTracks fetches all tracks inside a Kugou global_collection_id playlist (with pagination).
func (c *Client) GetPlaylistTracks(ctx context.Context, globalID, userID, token string) ([]domain.Track, error) {
	pl, err := c.getPlaylistDetail(ctx, globalID, userID, token)
	if err != nil {
		return nil, err
	}
	return pl.Tracks, nil
}

func (c *Client) getPlaylistDetail(ctx context.Context, globalID, userID, token string) (RemotePlaylist, error) {
	globalID = strings.TrimSpace(globalID)
	if globalID == "" {
		return RemotePlaylist{}, errors.New("缺少酷狗歌单 global_collection_id")
	}
	const (
		pageSize = 200
		maxPages = 15 // up to 3000 tracks
	)
	mid := randomHex(16)
	var (
		tracks     []domain.Track
		seen       = map[string]struct{}{}
		plName     string
		plCover    string
		totalCount int
	)

	for page := 0; page < maxPages; page++ {
		beginIdx := page * pageSize
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		params := map[string]string{
			"appid":                kgAppID,
			"area_code":            "1",
			"begin_idx":            strconv.Itoa(beginIdx),
			"clienttime":           ts,
			"clientver":            kgClientVer,
			"dfid":                 "-",
			"extend_fields":        "abtags,hot_cmt,popularization",
			"global_collection_id": globalID,
			"mid":                  mid,
			"mode":                 "1",
			"pagesize":             strconv.Itoa(pageSize),
			"personal_switch":      "1",
			"plat":                 "1",
			"type":                 "1",
		}
		if userID != "" && token != "" {
			params["userid"] = userID
			params["token"] = token
		}
		params["signature"] = SignAndroidParams(params, "")
		q := url.Values{}
		for k, v := range params {
			q.Set(k, v)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.gatewayBase()+"/pubsongs/v2/get_other_list_file_nofilt?"+q.Encode(), nil)
		if err != nil {
			if len(tracks) > 0 {
				break
			}
			return RemotePlaylist{}, err
		}
		req.Header.Set("User-Agent", "Android14-1070-11440-130-0-NetMusic-wifi")
		resp, err := c.httpClient(12 * time.Second).Do(req)
		if err != nil {
			if len(tracks) > 0 {
				break
			}
			return RemotePlaylist{}, err
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			if len(tracks) > 0 {
				break
			}
			return RemotePlaylist{}, readErr
		}

		var parsed struct {
			Status int `json:"status"`
			Data   struct {
				Count    int `json:"count"`
				ListInfo struct {
					Name  string `json:"name"`
					Pic   string `json:"pic"`
					Count int    `json:"count"`
				} `json:"list_info"`
				Songs []kgPlaylistSongItem `json:"songs"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			if len(tracks) > 0 {
				break
			}
			return RemotePlaylist{}, err
		}
		if page == 0 {
			plName = strings.TrimSpace(parsed.Data.ListInfo.Name)
			plCover = strings.ReplaceAll(strings.TrimSpace(parsed.Data.ListInfo.Pic), "{size}", "400")
			totalCount = parsed.Data.Count
			if totalCount <= 0 {
				totalCount = parsed.Data.ListInfo.Count
			}
		}
		if len(parsed.Data.Songs) == 0 {
			break
		}
		if cap(tracks) == 0 && totalCount > 0 {
			capHint := totalCount
			if capHint > pageSize*maxPages {
				capHint = pageSize * maxPages
			}
			tracks = make([]domain.Track, 0, capHint)
		}

		tracks = append(tracks, convertKugouPlaylistSongs(parsed.Data.Songs, seen)...)

		if len(parsed.Data.Songs) < pageSize {
			break
		}
		if totalCount > 0 && beginIdx+len(parsed.Data.Songs) >= totalCount {
			break
		}
	}

	return RemotePlaylist{
		ID:        globalID,
		GlobalID:  globalID,
		Name:      plName,
		CoverURL:  plCover,
		SongCount: len(tracks),
		Tracks:    tracks,
	}, nil
}

var (
	kgSpecialIDRe  = regexp.MustCompile(`(?:special/single/|global_collection_id=|collection_)([a-zA-Z0-9_]+)`)
	kgCodeInTextRe = regexp.MustCompile(`酷狗码[^0-9]{0,12}(\d{5,12})`)
	kgURLInTextRe  = regexp.MustCompile(`https?://[^\s"'<>]+kugou\.com[^\s"'<>]*`)
	kgPureDigitsRe = regexp.MustCompile(`^\d{5,12}$`)
	kgCollectionRe = regexp.MustCompile(`collection_[0-9]+_[0-9]+_[0-9]+_[0-9]+`)
	kgGCIDRe       = regexp.MustCompile(`gcid_([0-9a-zA-Z]+)`)
)

// decodeKugouGCID decodes Kugou's mobile share playlist ID (e.g. "gcid_3z1f5drp1z3z080")
// into its underlying global_collection_id ("collection_3_2634188201_3_0").
// Kugou encodes each numeric component in base-35 (0-9a-y), joins them with 'z',
// and appends a 2-character checksum suffix.
func decodeKugouGCID(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(s, "gcid_") {
		s = s[5:]
	}
	parts := strings.Split(s, "z")
	if len(parts) < 4 {
		return "", false
	}
	p0, err0 := strconv.ParseInt(parts[0], 35, 64)
	p1, err1 := strconv.ParseInt(parts[1], 35, 64)
	p2, err2 := strconv.ParseInt(parts[2], 35, 64)
	if err0 != nil || err1 != nil || err2 != nil || p0 < 0 || p1 <= 0 || p2 < 0 {
		return "", false
	}
	p3Part := parts[3]
	if len(p3Part) > 2 {
		p3Part = p3Part[:len(p3Part)-2]
	} else {
		p3Part = "0"
	}
	p3, err3 := strconv.ParseInt(p3Part, 35, 64)
	if err3 != nil || p3 < 0 {
		p3 = 0
	}
	return fmt.Sprintf("collection_%d_%d_%d_%d", p0, p1, p2, p3), true
}

func (c *Client) commandBase() string {
	if strings.TrimSpace(c.commandBaseURL) != "" {
		return strings.TrimRight(c.commandBaseURL, "/")
	}
	return "https://t.kugou.com"
}

type kugouCodeResult struct {
	GlobalCollectionID string
	Name               string
	CoverURL           string
	Count              int
	DirectTracks       []domain.Track
}

// ImportByKugouCode resolves strictly via Kugou's command API (no generic fallback),
// safe for auto-detecting numeric Kugou codes when no source platform was explicitly chosen.
func (c *Client) ImportByKugouCode(ctx context.Context, code string) (RemotePlaylist, error) {
	code = strings.TrimSpace(code)
	if !kgPureDigitsRe.MatchString(code) {
		return RemotePlaylist{}, errors.New("不是有效的纯数字酷狗码")
	}
	resolved, err := c.resolveKugouCode(ctx, code)
	if err != nil {
		return RemotePlaylist{}, err
	}
	return c.finishKugouImport(ctx, resolved.GlobalCollectionID, resolved)
}

// ImportPublicPlaylist resolves a Kugou share link (including gcid_ mobile URLs),
// global_collection_id, or numeric Kugou code (酷狗码).
func (c *Client) ImportPublicPlaylist(ctx context.Context, input string) (RemotePlaylist, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return RemotePlaylist{}, errors.New("请输入酷狗歌单链接、歌单 ID 或酷狗码")
	}
	gid := ""
	var codeRes kugouCodeResult
	rawURL := kgURLInTextRe.FindString(input)

	// 1. Direct global_collection_id anywhere in input (including share URLs)
	if m := kgCollectionRe.FindString(input); m != "" {
		gid = m
	} else if m := kgGCIDRe.FindString(input); m != "" {
		// 2. Kugou encoded gcid_ ID (e.g. https://m.kugou.com/songlist/gcid_3z1f5drp1z3z080/...)
		if decoded, ok := decodeKugouGCID(m); ok {
			gid = decoded
		}
	} else if m := kgCodeInTextRe.FindStringSubmatch(input); len(m) == 2 {
		// 3. Copy-pasted Kugou share text such as "酷狗码：40532997"
		if resolved, rErr := c.resolveKugouCode(ctx, m[1]); rErr == nil {
			codeRes = resolved
			gid = resolved.GlobalCollectionID
		} else {
			gid = "collection_3_" + m[1] + "_0_0"
		}
	} else if rawURL != "" {
		// 4. Kugou URL or short share link (e.g. t1.kugou.com / m.kugou.com / www.kugou.com)
		if m := kgSpecialIDRe.FindStringSubmatch(rawURL); len(m) == 2 {
			gid = m[1]
			if !strings.HasPrefix(gid, "collection_") {
				gid = "collection_3_" + gid + "_0_0"
			}
		} else {
			shareRes, resolvedCode := c.resolveKugouShareURL(ctx, rawURL)
			if shareRes.GlobalCollectionID != "" || len(shareRes.DirectTracks) > 0 {
				codeRes = shareRes
				gid = shareRes.GlobalCollectionID
			} else if resolvedCode != "" {
				if resolved, rErr := c.resolveKugouCode(ctx, resolvedCode); rErr == nil {
					codeRes = resolved
					gid = resolved.GlobalCollectionID
				}
			}
		}
	} else if m := kgSpecialIDRe.FindStringSubmatch(input); len(m) == 2 {
		gid = m[1]
		if !strings.HasPrefix(gid, "collection_") {
			gid = "collection_3_" + gid + "_0_0"
		}
	} else if _, err := strconv.ParseInt(input, 10, 64); err == nil {
		// 5. Pure numeric Kugou code (酷狗码) via t.kugou.com/command/, falling back to collection_3_<id>_0_0
		if resolved, rErr := c.resolveKugouCode(ctx, input); rErr == nil {
			codeRes = resolved
			gid = resolved.GlobalCollectionID
		} else {
			gid = "collection_3_" + input + "_0_0"
		}
	} else {
		gid = input
	}

	pl, err := c.finishKugouImport(ctx, gid, codeRes)
	if err == nil {
		return pl, nil
	}
	// Fallback: if a gcid_ URL's base-35 decode yielded no tracks, fetch the m.kugou.com SSR share page directly.
	fallbackURL := rawURL
	if fallbackURL == "" {
		if m := kgGCIDRe.FindString(input); m != "" {
			fallbackURL = "https://m.kugou.com/songlist/" + m + "/"
		}
	}
	if fallbackURL != "" && len(codeRes.DirectTracks) == 0 {
		shareRes, resolvedCode := c.resolveKugouShareURL(ctx, fallbackURL)
		if shareRes.GlobalCollectionID != "" && shareRes.GlobalCollectionID != gid {
			if pl2, err2 := c.finishKugouImport(ctx, shareRes.GlobalCollectionID, shareRes); err2 == nil {
				return pl2, nil
			}
		}
		if len(shareRes.DirectTracks) > 0 {
			return c.finishKugouImport(ctx, "", shareRes)
		}
		if resolvedCode != "" {
			if resolved, rErr := c.resolveKugouCode(ctx, resolvedCode); rErr == nil {
				if pl2, err2 := c.finishKugouImport(ctx, resolved.GlobalCollectionID, resolved); err2 == nil {
					return pl2, nil
				}
			}
		}
	}
	return RemotePlaylist{}, err
}

func (c *Client) finishKugouImport(ctx context.Context, gid string, codeRes kugouCodeResult) (RemotePlaylist, error) {
	var detail RemotePlaylist
	if strings.TrimSpace(gid) != "" {
		var err error
		detail, err = c.getPlaylistDetail(ctx, gid, "", "")
		if err != nil && len(codeRes.DirectTracks) == 0 {
			return RemotePlaylist{}, err
		}
	}
	tracks := detail.Tracks
	if len(tracks) == 0 && len(codeRes.DirectTracks) > 0 {
		tracks = codeRes.DirectTracks
	}
	if len(tracks) == 0 {
		return RemotePlaylist{}, errors.New("未从该酷狗歌单/酷狗码解析到歌曲，请检查链接或使用酷狗扫码登录导入个人歌单")
	}
	name := strings.TrimSpace(detail.Name)
	if name == "" {
		name = strings.TrimSpace(codeRes.Name)
	}
	if name == "" {
		name = "酷狗导入歌单"
	}
	cover := strings.TrimSpace(detail.CoverURL)
	if cover == "" {
		cover = strings.TrimSpace(codeRes.CoverURL)
	}
	id := strings.TrimSpace(gid)
	if id == "" {
		id = strings.TrimSpace(codeRes.GlobalCollectionID)
	}
	return RemotePlaylist{
		ID:        id,
		GlobalID:  id,
		Name:      name,
		CoverURL:  cover,
		SongCount: len(tracks),
		Tracks:    tracks,
	}, nil
}

func extractWindowOutputJSON(html string) []byte {
	idx := strings.Index(html, "window.$output")
	if idx < 0 {
		return nil
	}
	sub := html[idx:]
	start := strings.IndexByte(sub, '{')
	if start < 0 {
		return nil
	}
	sub = sub[start:]
	depth := 0
	inStr := false
	escaped := false
	for i := 0; i < len(sub); i++ {
		ch := sub[i]
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return []byte(sub[:i+1])
			}
		}
	}
	return nil
}

func (c *Client) resolveKugouShareURL(ctx context.Context, rawURL string) (res kugouCodeResult, code string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return kugouCodeResult{}, ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1")
	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return kugouCodeResult{}, ""
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL := resp.Request.URL.String()
		if m := kgCollectionRe.FindString(finalURL); m != "" {
			res.GlobalCollectionID = m
			return res, ""
		}
		if m := kgGCIDRe.FindString(finalURL); m != "" {
			if decoded, ok := decodeKugouGCID(m); ok {
				res.GlobalCollectionID = decoded
			}
		}
		if res.GlobalCollectionID == "" {
			if m := kgSpecialIDRe.FindStringSubmatch(finalURL); len(m) == 2 {
				id := m[1]
				if !strings.HasPrefix(id, "collection_") {
					id = "collection_3_" + id + "_0_0"
				}
				res.GlobalCollectionID = id
				return res, ""
			}
		}
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	text := string(body)

	// Parse mobile share page hydration payload `window.$output = {...}` when present.
	if rawJSON := extractWindowOutputJSON(text); len(rawJSON) > 0 {
		var out struct {
			EncodeGIC          string `json:"encode_gic"`
			GlobalCollectionID string `json:"global_collection_id"`
			SrcGID             string `json:"src_gid"`
			CopyGID            string `json:"copy_gid"`
			Info               struct {
				ListInfo struct {
					GlobalCollectionID string `json:"global_collection_id"`
					ListCreateGID      string `json:"list_create_gid"`
					Name               string `json:"name"`
					Pic                string `json:"pic"`
					Count              int    `json:"count"`
				} `json:"listinfo"`
				Songs []kgPlaylistSongItem `json:"songs"`
			} `json:"info"`
		}
		if json.Unmarshal(rawJSON, &out) == nil {
			for _, cand := range []string{
				out.GlobalCollectionID,
				out.Info.ListInfo.GlobalCollectionID,
				out.Info.ListInfo.ListCreateGID,
				out.SrcGID,
				out.CopyGID,
			} {
				if v := strings.TrimSpace(cand); v != "" {
					res.GlobalCollectionID = v
					break
				}
			}
			if res.GlobalCollectionID == "" && strings.TrimSpace(out.EncodeGIC) != "" {
				if decoded, ok := decodeKugouGCID(out.EncodeGIC); ok {
					res.GlobalCollectionID = decoded
				}
			}
			res.Name = strings.TrimSpace(out.Info.ListInfo.Name)
			res.CoverURL = strings.ReplaceAll(strings.TrimSpace(out.Info.ListInfo.Pic), "{size}", "400")
			res.Count = out.Info.ListInfo.Count
			if len(out.Info.Songs) > 0 {
				res.DirectTracks = convertKugouPlaylistSongs(out.Info.Songs, nil)
			}
			if res.GlobalCollectionID != "" || len(res.DirectTracks) > 0 {
				return res, ""
			}
		}
	}

	if res.GlobalCollectionID == "" {
		if m := kgCollectionRe.FindString(text); m != "" {
			res.GlobalCollectionID = m
			return res, ""
		}
		if m := kgGCIDRe.FindString(text); m != "" {
			if decoded, ok := decodeKugouGCID(m); ok {
				res.GlobalCollectionID = decoded
				return res, ""
			}
		}
	}
	if m := kgCodeInTextRe.FindStringSubmatch(text); len(m) == 2 {
		return res, m[1]
	}
	return res, ""
}

func rawJSONString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return strings.TrimSpace(s)
	}
	var n json.Number
	if json.Unmarshal(trimmed, &n) == nil {
		return strings.TrimSpace(n.String())
	}
	return strings.Trim(string(trimmed), `" `)
}

func (c *Client) resolveKugouCode(ctx context.Context, code string) (kugouCodeResult, error) {
	code = strings.TrimSpace(code)
	// Kugou's /command/ API expects `data` to be the raw numeric Kugou code string
	// paired with the signed fixed (appid, clientver, mid, clienttime, key) tuple.
	body := map[string]any{
		"appid":      1001,
		"clientver":  9020,
		"mid":        "21511157a05844bd085308bc76ef3343",
		"clienttime": 640612895,
		"key":        "36164c4015e704673c588ee202b9ecb8",
		"data":       code,
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.commandBase()+"/command/", bytes.NewReader(b))
	if err != nil {
		return kugouCodeResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return kugouCodeResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return kugouCodeResult{}, err
	}
	var envelope struct {
		Status  int             `json:"status"`
		ErrCode int             `json:"err_code"`
		Error   string          `json:"error"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return kugouCodeResult{}, err
	}
	trimmedData := bytes.TrimSpace(envelope.Data)
	if envelope.Status != 1 || len(trimmedData) == 0 || trimmedData[0] != '{' {
		return kugouCodeResult{}, fmt.Errorf("kugou command failed (status=%d err_code=%d): %s", envelope.Status, envelope.ErrCode, envelope.Error)
	}
	var payload struct {
		Info struct {
			Name               string          `json:"name"`
			Img                string          `json:"img"`
			ImgSize            string          `json:"img_size"`
			Count              int             `json:"count"`
			ID                 json.RawMessage `json:"id"`
			UserID             json.RawMessage `json:"userid"`
			GlobalCollectionID string          `json:"global_collection_id"`
			CopyGCID           string          `json:"copy_gcid"`
		} `json:"info"`
		List []struct {
			Hash     string `json:"hash"`
			FileName string `json:"filename"`
			Name     string `json:"name"`
			AlbumID  string `json:"album_id"`
			Duration int    `json:"duration"`
			Timelen  int    `json:"timelen"`
		} `json:"list"`
	}
	if err := json.Unmarshal(trimmedData, &payload); err != nil {
		return kugouCodeResult{}, err
	}
	gid := strings.TrimSpace(payload.Info.GlobalCollectionID)
	if gid == "" {
		gid = strings.TrimSpace(payload.Info.CopyGCID)
	}
	if gid == "" {
		uid := rawJSONString(payload.Info.UserID)
		lid := rawJSONString(payload.Info.ID)
		if uid != "" && uid != "0" && lid != "" && lid != "0" {
			gid = fmt.Sprintf("collection_3_%s_%s_0", uid, lid)
		}
	}
	cover := strings.TrimSpace(payload.Info.ImgSize)
	if cover == "" {
		cover = strings.TrimSpace(payload.Info.Img)
	}
	cover = strings.ReplaceAll(cover, "{size}", "400")

	direct := make([]domain.Track, 0, len(payload.List))
	for _, it := range payload.List {
		h := strings.TrimSpace(it.Hash)
		if h == "" {
			continue
		}
		rawName := strings.TrimSpace(it.Name)
		if rawName == "" {
			rawName = strings.TrimSpace(it.FileName)
		}
		var artists []string
		songName := rawName
		if idx := strings.Index(rawName, " - "); idx > 0 {
			artists = domain.SplitSingers(rawName[:idx])
			songName = strings.TrimSpace(rawName[idx+3:])
		}
		dur := it.Duration
		if dur <= 0 {
			dur = it.Timelen
		}
		if dur > 10000 {
			dur = dur / 1000
		}
		tr := domain.Track{
			Source:             domain.SourceKG,
			ID:                 h,
			Mid:                h,
			Name:               songName,
			Artists:            artists,
			ArtistText:         strings.Join(artists, " / "),
			AlbumID:            strings.TrimSpace(it.AlbumID),
			DurationSeconds:    dur,
			AvailableQualities: []string{"flac", "320k", "128k"},
			Meta:               map[string]string{"hash": h, "albumId": strings.TrimSpace(it.AlbumID)},
		}
		tr.EnsureNormalized()
		direct = append(direct, tr)
	}

	if gid == "" && len(direct) == 0 {
		return kugouCodeResult{}, errors.New("not a kugou code")
	}
	return kugouCodeResult{
		GlobalCollectionID: gid,
		Name:               strings.TrimSpace(payload.Info.Name),
		CoverURL:           cover,
		Count:              payload.Info.Count,
		DirectTracks:       direct,
	}, nil
}

// Search performs zero-JS pure-Go Kugou public song search.
func (c *Client) Search(ctx context.Context, query string, page, pageSize int) (domain.SearchResult, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = 20
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	mid := randomHex(16)
	params := map[string]string{
		"appid":        "1014",
		"bitrate":      "0",
		"callback":     "",
		"clienttime":   ts,
		"clientver":    "1000",
		"dfid":         "-",
		"filter":       "10",
		"inputtype":    "0",
		"iscorrection": "1",
		"isfuzzy":      "0",
		"keyword":      strings.TrimSpace(query),
		"mid":          mid,
		"page":         strconv.Itoa(page),
		"pagesize":     strconv.Itoa(pageSize),
		"platform":     "WebFilter",
		"privilege_filter": "0",
		"srcappid":     kgSrcAppID,
		"token":        "",
		"userid":       "0",
		"uuid":         mid,
	}
	params["signature"] = SignWebParams(params, "")
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://complexsearch.kugou.com/v2/search/song?"+q.Encode(), nil)
	if err != nil {
		return domain.SearchResult{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://www.kugou.com/")

	resp, err := c.httpClient(6 * time.Second).Do(req)
	if err != nil {
		return domain.SearchResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return domain.SearchResult{}, err
	}
	var parsed struct {
		Data struct {
			Total int `json:"total"`
			Lists []struct {
				FileHash   string `json:"FileHash"`
				HQFileHash string `json:"HQFileHash"`
				SQFileHash string `json:"SQFileHash"`
				SongName   string `json:"SongName"`
				SingerName string `json:"SingerName"`
				AlbumName  string `json:"AlbumName"`
				AlbumID    string `json:"AlbumID"`
				Duration   int    `json:"Duration"`
				Image      string `json:"Image"`
			} `json:"lists"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.SearchResult{}, err
	}
	items := make([]domain.Track, 0, len(parsed.Data.Lists))
	for _, it := range parsed.Data.Lists {
		h := strings.TrimSpace(it.FileHash)
		if h == "" {
			continue
		}
		name := stripEmTags(it.SongName)
		singer := stripEmTags(it.SingerName)
		tr := domain.Track{
			Source:             domain.SourceKG,
			ID:                 h,
			Mid:                h,
			Name:               name,
			ArtistText:         singer,
			Artists:            domain.SplitSingers(singer),
			Album:              stripEmTags(it.AlbumName),
			AlbumID:            strings.TrimSpace(it.AlbumID),
			CoverURL:           strings.ReplaceAll(strings.TrimSpace(it.Image), "{size}", "400"),
			DurationSeconds:    it.Duration,
			AvailableQualities: []string{"flac", "320k", "128k"},
			Meta:               map[string]string{"hash": h, "hqHash": strings.TrimSpace(it.HQFileHash), "sqHash": strings.TrimSpace(it.SQFileHash), "albumId": it.AlbumID},
		}
		tr.EnsureNormalized()
		items = append(items, tr)
	}
	return domain.SearchResult{
		Source:   domain.SourceKG,
		Query:    query,
		Page:     page,
		PageSize: pageSize,
		Total:    parsed.Data.Total,
		HasMore:  page*pageSize < parsed.Data.Total,
		Items:    items,
	}, nil
}

func stripEmTags(s string) string {
	s = strings.ReplaceAll(s, "<em>", "")
	s = strings.ReplaceAll(s, "</em>", "")
	return strings.TrimSpace(s)
}

func (c *Client) krcSearchBase() string {
	if strings.TrimSpace(c.krcSearchBaseURL) != "" {
		return strings.TrimRight(c.krcSearchBaseURL, "/")
	}
	return "https://krcs.kugou.com"
}

func (c *Client) lyricDownBase() string {
	if strings.TrimSpace(c.lyricDownBaseURL) != "" {
		return strings.TrimRight(c.lyricDownBaseURL, "/")
	}
	return "https://lyrics.kugou.com"
}

// SetLyricTestServerForTest configures local httptest endpoints for unit tests.
func (c *Client) SetLyricTestServerForTest(baseURL string, hc *http.Client) {
	c.krcSearchBaseURL = baseURL
	c.lyricDownBaseURL = baseURL
	c.testClient = hc
}

var kgHexHashRe = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

type kgLyricCandidate struct {
	ID        string `json:"id"`
	AccessKey string `json:"accesskey"`
	Song      string `json:"song"`
	Singer    string `json:"singer"`
}

func (c *Client) searchLyricCandidates(ctx context.Context, hash, keyword string, durationMs int) ([]kgLyricCandidate, error) {
	q := url.Values{
		"ver":     {"1"},
		"man":     {"yes"},
		"client":  {"mobi"},
		"keyword": {strings.TrimSpace(keyword)},
		"hash":    {strings.TrimSpace(hash)},
	}
	if durationMs > 0 {
		q.Set("duration", strconv.Itoa(durationMs))
	} else {
		q.Set("duration", "")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.krcSearchBase()+"/search?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://www.kugou.com/")

	resp, err := c.httpClient(6 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Candidates []kgLyricCandidate `json:"candidates"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return nil, err
	}
	return parsed.Candidates, nil
}

func (c *Client) downloadLyricContent(ctx context.Context, id, accessKey, format string) (string, error) {
	q := url.Values{
		"ver":       {"1"},
		"client":    {"pc"},
		"id":        {strings.TrimSpace(id)},
		"accesskey": {strings.TrimSpace(accessKey)},
		"fmt":       {format},
		"charset":   {"utf8"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.lyricDownBase()+"/download?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://www.kugou.com/")

	resp, err := c.httpClient(6 * time.Second).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	var parsed struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return "", err
	}
	return strings.TrimSpace(parsed.Content), nil
}

// GetLyrics fetches zero-JS Kugou lyrics (preferring KRC for word-by-word/translation/romanization,
// falling back to plain LRC) by song hash and/or keyword.
func (c *Client) GetLyrics(ctx context.Context, track domain.Track) (domain.Lyrics, error) {
	var hash string
	for _, cand := range []string{
		track.Meta["hash"],
		track.Meta["sqHash"],
		track.Meta["hqHash"],
		track.ID,
		track.Mid,
	} {
		cand = strings.TrimSpace(cand)
		if kgHexHashRe.MatchString(cand) {
			hash = cand
			break
		}
	}
	kw := strings.TrimSpace(track.Name)
	if artist := strings.TrimSpace(track.EffectiveArtist()); artist != "" && kw != "" {
		kw = artist + " - " + kw
	}
	if hash == "" && kw == "" {
		return domain.Lyrics{}, errors.New("missing kugou song hash and keyword")
	}

	durMs := 0
	if track.DurationSeconds > 0 {
		durMs = track.DurationSeconds * 1000
	}

	var cands []kgLyricCandidate
	var lastErr error
	if hash != "" {
		cands, lastErr = c.searchLyricCandidates(ctx, hash, kw, durMs)
	}
	if len(cands) == 0 && kw != "" {
		if kwCands, err := c.searchLyricCandidates(ctx, "", kw, durMs); err == nil && len(kwCands) > 0 {
			cands = kwCands
		} else if err != nil && lastErr == nil {
			lastErr = err
		}
	}
	if len(cands) == 0 {
		if lastErr != nil {
			return domain.Lyrics{}, lastErr
		}
		return domain.Lyrics{Source: domain.SourceKG, TrackID: track.ID, Title: track.Name, Artist: track.EffectiveArtist()}, nil
	}

	maxTry := len(cands)
	if maxTry > 3 {
		maxTry = 3
	}
	for i := 0; i < maxTry; i++ {
		cand := cands[i]
		if strings.TrimSpace(cand.ID) == "" || strings.TrimSpace(cand.AccessKey) == "" {
			continue
		}
		title := strings.TrimSpace(track.Name)
		if title == "" {
			title = strings.TrimSpace(cand.Song)
		}
		artist := strings.TrimSpace(track.EffectiveArtist())
		if artist == "" {
			artist = strings.TrimSpace(cand.Singer)
		}
		trackID := strings.TrimSpace(track.ID)
		if trackID == "" {
			trackID = hash
		}

		// 1. Prefer KRC (supports word-by-word + translation + romanization).
		if krcB64, err := c.downloadLyricContent(ctx, cand.ID, cand.AccessKey, "krc"); err == nil && krcB64 != "" {
			if lyr, dErr := domain.DecodeKRC(krcB64); dErr == nil && strings.TrimSpace(lyr.Lyric) != "" {
				lyr.Source = domain.SourceKG
				lyr.TrackID = trackID
				lyr.SongMid = hash
				lyr.Title = title
				lyr.Artist = artist
				lyr.Lines = domain.ParseStructuredLyrics(lyr.Lyric, lyr.Translation, lyr.Romanization, lyr.WordByWord)
				return lyr, nil
			}
		}

		// 2. Fallback to standard UTF-8 base64 LRC.
		if lrcB64, err := c.downloadLyricContent(ctx, cand.ID, cand.AccessKey, "lrc"); err == nil && lrcB64 != "" {
			if rawLRC, dErr := base64.StdEncoding.DecodeString(lrcB64); dErr == nil {
				text := strings.TrimPrefix(strings.ReplaceAll(string(rawLRC), "\r\n", "\n"), "\ufeff")
				text = strings.TrimSpace(text)
				if text != "" {
					return domain.Lyrics{
						Source:  domain.SourceKG,
						TrackID: trackID,
						SongMid: hash,
						Title:   title,
						Artist:  artist,
						Lyric:   text,
						Lines:   domain.ParseStructuredLyrics(text, "", "", ""),
					}, nil
				}
			}
		}
	}
	return domain.Lyrics{Source: domain.SourceKG, TrackID: track.ID, Title: track.Name, Artist: track.EffectiveArtist()}, nil
}
