package qishui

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
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
)

const (
	defaultLunaHost        = "https://beta-luna.douyin.com"
	defaultPCHost          = "https://api.qishui.com"
	defaultShareHost       = "https://music.douyin.com"
	defaultQishuiSignerURL = "http://127.0.0.1:8799"

	passportAID        = "386088"
	passportIID        = "27960026095955"
	passportVersion    = "30030000"
	passportPCVersion  = "3.5.2"
	pcAppVersionName   = "3.3.0"
	pcAppVersionCode   = "30030000"
	passportJSSDKVer   = "2.4.13"
	defaultWebUA       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
	defaultAppUA       = "Luna/19.1.0 Android"
	passportQRUA       = "LunaPC/3.0.0(290101097)"
	defaultPCUA        = "LunaPC/3.3.0(359450208)"
	defaultHotSeedSong = "7079108541549643812"
)

var allowedDomains = []string{
	"*.douyin.com",
	"*.iesdouyin.com",
	"*.qishui.com",
	"*.douyinvod.com",
	"*.bytedance.com",
	"*.bytedance.net",
	"*.bytecdn.cn",
	"*.bytecdntp.com",
	"*.snssdk.com",
	"*.zijieapi.com",
}

var (
	trackIDRe    = regexp.MustCompile(`(?i)(?:track_id=|/track/|/song/)(\d{10,22})`)
	playlistIDRe = regexp.MustCompile(`(?i)(?:playlist_id=|/playlist/)(\d{10,22})`)
	bareIDRe     = regexp.MustCompile(`^\d{10,22}$`)
	wordTagRe    = regexp.MustCompile(`<(\d+),(\d+),(\d+)>([^<\n]*)`)
	lineTagRe    = regexp.MustCompile(`^\[(\d+),(\d+)\](.*)$`)
)

// QRSession tracks an active Soda Music passport QR login session (confirmed via Qishui App).
type QRSession struct {
	ID               string
	SessionKey       string
	ViaSigner        bool
	Token            string
	QRURL            string
	PNG              []byte
	DeviceID         string
	InstallID        string
	MSToken          string
	VerifyPortraitID string
	IsFrontier       bool
	CooldownUntil    time.Time
	CookieHeader     string
	CSRFToken        string
	Cookies          map[string]string
	Status               string // pending | scanned | second_verify | completed | expired | failed
	Message              string
	ExpiresAt            time.Time
	SecondVerifyRequired bool
	SecondVerifyState    string // "" | pending | completed | failed
	SecondVerifyDecision map[string]any
	SecondVerifyGeneral  map[string]string
	UserID               string
	SessionID        string
	Cookie           string
	Nickname         string
	AvatarURL        string
	VIPLevel         int
	VIPLabel         string
}

// RemotePlaylist represents a Soda Music user or public playlist.
type RemotePlaylist struct {
	ID        string
	Name      string
	CoverURL  string
	SongCount int
	Tracks    []domain.Track
}

// AccountProfile represents a verified Soda Music user account.
type AccountProfile struct {
	UserID    string
	Nickname  string
	AvatarURL string
	DouyinID  string
	VIPLevel  int
	VIPLabel  string
	Cookie    string
	SessionID string
}

// Client implements pure-Go Soda Music (汽水音乐 / qs) support:
// discovery, leaderboards, playlists, share-link import, playback + spade_a decryption,
// word-by-word lyrics, Douyin App QR login, Cookie/sessionid verification, and search.
type Client struct {
	pool *media.TransportPool

	lunaHost   string
	pcHost     string
	shareHost  string
	signerURL  string
	deviceID   string
	installID  string
	testClient *http.Client

	embeddedSigner *embeddedSigner

	signerMu        sync.Mutex
	signerAlive     bool
	signerCheckedAt time.Time

	mu       sync.Mutex
	sessions map[string]*QRSession
}

// New creates a pure-Go Soda Music client backed by the SSRF-hardened TransportPool.
func New(pool *media.TransportPool) *Client {
	return &Client{
		pool:           pool,
		lunaHost:       defaultLunaHost,
		pcHost:         defaultPCHost,
		shareHost:      defaultShareHost,
		signerURL:      strings.TrimRight(strings.TrimSpace(os.Getenv("QISHUI_SIGNER_URL")), "/"),
		embeddedSigner: newEmbeddedSigner(),
		deviceID:       randomNumericID(16),
		installID:      randomNumericID(15),
		sessions:       map[string]*QRSession{},
	}
}

// Close releases any lazily launched embedded headless Chromium signer process.
func (c *Client) Close() {
	if c != nil && c.embeddedSigner != nil {
		c.embeddedSigner.Close()
	}
}

func (c *Client) Name() string { return "qishui-native" }
func (c *Client) Tier() string { return "account_pool" }
func (c *Client) SupportsSource(source string) bool {
	return domain.NormalizeSource(source) == domain.SourceQS
}

func (c *Client) httpClient(timeout time.Duration) *http.Client {
	if c.testClient != nil {
		return c.testClient
	}
	if c.pool == nil {
		return &http.Client{Timeout: timeout}
	}
	return c.pool.NewClient("music", timeout, timeout, allowedDomains)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func randomNumericID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		if i == 0 {
			out[i] = byte('1' + int(b[i]%8))
		} else {
			out[i] = byte('0' + int(b[i]%10))
		}
	}
	return string(out)
}

func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func randomMSToken() string {
	b := make([]byte, 88)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b) + "=="
}

func md5HexUpper(data []byte) string {
	sum := md5.Sum(data)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// NormalizeSessionCookie converts either a raw sessionid or a full Cookie header into a clean Cookie string + sessionid.
func NormalizeSessionCookie(raw string) (cookieHeader, sessionID string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "cookie:") {
		trimmed = strings.TrimSpace(trimmed[len("cookie:"):])
	}
	trimmed = strings.Trim(trimmed, "\"'")
	trimmed = strings.ReplaceAll(trimmed, "\r\n", "; ")
	trimmed = strings.ReplaceAll(trimmed, "\n", "; ")
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == "" {
		return "", ""
	}
	if !strings.Contains(trimmed, "=") && !strings.Contains(trimmed, ";") {
		return "sessionid=" + trimmed + ";", trimmed
	}
	for _, part := range strings.Split(trimmed, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		if (k == "sessionid" || k == "sessionid_ss" || k == "sid_tt") && v != "" && sessionID == "" {
			sessionID = v
		}
	}
	if sessionID != "" && !strings.Contains(strings.ToLower(trimmed), "sessionid=") {
		trimmed = "sessionid=" + sessionID + "; " + trimmed
	}
	return trimmed, sessionID
}

// expandSessionCookie ensures ByteDance companion auth cookies (sessionid_ss / sid_tt)
// are populated alongside sessionid for outbound requests when only a bare sessionid was provided.
func expandSessionCookie(cookie, sid string) string {
	cookie = strings.TrimSpace(cookie)
	sid = strings.TrimSpace(sid)
	if cookie == "" || sid == "" {
		return cookie
	}
	seen := map[string]bool{}
	var parts []string
	for _, rawPart := range strings.Split(cookie, ";") {
		p := strings.TrimSpace(rawPart)
		if p == "" {
			continue
		}
		kv := strings.SplitN(p, "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.TrimSpace(kv[0])
		v := strings.TrimSpace(kv[1])
		if k == "" || v == "" {
			continue
		}
		lk := strings.ToLower(k)
		seen[lk] = true
		parts = append(parts, k+"="+v)
	}
	if !seen["sessionid"] {
		parts = append(parts, "sessionid="+sid)
	}
	if !seen["sessionid_ss"] {
		parts = append(parts, "sessionid_ss="+sid)
	}
	if !seen["sid_tt"] {
		parts = append(parts, "sid_tt="+sid)
	}
	return strings.Join(parts, "; ")
}

func (c *Client) pcAppParams() url.Values {
	did := c.deviceID
	if did == "" {
		did = randomNumericID(16)
	}
	iid := c.installID
	if iid == "" {
		iid = randomNumericID(15)
	}
	return url.Values{
		"aid":             {passportAID},
		"app_name":        {"luna_pc"},
		"region":          {"cn"},
		"geo_region":      {"cn"},
		"os_region":       {"cn"},
		"sim_region":      {""},
		"device_id":       {did},
		"cdid":            {""},
		"iid":             {iid},
		"version_name":    {pcAppVersionName},
		"version_code":    {pcAppVersionCode},
		"channel":         {"official"},
		"build_mode":      {"master"},
		"network_carrier": {""},
		"ac":              {"wifi"},
		"tz_name":         {"Asia/Shanghai"},
		"resolution":      {""},
		"device_platform": {"windows"},
		"device_type":     {"Windows"},
		"os_version":      {"Windows 11"},
		"fp":              {did},
	}
}

func (c *Client) passportCommonParams(sess *QRSession, bizTraceID string) url.Values {
	did := sess.DeviceID
	if did == "" {
		did = c.deviceID
	}
	iid := sess.InstallID
	if iid == "" {
		iid = c.installID
	}
	msToken := sess.MSToken
	if msToken == "" {
		msToken = randomMSToken()
	}
	return url.Values{
		"passport_jssdk_version":  {passportJSSDKVer},
		"passport_jssdk_type":     {"normal"},
		"is_from_ttaccountsdk":    {"1"},
		"aid":                     {passportAID},
		"language":                {"zh"},
		"account_sdk_source":      {"web"},
		"p_js_v":                  {passportJSSDKVer},
		"p_js_t":                  {"pro"},
		"p_zt":                    {"3.3.5"},
		"p_ver":                   {"1.0.29"},
		"request_host":            {"app%3A%2F%2Fresources"},
		"p_bd":                    {"1.0.0.41"},
		"is_new_login":            {"1"},
		"is_from_iesaccountsaas":  {"1"},
		"device_platform":         {"PC"},
		"version_code":            {passportPCVersion},
		"account_sdk_source_info": {"00"},
		"biz_trace_id":            {bizTraceID},
		"device_id":               {did},
		"install_id":              {iid},
		"did":                     {did},
		"iid":                     {iid},
		"msToken":                 {msToken},
	}
}

func pickMediaURL(raw any) string {
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		if strings.HasPrefix(s, "http://") {
			return "https://" + strings.TrimPrefix(s, "http://")
		}
		if strings.HasPrefix(s, "https://") {
			return s
		}
	case map[string]any:
		uri := strings.TrimSpace(fmt.Sprint(v["uri"]))
		if uri == "<nil>" {
			uri = ""
		}
		if urls, ok := v["urls"].([]any); ok && len(urls) > 0 {
			for _, u := range urls {
				base := strings.TrimSpace(fmt.Sprint(u))
				if base == "" || base == "<nil>" {
					continue
				}
				if strings.HasPrefix(base, "http://") {
					base = "https://" + strings.TrimPrefix(base, "http://")
				}
				if !strings.HasPrefix(base, "https://") {
					continue
				}
				if uri != "" && !strings.Contains(base, uri) {
					if strings.HasSuffix(base, "/") {
						return base + uri + "~c5_720x720.jpeg"
					}
					return base + "/" + uri + "~c5_720x720.jpeg"
				}
				return base
			}
		}
		for _, k := range []string{"url", "main_url", "backup_url", "cover_url", "coverURL"} {
			if sub, ok := v[k]; ok {
				if s := pickMediaURL(sub); s != "" {
					return s
				}
			}
		}
	case []any:
		for _, it := range v {
			if s := pickMediaURL(it); s != "" {
				return s
			}
		}
	}
	return ""
}

// =============================================================================
// Qishui App QR Login & Cookie/SessionID Auth
// =============================================================================

func mergeHTTPCookies(dst map[string]string, cookies []*http.Cookie) map[string]string {
	if dst == nil {
		dst = map[string]string{}
	}
	for _, sc := range cookies {
		if sc == nil {
			continue
		}
		name := strings.TrimSpace(sc.Name)
		val := strings.TrimSpace(sc.Value)
		if name == "" {
			continue
		}
		if sc.MaxAge < 0 || val == "" {
			delete(dst, name)
			continue
		}
		dst[name] = val
	}
	return dst
}

func formatCookieMap(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k, v := range m {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+m[k])
	}
	return strings.Join(parts, "; ")
}

func cookieMapNames(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func extractCSRFToken(m map[string]string) string {
	for _, key := range []string{"passport_csrf_token", "passport_csrf_token_default"} {
		for k, v := range m {
			if strings.EqualFold(k, key) && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func extractSessionIDFromCookieMap(m map[string]string) string {
	for _, key := range []string{"sessionid", "sessionid_ss", "sid_tt"} {
		for k, v := range m {
			if strings.EqualFold(k, key) && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func (c *Client) isAllowedPassportRedirectHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if pcU, err := url.Parse(c.pcHost); err == nil && strings.EqualFold(pcU.Hostname(), h) {
		return true
	}
	for _, suf := range []string{"qishui.com", "douyin.com", "iesdouyin.com", "bytedance.com", "snssdk.com", "zijieapi.com"} {
		if h == suf || strings.HasSuffix(h, "."+suf) {
			return true
		}
	}
	return false
}

// followPassportRedirect walks redirect_url hop-by-hop without auto-following so Set-Cookie
// headers emitted on intermediate 302 responses (such as sessionid / sid_tt) are never dropped.
func (c *Client) followPassportRedirect(ctx context.Context, startURL string, ckMap map[string]string) {
	cur := strings.TrimSpace(startURL)
	if cur == "" {
		return
	}
	baseCli := c.httpClient(10 * time.Second)
	cli := *baseCli
	cli.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	for hop := 0; hop < 6; hop++ {
		u, err := url.Parse(cur)
		if err != nil || !c.isAllowedPassportRedirectHost(u.Hostname()) {
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cur, nil)
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", defaultWebUA)
		req.Header.Set("Accept", "text/html,application/json,*/*")
		req.Header.Set("Referer", c.pcHost+"/")
		if hdr := formatCookieMap(ckMap); hdr != "" {
			req.Header.Set("Cookie", hdr)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return
		}
		mergeHTTPCookies(ckMap, resp.Cookies())
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 256<<10))
		resp.Body.Close()
		if extractSessionIDFromCookieMap(ckMap) != "" && (resp.StatusCode < 300 || resp.StatusCode >= 400 || loc == "") {
			return
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && loc != "" {
			nextU, pErr := u.Parse(loc)
			if pErr != nil {
				return
			}
			cur = nextU.String()
			continue
		}
		return
	}
}

func mergeCookieStringIntoMap(dst map[string]string, raw string) map[string]string {
	if dst == nil {
		dst = map[string]string{}
	}
	for _, part := range strings.Split(raw, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.TrimSpace(kv[0])
		v := strings.TrimSpace(kv[1])
		if k == "" || v == "" {
			continue
		}
		switch strings.ToLower(k) {
		case "path", "domain", "expires", "max-age", "samesite", "secure", "httponly":
			continue
		}
		dst[k] = v
	}
	return dst
}

func (c *Client) signerHTTPClient(timeout time.Duration) *http.Client {
	if c.testClient != nil {
		return c.testClient
	}
	return &http.Client{Timeout: timeout}
}

// activeSignerURL returns the healthy local qishui-signer identifier (embedded CDP or external HTTP base URL),
// or "" if disabled/unavailable.
func (c *Client) activeSignerURL(ctx context.Context) string {
	raw := strings.TrimSpace(c.signerURL)
	if strings.EqualFold(raw, "off") || strings.EqualFold(raw, "none") || strings.EqualFold(raw, "false") {
		return ""
	}
	if raw == "" && c.testClient != nil {
		return ""
	}
	if raw == "" && (runtime.GOOS == "android" || runtime.GOOS == "ios") {
		return ""
	}
	if raw == "" && c.embeddedSigner != nil && c.embeddedSigner.Available() {
		return embeddedSignerSentinel
	}
	base := raw
	if base == "" {
		base = defaultQishuiSignerURL
	}
	base = strings.TrimRight(base, "/")

	c.signerMu.Lock()
	checkedAt := c.signerCheckedAt
	alive := c.signerAlive
	c.signerMu.Unlock()

	ttl := 20 * time.Second
	if !alive {
		ttl = 10 * time.Second
	}
	if !checkedAt.IsZero() && time.Since(checkedAt) < ttl {
		if alive {
			return base
		}
		return ""
	}

	probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return ""
	}
	resp, err := c.signerHTTPClient(2 * time.Second).Do(req)
	ok := false
	if err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		ok = resp.StatusCode == http.StatusOK
	}
	c.signerMu.Lock()
	c.signerAlive = ok
	c.signerCheckedAt = time.Now()
	c.signerMu.Unlock()
	if ok {
		return base
	}
	return ""
}

type signerCookieItem struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain,omitempty"`
}

type signerResponse struct {
	Status      int
	Body        []byte
	Headers     string
	ResponseURL string
	ABogusLen   int
	Cookies     map[string]string
}

func (c *Client) doSignerRequestWithCookies(
	ctx context.Context,
	signerBase, sessionKey, method, targetURL string,
	headers map[string]string,
	cookies []signerCookieItem,
	body, msToken string,
	requireABogus bool,
) (signerResponse, error) {
	if signerBase == embeddedSignerSentinel {
		if c.embeddedSigner == nil {
			return signerResponse{}, errors.New("内置汽水签名器未初始化")
		}
		return c.embeddedSigner.DoRequest(ctx, sessionKey, method, targetURL, headers, cookies, body, msToken, requireABogus)
	}
	payload := map[string]any{
		"sessionKey":    sessionKey,
		"method":        method,
		"url":           targetURL,
		"headers":       headers,
		"msToken":       msToken,
		"requireABogus": requireABogus,
	}
	if len(cookies) > 0 {
		payload["cookies"] = cookies
	}
	if body != "" {
		payload["body"] = body
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return signerResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, signerBase+"/request", bytes.NewReader(encoded))
	if err != nil {
		return signerResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.signerHTTPClient(35 * time.Second).Do(req)
	if err != nil {
		return signerResponse{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return signerResponse{}, err
	}
	var envelope struct {
		OK          bool               `json:"ok"`
		Status      int                `json:"status"`
		Body        string             `json:"body"`
		Headers     string             `json:"headers"`
		ResponseURL string             `json:"responseURL"`
		ABogusLen   int                `json:"aBogusLen"`
		Cookies     []signerCookieItem `json:"cookies"`
		Error       string             `json:"error"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return signerResponse{Status: resp.StatusCode}, fmt.Errorf("解析汽水签名器响应失败: %w", err)
	}
	if !envelope.OK {
		msg := strings.TrimSpace(envelope.Error)
		if msg == "" {
			msg = fmt.Sprintf("汽水签名器返回 HTTP %d", resp.StatusCode)
		}
		return signerResponse{Status: envelope.Status, ABogusLen: envelope.ABogusLen}, errors.New(msg)
	}
	ck := map[string]string{}
	for _, item := range envelope.Cookies {
		k := strings.TrimSpace(item.Name)
		v := strings.TrimSpace(item.Value)
		if k != "" && v != "" {
			ck[k] = v
		}
	}
	return signerResponse{
		Status:      envelope.Status,
		Body:        []byte(envelope.Body),
		Headers:     envelope.Headers,
		ResponseURL: envelope.ResponseURL,
		ABogusLen:   envelope.ABogusLen,
		Cookies:     ck,
	}, nil
}

func (c *Client) doSignerRequestFull(
	ctx context.Context,
	signerBase, sessionKey, method, targetURL string,
	headers map[string]string,
	body, msToken string,
	requireABogus bool,
) (signerResponse, error) {
	return c.doSignerRequestWithCookies(ctx, signerBase, sessionKey, method, targetURL, headers, nil, body, msToken, requireABogus)
}

func (c *Client) doSignerRequest(
	ctx context.Context,
	signerBase, sessionKey, method, targetURL string,
	headers map[string]string,
	body, msToken string,
	requireABogus bool,
) (statusCode int, respBody []byte, jarCookies map[string]string, aBogusLen int, err error) {
	res, err := c.doSignerRequestFull(ctx, signerBase, sessionKey, method, targetURL, headers, body, msToken, requireABogus)
	return res.Status, res.Body, res.Cookies, res.ABogusLen, err
}

func (c *Client) closeSignerSession(signerBase, sessionKey string) {
	if signerBase == "" || sessionKey == "" {
		return
	}
	if signerBase == embeddedSignerSentinel {
		if c.embeddedSigner != nil {
			go c.embeddedSigner.CloseSession(sessionKey)
		}
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		payload, _ := json.Marshal(map[string]string{"sessionKey": sessionKey})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, signerBase+"/close", bytes.NewReader(payload))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.signerHTTPClient(5 * time.Second).Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
			resp.Body.Close()
		}
	}()
}

// StartQRLogin starts a real Soda Music passport QR login session (confirmed via Qishui Music App)
// using the local bdms qishui-signer sidecar when available (falling back to direct PC 3.5.2 HTTP).
func (c *Client) StartQRLogin(ctx context.Context) (*QRSession, error) {
	sessDraft := &QRSession{
		SessionKey:       "qr-" + randomHex(12),
		DeviceID:         c.deviceID,
		InstallID:        c.installID,
		MSToken:          randomMSToken(),
		VerifyPortraitID: randomUUID() + ".login",
	}
	bizTraceID := randomHex(4)
	q := c.passportCommonParams(sessDraft, bizTraceID)
	q.Set("next", c.pcHost)
	q.Set("need_logo", "false")
	q.Set("need_short_url", "false")

	endpoint := c.pcHost + "/passport/web/get_qrcode/?" + q.Encode()
	hdrMap := map[string]string{
		"Accept":                        "application/json, text/javascript",
		"x-tt-passport-verify-portrait": sessDraft.VerifyPortraitID,
		"x-tt-passport-trace-id":        bizTraceID,
	}

	var body []byte
	ckMap := map[string]string{}
	viaSigner := false
	signerBase := c.activeSignerURL(ctx)
	if signerBase != "" {
		stCode, sBody, sCookies, aBogusLen, sErr := c.doSignerRequest(
			ctx, signerBase, sessDraft.SessionKey, http.MethodGet, endpoint, hdrMap, "", sessDraft.MSToken, true,
		)
		if sErr == nil && stCode == http.StatusOK && len(sBody) > 0 {
			body = sBody
			for k, v := range sCookies {
				ckMap[k] = v
			}
			viaSigner = true
			log.Printf("[qishui-qr] get_qrcode signed via qishui-signer (a_bogus=%d, cookies=%v)", aBogusLen, cookieMapNames(ckMap))
		} else {
			log.Printf("[qishui-qr] qishui-signer get_qrcode failed (status=%d err=%v), falling back to direct HTTP", stCode, sErr)
			c.closeSignerSession(signerBase, sessDraft.SessionKey)
		}
	}

	if !viaSigner {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", passportQRUA)
		for k, v := range hdrMap {
			req.Header.Set(k, v)
		}
		resp, err := c.httpClient(12 * time.Second).Do(req)
		if err != nil {
			return nil, fmt.Errorf("请求汽水登录二维码失败: %w", err)
		}
		defer resp.Body.Close()
		var rErr error
		body, rErr = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if rErr != nil {
			return nil, rErr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("汽水登录二维码接口返回 HTTP %d", resp.StatusCode)
		}
		mergeHTTPCookies(ckMap, resp.Cookies())
	}

	var parsed struct {
		Data struct {
			Token          string `json:"token"`
			QRCode         string `json:"qrcode"`
			QRCodeIndexURL string `json:"qrcode_index_url"`
			ExpireTime     int64  `json:"expire_time"`
			IsFrontier     bool   `json:"is_frontier"`
			ErrorCode      int    `json:"error_code"`
			Description    string `json:"description"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		if viaSigner {
			c.closeSignerSession(signerBase, sessDraft.SessionKey)
		}
		return nil, fmt.Errorf("解析汽水登录二维码响应失败: %w", err)
	}
	if parsed.Data.Token == "" {
		if viaSigner {
			c.closeSignerSession(signerBase, sessDraft.SessionKey)
		}
		msg := strings.TrimSpace(parsed.Data.Description)
		if msg == "" {
			msg = fmt.Sprintf("汽水二维码生成失败 (error_code=%d)", parsed.Data.ErrorCode)
		}
		return nil, errors.New(msg)
	}

	var pngBytes []byte
	rawQR := strings.TrimSpace(parsed.Data.QRCode)
	if rawQR != "" {
		if idx := strings.Index(rawQR, ","); idx >= 0 {
			rawQR = rawQR[idx+1:]
		}
		if dec, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(rawQR)); decErr == nil && len(dec) > 64 {
			pngBytes = dec
		}
	}
	if len(pngBytes) == 0 && strings.TrimSpace(parsed.Data.QRCodeIndexURL) != "" {
		var qErr error
		pngBytes, qErr = qrcode.Encode(parsed.Data.QRCodeIndexURL, qrcode.Medium, 320)
		if qErr != nil {
			if viaSigner {
				c.closeSignerSession(signerBase, sessDraft.SessionKey)
			}
			return nil, qErr
		}
	}
	if len(pngBytes) == 0 {
		if viaSigner {
			c.closeSignerSession(signerBase, sessDraft.SessionKey)
		}
		return nil, errors.New("汽水登录二维码图片为空")
	}

	csrfToken := extractCSRFToken(ckMap)
	exp := time.Now().Add(3 * time.Minute)
	if parsed.Data.ExpireTime > time.Now().Unix() {
		exp = time.Unix(parsed.Data.ExpireTime, 0)
	}

	sess := &QRSession{
		ID:               "qs_" + randomHex(12),
		SessionKey:       sessDraft.SessionKey,
		ViaSigner:        viaSigner,
		Token:            strings.TrimSpace(parsed.Data.Token),
		QRURL:            strings.TrimSpace(parsed.Data.QRCodeIndexURL),
		PNG:              pngBytes,
		DeviceID:         sessDraft.DeviceID,
		InstallID:        sessDraft.InstallID,
		MSToken:          sessDraft.MSToken,
		VerifyPortraitID: sessDraft.VerifyPortraitID,
		IsFrontier:       parsed.Data.IsFrontier,
		CookieHeader:     formatCookieMap(ckMap),
		CSRFToken:        csrfToken,
		Cookies:          ckMap,
		Status:           "pending",
		Message:          "请使用已登录的「汽水音乐 App」扫描二维码确认登录（暂不支持抖音 App 直接扫码）",
		ExpiresAt:        exp,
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
		return nil, errors.New("汽水扫码会话不存在或已过期")
	}
	return sess.PNG, nil
}

func (c *Client) CancelQRLogin(sessionID string) {
	c.mu.Lock()
	sess, ok := c.sessions[sessionID]
	delete(c.sessions, sessionID)
	c.mu.Unlock()
	if ok && sess != nil && sess.ViaSigner {
		if base := c.activeSignerURL(context.Background()); base != "" {
			c.closeSignerSession(base, sess.SessionKey)
		}
	}
}

func flattenURLValues(v url.Values) map[string]string {
	out := make(map[string]string, len(v))
	for k, vals := range v {
		if len(vals) > 0 {
			out[k] = vals[0]
		}
	}
	return out
}

// normalizeBizParams converts a ByteDance 2046 decision.biz_params value (JSON string, query string, or map)
// into string key/value pairs for resending check_qrconnect after secondary verification completes.
func normalizeBizParams(val any) map[string]string {
	out := map[string]string{}
	if val == nil {
		return out
	}
	switch v := val.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return out
		}
		var obj map[string]any
		if json.Unmarshal([]byte(s), &obj) == nil && len(obj) > 0 {
			return normalizeBizParams(obj)
		}
		if q, err := url.ParseQuery(s); err == nil {
			for k, vals := range q {
				if strings.TrimSpace(k) != "" && len(vals) > 0 {
					out[strings.TrimSpace(k)] = vals[0]
				}
			}
		}
	case map[string]any:
		for k, item := range v {
			k = strings.TrimSpace(k)
			if k == "" || item == nil {
				continue
			}
			switch it := item.(type) {
			case string:
				out[k] = it
			default:
				if b, err := json.Marshal(it); err == nil {
					out[k] = string(b)
				}
			}
		}
	}
	return out
}

func (c *Client) isAllowedSecondVerifyURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.User != nil {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if h == "" {
		return false
	}
	if c.testClient != nil && (h == "127.0.0.1" || h == "localhost" || h == "::1") {
		return u.Scheme == "http" || u.Scheme == "https"
	}
	if u.Scheme != "https" {
		return false
	}
	for _, suf := range []string{"qishui.com", "zijieapi.com", "douyin.com", "bytedance.com"} {
		if h == suf || strings.HasSuffix(h, "."+suf) {
			return true
		}
	}
	return false
}

// GetSecondVerifyBootstrap returns the stored ByteDance 2046 decision + common passport params
// for rendering the official second-verification UI inside a user-visible modal.
func (c *Client) GetSecondVerifyBootstrap(sessionID string) (decision map[string]any, generalParams map[string]string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	sess, ok := c.sessions[sessionID]
	if !ok {
		return nil, nil, errors.New("汽水二次验证会话不存在或已过期，请重新扫码")
	}
	if time.Now().After(sess.ExpiresAt) {
		return nil, nil, errors.New("汽水二次验证会话已过期，请重新扫码")
	}
	if len(sess.SecondVerifyDecision) == 0 {
		return nil, nil, errors.New("当前会话无需二次验证")
	}
	decCopy := make(map[string]any, len(sess.SecondVerifyDecision))
	for k, v := range sess.SecondVerifyDecision {
		decCopy[k] = v
	}
	genCopy := make(map[string]string, len(sess.SecondVerifyGeneral))
	for k, v := range sess.SecondVerifyGeneral {
		genCopy[k] = v
	}
	return decCopy, genCopy, nil
}

// ProxySecondVerifyRequest bridges requests issued by ByteDance's official ucWebSecondVerify UI
// through the QR session's isolated qishui-signer Chromium context (preserving bdms a_bogus + cookies).
func (c *Client) ProxySecondVerifyRequest(
	ctx context.Context,
	sessionID, method, targetURL string,
	headers map[string]string,
	body string,
) (statusCode int, respBody, respHeaders, finalURL string, err error) {
	if !c.isAllowedSecondVerifyURL(targetURL) {
		return 0, "", "", "", errors.New("不允许的二次验证目标地址")
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodPost {
		return 0, "", "", "", errors.New("不支持的二次验证请求方法")
	}

	c.mu.Lock()
	sess, ok := c.sessions[sessionID]
	if !ok {
		c.mu.Unlock()
		return 0, "", "", "", errors.New("汽水二次验证会话已失效，请重新扫码")
	}
	if time.Now().After(sess.ExpiresAt) {
		c.mu.Unlock()
		return 0, "", "", "", errors.New("汽水二次验证会话已过期，请重新扫码")
	}
	sessSnapshot := *sess
	ckMap := map[string]string{}
	for k, v := range sess.Cookies {
		ckMap[k] = v
	}
	c.mu.Unlock()

	cleanHdrs := map[string]string{}
	for k, v := range headers {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" || lk == "cookie" || lk == "host" || lk == "origin" || lk == "referer" || lk == "content-length" {
			continue
		}
		cleanHdrs[k] = v
	}
	if method == http.MethodPost && body != "" {
		hasStub := false
		for k := range cleanHdrs {
			if strings.EqualFold(k, "x-ss-stub") {
				hasStub = true
				break
			}
		}
		if !hasStub {
			cleanHdrs["x-ss-stub"] = md5HexUpper([]byte(body))
		}
	}

	if sessSnapshot.ViaSigner {
		if signerBase := c.activeSignerURL(ctx); signerBase != "" {
			res, sErr := c.doSignerRequestFull(
				ctx, signerBase, sessSnapshot.SessionKey, method, targetURL,
				cleanHdrs, body, sessSnapshot.MSToken, false,
			)
			if sErr != nil {
				return 0, "", "", "", fmt.Errorf("二次验证签名转发失败: %w", sErr)
			}
			if len(res.Cookies) > 0 {
				c.mu.Lock()
				if cur, exists := c.sessions[sessionID]; exists {
					if cur.Cookies == nil {
						cur.Cookies = map[string]string{}
					}
					for k, v := range res.Cookies {
						cur.Cookies[k] = v
					}
					cur.CookieHeader = formatCookieMap(cur.Cookies)
					if csrf := extractCSRFToken(cur.Cookies); csrf != "" {
						cur.CSRFToken = csrf
					}
				}
				c.mu.Unlock()
			}
			return res.Status, string(res.Body), res.Headers, res.ResponseURL, nil
		}
	}

	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return 0, "", "", "", err
	}
	req.Header.Set("User-Agent", passportQRUA)
	for k, v := range cleanHdrs {
		req.Header.Set(k, v)
	}
	if ckHdr := formatCookieMap(ckMap); ckHdr != "" {
		req.Header.Set("Cookie", ckHdr)
	}
	resp, err := c.httpClient(20 * time.Second).Do(req)
	if err != nil {
		return 0, "", "", "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return 0, "", "", "", err
	}
	if len(resp.Cookies()) > 0 {
		c.mu.Lock()
		if cur, exists := c.sessions[sessionID]; exists {
			cur.Cookies = mergeHTTPCookies(cur.Cookies, resp.Cookies())
			cur.CookieHeader = formatCookieMap(cur.Cookies)
			if csrf := extractCSRFToken(cur.Cookies); csrf != "" {
				cur.CSRFToken = csrf
			}
		}
		c.mu.Unlock()
	}
	var hdrBuf strings.Builder
	for k, vals := range resp.Header {
		for _, v := range vals {
			hdrBuf.WriteString(k)
			hdrBuf.WriteString(": ")
			hdrBuf.WriteString(v)
			hdrBuf.WriteString("\r\n")
		}
	}
	final := targetURL
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return resp.StatusCode, string(raw), hdrBuf.String(), final, nil
}

// CompleteSecondVerify resends check_qrconnect with isResend=true and the original decision's biz_params
// after the human user finishes ByteDance's official second-verification UI.
func (c *Client) CompleteSecondVerify(ctx context.Context, sessionID string) (*QRSession, error) {
	c.mu.Lock()
	sess, ok := c.sessions[sessionID]
	if !ok {
		c.mu.Unlock()
		return nil, errors.New("汽水二次验证会话不存在或已过期，请重新扫码")
	}
	if sess.Status == "completed" {
		cp := *sess
		c.mu.Unlock()
		return &cp, nil
	}
	extraForm := normalizeBizParams(sess.SecondVerifyDecision["biz_params"])
	c.mu.Unlock()
	return c.checkQRConnect(ctx, sessionID, true, extraForm)
}

// PollQRLogin polls ByteDance passport check_qrconnect (via local bdms signer when enabled, or direct PC 3.5.2 HTTP)
// and extracts sessionid on confirmation.
func (c *Client) PollQRLogin(ctx context.Context, sessionID string) (*QRSession, error) {
	return c.checkQRConnect(ctx, sessionID, false, nil)
}

func (c *Client) checkQRConnect(ctx context.Context, sessionID string, isResend bool, extraForm map[string]string) (*QRSession, error) {
	c.mu.Lock()
	sess, ok := c.sessions[sessionID]
	if !ok {
		c.mu.Unlock()
		return nil, errors.New("汽水扫码会话不存在或已失效")
	}
	if time.Now().After(sess.ExpiresAt) && sess.Status != "completed" {
		sess.Status = "expired"
		sess.Message = "二维码已过期，请刷新重试"
		sKey := sess.SessionKey
		viaSigner := sess.ViaSigner
		cp := *sess
		c.mu.Unlock()
		if viaSigner {
			if base := c.activeSignerURL(ctx); base != "" {
				c.closeSignerSession(base, sKey)
			}
		}
		return &cp, nil
	}
	if sess.Status == "completed" || sess.Status == "expired" || sess.Status == "failed" {
		cp := *sess
		c.mu.Unlock()
		return &cp, nil
	}
	// While awaiting human completion of ByteDance 2046 secondary verification, pause normal polling
	// so the active decision and signer BrowserContext stay intact until CompleteSecondVerify runs.
	if !isResend && sess.Status == "second_verify" && sess.SecondVerifyState != "completed" {
		cp := *sess
		c.mu.Unlock()
		return &cp, nil
	}
	if !isResend && !sess.CooldownUntil.IsZero() && time.Now().Before(sess.CooldownUntil) {
		cp := *sess
		c.mu.Unlock()
		return &cp, nil
	}
	sessSnapshot := *sess
	tok := sess.Token
	csrfToken := sess.CSRFToken
	ckMap := map[string]string{}
	for k, v := range sess.Cookies {
		ckMap[k] = v
	}
	if len(ckMap) == 0 && sess.CookieHeader != "" {
		mergeCookieStringIntoMap(ckMap, sess.CookieHeader)
	}
	if csrfToken == "" {
		csrfToken = extractCSRFToken(ckMap)
	}
	c.mu.Unlock()

	bizTraceID := randomHex(4)
	q := c.passportCommonParams(&sessSnapshot, bizTraceID)
	if isResend {
		q.Set("isResend", "true")
	}
	form := url.Values{
		"need_logo":      {"false"},
		"need_short_url": {"false"},
		"is_frontier":    {strconv.FormatBool(sessSnapshot.IsFrontier)},
		"token":          {tok},
		"is_new_login":   {"1"},
		"next":           {c.pcHost},
	}
	for k, v := range extraForm {
		if strings.TrimSpace(k) != "" {
			form.Set(k, v)
		}
	}
	formBody := form.Encode()
	checkURL := c.pcHost + "/passport/web/check_qrconnect/?" + q.Encode()
	hdrMap := map[string]string{
		"Content-Type":           "application/x-www-form-urlencoded",
		"Accept":                 "application/json, text/javascript",
		"x-ss-stub":              md5HexUpper([]byte(formBody)),
		"x-tt-passport-trace-id": bizTraceID,
	}
	if sessSnapshot.VerifyPortraitID != "" {
		hdrMap["x-tt-passport-verify-portrait"] = sessSnapshot.VerifyPortraitID
	}
	if csrfToken != "" {
		hdrMap["x-tt-passport-csrf-token"] = csrfToken
	}

	var body []byte
	signerBase := ""
	if sessSnapshot.ViaSigner {
		signerBase = c.activeSignerURL(ctx)
	}
	usedSigner := false
	if sessSnapshot.ViaSigner && signerBase != "" {
		stCode, sBody, sCookies, _, sErr := c.doSignerRequest(
			ctx, signerBase, sessSnapshot.SessionKey, http.MethodPost, checkURL, hdrMap, formBody, sessSnapshot.MSToken, true,
		)
		if sErr != nil {
			return nil, fmt.Errorf("汽水扫码签名轮询失败: %w", sErr)
		}
		if stCode != http.StatusOK && len(sBody) == 0 {
			return nil, fmt.Errorf("汽水扫码轮询返回 HTTP %d", stCode)
		}
		body = sBody
		for k, v := range sCookies {
			ckMap[k] = v
		}
		usedSigner = true
	} else {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, checkURL, strings.NewReader(formBody))
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", passportQRUA)
		for k, v := range hdrMap {
			req.Header.Set(k, v)
		}
		if ckHdr := formatCookieMap(ckMap); ckHdr != "" {
			req.Header.Set("Cookie", ckHdr)
		}

		resp, err := c.httpClient(12 * time.Second).Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		var rErr error
		body, rErr = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if rErr != nil {
			return nil, rErr
		}
		mergeHTTPCookies(ckMap, resp.Cookies())
	}

	var rawEnvelope map[string]any
	_ = json.Unmarshal(body, &rawEnvelope)
	rawData, _ := rawEnvelope["data"].(map[string]any)

	var parsed struct {
		Message       string `json:"message"`
		SessionCookie string `json:"session_cookie"`
		Cookie        string `json:"cookie"`
		Data          struct {
			Status        any    `json:"status"`
			ErrorCode     int    `json:"error_code"`
			Description   string `json:"description"`
			RedirectURL   string `json:"redirect_url"`
			ScanAppID     int64  `json:"scan_app_id"`
			LoggedIn      bool   `json:"logged_in"`
			SessionKey    string `json:"session_key"`
			SessionID     string `json:"sessionid"`
			SessionIDAlt  string `json:"session_id"`
			SessionCookie string `json:"session_cookie"`
			Cookie        string `json:"cookie"`
			Auth          struct {
				SessionID    string `json:"sessionid"`
				SessionIDAlt string `json:"session_id"`
			} `json:"auth"`
			UserInfo struct {
				UserID     any    `json:"user_id"`
				ScreenName string `json:"screen_name"`
				AvatarURL  string `json:"avatar_url"`
				SessionKey string `json:"session_key"`
			} `json:"user_info"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	for _, rawCk := range []string{parsed.SessionCookie, parsed.Cookie, parsed.Data.SessionCookie, parsed.Data.Cookie} {
		if strings.TrimSpace(rawCk) != "" {
			mergeCookieStringIntoMap(ckMap, rawCk)
		}
	}
	if nextCSRF := extractCSRFToken(ckMap); nextCSRF != "" {
		csrfToken = nextCSRF
	}

	statusStr := strings.ToLower(strings.TrimSpace(fmt.Sprint(parsed.Data.Status)))
	if statusStr == "<nil>" {
		statusStr = ""
	}
	if f, ok := parsed.Data.Status.(float64); ok {
		statusStr = strconv.FormatInt(int64(f), 10)
	}
	redirectURL := strings.TrimSpace(parsed.Data.RedirectURL)

	foundSessionID := extractSessionIDFromCookieMap(ckMap)
	if foundSessionID == "" {
		for _, cand := range []string{
			parsed.Data.SessionID,
			parsed.Data.SessionIDAlt,
			parsed.Data.Auth.SessionID,
			parsed.Data.Auth.SessionIDAlt,
			parsed.Data.SessionKey,
			parsed.Data.UserInfo.SessionKey,
		} {
			if s := strings.TrimSpace(cand); s != "" {
				foundSessionID = s
				ckMap["sessionid"] = s
				break
			}
		}
	}

	isConfirmedStatus := statusStr == "confirmed" || statusStr == "verified" || statusStr == "success" || statusStr == "confirm" || statusStr == "3" ||
		parsed.Data.LoggedIn || strings.TrimSpace(parsed.Data.SessionCookie) != "" ||
		(statusStr == "1" && (foundSessionID != "" || redirectURL != "")) ||
		foundSessionID != ""

	// Follow redirect_url inside the same Chromium signer context (or hop-by-hop HTTP) to harvest session cookies.
	if (isConfirmedStatus || redirectURL != "") && foundSessionID == "" && redirectURL != "" {
		if usedSigner && signerBase != "" {
			if _, _, rCookies, _, rErr := c.doSignerRequest(
				ctx, signerBase, sessSnapshot.SessionKey, http.MethodGet, redirectURL,
				map[string]string{"Accept": "application/json, text/javascript"}, "", sessSnapshot.MSToken, false,
			); rErr == nil {
				for k, v := range rCookies {
					ckMap[k] = v
				}
			}
		} else {
			c.followPassportRedirect(ctx, redirectURL, ckMap)
		}
		foundSessionID = extractSessionIDFromCookieMap(ckMap)
		if foundSessionID != "" {
			isConfirmedStatus = true
		}
	}

	if statusStr != "new" || parsed.Data.ErrorCode != 0 || parsed.Data.ScanAppID != 0 || redirectURL != "" || foundSessionID != "" || isResend {
		log.Printf("[qishui-qr] poll via_signer=%v resend=%v status=%q err=%d scan_app_id=%d has_redirect=%v cookies=%v has_sid=%v",
			usedSigner, isResend, statusStr, parsed.Data.ErrorCode, parsed.Data.ScanAppID, redirectURL != "", cookieMapNames(ckMap), foundSessionID != "")
	}

	var profile AccountProfile
	if isConfirmedStatus && foundSessionID != "" {
		if _, has := ckMap["sessionid"]; !has {
			ckMap["sessionid"] = foundSessionID
		}
		fullCookie := formatCookieMap(ckMap)
		if fullCookie == "" {
			fullCookie = "sessionid=" + foundSessionID + ";"
		}
		if p, pErr := c.VerifyAccount(ctx, fullCookie); pErr == nil {
			profile = p
		} else {
			uid := cleanAnyStr(parsed.Data.UserInfo.UserID)
			if uid == "" || uid == "0" {
				uid = "qs_" + foundSessionID[:minInt(8, len(foundSessionID))]
			}
			nick := strings.TrimSpace(parsed.Data.UserInfo.ScreenName)
			if nick == "" {
				nick = "汽水用户"
			}
			profile = AccountProfile{
				UserID:    uid,
				Nickname:  nick,
				AvatarURL: strings.TrimSpace(parsed.Data.UserInfo.AvatarURL),
				VIPLabel:  "汽水已授权",
				Cookie:    fullCookie,
				SessionID: foundSessionID,
			}
		}
	}

	c.mu.Lock()
	sess, ok = c.sessions[sessionID]
	if !ok {
		c.mu.Unlock()
		return nil, errors.New("汽水扫码会话已取消")
	}
	sess.Cookies = ckMap
	sess.CookieHeader = formatCookieMap(ckMap)
	sess.CSRFToken = csrfToken

	desc := strings.TrimSpace(parsed.Data.Description)
	switch {
	case isConfirmedStatus:
		if foundSessionID == "" {
			sess.Status = "failed"
			sess.Message = fmt.Sprintf("汽水 App 已确认登录，但未返回有效 sessionid 凭据（status=%s, hasRedirect=%v），请刷新重试", statusStr, redirectURL != "")
		} else {
			sess.Status = "completed"
			sess.SecondVerifyState = "completed"
			sess.Message = "汽水音乐登录成功"
			sess.SessionID = foundSessionID
			sess.Cookie = profile.Cookie
			sess.UserID = profile.UserID
			sess.Nickname = profile.Nickname
			sess.AvatarURL = profile.AvatarURL
			sess.VIPLevel = profile.VIPLevel
			sess.VIPLabel = profile.VIPLabel
		}
	case parsed.Data.ErrorCode == 7 || strings.Contains(desc, "访问太频繁") || strings.Contains(desc, "操作频繁"):
		// Temporary rate-limit: cool down for 5 seconds without marking the QR failed.
		sess.CooldownUntil = time.Now().Add(5 * time.Second)
		if sess.Status == "" || sess.Status == "pending" {
			sess.Status = "pending"
		}
		sess.Message = "汽水正在确认登录，请稍候…"
	case parsed.Data.ErrorCode == 2046:
		// ByteDance secondary identity verification: keep signer BrowserContext alive & extend TTL to 10 minutes.
		sess.Status = "second_verify"
		sess.SecondVerifyRequired = true
		sess.SecondVerifyState = "pending"
		if len(rawData) > 0 {
			sess.SecondVerifyDecision = rawData
		}
		sess.SecondVerifyGeneral = flattenURLValues(c.passportCommonParams(&sessSnapshot, randomHex(4)))
		if time.Until(sess.ExpiresAt) < 10*time.Minute {
			sess.ExpiresAt = time.Now().Add(10 * time.Minute)
		}
		if isResend {
			sess.Message = "请继续完成字节安全二次验证"
		} else {
			sess.Message = "账号需完成字节安全二次验证，请在下方官方验证框中完成验证"
		}
	case statusStr == "scanned" || statusStr == "2" || (statusStr == "new" && parsed.Data.ScanAppID > 0):
		sess.Status = "scanned"
		sess.Message = "汽水音乐 App 已扫码，请在手机端点击「允许登录」"
	case statusStr == "expired" || statusStr == "expire" || statusStr == "timeout" || statusStr == "4" || parsed.Data.ErrorCode == 2:
		sess.Status = "expired"
		sess.Message = "二维码已过期，请刷新重试"
	case statusStr == "refused" || statusStr == "canceled" || statusStr == "cancelled" || statusStr == "5":
		sess.Status = "failed"
		sess.Message = "手机端已取消授权"
	case parsed.Data.ErrorCode != 0:
		if desc == "" {
			desc = fmt.Sprintf("上游返回错误码 %d", parsed.Data.ErrorCode)
		}
		sess.Status = "failed"
		if parsed.Data.ErrorCode == 1049 {
			sess.Message = fmt.Sprintf("汽水服务端风控拦截(1049)：%s。请刷新二维码重试或改用歌单分享链接导入", desc)
		} else {
			sess.Message = fmt.Sprintf("汽水扫码校验失败(%d)：%s", parsed.Data.ErrorCode, desc)
		}
	default:
		sess.Status = "pending"
		sess.Message = "请使用已登录的「汽水音乐 App」扫描二维码确认登录"
	}
	shouldClose := usedSigner && signerBase != "" && (sess.Status == "completed" || sess.Status == "expired" || sess.Status == "failed")
	cp := *sess
	c.mu.Unlock()

	if shouldClose {
		c.closeSignerSession(signerBase, sessSnapshot.SessionKey)
	}
	return &cp, nil
}

func (c *Client) cleanupExpiredLocked() {
	now := time.Now()
	for k, v := range c.sessions {
		if now.After(v.ExpiresAt.Add(2 * time.Minute)) {
			if v.ViaSigner && v.SessionKey != "" {
				if base := c.signerURL; base != "" {
					c.closeSignerSession(base, v.SessionKey)
				} else if c.testClient == nil {
					if c.embeddedSigner != nil && c.embeddedSigner.Available() {
						c.closeSignerSession(embeddedSignerSentinel, v.SessionKey)
					} else {
						c.closeSignerSession(defaultQishuiSignerURL, v.SessionKey)
					}
				}
			}
			delete(c.sessions, k)
		}
	}
}

func (c *Client) isProbeHostAllowed(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	if c.testClient == nil {
		return true
	}
	u, err := url.Parse(host)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

type accountProbeTarget struct {
	label string
	host  string
	url   string
	kind  string // "luna_h5" | "luna_pc" | "passport"
}

func (c *Client) buildAccountProbeTargets() []accountProbeTarget {
	pcQuery := c.pcAppParams().Encode()
	var targets []accountProbeTarget
	seen := map[string]bool{}
	add := func(label, host, fullURL, kind string) {
		if !c.isProbeHostAllowed(host) || seen[fullURL] {
			return
		}
		seen[fullURL] = true
		targets = append(targets, accountProbeTarget{label: label, host: host, url: fullURL, kind: kind})
	}
	// 1. Qishui H5 /luna/h5/me (api.qishui.com) — works without X-Helios/X-Medusa & returns full user_info + is_vip + vip_stage!
	add("api.qishui.com/luna/h5/me", c.pcHost, c.pcHost+"/luna/h5/me?aid="+passportAID, "luna_h5")
	// 2. Douyin Luna H5 /luna/h5/me (beta-luna.douyin.com) — .douyin.com mirror with full user_info + is_vip + vip_stage.
	if c.lunaHost != c.pcHost {
		add("beta-luna.douyin.com/luna/h5/me", c.lunaHost, c.lunaHost+"/luna/h5/me?aid="+passportAID, "luna_h5")
	}
	// 3. Qishui PC /luna/pc/me — legacy / signed desktop fallback.
	add("api.qishui.com/luna/pc/me", c.pcHost, c.pcHost+"/luna/pc/me?"+pcQuery, "luna_pc")
	// 4. Qishui Passport /passport/web/account/info/ — validates sessionid even if account hasn't activated Luna yet.
	add("api.qishui.com/passport", c.pcHost, c.pcHost+"/passport/web/account/info/?aid="+passportAID+"&account_sdk_source=web", "passport")
	// 5. Douyin Luna Passport /passport/web/account/info/ — .douyin.com Passport fallback.
	if c.lunaHost != c.pcHost {
		add("beta-luna.douyin.com/passport", c.lunaHost, c.lunaHost+"/passport/web/account/info/?account_sdk_source=web", "passport")
	}
	return targets
}

func mergeRotatedCookies(cookie, sid string, respCookies []*http.Cookie) (string, string) {
	if len(respCookies) == 0 {
		return cookie, sid
	}
	ckMap := map[string]string{}
	var order []string
	add := func(k, v string) {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || v == "" {
			return
		}
		if _, ok := ckMap[k]; !ok {
			order = append(order, k)
		}
		ckMap[k] = v
	}
	for _, part := range strings.Split(cookie, ";") {
		if kv := strings.SplitN(strings.TrimSpace(part), "=", 2); len(kv) == 2 {
			add(kv[0], kv[1])
		}
	}
	for _, sc := range respCookies {
		if sc != nil && sc.Name != "" && sc.Value != "" && sc.MaxAge >= 0 {
			add(sc.Name, sc.Value)
			lower := strings.ToLower(sc.Name)
			if lower == "sessionid" || lower == "sessionid_ss" || lower == "sid_tt" {
				sid = sc.Value
			}
		}
	}
	parts := make([]string, 0, len(order))
	for _, k := range order {
		parts = append(parts, k+"="+ckMap[k])
	}
	return strings.Join(parts, "; "), sid
}

func parseLunaProfile(parsed map[string]any, cookie, sid string) (AccountProfile, string, bool) {
	info, _ := parsed["user_info"].(map[string]any)
	if info == nil {
		info, _ = parsed["my_info"].(map[string]any)
	}
	if info == nil {
		info, _ = parsed["user"].(map[string]any)
	}
	if info == nil {
		info = parsed
	}
	uid := cleanAnyStr(info["id"])
	if uid == "" {
		uid = cleanAnyStr(info["user_id"])
	}
	if uid == "" || uid == "0" {
		code := cleanAnyStr(parsed["status_code"])
		msg := ""
		if si, ok := parsed["status_info"].(map[string]any); ok {
			msg = cleanAnyStr(si["status_msg"])
		}
		if msg == "" {
			msg = cleanAnyStr(parsed["status_msg"])
		}
		reason := strings.TrimSpace(strings.TrimSpace(code + " " + msg))
		return AccountProfile{}, reason, false
	}
	nick := cleanAnyStr(info["nickname"])
	if nick == "" {
		nick = cleanAnyStr(info["name"])
	}
	if nick == "" {
		nick = "汽水用户 " + uid
	}
	avatar := pickMediaURL(info["avatar_url"])
	if avatar == "" {
		avatar = pickMediaURL(info["url_avatar"])
	}
	if avatar == "" {
		avatar = pickMediaURL(info["medium_avatar_url"])
	}
	if avatar == "" {
		avatar = pickMediaURL(info["thumb_avatar_url"])
	}
	stage := cleanAnyStr(info["vip_stage"])
	stageLower := strings.ToLower(stage)
	isVIP, _ := info["is_vip"].(bool)
	if stageLower == "vip" || stageLower == "svip" {
		isVIP = true
	}
	vipLevel := 0
	vipLabel := "普通用户"
	if isVIP {
		vipLevel = 1
		vipLabel = "汽水 VIP"
		if stage != "" {
			vipLabel = "汽水 VIP (" + stage + ")"
		}
	}
	return AccountProfile{
		UserID:    uid,
		Nickname:  nick,
		AvatarURL: avatar,
		DouyinID:  cleanAnyStr(info["douyin_id"]),
		VIPLevel:  vipLevel,
		VIPLabel:  vipLabel,
		Cookie:    cookie,
		SessionID: sid,
	}, "", true
}

func parsePassportAccountProfile(parsed map[string]any, cookie, sid string) (AccountProfile, string, bool) {
	msgFlag := strings.ToLower(cleanAnyStr(parsed["message"]))
	data, _ := parsed["data"].(map[string]any)
	if data == nil {
		return AccountProfile{}, msgFlag, false
	}
	if msgFlag == "error" {
		desc := cleanAnyStr(data["description"])
		if desc == "" {
			desc = cleanAnyStr(data["name"])
		}
		if code := cleanAnyStr(data["error_code"]); code != "" && code != "0" {
			if desc != "" {
				desc = code + " " + desc
			} else {
				desc = code
			}
		}
		return AccountProfile{}, desc, false
	}
	uid := cleanAnyStr(data["user_id_str"])
	if uid == "" || uid == "0" {
		uid = cleanAnyStr(data["user_id"])
	}
	if uid == "" || uid == "0" {
		uid = cleanAnyStr(data["id"])
	}
	if uid == "" || uid == "0" {
		uid = cleanAnyStr(data["uid"])
	}
	if uid == "" || uid == "0" {
		desc := cleanAnyStr(data["description"])
		if desc == "" {
			desc = cleanAnyStr(data["name"])
		}
		return AccountProfile{}, desc, false
	}
	nick := cleanAnyStr(data["screen_name"])
	if nick == "" {
		nick = cleanAnyStr(data["nickname"])
	}
	if nick == "" {
		nick = cleanAnyStr(data["name"])
	}
	if nick == "" {
		nick = cleanAnyStr(data["user_name"])
	}
	if nick == "" {
		nick = "抖音/汽水用户 " + uid
	}
	avatar := pickMediaURL(data["avatar_url"])
	if avatar == "" {
		avatar = pickMediaURL(data["url_avatar"])
	}
	isVIP, _ := data["is_vip"].(bool)
	vipLevel := 0
	vipLabel := "抖音/汽水已授权 (普通)"
	if isVIP {
		vipLevel = 1
		vipLabel = "汽水 VIP"
	}
	return AccountProfile{
		UserID:    uid,
		Nickname:  nick,
		AvatarURL: avatar,
		DouyinID:  cleanAnyStr(data["unique_id"]),
		VIPLevel:  vipLevel,
		VIPLabel:  vipLabel,
		Cookie:    cookie,
		SessionID: sid,
	}, "", true
}

func (c *Client) verifySession(ctx context.Context, cookieOrSessionID string) (profile AccountProfile, authExpired bool, err error) {
	cookie, sid := NormalizeSessionCookie(cookieOrSessionID)
	if cookie == "" {
		return AccountProfile{}, true, errors.New("汽水 Cookie 或 sessionid 不能为空")
	}
	outboundCookie := expandSessionCookie(cookie, sid)
	targets := c.buildAccountProbeTargets()
	if len(targets) == 0 {
		return AccountProfile{}, false, errors.New("未配置有效的汽水账号校验端点")
	}

	var reasons []string
	var lastNetErr error
	sawAuthRejected := false

	for _, t := range targets {
		req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, t.url, nil)
		if rErr != nil {
			lastNetErr = rErr
			continue
		}
		if t.kind == "luna_pc" {
			req.Header.Set("User-Agent", defaultPCUA)
			req.Header.Set("x-luna-background-type", "foreground")
			req.Header.Set("x-luna-is-background-req", "0")
			req.Header.Set("x-luna-is-local-user", "1")
		} else {
			req.Header.Set("User-Agent", defaultWebUA)
			req.Header.Set("Referer", t.host+"/")
		}
		req.Header.Set("Cookie", outboundCookie)
		req.Header.Set("Accept", "application/json")

		resp, dErr := c.httpClient(12 * time.Second).Do(req)
		if dErr != nil {
			lastNetErr = dErr
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			lastNetErr = readErr
			continue
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			sawAuthRejected = true
			reasons = append(reasons, fmt.Sprintf("%s: HTTP %d", t.label, resp.StatusCode))
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastNetErr = fmt.Errorf("%s 返回 HTTP %d", t.label, resp.StatusCode)
			continue
		}
		var parsed map[string]any
		if uErr := json.Unmarshal(raw, &parsed); uErr != nil {
			lastNetErr = fmt.Errorf("解析 %s 响应失败: %w", t.label, uErr)
			continue
		}
		mergedCookie, mergedSID := mergeRotatedCookies(cookie, sid, resp.Cookies())
		var p AccountProfile
		var reason string
		var ok bool
		if t.kind == "luna_h5" || t.kind == "luna_pc" {
			p, reason, ok = parseLunaProfile(parsed, mergedCookie, mergedSID)
		} else {
			p, reason, ok = parsePassportAccountProfile(parsed, mergedCookie, mergedSID)
		}
		if ok {
			return p, false, nil
		}
		sawAuthRejected = true
		if reason != "" {
			reasons = append(reasons, fmt.Sprintf("%s: %s", t.label, reason))
		}
	}

	if sawAuthRejected {
		if len(reasons) > 0 {
			if len(reasons) > 2 {
				reasons = reasons[:2]
			}
			return AccountProfile{}, true, fmt.Errorf("汽水 sessionid/Cookie 已失效或未登录（%s）", strings.Join(reasons, "；"))
		}
		return AccountProfile{}, true, errors.New("汽水 sessionid/Cookie 已失效或未登录")
	}
	if lastNetErr != nil {
		return AccountProfile{}, false, fmt.Errorf("校验汽水账号网络异常: %w", lastNetErr)
	}
	return AccountProfile{}, false, errors.New("校验汽水账号失败")
}

// VerifyAccount validates a Soda Music / Douyin sessionid or Cookie across Qishui PC and Douyin Passport endpoints.
func (c *Client) VerifyAccount(ctx context.Context, cookieOrSessionID string) (AccountProfile, error) {
	profile, _, err := c.verifySession(ctx, cookieOrSessionID)
	return profile, err
}

// RefreshSession keeps a Soda Music / Douyin sessionid/Cookie alive,
// captures any rotated Set-Cookie session tokens (sessionid / sessionid_ss / sid_tt),
// and distinguishes explicit auth expiry from transient network errors.
func (c *Client) RefreshSession(ctx context.Context, cookieOrSessionID string) (profile AccountProfile, authExpired bool, err error) {
	return c.verifySession(ctx, cookieOrSessionID)
}

// =============================================================================
// User Playlists, Discover Square, Official Leaderboards & Share-Link Import
// =============================================================================

// GetUserPlaylists fetches personal playlists via PC/H5 endpoints using default headers.
func (c *Client) GetUserPlaylists(ctx context.Context, cookieOrSessionID string) ([]RemotePlaylist, error) {
	return c.GetUserPlaylistsWithHeaders(ctx, cookieOrSessionID, "", "")
}

// GetUserPlaylistsWithHeaders fetches personal created/favorite/collected playlists,
// honoring optional X-Helios/X-Medusa headers and automatically falling back to H5 endpoints
// or the local bdms qishui-signer bridge when ByteDance rejects unsigned PC endpoints (1000006).
func (c *Client) GetUserPlaylistsWithHeaders(ctx context.Context, cookieOrSessionID, xHelios, xMedusa string) ([]RemotePlaylist, error) {
	cookie, sid := NormalizeSessionCookie(cookieOrSessionID)
	if cookie == "" {
		return nil, errors.New("汽水 Cookie 或 sessionid 不能为空")
	}
	outboundCookie := expandSessionCookie(cookie, sid)
	hosts := []string{c.pcHost}
	if c.lunaHost != "" && c.lunaHost != c.pcHost && c.isProbeHostAllowed(c.lunaHost) {
		hosts = append(hosts, c.lunaHost)
	}

	var (
		signerBase    string
		signerSessKey string
		signerCookies []signerCookieItem
		signerChecked bool
	)
	defer func() {
		if signerBase != "" && signerSessKey != "" {
			c.closeSignerSession(signerBase, signerSessKey)
		}
	}()
	ensureSigner := func() string {
		if !signerChecked {
			signerChecked = true
			signerBase = c.activeSignerURL(ctx)
			if signerBase != "" {
				signerSessKey = "qs_pl_" + randomHex(6)
				ckMap := map[string]string{}
				mergeCookieStringIntoMap(ckMap, outboundCookie)
				for _, dom := range []string{".qishui.com", ".douyin.com"} {
					for k, v := range ckMap {
						signerCookies = append(signerCookies, signerCookieItem{Name: k, Value: v, Domain: dom})
					}
				}
			}
		}
		return signerBase
	}

	fetchJSON := func(path string, extra map[string]string) (map[string]any, error) {
		q := c.pcAppParams()
		for k, v := range extra {
			q.Set(k, v)
		}
		var lastErr error
		hitForbidden := false
		for _, host := range hosts {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+path+"?"+q.Encode(), nil)
			if err != nil {
				lastErr = err
				continue
			}
			req.Header.Set("User-Agent", defaultPCUA)
			req.Header.Set("x-luna-background-type", "foreground")
			req.Header.Set("x-luna-is-background-req", "0")
			req.Header.Set("x-luna-is-local-user", "1")
			req.Header.Set("Cookie", outboundCookie)
			req.Header.Set("Accept", "application/json")
			if strings.TrimSpace(xHelios) != "" {
				req.Header.Set("X-Helios", strings.TrimSpace(xHelios))
			}
			if strings.TrimSpace(xMedusa) != "" {
				req.Header.Set("X-Medusa", strings.TrimSpace(xMedusa))
			}

			resp, err := c.httpClient(12 * time.Second).Do(req)
			if err != nil {
				lastErr = err
				continue
			}
			raw, rErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			resp.Body.Close()
			if rErr != nil {
				lastErr = rErr
				continue
			}
			var parsed map[string]any
			if err := json.Unmarshal(raw, &parsed); err != nil {
				lastErr = err
				continue
			}
			sc := anyInt(parsed["status_code"])
			if sc == 0 {
				return parsed, nil
			}
			if sc == 1000006 {
				hitForbidden = true
			}
			lastErr = fmt.Errorf("汽水歌单接口(%s)返回 status_code=%d", path, sc)
		}
		if hitForbidden {
			if base := ensureSigner(); base != "" {
				hdrs := map[string]string{
					"Accept":                   "application/json",
					"x-luna-background-type":   "foreground",
					"x-luna-is-background-req": "0",
					"x-luna-is-local-user":     "1",
				}
				if strings.TrimSpace(xHelios) != "" {
					hdrs["X-Helios"] = strings.TrimSpace(xHelios)
				}
				if strings.TrimSpace(xMedusa) != "" {
					hdrs["X-Medusa"] = strings.TrimSpace(xMedusa)
				}
				targetURL := c.pcHost + path + "?" + q.Encode()
				sRes, sErr := c.doSignerRequestWithCookies(ctx, base, signerSessKey, http.MethodGet, targetURL, hdrs, signerCookies, "", randomMSToken(), false)
				if sErr == nil && len(sRes.Body) > 0 {
					var parsed map[string]any
					if json.Unmarshal(sRes.Body, &parsed) == nil && anyInt(parsed["status_code"]) == 0 {
						return parsed, nil
					}
				}
			}
		}
		return nil, lastErr
	}

	var out []RemotePlaylist
	seen := map[string]bool{}
	appendRaw := func(pl map[string]any) {
		if pl == nil {
			return
		}
		if sub, ok := pl["playlist"].(map[string]any); ok {
			pl = sub
		}
		id := cleanAnyStr(pl["id"])
		if id == "" || seen[id] {
			return
		}
		name := cleanAnyStr(pl["title"])
		if name == "" {
			name = cleanAnyStr(pl["name"])
		}
		if name == "" {
			name = "汽水歌单 " + id
		}
		cnt := anyInt(pl["count_tracks"])
		if cnt == 0 {
			cnt = anyInt(pl["track_count"])
		}
		cover := pickMediaURL(pl["url_cover"])
		if cover == "" {
			cover = pickMediaURL(pl["cover_url"])
		}
		seen[id] = true
		out = append(out, RemotePlaylist{
			ID:        id,
			Name:      name,
			CoverURL:  cover,
			SongCount: cnt,
		})
	}

	var firstErr error
	succeeded := false
	// 1. Created playlists (/luna/pc/me/playlist)
	if parsed, err := fetchJSON("/luna/pc/me/playlist", map[string]string{"cursor": "", "count": "50"}); err == nil {
		succeeded = true
		if arr, ok := parsed["playlists"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					appendRaw(m)
				}
			}
		}
	} else {
		firstErr = err
	}

	// 2. User playlists including "我喜欢的音乐" (/luna/pc/user/playlist?user_id=...)
	if prof, pErr := c.VerifyAccount(ctx, cookieOrSessionID); pErr == nil && prof.UserID != "" {
		if parsed, err := fetchJSON("/luna/pc/user/playlist", map[string]string{"user_id": prof.UserID, "cursor": "", "count": "50"}); err == nil {
			succeeded = true
			if arr, ok := parsed["playlists"].([]any); ok {
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok {
						appendRaw(m)
					}
				}
			}
		} else if firstErr == nil {
			firstErr = err
		}
	}

	// 3. Collected playlists (/luna/pc/me/collection/mixed)
	if parsed, err := fetchJSON("/luna/pc/me/collection/mixed", map[string]string{"cursor": "", "count": "50", "item_types": "playlist"}); err == nil {
		succeeded = true
		for _, key := range []string{"mixed_collections", "playlists"} {
			if arr, ok := parsed[key].([]any); ok {
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok {
						appendRaw(m)
					}
				}
			}
		}
	}

	// 4. H5 fallback (/luna/h5/me/playlist) when PC endpoints returned nothing or were gated.
	if len(out) == 0 {
		if parsed, err := fetchJSON("/luna/h5/me/playlist", map[string]string{"cursor": "", "count": "50"}); err == nil {
			succeeded = true
			if arr, ok := parsed["playlists"].([]any); ok {
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok {
						appendRaw(m)
					}
				}
			}
		}
	}

	if !succeeded && firstErr != nil {
		return nil, fmt.Errorf("%v（请使用「汽水 App 扫码登录」或直接粘贴汽水歌单分享短链导入）", firstErr)
	}
	return out, nil
}

// GetPlaylistDetail fetches tracks of a Soda Music playlist via beta-luna.douyin.com/luna/playlist/detail.
func (c *Client) GetPlaylistDetail(ctx context.Context, playlistID, cookieOrSessionID string) (RemotePlaylist, error) {
	pid := ExtractPlaylistID(playlistID)
	if pid == "" {
		return RemotePlaylist{}, errors.New("无效的汽水歌单 ID")
	}
	cookie, sid := NormalizeSessionCookie(cookieOrSessionID)
	cookie = expandSessionCookie(cookie, sid)
	var (
		title     string
		coverURL  string
		songCount int
		tracks    []domain.Track
		seen      = map[string]bool{}
		cursor    = ""
	)
	for page := 0; page < 4; page++ {
		payload := map[string]any{
			"playlist_id": pid,
			"count":       50,
		}
		if cursor != "" {
			payload["cursor"] = cursor
		}
		bodyBytes, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.lunaHost+"/luna/playlist/detail", bytes.NewReader(bodyBytes))
		if err != nil {
			return RemotePlaylist{}, err
		}
		req.Header.Set("User-Agent", defaultAppUA)
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		resp, err := c.httpClient(12 * time.Second).Do(req)
		if err != nil {
			if page == 0 {
				return RemotePlaylist{}, err
			}
			break
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			if page == 0 {
				return RemotePlaylist{}, fmt.Errorf("汽水歌单详情请求失败 (HTTP %d)", resp.StatusCode)
			}
			break
		}
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			if page == 0 {
				return RemotePlaylist{}, err
			}
			break
		}
		if pl, ok := parsed["playlist"].(map[string]any); ok {
			if title == "" {
				title = cleanAnyStr(pl["title"])
				if title == "" {
					title = cleanAnyStr(pl["name"])
				}
			}
			if coverURL == "" {
				coverURL = pickMediaURL(pl["url_cover"])
			}
			if songCount == 0 {
				songCount = anyInt(pl["count_tracks"])
			}
		}
		resources, _ := parsed["media_resources"].([]any)
		addedThisPage := 0
		for _, item := range resources {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			tr, ok := extractTrackFromResource(m)
			if !ok || seen[tr.ID] {
				continue
			}
			seen[tr.ID] = true
			tracks = append(tracks, tr)
			addedThisPage++
		}
		nextCur := cleanAnyStr(parsed["next_cursor"])
		hasMore, _ := parsed["has_more"].(bool)
		if !hasMore || nextCur == "" || nextCur == cursor || addedThisPage == 0 {
			break
		}
		cursor = nextCur
	}
	if title == "" {
		title = "汽水歌单 " + pid
	}
	if songCount < len(tracks) {
		songCount = len(tracks)
	}
	return RemotePlaylist{
		ID:        pid,
		Name:      title,
		CoverURL:  coverURL,
		SongCount: songCount,
		Tracks:    tracks,
	}, nil
}

// GetDiscoverSongLists fetches curated recommended playlists from /luna/discover/mix (no login required).
func (c *Client) GetDiscoverSongLists(ctx context.Context, count int) ([]domain.SongListSummary, error) {
	if count <= 0 || count > 30 {
		count = 18
	}
	payload, _ := json.Marshal(map[string]any{"count": count})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.lunaHost+"/luna/discover/mix", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultAppUA)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("汽水发现歌单返回 HTTP %d", resp.StatusCode)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	var out []domain.SongListSummary
	seen := map[string]bool{}
	blocks, _ := parsed["inner_block"].([]any)
	for _, b := range blocks {
		bm, _ := b.(map[string]any)
		resources, _ := bm["resources"].([]any)
		for _, r := range resources {
			rm, _ := r.(map[string]any)
			ent, _ := rm["entity"].(map[string]any)
			pl, _ := ent["playlist"].(map[string]any)
			if pl == nil {
				pl, _ = rm["playlist"].(map[string]any)
			}
			if pl == nil {
				continue
			}
			id := cleanAnyStr(pl["id"])
			title := cleanAnyStr(pl["title"])
			if id == "" || title == "" || seen[id] {
				continue
			}
			seen[id] = true
			cnt := anyInt(pl["count_tracks"])
			playBadge := "汽水精选"
			if cnt > 0 {
				playBadge = fmt.Sprintf("%d 首", cnt)
			}
			out = append(out, domain.SongListSummary{
				Source:    domain.SourceQS,
				ID:        id,
				Name:      title,
				Author:    "汽水音乐精选",
				CoverURL:  pickMediaURL(pl["url_cover"]),
				PlayCount: playBadge,
				Total:     cnt,
			})
		}
	}
	return out, nil
}

// GetLeaderboards returns Soda Music official charts (Hot chart + top discover curated charts, all with covers).
func (c *Client) GetLeaderboards(ctx context.Context) ([]domain.Leaderboard, error) {
	var out []domain.Leaderboard
	if hotTracks, cover, err := c.fetchShareChartTracks(ctx); err == nil && len(hotTracks) > 0 {
		if cover == "" && len(hotTracks) > 0 {
			cover = hotTracks[0].CoverURL
		}
		out = append(out, domain.Leaderboard{
			Source:   domain.SourceQS,
			ID:       "qs_hot",
			BangID:   "qs_hot",
			Name:     "汽水热歌榜",
			CoverURL: cover,
			Update:   "每日更新",
		})
	}
	if lists, err := c.GetDiscoverSongLists(ctx, 18); err == nil {
		for _, sl := range lists {
			if len(out) >= 16 {
				break
			}
			out = append(out, domain.Leaderboard{
				Source:   domain.SourceQS,
				ID:       sl.ID,
				BangID:   sl.ID,
				Name:     sl.Name,
				CoverURL: sl.CoverURL,
				Update:   "汽水精选",
			})
		}
	}
	return out, nil
}

// GetLeaderboardTracks loads tracks for a Soda Music chart ("qs_hot" or playlist ID).
func (c *Client) GetLeaderboardTracks(ctx context.Context, bangID string, page int) (domain.SearchResult, error) {
	if page < 1 {
		page = 1
	}
	bangID = strings.TrimSpace(bangID)
	if bangID == "" || bangID == "qs_hot" {
		tracks, _, err := c.fetchShareChartTracks(ctx)
		if err != nil {
			return domain.SearchResult{}, err
		}
		return paginateQSTracks(tracks, page, 30), nil
	}
	pl, err := c.GetPlaylistDetail(ctx, bangID, "")
	if err != nil {
		return domain.SearchResult{}, err
	}
	return paginateQSTracks(pl.Tracks, page, 30), nil
}

// ResolveShareLink resolves qishui.douyin.com/s/... or music.douyin.com/qishui/share/... into a playlist or single track.
func (c *Client) ResolveShareLink(ctx context.Context, rawInput string) (RemotePlaylist, error) {
	input := strings.TrimSpace(rawInput)
	if input == "" {
		return RemotePlaylist{}, errors.New("请输入汽水音乐分享链接或歌单/歌曲 ID")
	}
	// Extract embedded http(s) URL if user pasted share text from Soda App.
	if idx := strings.Index(input, "http://"); idx >= 0 {
		input = strings.Fields(input[idx:])[0]
	} else if idx := strings.Index(input, "https://"); idx >= 0 {
		input = strings.Fields(input[idx:])[0]
	}

	resolvedURL := input
	if strings.HasPrefix(strings.ToLower(input), "http://") || strings.HasPrefix(strings.ToLower(input), "https://") {
		finalURL, err := c.followShareRedirects(ctx, input)
		if err == nil && finalURL != "" {
			resolvedURL = finalURL
		}
	}

	if pid := ExtractPlaylistID(resolvedURL); pid != "" {
		return c.GetPlaylistDetail(ctx, pid, "")
	}
	if tid := ExtractTrackID(resolvedURL); tid != "" {
		tr, _, _, err := c.fetchTrackViaH5SEO(ctx, tid, "", "")
		if err != nil {
			tr, _, _, err = c.fetchTrackViaSharePage(ctx, tid, "")
		}
		if err != nil {
			return RemotePlaylist{}, err
		}
		return RemotePlaylist{
			ID:        tid,
			Name:      "汽水单曲：" + tr.Name,
			CoverURL:  tr.CoverURL,
			SongCount: 1,
			Tracks:    []domain.Track{tr},
		}, nil
	}
	return RemotePlaylist{}, errors.New("无法从汽水音乐链接中解析歌单或歌曲 ID")
}

func (c *Client) followShareRedirects(ctx context.Context, startURL string) (string, error) {
	cur := startURL
	client := c.httpClient(10 * time.Second)
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	for i := 0; i < 6; i++ {
		u, err := url.Parse(cur)
		if err != nil {
			return cur, err
		}
		host := strings.ToLower(u.Hostname())
		if !strings.HasSuffix(host, "douyin.com") && !strings.HasSuffix(host, "qishui.com") {
			return cur, errors.New("仅允许汽水/抖音分享域名")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cur, nil)
		if err != nil {
			return cur, err
		}
		req.Header.Set("User-Agent", defaultWebUA)
		resp, err := client.Do(req)
		if err != nil {
			return cur, err
		}
		loc := resp.Header.Get("Location")
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && loc != "" {
			nextU, pErr := u.Parse(loc)
			if pErr != nil {
				return cur, nil
			}
			cur = nextU.String()
			continue
		}
		return cur, nil
	}
	return cur, nil
}

// =============================================================================
// Playback Resolution, Word-by-Word Lyrics & Search
// =============================================================================

// ResolveURL implements provider.PlaybackProvider for Soda Music tracks (anonymous fallback).
func (c *Client) ResolveURL(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
	cand, _, _, err := c.ResolvePlaybackWithAccount(ctx, track, quality, "")
	return cand, err
}

// ResolvePlaybackWithAccount resolves a Soda Music track using an optional authenticated VIP pool cookie.
func (c *Client) ResolvePlaybackWithAccount(
	ctx context.Context,
	track domain.Track,
	quality, cookieOrSessionID string,
) (cand *provider.PlaybackCandidate, isTrial bool, authExpired bool, err error) {
	tid := ExtractTrackID(track.ID)
	if tid == "" {
		tid = ExtractTrackID(track.Mid)
	}
	if tid == "" {
		return nil, false, false, errors.New("缺少汽水歌曲 track_id")
	}
	cookie := ""
	if strings.TrimSpace(cookieOrSessionID) != "" {
		ck, sid := NormalizeSessionCookie(cookieOrSessionID)
		cookie = expandSessionCookie(ck, sid)
	}
	// Primary: beta-luna.douyin.com/luna/h5/seo_track (multi-bitrate url_player_info + video_model)
	if _, c1, _, err1 := c.fetchTrackViaH5SEO(ctx, tid, quality, cookie); err1 == nil && c1 != nil && c1.URL != "" {
		trial := c1.Size > 0 && c1.Size < 650*1024 && track.DurationSeconds >= 90
		return c1, trial, false, nil
	}
	// Fallback: music.douyin.com/qishui/share/track _ROUTER_DATA
	if _, c2, _, err2 := c.fetchTrackViaSharePage(ctx, tid, cookie); err2 == nil && c2 != nil && c2.URL != "" {
		trial := c2.Size > 0 && c2.Size < 650*1024 && track.DurationSeconds >= 90
		return c2, trial, false, nil
	}
	return nil, false, false, errors.New("汽水音乐暂无可用音频流地址")
}

// GetLyrics fetches synced word-by-word & line LRC lyrics for a Soda Music track anonymously.
func (c *Client) GetLyrics(ctx context.Context, trackID string) (domain.Lyrics, error) {
	return c.GetLyricsWithCookie(ctx, trackID, "")
}

// GetLyricsWithCookie fetches synced word-by-word & line LRC lyrics for a Soda Music track,
// trying an optional authenticated session cookie first and automatically falling back to anonymous endpoints.
func (c *Client) GetLyricsWithCookie(ctx context.Context, trackID, cookieOrSessionID string) (domain.Lyrics, error) {
	tid := ExtractTrackID(trackID)
	if tid == "" {
		return domain.Lyrics{Source: domain.SourceQS, TrackID: trackID}, errors.New("缺少汽水歌曲 track_id")
	}
	cookie, _ := NormalizeSessionCookie(cookieOrSessionID)
	cookiesToTry := []string{""}
	if cookie != "" {
		cookiesToTry = []string{cookie, ""}
	}
	for _, ck := range cookiesToTry {
		if tr, _, lyr, err := c.fetchTrackViaH5SEO(ctx, tid, "", ck); err == nil && strings.TrimSpace(lyr.Lyric) != "" {
			lyr.Title = tr.Name
			lyr.Artist = tr.EffectiveArtist()
			return lyr, nil
		}
		if tr, _, lyr, err := c.fetchTrackViaSharePage(ctx, tid, ck); err == nil && strings.TrimSpace(lyr.Lyric) != "" {
			lyr.Title = tr.Name
			lyr.Artist = tr.EffectiveArtist()
			return lyr, nil
		}
	}
	return domain.Lyrics{Source: domain.SourceQS, TrackID: tid}, nil
}

// Search queries Soda Music PC mixed search using an authenticated sessionid cookie (and optional signature headers).
func (c *Client) Search(ctx context.Context, keyword string, page, pageSize int, cookieOrSessionID, xHelios, xMedusa string) (domain.SearchResult, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return domain.SearchResult{}, errors.New("搜索关键词不能为空")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = 20
	}
	cookie, _ := NormalizeSessionCookie(cookieOrSessionID)
	cursor := strconv.Itoa((page - 1) * pageSize)
	q := url.Values{
		"aid":             {passportAID},
		"app_name":        {"luna_pc"},
		"region":          {"cn"},
		"geo_region":      {"cn"},
		"os_region":       {"cn"},
		"device_id":       {c.deviceID},
		"iid":             {c.installID},
		"version_name":    {"3.0.0"},
		"version_code":    {"30000000"},
		"channel":         {"official"},
		"build_mode":      {"master"},
		"ac":              {"wifi"},
		"tz_name":         {"Asia/Shanghai"},
		"device_platform": {"windows"},
		"device_type":     {"Windows"},
		"os_version":      {"Windows 11"},
		"fp":              {c.deviceID},
		"q":               {keyword},
		"cursor":          {cursor},
		"search_method":   {"input"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.pcHost+"/luna/pc/search/mixed?"+q.Encode(), nil)
	if err != nil {
		return domain.SearchResult{}, err
	}
	req.Header.Set("User-Agent", defaultPCUA)
	req.Header.Set("Accept", "application/json")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if strings.TrimSpace(xHelios) != "" {
		req.Header.Set("X-Helios", strings.TrimSpace(xHelios))
	}
	if strings.TrimSpace(xMedusa) != "" {
		req.Header.Set("X-Medusa", strings.TrimSpace(xMedusa))
	}
	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return domain.SearchResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || len(raw) == 0 {
		return domain.SearchResult{Source: domain.SourceQS, Query: keyword, Page: page, PageSize: pageSize, Items: []domain.Track{}}, nil
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.SearchResult{Source: domain.SourceQS, Query: keyword, Page: page, PageSize: pageSize, Items: []domain.Track{}}, nil
	}
	groups, _ := parsed["result_groups"].([]any)
	var items []domain.Track
	seen := map[string]bool{}
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		arr, _ := gm["data"].([]any)
		for _, r := range arr {
			rm, _ := r.(map[string]any)
			tr, ok := extractTrackFromResource(rm)
			if !ok || seen[tr.ID] {
				continue
			}
			seen[tr.ID] = true
			items = append(items, tr)
			if len(items) >= pageSize {
				break
			}
		}
		if len(items) >= pageSize {
			break
		}
	}
	return domain.SearchResult{
		Source:   domain.SourceQS,
		Query:    keyword,
		Page:     page,
		PageSize: pageSize,
		Total:    len(items),
		HasMore:  len(items) >= pageSize,
		Items:    items,
	}, nil
}

func (c *Client) fetchTrackViaH5SEO(ctx context.Context, trackID, quality, cookie string) (domain.Track, *provider.PlaybackCandidate, domain.Lyrics, error) {
	endpoint := c.lunaHost + "/luna/h5/seo_track?track_id=" + url.QueryEscape(trackID) + "&device_platform=web"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return domain.Track{}, nil, domain.Lyrics{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 10) AppleWebKit/537.36")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(cookie) != "" {
		req.Header.Set("Cookie", strings.TrimSpace(cookie))
	}

	resp, err := c.httpClient(12 * time.Second).Do(req)
	if err != nil {
		return domain.Track{}, nil, domain.Lyrics{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return domain.Track{}, nil, domain.Lyrics{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return domain.Track{}, nil, domain.Lyrics{}, fmt.Errorf("汽水 seo_track 返回 HTTP %d", resp.StatusCode)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.Track{}, nil, domain.Lyrics{}, err
	}

	var track domain.Track
	if seoTrack, ok := parsed["seo_track"].(map[string]any); ok {
		if tMap, ok := seoTrack["track"].(map[string]any); ok {
			track = normalizeTrackMap(tMap)
		}
	}
	if track.ID == "" {
		track.Source = domain.SourceQS
		track.ID = trackID
		track.Mid = trackID
	}
	track.EnsureNormalized()

	var lyr domain.Lyrics
	if lyrMap, ok := parsed["lyric"].(map[string]any); ok {
		if rawContent := cleanAnyStr(lyrMap["content"]); rawContent != "" {
			lrcText, lines := ParseSodaLyricContent(rawContent)
			lyr = domain.Lyrics{
				Source:     domain.SourceQS,
				TrackID:    trackID,
				Title:      track.Name,
				Artist:     track.EffectiveArtist(),
				Lyric:      lrcText,
				WordByWord: rawContent,
				Lines:      lines,
			}
		}
	}

	var cand *provider.PlaybackCandidate
	if tp, ok := parsed["track_player"].(map[string]any); ok {
		// 1. Prefer url_player_info PlayInfoList (returns highest available bitrate + PlayAuth if encrypted).
		if upi := cleanAnyStr(tp["url_player_info"]); upi != "" {
			if c2 := c.resolveURLPlayerInfo(ctx, upi, quality); c2 != nil {
				cand = c2
			}
		}
		// 2. Fallback to inline video_model JSON.
		if cand == nil {
			if vmRaw := cleanAnyStr(tp["video_model"]); vmRaw != "" {
				var vm struct {
					VideoList []struct {
						MainURL   string `json:"main_url"`
						BackupURL string `json:"backup_url"`
						SpadeA    string `json:"spade_a"`
						Bitrate   int    `json:"bitrate"`
						Size      int64  `json:"size"`
					} `json:"video_list"`
				}
				if json.Unmarshal([]byte(vmRaw), &vm) == nil && len(vm.VideoList) > 0 {
					best := vm.VideoList[0]
					for _, it := range vm.VideoList[1:] {
						if it.Bitrate > best.Bitrate && (it.MainURL != "" || it.BackupURL != "") {
							best = it
						}
					}
					playURL := strings.TrimSpace(best.MainURL)
					if playURL == "" {
						playURL = strings.TrimSpace(best.BackupURL)
					}
					if playURL != "" {
						hdrs := map[string]string{}
						if strings.TrimSpace(best.SpadeA) != "" {
							if hexKey, kErr := media.DecryptSpadeA(best.SpadeA); kErr == nil {
								hdrs["X-Suxin-Decrypt-Key"] = hexKey
							}
						}
						cand = &provider.PlaybackCandidate{
							ProviderName: c.Name(),
							Source:       domain.SourceQS,
							Quality:      bitrateToQuality(best.Bitrate),
							URL:          playURL,
							Referer:      "https://music.douyin.com/",
							Headers:      hdrs,
							Size:         best.Size,
						}
					}
				}
			}
		}
	}
	return track, cand, lyr, nil
}

func (c *Client) resolveURLPlayerInfo(ctx context.Context, infoURL, requestedQuality string) *provider.PlaybackCandidate {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, infoURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", defaultWebUA)
	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil
	}
	var parsed struct {
		Result struct {
			Data struct {
				PlayInfoList []struct {
					MainPlayURL   string `json:"MainPlayUrl"`
					BackupPlayURL string `json:"BackupPlayUrl"`
					Bitrate       int    `json:"Bitrate"`
					Size          int64  `json:"Size"`
					Quality       string `json:"Quality"`
					PlayAuth      string `json:"PlayAuth"`
				} `json:"PlayInfoList"`
			} `json:"Data"`
		} `json:"Result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Result.Data.PlayInfoList) == 0 {
		return nil
	}
	best := parsed.Result.Data.PlayInfoList[0]
	for _, it := range parsed.Result.Data.PlayInfoList[1:] {
		if it.MainPlayURL == "" && it.BackupPlayURL == "" {
			continue
		}
		if it.Bitrate > best.Bitrate {
			best = it
		}
	}
	playURL := strings.TrimSpace(best.MainPlayURL)
	if playURL == "" {
		playURL = strings.TrimSpace(best.BackupPlayURL)
	}
	if playURL == "" {
		return nil
	}
	hdrs := map[string]string{}
	if strings.TrimSpace(best.PlayAuth) != "" {
		if hexKey, kErr := media.DecryptSpadeA(best.PlayAuth); kErr == nil {
			hdrs["X-Suxin-Decrypt-Key"] = hexKey
		}
	}
	q := bitrateToQuality(best.Bitrate)
	if requestedQuality != "" && q == "" {
		q = domain.NormalizeQuality(requestedQuality)
	}
	return &provider.PlaybackCandidate{
		ProviderName: c.Name(),
		Source:       domain.SourceQS,
		Quality:      q,
		URL:          playURL,
		Referer:      "https://music.douyin.com/",
		Headers:      hdrs,
		Size:         best.Size,
	}
}

func (c *Client) fetchTrackViaSharePage(ctx context.Context, trackID, cookie string) (domain.Track, *provider.PlaybackCandidate, domain.Lyrics, error) {
	rd, err := c.fetchShareRouterData(ctx, trackID, cookie)
	if err != nil {
		return domain.Track{}, nil, domain.Lyrics{}, err
	}
	awo := findAudioWithLyricsOption(rd)
	if awo == nil {
		return domain.Track{}, nil, domain.Lyrics{}, errors.New("分享页未找到音频元数据")
	}
	var track domain.Track
	if ti, ok := awo["trackInfo"].(map[string]any); ok {
		track = normalizeTrackMap(ti)
	}
	if track.ID == "" {
		track.Source = domain.SourceQS
		track.ID = trackID
		track.Mid = trackID
	}
	if track.Name == "" {
		track.Name = cleanAnyStr(awo["trackName"])
	}
	if len(track.Artists) == 0 {
		if aName := cleanAnyStr(awo["artistName"]); aName != "" {
			track.Artists = []string{aName}
		}
	}
	if track.CoverURL == "" {
		track.CoverURL = pickMediaURL(awo["coverURL"])
	}
	track.EnsureNormalized()

	var lyr domain.Lyrics
	if lMap, ok := awo["lyrics"].(map[string]any); ok {
		if sents, ok := lMap["sentences"].([]any); ok && len(sents) > 0 {
			lrcText, lines := SentencesToLRC(sents)
			lyr = domain.Lyrics{
				Source:  domain.SourceQS,
				TrackID: track.ID,
				Title:   track.Name,
				Artist:  track.EffectiveArtist(),
				Lyric:   lrcText,
				Lines:   lines,
			}
		}
	}

	var cand *provider.PlaybackCandidate
	if audioURL := strings.TrimSpace(cleanAnyStr(awo["url"])); audioURL != "" {
		cand = &provider.PlaybackCandidate{
			ProviderName: c.Name(),
			Source:       domain.SourceQS,
			Quality:      "128k",
			URL:          audioURL,
			Referer:      "https://music.douyin.com/",
		}
	}
	return track, cand, lyr, nil
}

func (c *Client) fetchShareChartTracks(ctx context.Context) ([]domain.Track, string, error) {
	rd, err := c.fetchShareRouterData(ctx, defaultHotSeedSong, "")
	if err != nil {
		return nil, "", err
	}
	awo := findAudioWithLyricsOption(rd)
	if awo == nil {
		return nil, "", errors.New("未找到汽水榜单数据")
	}
	var tracks []domain.Track
	seen := map[string]bool{}
	for _, key := range []string{"chartTracks", "relatedTracks", "artistTracks"} {
		arr, _ := awo[key].([]any)
		for _, item := range arr {
			im, _ := item.(map[string]any)
			tr, ok := extractTrackFromResource(im)
			if !ok || seen[tr.ID] {
				continue
			}
			seen[tr.ID] = true
			tracks = append(tracks, tr)
		}
	}
	cover := ""
	if len(tracks) > 0 {
		cover = tracks[0].CoverURL
	}
	return tracks, cover, nil
}

func (c *Client) fetchShareRouterData(ctx context.Context, trackID, cookie string) (map[string]any, error) {
	endpoint := c.shareHost + "/qishui/share/track?track_id=" + url.QueryEscape(trackID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultWebUA)
	if strings.TrimSpace(cookie) != "" {
		req.Header.Set("Cookie", strings.TrimSpace(cookie))
	}
	resp, err := c.httpClient(12 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("汽水分享页返回 HTTP %d", resp.StatusCode)
	}
	return ExtractRouterData(string(raw))
}

// =============================================================================
// Parsing Helpers (Pure Go, Exported for Unit Tests)
// =============================================================================

// ExtractTrackID extracts a numeric Soda Music track ID from a URL or bare ID string.
func ExtractTrackID(input string) string {
	s := strings.TrimSpace(input)
	if s == "" {
		return ""
	}
	if bareIDRe.MatchString(s) {
		return s
	}
	if m := trackIDRe.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	if u, err := url.Parse(s); err == nil {
		for _, k := range []string{"track_id", "trackId", "id"} {
			if v := strings.TrimSpace(u.Query().Get(k)); bareIDRe.MatchString(v) {
				return v
			}
		}
	}
	return ""
}

// ExtractPlaylistID extracts a numeric Soda Music playlist ID from a URL or bare ID string.
func ExtractPlaylistID(input string) string {
	s := strings.TrimSpace(input)
	if s == "" {
		return ""
	}
	if bareIDRe.MatchString(s) {
		return s
	}
	if m := playlistIDRe.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	if u, err := url.Parse(s); err == nil {
		for _, k := range []string{"playlist_id", "playlistId"} {
			if v := strings.TrimSpace(u.Query().Get(k)); bareIDRe.MatchString(v) {
				return v
			}
		}
	}
	return ""
}

// ExtractRouterData locates and parses the balanced _ROUTER_DATA JSON object from Soda Music share HTML.
func ExtractRouterData(htmlText string) (map[string]any, error) {
	markerIdx := strings.Index(htmlText, "_ROUTER_DATA")
	if markerIdx < 0 {
		return nil, errors.New("分享页未找到 _ROUTER_DATA")
	}
	startIdx := strings.IndexByte(htmlText[markerIdx:], '{')
	if startIdx < 0 {
		return nil, errors.New("分享页 _ROUTER_DATA 起始格式异常")
	}
	startIdx += markerIdx
	depth := 0
	inStr := false
	escaped := false
	endIdx := -1
	for i := startIdx; i < len(htmlText); i++ {
		ch := htmlText[i]
		if inStr {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
		} else if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				endIdx = i + 1
				break
			}
		}
	}
	if endIdx <= startIdx {
		return nil, errors.New("分享页 _ROUTER_DATA JSON 不完整")
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(htmlText[startIdx:endIdx]), &out); err != nil {
		return nil, fmt.Errorf("解析 _ROUTER_DATA JSON 失败: %w", err)
	}
	return out, nil
}

func findAudioWithLyricsOption(routerData map[string]any) map[string]any {
	loaderData, _ := routerData["loaderData"].(map[string]any)
	if loaderData == nil {
		return nil
	}
	for _, k := range []string{"track_page", "song_(id)/page", "track_(id)/page"} {
		if page, ok := loaderData[k].(map[string]any); ok {
			if opt, ok := page["audioWithLyricsOption"].(map[string]any); ok {
				return opt
			}
		}
	}
	for _, v := range loaderData {
		if page, ok := v.(map[string]any); ok {
			if opt, ok := page["audioWithLyricsOption"].(map[string]any); ok {
				return opt
			}
		}
	}
	return nil
}

// ParseSodaLyricContent converts Soda Music's `[startMs,durMs]<off,dur,0>word` format into standard LRC + LyricLines.
func ParseSodaLyricContent(raw string) (string, []domain.LyricLine) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	var lrcLines []string
	var lines []domain.LyricLine
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := lineTagRe.FindStringSubmatch(line)
		if len(m) != 4 {
			if strings.HasPrefix(line, "[") {
				lrcLines = append(lrcLines, line)
			}
			continue
		}
		startMs, _ := strconv.Atoi(m[1])
		durMs, _ := strconv.Atoi(m[2])
		body := m[3]
		var words []domain.LyricWord
		var textBuf strings.Builder
		matches := wordTagRe.FindAllStringSubmatch(body, -1)
		if len(matches) > 0 {
			for _, wm := range matches {
				wOff, _ := strconv.Atoi(wm[1])
				wDur, _ := strconv.Atoi(wm[2])
				wTxt := wm[4]
				textBuf.WriteString(wTxt)
				words = append(words, domain.LyricWord{
					StartMs:    startMs + wOff,
					DurationMs: wDur,
					Text:       wTxt,
				})
			}
		} else {
			textBuf.WriteString(body)
		}
		text := strings.TrimSpace(textBuf.String())
		if text == "" {
			continue
		}
		lrcLines = append(lrcLines, formatLRCTime(startMs)+text)
		lines = append(lines, domain.LyricLine{
			TimeMs:     startMs,
			DurationMs: durMs,
			Text:       text,
			Words:      words,
		})
	}
	joined := strings.Join(lrcLines, "\n")
	if len(lines) == 0 && strings.TrimSpace(joined) != "" {
		lines = domain.ParseStructuredLyrics(joined, "", "", "")
	}
	return joined, lines
}

// SentencesToLRC converts _ROUTER_DATA audioWithLyricsOption.lyrics.sentences into standard LRC + LyricLines.
func SentencesToLRC(sentences []any) (string, []domain.LyricLine) {
	var lrcLines []string
	var lines []domain.LyricLine
	for _, s := range sentences {
		sm, _ := s.(map[string]any)
		if sm == nil {
			continue
		}
		startMs := anyInt(sm["startMs"])
		endMs := anyInt(sm["endMs"])
		durMs := endMs - startMs
		if durMs < 0 {
			durMs = 0
		}
		var textBuf strings.Builder
		var words []domain.LyricWord
		if wArr, ok := sm["words"].([]any); ok {
			for _, w := range wArr {
				wm, _ := w.(map[string]any)
				if wm == nil {
					continue
				}
				wt := cleanAnyStr(wm["text"])
				textBuf.WriteString(wt)
				wStart := anyInt(wm["startMs"])
				wEnd := anyInt(wm["endMs"])
				wDur := wEnd - wStart
				if wDur < 0 {
					wDur = 0
				}
				words = append(words, domain.LyricWord{StartMs: wStart, DurationMs: wDur, Text: wt})
			}
		}
		text := strings.TrimSpace(textBuf.String())
		if text == "" {
			text = cleanAnyStr(sm["text"])
		}
		if text == "" {
			continue
		}
		lrcLines = append(lrcLines, formatLRCTime(startMs)+text)
		lines = append(lines, domain.LyricLine{
			TimeMs:     startMs,
			DurationMs: durMs,
			Text:       text,
			Words:      words,
		})
	}
	joined := strings.Join(lrcLines, "\n")
	if len(lines) == 0 && strings.TrimSpace(joined) != "" {
		lines = domain.ParseStructuredLyrics(joined, "", "", "")
	}
	return joined, lines
}

func formatLRCTime(ms int) string {
	if ms < 0 {
		ms = 0
	}
	m := ms / 60000
	s := (ms % 60000) / 1000
	cs := (ms % 1000) / 10
	return fmt.Sprintf("[%02d:%02d.%02d]", m, s, cs)
}

func extractTrackFromResource(m map[string]any) (domain.Track, bool) {
	if m == nil {
		return domain.Track{}, false
	}
	if ent, ok := m["entity"].(map[string]any); ok {
		m = ent
	}
	if tw, ok := m["track_wrapper"].(map[string]any); ok {
		if t, ok := tw["track"].(map[string]any); ok {
			tr := normalizeTrackMap(t)
			return tr, tr.ID != "" && tr.Name != ""
		}
	}
	if t, ok := m["track"].(map[string]any); ok {
		tr := normalizeTrackMap(t)
		return tr, tr.ID != "" && tr.Name != ""
	}
	tr := normalizeTrackMap(m)
	return tr, tr.ID != "" && tr.Name != ""
}

func normalizeTrackMap(t map[string]any) domain.Track {
	id := cleanAnyStr(t["id"])
	if id == "" {
		id = cleanAnyStr(t["track_id"])
	}
	name := cleanAnyStr(t["name"])
	if name == "" {
		name = cleanAnyStr(t["title"])
	}
	var artists []string
	if arr, ok := t["artists"].([]any); ok {
		for _, a := range arr {
			am, _ := a.(map[string]any)
			if am == nil {
				continue
			}
			an := cleanAnyStr(am["name"])
			if an == "" {
				an = cleanAnyStr(am["simple_display_name"])
			}
			if an == "" {
				if ui, ok := am["user_info"].(map[string]any); ok {
					an = cleanAnyStr(ui["nickname"])
				}
			}
			if an != "" {
				artists = append(artists, an)
			}
		}
	}
	albumName := ""
	albumID := ""
	cover := ""
	if al, ok := t["album"].(map[string]any); ok {
		albumName = cleanAnyStr(al["name"])
		albumID = cleanAnyStr(al["id"])
		cover = pickMediaURL(al["url_cover"])
		if cover == "" {
			cover = pickMediaURL(al["cover_url"])
		}
	}
	if cover == "" {
		cover = pickMediaURL(t["url_cover"])
	}
	if cover == "" {
		cover = pickMediaURL(t["cover_url"])
	}
	dur := anyInt(t["duration"])
	if dur > 10000 {
		dur = dur / 1000
	}
	tr := domain.Track{
		Source:             domain.SourceQS,
		ID:                 id,
		Mid:                id,
		Name:               name,
		Artists:            artists,
		Album:              albumName,
		AlbumID:            albumID,
		CoverURL:           cover,
		DurationSeconds:    dur,
		AvailableQualities: []string{"320k", "128k"},
	}
	tr.EnsureNormalized()
	return tr
}

func bitrateToQuality(bitrate int) string {
	switch {
	case bitrate >= 600000:
		return "flac"
	case bitrate >= 250000:
		return "320k"
	case bitrate >= 160000:
		return "192k"
	default:
		return "128k"
	}
}

func paginateQSTracks(all []domain.Track, page, pageSize int) domain.SearchResult {
	if page < 1 {
		page = 1
	}
	start := (page - 1) * pageSize
	if start >= len(all) {
		return domain.SearchResult{Source: domain.SourceQS, Page: page, PageSize: pageSize, Total: len(all), Items: []domain.Track{}}
	}
	end := start + pageSize
	if end > len(all) {
		end = len(all)
	}
	return domain.SearchResult{
		Source:   domain.SourceQS,
		Page:     page,
		PageSize: pageSize,
		Total:    len(all),
		HasMore:  end < len(all),
		Items:    all[start:end],
	}
}

func cleanAnyStr(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	default:
		s := strings.TrimSpace(fmt.Sprint(v))
		if s == "<nil>" {
			return ""
		}
		return s
	}
}

func anyInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
