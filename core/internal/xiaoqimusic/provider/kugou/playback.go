package kugou

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
)

const (
	kugouKeyMagic     = "57ae12eb6890223e355ccfcb74edf70d"
	kugouLiteKeyMagic = "185672dd44712f60bb1736df5a377e82"
)

func (c *Client) gatewayBase() string {
	if strings.TrimSpace(c.gatewayBaseURL) != "" {
		return strings.TrimRight(c.gatewayBaseURL, "/")
	}
	return "https://gateway.kugou.com"
}

func (c *Client) webPlayBase() string {
	if strings.TrimSpace(c.webPlayBaseURL) != "" {
		return strings.TrimRight(c.webPlayBaseURL, "/")
	}
	return "https://wwwapi.kugou.com"
}

func selectKugouHashAndQuality(track domain.Track, quality string) (hash, apiQuality string) {
	normQ := domain.NormalizeQuality(quality)
	firstNonEmpty := func(vals ...string) string {
		for _, v := range vals {
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	switch normQ {
	case "master", "flac24bit", "flac":
		hash = firstNonEmpty(track.Meta["sqHash"], track.Meta["hash"], track.Mid, track.ID)
		apiQuality = "flac"
	case "320k":
		hash = firstNonEmpty(track.Meta["hqHash"], track.Meta["hash"], track.Mid, track.ID)
		apiQuality = "320"
	default:
		hash = firstNonEmpty(track.Meta["hash"], track.Mid, track.ID)
		apiQuality = "128"
	}
	return strings.ToLower(hash), apiQuality
}

// ResolvePlaybackWithAccount resolves a Kugou track playback URL using an optional VIP pool account (standard appid=1005).
func (c *Client) ResolvePlaybackWithAccount(
	ctx context.Context,
	track domain.Track,
	quality, userID, token, mid, dfid string,
) (cand *provider.PlaybackCandidate, isTrial bool, authExpired bool, err error) {
	return c.ResolvePlaybackWithAccountAndApp(ctx, track, quality, kgAppID, userID, token, mid, dfid)
}

// ResolvePlaybackWithAccountAndApp resolves a Kugou track playback URL honoring the account's appID (1005 standard or 3116 Lite).
func (c *Client) ResolvePlaybackWithAccountAndApp(
	ctx context.Context,
	track domain.Track,
	quality, appID, userID, token, mid, dfid string,
) (cand *provider.PlaybackCandidate, isTrial bool, authExpired bool, err error) {
	hash, apiQ := selectKugouHashAndQuality(track, quality)
	if hash == "" {
		return nil, false, false, errors.New("缺少酷狗歌曲 hash")
	}
	normQ := domain.NormalizeQuality(quality)
	albumID := strings.TrimSpace(track.AlbumID)
	if albumID == "" && track.Meta != nil {
		albumID = strings.TrimSpace(track.Meta["albumId"])
	}
	if albumID == "" {
		albumID = "0"
	}
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	mid = strings.TrimSpace(mid)
	if mid == "" {
		mid = randomHex(16)
	}
	dfid = strings.TrimSpace(dfid)
	if dfid == "" {
		dfid = "-"
	}
	useApp, useVer, _, isLite := normalizeKugouApp(appID)

	// 1. Authenticated Android gateway /v5/url (honors VIP userid + token).
	var gwLastErr string
	if userID != "" && token != "" {
		type gwProfile struct {
			pid      string
			keyMagic string
			youthHdr bool
		}
		profiles := []gwProfile{{pid: "2", keyMagic: kugouKeyMagic, youthHdr: false}}
		if isLite {
			profiles = []gwProfile{
				{pid: "411", keyMagic: kugouLiteKeyMagic, youthHdr: true},
				{pid: "2", keyMagic: kugouKeyMagic, youthHdr: true},
			}
		}
		for _, prof := range profiles {
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			keySum := md5.Sum([]byte(hash + prof.keyMagic + useApp + mid + userID))
			params := map[string]string{
				"album_id":   albumID,
				"appid":      useApp,
				"behavior":   "play",
				"clienttime": ts,
				"clientver":  useVer,
				"cmd":        "26",
				"dfid":       dfid,
				"hash":       hash,
				"key":        hex.EncodeToString(keySum[:]),
				"mid":        mid,
				"pid":        prof.pid,
				"pidversion": "3001",
				"quality":    apiQ,
				"token":      token,
				"userid":     userID,
				"version":    useVer,
				"vipType":    "6",
			}
			params["signature"] = SignAndroidParamsForApp(useApp, params, "")
			q := url.Values{}
			for k, v := range params {
				q.Set(k, v)
			}
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, c.gatewayBase()+"/v5/url?"+q.Encode(), nil)
			if reqErr != nil {
				gwLastErr = reqErr.Error()
				continue
			}
			if prof.youthHdr {
				applyYouthCommonHeaders(req, dfid, mid, ts)
			} else {
				req.Header.Set("User-Agent", "Android14-1070-"+useVer+"-130-0-NetMusic-wifi")
			}
			req.Header.Set("x-router", "tracker.kugou.com")
			resp, doErr := c.httpClient(6 * time.Second).Do(req)
			if doErr != nil {
				gwLastErr = doErr.Error()
				continue
			}
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
			resp.Body.Close()
			var doc struct {
				Status     int      `json:"status"`
				ErrCode    int      `json:"errcode"`
				ErrorCode  int      `json:"error_code"`
				ErrorMsg   string   `json:"error"`
				ErrMsgAlt  string   `json:"error_msg"`
				URL        []string `json:"url"`
				BackupURL  []string `json:"backupUrl"`
				FileSize   int64    `json:"fileSize"`
				IsFreePart int      `json:"is_free_part"`
			}
			if json.Unmarshal(raw, &doc) == nil {
				code := doc.ErrCode
				if code == 0 {
					code = doc.ErrorCode
				}
				errMsg := strings.TrimSpace(doc.ErrorMsg)
				if errMsg == "" {
					errMsg = strings.TrimSpace(doc.ErrMsgAlt)
				}
				if code == 20010 || strings.Contains(errMsg, "token") || strings.Contains(errMsg, "登录") {
					authExpired = true
				}
				playURL := firstHTTPURL(doc.URL, doc.BackupURL)
				if playURL != "" {
					trial := doc.IsFreePart == 1 || (doc.FileSize > 0 && doc.FileSize < 650*1024 && track.DurationSeconds >= 90)
					return &provider.PlaybackCandidate{
						ProviderName: "kugou-pool",
						Source:       domain.SourceKG,
						Quality:      normQ,
						URL:          playURL,
						Referer:      "https://www.kugou.com/",
						Size:         doc.FileSize,
					}, trial, false, nil
				}
				if code != 0 || errMsg != "" {
					gwLastErr = fmt.Sprintf("v5/url(appid=%s,pid=%s) status=%d code=%d %s", useApp, prof.pid, doc.Status, code, errMsg)
				}
			}
		}
	}

	// 2. Fallback: Kugou web play/songinfo API.
	uidVal := userID
	if uidVal == "" {
		uidVal = "0"
	}
	params := map[string]string{
		"appid":      "1014",
		"clienttime": strconv.FormatInt(time.Now().UnixMilli(), 10),
		"clientver":  "20000",
		"dfid":       dfid,
		"encode_album_audio_id": "",
		"hash":       hash,
		"mid":        mid,
		"platid":     "4",
		"srcappid":   kgSrcAppID,
		"token":      token,
		"userid":     uidVal,
		"uuid":       mid,
	}
	if albumID != "" && albumID != "0" {
		params["album_id"] = albumID
	}
	params["signature"] = SignWebParams(params, "")
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, c.webPlayBase()+"/play/songinfo?"+q.Encode(), nil)
	if reqErr != nil {
		return nil, false, authExpired, reqErr
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://www.kugou.com/")
	if userID != "" && token != "" {
		req.Header.Set("Cookie", fmt.Sprintf("kg_mid=%s; kg_dfid=%s; t=%s; KuGoo=KugooID=%s", mid, dfid, token, userID))
	}
	resp, doErr := c.httpClient(6 * time.Second).Do(req)
	if doErr != nil {
		return nil, false, authExpired, doErr
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var doc struct {
		Status  int `json:"status"`
		ErrCode int `json:"err_code"`
		Data    struct {
			PlayURL       string `json:"play_url"`
			PlayBackupURL string `json:"play_backup_url"`
			FileSize      int64  `json:"filesize"`
			IsFreePart    int    `json:"is_free_part"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, false, authExpired, fmt.Errorf("解析酷狗播放地址失败: %w", err)
	}
	if doc.ErrCode == 20010 {
		authExpired = true
	}
	playURL := strings.TrimSpace(doc.Data.PlayURL)
	if playURL == "" {
		playURL = strings.TrimSpace(doc.Data.PlayBackupURL)
	}
	if strings.HasPrefix(playURL, "http://") || strings.HasPrefix(playURL, "https://") {
		trial := doc.Data.IsFreePart == 1 || (doc.Data.FileSize > 0 && doc.Data.FileSize < 650*1024 && track.DurationSeconds >= 90)
		return &provider.PlaybackCandidate{
			ProviderName: "kugou-pool",
			Source:       domain.SourceKG,
			Quality:      normQ,
			URL:          playURL,
			Referer:      "https://www.kugou.com/",
			Size:         doc.Data.FileSize,
		}, trial, false, nil
	}
	if gwLastErr != "" {
		return nil, false, authExpired, fmt.Errorf("酷狗号池未返回可播地址(%s)", gwLastErr)
	}
	return nil, false, authExpired, errors.New("酷狗号池未返回可播地址")
}

func firstHTTPURL(lists ...[]string) string {
	for _, arr := range lists {
		for _, u := range arr {
			u = strings.TrimSpace(u)
			if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				return u
			}
		}
	}
	return ""
}
