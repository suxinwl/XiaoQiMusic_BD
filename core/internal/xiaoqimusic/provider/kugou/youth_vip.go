package kugou

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	kgYouthSignSalt  = "LnT6xpN3khm36zse0QzvmgTZ3waWdRSA"
	kgYouthAppID     = "3116"
	kgYouthClientVer = "11440"
	kgYouthSourceID  = "90139"
	kgYouthUA        = "Android15-1070-11083-46-0-DiscoveryDRADProtocol-wifi"
)

var (
	// ErrKugouRiskControl indicates Kugou returned anti-abuse risk control (e.g. error_code 20028).
	ErrKugouRiskControl = errors.New("酷狗概念版触发风控限制，请稍后或次日再试")
	// ErrKugouLoginInvalid indicates Kugou rejected userid/token.
	ErrKugouLoginInvalid = errors.New("酷狗登录凭据已失效，请重新扫码或短信登录")
	// ErrKugouAppIDMismatch indicates a standard Kugou (appid=1005) token was used on a Lite (appid=3116) endpoint (error_code=51002).
	ErrKugouAppIDMismatch = errors.New("酷狗概念版凭据不匹配(51002)：该账号当前为普通版酷狗凭据（普通版 1005 与概念版 3116 的 Token 不互通），请通过「酷狗短信（概念版）」或「酷狗概念版扫码」重新绑定后再领每日 VIP")
)

// UnionVIPStatus represents normalized Kugou VIP / Lite (Concept) VIP entitlement from /v1/get_union_vip.
type UnionVIPStatus struct {
	Active    bool   `json:"active"`
	Level     int    `json:"level"`
	Label     string `json:"label"`
	ExpiresAt int64  `json:"expiresAt"` // unix seconds
}

// YouthVIPClaimResult summarizes a single Kugou Lite daily 1-day VIP claim attempt.
type YouthVIPClaimResult struct {
	Claimed             bool           `json:"claimed"`
	AlreadyClaimedToday bool           `json:"alreadyClaimedToday"`
	Upgraded            bool           `json:"upgraded"`
	ErrorCode           int            `json:"errorCode,omitempty"`
	Message             string         `json:"message"`
	VIPStatus           UnionVIPStatus `json:"vipStatus"`
}

// SignYouthParams computes Kugou Lite (appid=3116) MD5 sandwich signature.
func SignYouthParams(params map[string]string, body string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "signature" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(kgYouthSignSalt)
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(params[k])
	}
	b.WriteString(body)
	b.WriteString(kgYouthSignSalt)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func (c *Client) youthGatewayBase() string {
	if strings.TrimSpace(c.gatewayBaseURL) != "" {
		return strings.TrimRight(c.gatewayBaseURL, "/")
	}
	return "https://gateway.kugou.com"
}

func (c *Client) vipGatewayBase() string {
	if strings.TrimSpace(c.vipBaseURL) != "" {
		return strings.TrimRight(c.vipBaseURL, "/")
	}
	if strings.TrimSpace(c.gatewayBaseURL) != "" {
		return strings.TrimRight(c.gatewayBaseURL, "/")
	}
	return "https://kugouvip.kugou.com"
}

func applyYouthCommonHeaders(req *http.Request, dfid, mid, ts string) {
	req.Header.Set("User-Agent", kgYouthUA)
	req.Header.Set("dfid", dfid)
	req.Header.Set("mid", mid)
	req.Header.Set("clienttime", ts)
	req.Header.Set("kg-rc", "1")
	req.Header.Set("kg-thash", "5d816a0")
	req.Header.Set("kg-rec", "1")
	req.Header.Set("kg-rf", "B9EDA08A64250DEFFBCADDEE00F8F25F")
}

func parseKugouTime(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0" || strings.HasPrefix(raw, "0000-") || strings.HasPrefix(raw, "1970-") {
		return 0
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if n > 1e12 {
			return n / 1000
		}
		if n > 0 {
			return n
		}
		return 0
	}
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, loc); err == nil {
			if layout == "2006-01-02" {
				t = t.Add(24*time.Hour - time.Second)
			}
			return t.Unix()
		}
	}
	return 0
}

// GetUnionVIP queries Kugou's /v1/get_union_vip (Lite appid=3116) for real VIP & Concept VIP expiry.
func (c *Client) GetUnionVIP(ctx context.Context, userID, token, mid, dfid string) (UnionVIPStatus, error) {
	return c.GetUnionVIPWithApp(ctx, kgYouthAppID, userID, token, mid, dfid)
}

// GetUnionVIPWithApp queries https://kugouvip.kugou.com/v1/get_union_vip honoring the account's appID (3116 Lite or 1005 Standard).
func (c *Client) GetUnionVIPWithApp(ctx context.Context, appID, userID, token, mid, dfid string) (UnionVIPStatus, error) {
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	if userID == "" || token == "" {
		return UnionVIPStatus{}, ErrKugouLoginInvalid
	}
	if strings.TrimSpace(mid) == "" {
		mid = randomHex(16)
	}
	if strings.TrimSpace(dfid) == "" {
		dfid = "-"
	}
	useApp, useVer, _, _ := normalizeKugouApp(appID)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	params := map[string]string{
		"appid":             useApp,
		"busi_type":         "concept",
		"clienttime":        ts,
		"clientver":         useVer,
		"dfid":              dfid,
		"mid":               mid,
		"opt_product_types": "dvip,qvip",
		"product_type":      "svip",
		"token":             token,
		"userid":            userID,
		"uuid":              "-",
	}
	params["signature"] = SignAndroidParamsForApp(useApp, params, "")
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.vipGatewayBase()+"/v1/get_union_vip?"+q.Encode(), nil)
	if err != nil {
		return UnionVIPStatus{}, err
	}
	applyYouthCommonHeaders(req, dfid, mid, ts)

	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return UnionVIPStatus{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return UnionVIPStatus{}, err
	}

	var parsed struct {
		Status  int             `json:"status"`
		ErrCode int             `json:"error_code"`
		ErrMsg  string          `json:"error_msg"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return UnionVIPStatus{}, err
	}
	if parsed.Status != 1 && parsed.ErrCode != 0 {
		if parsed.ErrCode == 20010 || parsed.ErrCode == 20013 || parsed.ErrCode == 20018 {
			return UnionVIPStatus{}, ErrKugouLoginInvalid
		}
		return UnionVIPStatus{}, fmt.Errorf("酷狗 VIP 查询失败(%d): %s", parsed.ErrCode, strings.TrimSpace(parsed.ErrMsg))
	}

	var data struct {
		IsVIP       int    `json:"is_vip"`
		VIPType     int    `json:"vip_type"`
		VIPEndTime  string `json:"vip_end_time"`
		SVIPEndTime string `json:"svip_end_time"`
		RoamEndTime string `json:"roam_end_time"`
		BusiVIP     []struct {
			IsVIP       int    `json:"is_vip"`
			ProductType string `json:"product_type"`
			VIPEndTime  string `json:"vip_end_time"`
			VIPType     int    `json:"vip_type"`
		} `json:"busi_vip"`
	}
	_ = json.Unmarshal(parsed.Data, &data)

	now := time.Now().Unix()
	bestLevel := 0
	bestLabel := "酷狗普通用户"
	bestExp := int64(0)

	consider := func(level int, label string, exp int64, flagActive bool) {
		if exp > 0 && exp <= now {
			return
		}
		if !flagActive && exp <= now {
			return
		}
		if level > bestLevel || (level == bestLevel && exp > bestExp) {
			bestLevel = level
			bestLabel = label
			if exp > 0 {
				bestExp = exp
			}
		} else if bestExp == 0 && exp > now {
			bestExp = exp
		}
	}

	if exp := parseKugouTime(data.SVIPEndTime); exp > now {
		consider(3, "酷狗超级 VIP", exp, true)
	}
	if exp := parseKugouTime(data.VIPEndTime); exp > now || (data.IsVIP > 0 && exp == 0) {
		lvl := 1
		lbl := "酷狗 VIP"
		if data.VIPType >= 6 {
			lvl = 2
			lbl = "酷狗豪华 VIP"
		}
		consider(lvl, lbl, exp, data.IsVIP > 0 || data.VIPType > 0)
	}
	if exp := parseKugouTime(data.RoamEndTime); exp > now {
		consider(1, "酷狗概念版畅听 VIP", exp, true)
	}
	for _, b := range data.BusiVIP {
		exp := parseKugouTime(b.VIPEndTime)
		if b.IsVIP <= 0 && exp <= now {
			continue
		}
		pt := strings.ToLower(strings.TrimSpace(b.ProductType))
		switch {
		case strings.Contains(pt, "svip"):
			consider(3, "酷狗超级 VIP", exp, b.IsVIP > 0)
		case strings.Contains(pt, "tvip") || strings.Contains(pt, "concept") || strings.Contains(pt, "youth") || strings.Contains(pt, "roam"):
			consider(1, "酷狗概念版畅听 VIP", exp, b.IsVIP > 0)
		default:
			consider(2, "酷狗豪华 VIP", exp, b.IsVIP > 0)
		}
	}

	return UnionVIPStatus{
		Active:    bestLevel > 0,
		Level:     bestLevel,
		Label:     bestLabel,
		ExpiresAt: bestExp,
	}, nil
}

// ClaimDailyYouthVIP claims Kugou Lite's daily 1-day free listening VIP via
// POST /youth/v1/recharge/receive_vip_listen_song (query params source_id=90139 + receive_day, empty form body, aligned with KuGouMusicApi)
// and best-effort upgrades via POST /youth/v1/listen_song/upgrade_vip_reward.
func (c *Client) ClaimDailyYouthVIP(ctx context.Context, userID, token, mid, dfid string) (YouthVIPClaimResult, error) {
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	if userID == "" || token == "" {
		return YouthVIPClaimResult{}, ErrKugouLoginInvalid
	}
	if strings.TrimSpace(mid) == "" {
		mid = randomHex(16)
	}
	if strings.TrimSpace(dfid) == "" {
		dfid = "-"
	}

	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	receiveDay := time.Now().In(loc).Format("2006-01-02")

	status, errCode, errText, err := c.postReceiveVIPListenSong(ctx, userID, token, mid, dfid, receiveDay)
	if err != nil {
		return YouthVIPClaimResult{}, err
	}
	// If Kugou requires a listen-song report before granting today's 1-day listening VIP, report once and retry.
	if status != 1 && errCode != 0 && errCode != 131001 && errCode != 51002 && errCode != 20028 &&
		(strings.Contains(errText, "听歌") || strings.Contains(errText, "任务")) &&
		!strings.Contains(errText, "已领") {
		if c.reportYouthListenSong(ctx, userID, token, mid, dfid) {
			if st2, ec2, et2, err2 := c.postReceiveVIPListenSong(ctx, userID, token, mid, dfid, receiveDay); err2 == nil {
				status, errCode, errText = st2, ec2, et2
			}
		}
	}

	res := YouthVIPClaimResult{ErrorCode: errCode}
	switch {
	case status == 1 && errCode == 0:
		res.Claimed = true
		res.Message = "已成功领取酷狗概念版今日 1 天畅听 VIP"
		if upOK := c.tryUpgradeYouthVIPReward(ctx, userID, token, mid, dfid); upOK {
			res.Upgraded = true
			res.Message += "（已自动同步升级概念版 VIP 权益）"
		}
	case errCode == 131001 || strings.Contains(errText, "已领") || strings.Contains(errText, "重复"):
		res.AlreadyClaimedToday = true
		res.Message = "今日已领取过酷狗概念版 1 天 VIP"
		if errText != "" {
			res.Message = errText
		}
	case errCode == 51002:
		res.Message = ErrKugouAppIDMismatch.Error()
		return res, ErrKugouAppIDMismatch
	case errCode == 20028:
		res.Message = fmt.Sprintf("触发酷狗风控(20028)：%s", errText)
		return res, fmt.Errorf("%w (%s)", ErrKugouRiskControl, errText)
	case errCode == 20010 || errCode == 20013 || errCode == 20018:
		return res, ErrKugouLoginInvalid
	default:
		if errText == "" {
			errText = fmt.Sprintf("status=%d error_code=%d", status, errCode)
		}
		res.Message = fmt.Sprintf("酷狗每日领 VIP 失败(%d): %s", errCode, errText)
		return res, errors.New(res.Message)
	}

	if st, sErr := c.GetUnionVIPWithApp(ctx, kgYouthAppID, userID, token, mid, dfid); sErr == nil {
		res.VIPStatus = st
	}
	return res, nil
}

func (c *Client) postReceiveVIPListenSong(ctx context.Context, userID, token, mid, dfid, receiveDay string) (status, errCode int, errText string, err error) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	params := map[string]string{
		"appid":       kgYouthAppID,
		"clienttime":  ts,
		"clientver":   kgYouthClientVer,
		"dfid":        dfid,
		"mid":         mid,
		"receive_day": receiveDay,
		"source_id":   kgYouthSourceID,
		"token":       token,
		"userid":      userID,
		"uuid":        "-",
	}
	params["signature"] = SignYouthParams(params, "")
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.youthGatewayBase()+"/youth/v1/recharge/receive_vip_listen_song?"+q.Encode(), nil)
	if err != nil {
		return 0, 0, "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	applyYouthCommonHeaders(req, dfid, mid, ts)

	resp, err := c.httpClient(12 * time.Second).Do(req)
	if err != nil {
		return 0, 0, "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return 0, 0, "", err
	}

	var parsed struct {
		Status  int    `json:"status"`
		ErrCode int    `json:"error_code"`
		ErrMsg  string `json:"error_msg"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return 0, 0, "", fmt.Errorf("解析酷狗每日领 VIP 响应失败: %w", err)
	}
	msg := strings.TrimSpace(parsed.ErrMsg)
	if msg == "" {
		msg = strings.TrimSpace(parsed.Error)
	}
	return parsed.Status, parsed.ErrCode, msg, nil
}

func (c *Client) reportYouthListenSong(ctx context.Context, userID, token, mid, dfid string) bool {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	bodyBytes := []byte(`{"mixsongid":666075191}`)
	params := map[string]string{
		"appid":      kgYouthAppID,
		"clienttime": ts,
		"clientver":  "10566",
		"dfid":       dfid,
		"mid":        mid,
		"token":      token,
		"userid":     userID,
		"uuid":       "-",
	}
	params["signature"] = SignYouthParams(params, string(bodyBytes))
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.youthGatewayBase()+"/youth/v2/report/listen_song?"+q.Encode(), bytes.NewReader(bodyBytes))
	if err != nil {
		return false
	}
	applyYouthCommonHeaders(req, dfid, mid, ts)
	req.Header.Set("User-Agent", "Android13-1070-10566-201-0-ReportPlaySongToServerProtocol-wifi")
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := c.httpClient(8 * time.Second).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		Status  int `json:"status"`
		ErrCode int `json:"error_code"`
	}
	return json.Unmarshal(raw, &parsed) == nil && parsed.Status == 1 && parsed.ErrCode == 0
}

func (c *Client) tryUpgradeYouthVIPReward(ctx context.Context, userID, token, mid, dfid string) bool {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	params := map[string]string{
		"ad_type":    "1",
		"appid":      kgYouthAppID,
		"clienttime": ts,
		"clientver":  kgYouthClientVer,
		"dfid":       dfid,
		"kugouid":    userID,
		"mid":        mid,
		"token":      token,
		"userid":     userID,
		"uuid":       "-",
	}
	params["signature"] = SignYouthParams(params, "")
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.youthGatewayBase()+"/youth/v1/listen_song/upgrade_vip_reward?"+q.Encode(), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	applyYouthCommonHeaders(req, dfid, mid, ts)
	resp, err := c.httpClient(8 * time.Second).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		Status  int `json:"status"`
		ErrCode int `json:"error_code"`
	}
	if json.Unmarshal(raw, &parsed) == nil && parsed.Status == 1 && parsed.ErrCode == 0 {
		return true
	}
	return false
}
