package kuwo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
)

var allowedDomains = []string{
	"search.kuwo.cn",
	"m.kuwo.cn",
	"www.kuwo.cn",
	"wapi.kuwo.cn",
	"nplserver.kuwo.cn",
	"user.kuwo.cn",
	"vip1.kuwo.cn",
	"antiserver.kuwo.cn",
	"nmobi.kuwo.cn",
	"newlyric.kuwo.cn",
}

// CaptchaInfo represents Kuwo's web captcha challenge required before SMS/password login.
type CaptchaInfo struct {
	Token    string `json:"token"`
	ImageURL string `json:"imageUrl"` // data:image/png;base64,... or raw base64
}

// LoginResult carries parsed Kuwo login credentials returned by wapi.kuwo.cn or Cookie import.
type LoginResult struct {
	UserID    string
	WebSID    string
	KWToken   string
	Cookie    string
	Nickname  string
	AvatarURL string
}

// RemotePlaylist represents a Kuwo user or public playlist.
type RemotePlaylist struct {
	ID        string
	Name      string
	CoverURL  string
	SongCount int
	Tracks    []domain.Track
}

// AccountStatus carries verified Kuwo account metadata & VIP entitlements.
type AccountStatus struct {
	Nickname     string
	VIPLevel     int
	VIPLabel     string
	VIPExpiresAt int64
	Valid        bool
}

// Client provides zero-JS pure-Go Kuwo metadata (search + lyrics), official web login
// (captcha + SMS / password / Cookie import), and personal + public playlist import.
type Client struct {
	pool        *media.TransportPool
	wwwBaseURL  string // optional test override (default https://www.kuwo.cn)
	wapiBaseURL string // optional test override (default https://wapi.kuwo.cn)
	vipBaseURL  string // optional test override (default https://vip1.kuwo.cn)
	plBaseURL    string // optional test override (default http://nplserver.kuwo.cn)
	antiBaseURL     string // optional test override (default https://antiserver.kuwo.cn)
	nmobiBaseURL    string // optional test override (default https://nmobi.kuwo.cn)
	mBaseURL        string // optional test override (default https://m.kuwo.cn)
	newLyricBaseURL string // optional test override (default http://newlyric.kuwo.cn)
	testClient      *http.Client
}

func New(pool *media.TransportPool) *Client {
	return &Client{pool: pool}
}

func (c *Client) wwwBase() string {
	if strings.TrimSpace(c.wwwBaseURL) != "" {
		return strings.TrimRight(c.wwwBaseURL, "/")
	}
	return "https://www.kuwo.cn"
}

func (c *Client) wapiBase() string {
	if strings.TrimSpace(c.wapiBaseURL) != "" {
		return strings.TrimRight(c.wapiBaseURL, "/")
	}
	return "https://wapi.kuwo.cn"
}

func (c *Client) vipBase() string {
	if strings.TrimSpace(c.vipBaseURL) != "" {
		return strings.TrimRight(c.vipBaseURL, "/")
	}
	return "https://vip1.kuwo.cn"
}

func (c *Client) plBase() string {
	if strings.TrimSpace(c.plBaseURL) != "" {
		return strings.TrimRight(c.plBaseURL, "/")
	}
	return "http://nplserver.kuwo.cn"
}

var numericUIDRe = regexp.MustCompile(`^\d{4,20}$`)

func isValidKuwoUID(uid string) bool {
	return numericUIDRe.MatchString(strings.TrimSpace(uid))
}

func unescapeCookieField(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if decoded, err := url.QueryUnescape(s); err == nil && strings.TrimSpace(decoded) != "" {
		return strings.TrimSpace(decoded)
	}
	return s
}

func (c *Client) httpClient(timeout time.Duration) *http.Client {
	if c.testClient != nil {
		return c.testClient
	}
	return c.pool.NewClient("music", timeout, timeout, allowedDomains)
}

func jsonScalarString(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(val)
	case json.Number:
		return strings.TrimSpace(val.String())
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	default:
		s := strings.TrimSpace(fmt.Sprint(val))
		if s == "<nil>" {
			return ""
		}
		return s
	}
}

func (c *Client) Search(ctx context.Context, query string, page, pageSize int) (domain.SearchResult, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = 20
	}
	u := fmt.Sprintf(
		"http://search.kuwo.cn/r.s?client=kt&all=%s&pn=%d&rn=%d&uid=794762570&ver=kwplayer_ar_9.2.2.1&vipver=1&show_copyright_off=1&newver=1&ft=music&cluster=0&strategy=2012&encoding=utf8&rformat=json&vermerge=1&mobi=1&issubtitle=1",
		url.QueryEscape(strings.TrimSpace(query)), page-1, pageSize,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return domain.SearchResult{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "http://www.kuwo.cn/")

	resp, err := c.httpClient(6 * time.Second).Do(req)
	if err != nil {
		return domain.SearchResult{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return domain.SearchResult{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return domain.SearchResult{}, fmt.Errorf("kuwo search http %d", resp.StatusCode)
	}

	var parsed struct {
		Total   string `json:"TOTAL"`
		AbsList []struct {
			MusicRID string `json:"MUSICRID"`
			SongName string `json:"SONGNAME"`
			Artist   string `json:"ARTIST"`
			Album    string `json:"ALBUM"`
			AlbumID  string `json:"ALBUMID"`
			Duration string `json:"DURATION"`
			Pic      string `json:"hts_MVPIC"`
			WebPic   string `json:"web_albumpic_short"`
		} `json:"abslist"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(body), &parsed); err != nil {
		return domain.SearchResult{}, err
	}
	total, _ := strconv.Atoi(parsed.Total)
	items := make([]domain.Track, 0, len(parsed.AbsList))
	for _, it := range parsed.AbsList {
		rid := strings.TrimPrefix(strings.TrimSpace(it.MusicRID), "MUSIC_")
		if rid == "" {
			continue
		}
		dur, _ := strconv.Atoi(it.Duration)
		artist := html.UnescapeString(strings.ReplaceAll(it.Artist, "&", " / "))
		cover := strings.TrimSpace(it.Pic)
		if cover == "" && it.WebPic != "" {
			if strings.HasPrefix(it.WebPic, "http") {
				cover = it.WebPic
			} else {
				cover = "https://img4.kuwo.cn/star/albumcover/" + strings.TrimLeft(it.WebPic, "/")
			}
		}
		tr := domain.Track{
			Source:             domain.SourceKW,
			ID:                 rid,
			Mid:                rid,
			Name:               html.UnescapeString(it.SongName),
			ArtistText:         artist,
			Artists:            strings.Split(artist, " / "),
			Album:              html.UnescapeString(it.Album),
			AlbumID:            it.AlbumID,
			CoverURL:           cover,
			DurationSeconds:    dur,
			AvailableQualities: []string{"flac", "320k", "128k"},
		}
		tr.EnsureNormalized()
		items = append(items, tr)
	}
	return domain.SearchResult{
		Source:   domain.SourceKW,
		Query:    query,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  page*pageSize < total,
		Items:    items,
	}, nil
}

const kuwoChromeUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"

func (c *Client) mBase() string {
	if strings.TrimSpace(c.mBaseURL) != "" {
		return strings.TrimRight(c.mBaseURL, "/")
	}
	return "https://m.kuwo.cn"
}

func (c *Client) newLyricBase() string {
	if strings.TrimSpace(c.newLyricBaseURL) != "" {
		return strings.TrimRight(c.newLyricBaseURL, "/")
	}
	return "http://newlyric.kuwo.cn"
}

// SetLyricTestServerForTest configures local httptest endpoints for unit tests.
func (c *Client) SetLyricTestServerForTest(baseURL string, hc *http.Client) {
	c.wwwBaseURL = baseURL
	c.mBaseURL = baseURL
	c.newLyricBaseURL = baseURL
	c.testClient = hc
}

func formatKuwoLrcList(items []struct {
	LineLyric string `json:"lineLyric"`
	Time      string `json:"time"`
}) string {
	var sb strings.Builder
	for _, line := range items {
		sec, err := strconv.ParseFloat(strings.TrimSpace(line.Time), 64)
		if err != nil {
			continue
		}
		mins := int(sec) / 60
		rem := sec - float64(mins*60)
		text := strings.TrimSpace(html.UnescapeString(line.LineLyric))
		sb.WriteString(fmt.Sprintf("[%02d:%05.2f]%s\n", mins, rem, text))
	}
	return strings.TrimSpace(sb.String())
}

func (c *Client) fetchKuwoJSONLyric(ctx context.Context, endpoint, referer string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", kuwoChromeUA)
	req.Header.Set("Referer", referer)

	resp, err := c.httpClient(6 * time.Second).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var parsed struct {
		Status int `json:"status"`
		Code   int `json:"code"`
		Data   struct {
			LrcList []struct {
				LineLyric string `json:"lineLyric"`
				Time      string `json:"time"`
			} `json:"lrclist"`
		} `json:"data"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(body), &parsed); err != nil {
		return "", err
	}
	if len(parsed.Data.LrcList) == 0 {
		return "", fmt.Errorf("kuwo lyric empty (status=%d code=%d)", parsed.Status, parsed.Code)
	}
	rawLrc := formatKuwoLrcList(parsed.Data.LrcList)
	if rawLrc == "" {
		return "", errors.New("kuwo lyric formatted empty")
	}
	return rawLrc, nil
}

func (c *Client) fetchKuwoBinaryLyric(ctx context.Context, rid string) (string, error) {
	u := c.newLyricBase() + "/newlyric.lrc?" + domain.EncodeKuwoLyricParams(rid, false)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", kuwoChromeUA)
	resp, err := c.httpClient(6 * time.Second).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	decoded, err := domain.DecodeKuwoLRCX(body, false)
	if err != nil {
		return "", err
	}
	decoded = strings.TrimSpace(strings.ReplaceAll(decoded, "\r\n", "\n"))
	if decoded == "" {
		return "", errors.New("kuwo newlyric empty")
	}
	return decoded, nil
}

// GetLyrics fetches zero-JS Kuwo lyrics using a 3-tier fallback cascade:
// 1. www.kuwo.cn/openapi/v1/www/lyric/getlyric (most reliable)
// 2. m.kuwo.cn/newh5/singles/songinfoandlrc (full Chrome UA)
// 3. newlyric.kuwo.cn/newlyric.lrc (zlib + GB18030 -> UTF-8 decode)
func (c *Client) GetLyrics(ctx context.Context, rid string) (domain.Lyrics, error) {
	rid = strings.TrimPrefix(strings.TrimSpace(rid), "MUSIC_")
	if rid == "" {
		return domain.Lyrics{}, fmt.Errorf("empty kuwo rid")
	}
	var lastErr error
	attempts := []func() (string, error){
		func() (string, error) {
			return c.fetchKuwoJSONLyric(
				ctx,
				c.wwwBase()+"/openapi/v1/www/lyric/getlyric?musicId="+url.QueryEscape(rid),
				"https://www.kuwo.cn/play_detail/"+url.PathEscape(rid),
			)
		},
		func() (string, error) {
			return c.fetchKuwoJSONLyric(
				ctx,
				c.mBase()+"/newh5/singles/songinfoandlrc?musicId="+url.QueryEscape(rid),
				"https://m.kuwo.cn/",
			)
		},
		func() (string, error) {
			return c.fetchKuwoBinaryLyric(ctx, rid)
		},
	}
	for _, tryFetch := range attempts {
		rawLrc, err := tryFetch()
		if err == nil && strings.TrimSpace(rawLrc) != "" {
			return domain.Lyrics{
				Source:  domain.SourceKW,
				TrackID: rid,
				Lyric:   rawLrc,
				Lines:   domain.ParseStructuredLyrics(rawLrc, "", "", ""),
			}, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr != nil {
		return domain.Lyrics{}, lastErr
	}
	return domain.Lyrics{Source: domain.SourceKW, TrackID: rid}, nil
}

// =============================================================================
// Kuwo Official Web Login (Captcha + SMS / Password / Cookie Import)
// =============================================================================

func (c *Client) GetCaptcha(ctx context.Context) (CaptchaInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.wwwBase()+"/api/common/captcha/getcode?httpsStatus=1", nil)
	if err != nil {
		return CaptchaInfo{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://www.kuwo.cn/")
	resp, err := c.httpClient(8 * time.Second).Do(req)
	if err != nil {
		return CaptchaInfo{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Token string `json:"token"`
			Img   string `json:"img"`
			Image string `json:"image"`
		} `json:"data"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return CaptchaInfo{}, err
	}
	img := parsed.Data.Img
	if img == "" {
		img = parsed.Data.Image
	}
	if parsed.Data.Token == "" || img == "" {
		return CaptchaInfo{}, fmt.Errorf("酷我获取图形验证码失败 (code=%d %s)", parsed.Code, parsed.Msg)
	}
	if !strings.HasPrefix(img, "data:image") {
		img = "data:image/png;base64," + img
	}
	return CaptchaInfo{Token: parsed.Data.Token, ImageURL: img}, nil
}

func (c *Client) SendSMS(ctx context.Context, mobile, verifyCodeToken, verifyCode string) (string, error) {
	payload := map[string]string{
		"mobile":          strings.TrimSpace(mobile),
		"verifyCodeToken": strings.TrimSpace(verifyCodeToken),
		"verifyCode":      strings.TrimSpace(verifyCode),
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.wwwBase()+"/api/sms/mobileLoginCode?httpsStatus=1", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://www.kuwo.cn/")
	req.Header.Set("Origin", "https://www.kuwo.cn")
	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var parsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			TM any `json:"tm"`
		} `json:"data"`
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return "", err
	}
	if parsed.Code != 200 {
		return "", fmt.Errorf("发送短信验证码失败: %s (code=%d)", parsed.Msg, parsed.Code)
	}
	tm := jsonScalarString(parsed.Data.TM)
	if tm == "" {
		return "", errors.New("酷我短信发送成功但未返回 tm 凭据，请重试")
	}
	return tm, nil
}

func (c *Client) LoginByMobile(ctx context.Context, mobile, smsCode, tm string) (LoginResult, error) {
	mobile = strings.TrimSpace(mobile)
	smsCode = strings.TrimSpace(smsCode)
	tm = strings.TrimSpace(tm)
	if mobile == "" || smsCode == "" {
		return LoginResult{}, errors.New("请输入手机号与短信验证码")
	}
	if tm == "" {
		return LoginResult{}, errors.New("请先点击「发送短信验证码」获取最新验证码后再提交登录")
	}
	// Official kuwo.cn web client (shortAccountLogin) posts {mobile, smsCode, tm}.
	// Sending "code" instead of "smsCode" makes wapi.kuwo.cn treat smsCode as missing and reject with code=1108.
	payload := map[string]string{
		"mobile":  mobile,
		"smsCode": smsCode,
		"tm":      tm,
	}
	return c.postKuwoLogin(ctx, c.wapiBase()+"/api/www/login/loginByMobile?httpsStatus=1", payload)
}

func (c *Client) LoginByPassword(ctx context.Context, username, password, verifyCodeToken, verifyCode string) (LoginResult, error) {
	payload := map[string]string{
		"uname":           strings.TrimSpace(username),
		"password":        strings.TrimSpace(password),
		"verifyCodeToken": strings.TrimSpace(verifyCodeToken),
		"verifyCode":      strings.TrimSpace(verifyCode),
	}
	return c.postKuwoLogin(ctx, c.wapiBase()+"/api/www/login/loginByKw?httpsStatus=1", payload)
}

func (c *Client) postKuwoLogin(ctx context.Context, endpoint string, payload map[string]string) (LoginResult, error) {
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return LoginResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://www.kuwo.cn/")
	req.Header.Set("Origin", "https://www.kuwo.cn")

	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return LoginResult{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Cookies map[string]any `json:"cookies"`
		} `json:"data"`
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return LoginResult{}, err
	}
	mergedCookies := make(map[string]string, len(parsed.Data.Cookies))
	for k, v := range parsed.Data.Cookies {
		if sv := jsonScalarString(v); sv != "" {
			mergedCookies[k] = sv
		}
	}
	for _, ck := range resp.Cookies() {
		if strings.TrimSpace(ck.Name) != "" && strings.TrimSpace(ck.Value) != "" {
			if _, exists := mergedCookies[ck.Name]; !exists {
				mergedCookies[ck.Name] = strings.TrimSpace(ck.Value)
			}
		}
	}
	if parsed.Code != 200 || len(mergedCookies) == 0 {
		return LoginResult{}, fmt.Errorf("酷我登录失败: %s (code=%d)", parsed.Msg, parsed.Code)
	}
	var pairs []string
	lowerCookies := make(map[string]string, len(mergedCookies))
	for k, sv := range mergedCookies {
		pairs = append(pairs, k+"="+sv)
		lowerCookies[strings.ToLower(k)] = sv
	}
	pickFirst := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(lowerCookies[k]); v != "" {
				return v
			}
		}
		return ""
	}
	res := LoginResult{
		UserID:    pickFirst("userid", "loginuid", "t3kwid"),
		WebSID:    pickFirst("websid", "loginsid", "sid"),
		KWToken:   pickFirst("kw_token", "hm_token"),
		Nickname:  unescapeCookieField(pickFirst("uname3", "uname", "nickname", "username")),
		AvatarURL: unescapeCookieField(pickFirst("pic3", "headimg")),
		Cookie:    strings.Join(pairs, "; "),
	}
	if res.UserID == "" {
		return LoginResult{}, errors.New("酷我登录响应缺少 userid")
	}
	if res.Nickname == "" {
		res.Nickname = "酷我用户 " + res.UserID
	}
	return res, nil
}

// ParseCookieCredential extracts userid, websid, and kw_token from a pasted browser Cookie string.
func ParseCookieCredential(rawCookie, explicitUID, explicitWebSID string) (LoginResult, error) {
	lowerCookies := make(map[string]string)
	for _, part := range strings.Split(rawCookie, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		if k != "" && v != "" {
			if _, exists := lowerCookies[k]; !exists {
				lowerCookies[k] = v
			}
		}
	}
	pickFirst := func(explicit string, keys ...string) string {
		if strings.TrimSpace(explicit) != "" {
			return strings.TrimSpace(explicit)
		}
		for _, k := range keys {
			if v := strings.TrimSpace(lowerCookies[k]); v != "" {
				return v
			}
		}
		return ""
	}
	res := LoginResult{
		UserID:    pickFirst(explicitUID, "userid", "loginuid", "t3kwid"),
		WebSID:    pickFirst(explicitWebSID, "websid", "loginsid", "sid"),
		KWToken:   pickFirst("", "kw_token", "hm_token"),
		Nickname:  unescapeCookieField(pickFirst("", "uname3", "uname", "nickname", "username")),
		AvatarURL: unescapeCookieField(pickFirst("", "pic3", "headimg")),
		Cookie:    strings.TrimSpace(rawCookie),
	}
	if res.UserID == "" || (res.WebSID == "" && res.Cookie == "") {
		return LoginResult{}, errors.New("请提供酷我 userid 与 websid（或完整浏览器 Cookie）")
	}
	if res.Cookie == "" {
		res.Cookie = fmt.Sprintf("userid=%s; websid=%s", res.UserID, res.WebSID)
	}
	if res.Nickname == "" {
		res.Nickname = "酷我用户 " + res.UserID
	}
	return res, nil
}

// FetchVIPStatus queries vip1.kuwo.cn to inspect real Kuwo account validity & VIP tier.
func (c *Client) FetchVIPStatus(ctx context.Context, userID, webSID string) (vipLevel int, vipLabel string, vipExpiresAt int64, ok bool, err error) {
	userID = strings.TrimSpace(userID)
	webSID = strings.TrimSpace(webSID)
	if !isValidKuwoUID(userID) {
		return 0, "", 0, false, errors.New("酷我账号 ID 格式异常（非纯数字），请删除旧记录后重新登录")
	}
	u := fmt.Sprintf("%s/vip/v2/user/vip?op=ui&uid=%s&sid=%s", c.vipBase(), url.QueryEscape(userID), url.QueryEscape(webSID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, "", 0, false, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://www.kuwo.cn/")
	if webSID != "" {
		req.Header.Set("Cookie", fmt.Sprintf("userid=%s; websid=%s; sid=%s", userID, webSID, webSID))
	}
	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return 0, "", 0, false, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return 0, "", 0, false, err
	}
	var parsed struct {
		Data map[string]any `json:"data"`
		Meta struct {
			Code int    `json:"code"`
			Desc string `json:"desc"`
		} `json:"meta"`
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return 0, "", 0, false, err
	}
	if parsed.Meta.Code != 200 || len(parsed.Data) == 0 {
		return 0, "", 0, false, fmt.Errorf("酷我账号校验失败 (code=%d %s)", parsed.Meta.Code, parsed.Meta.Desc)
	}
	parseExpireMs := func(key string) int64 {
		s := jsonScalarString(parsed.Data[key])
		if s == "" || s == "0" {
			return 0
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v <= 0 {
			return 0
		}
		if v < 1e11 { // seconds -> ms
			v *= 1000
		}
		return v
	}
	nowMs := time.Now().UnixMilli()
	svipMs := parseExpireMs("svipExpire")
	luxMs := parseExpireMs("vipLuxuryExpire")
	vipMs := parseExpireMs("vipExpire")
	vipmMs := parseExpireMs("vipmExpire")
	vip3Ms := parseExpireMs("vip3Expire")
	switch {
	case svipMs > nowMs:
		return 3, "酷我SVIP", svipMs / 1000, true, nil
	case luxMs > nowMs:
		return 2, "豪华VIP", luxMs / 1000, true, nil
	case vipMs > nowMs || vipmMs > nowMs || vip3Ms > nowMs:
		best := vipMs
		if vipmMs > best {
			best = vipmMs
		}
		if vip3Ms > best {
			best = vip3Ms
		}
		return 1, "酷我VIP", best / 1000, true, nil
	default:
		return 0, "酷我已授权", 0, true, nil
	}
}

func (c *Client) VerifyAccount(ctx context.Context, userID, webSID, existingNickname string) (AccountStatus, error) {
	userID = strings.TrimSpace(userID)
	webSID = strings.TrimSpace(webSID)
	if !isValidKuwoUID(userID) {
		return AccountStatus{}, errors.New("酷我账号 ID 格式异常（非纯数字），请删除旧记录后重新登录")
	}
	if webSID == "" {
		return AccountStatus{}, errors.New("酷我凭据缺少 websid，请重新登录")
	}
	vl, vlab, vexp, ok, err := c.FetchVIPStatus(ctx, userID, webSID)
	if err != nil || !ok {
		if err == nil {
			err = errors.New("酷我登录态校验失败，请重新登录")
		}
		return AccountStatus{}, err
	}
	// Check personal playlists endpoint; treat explicit "result":"fail" as expired,
	// while gracefully tolerating empty 200 responses from Kuwo's legacy nplserver.
	if _, pErr := c.GetUserPlaylists(ctx, userID, webSID); pErr != nil {
		if strings.Contains(pErr.Error(), "已失效") {
			return AccountStatus{}, pErr
		}
	}
	nick := strings.TrimSpace(existingNickname)
	if nick == "" {
		nick = "酷我用户 " + userID
	}
	return AccountStatus{
		Nickname:     nick,
		VIPLevel:     vl,
		VIPLabel:     vlab,
		VIPExpiresAt: vexp,
		Valid:        true,
	}, nil
}

// KeepAliveAndRefresh probes Kuwo's VIP & web session endpoints to keep websid alive,
// captures any rotated Set-Cookie values (websid / kw_token / sid), and distinguishes
// explicit auth expiry from transient network errors.
func (c *Client) KeepAliveAndRefresh(ctx context.Context, userID, webSID, kwToken, cookie, existingNickname string) (st AccountStatus, newWebSID, newKWToken, newCookie string, authExpired bool, err error) {
	newWebSID = strings.TrimSpace(webSID)
	newKWToken = strings.TrimSpace(kwToken)
	newCookie = strings.TrimSpace(cookie)
	if !isValidKuwoUID(userID) || newWebSID == "" {
		return AccountStatus{}, newWebSID, newKWToken, newCookie, true, errors.New("酷我凭据不完整，请重新登录")
	}

	// Best-effort web session keep-alive to extend websid/kw_token cookies.
	kaReq, rErr := http.NewRequestWithContext(ctx, http.MethodGet, c.wwwBase()+"/api/www/user/userInfo?httpsStatus=1", nil)
	if rErr == nil {
		kaReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
		kaReq.Header.Set("Referer", "https://www.kuwo.cn/")
		ck := newCookie
		if ck == "" {
			ck = fmt.Sprintf("userid=%s; websid=%s; sid=%s", userID, newWebSID, newWebSID)
			if newKWToken != "" {
				ck += "; kw_token=" + newKWToken
			}
		}
		kaReq.Header.Set("Cookie", ck)
		if kaResp, dErr := c.httpClient(8 * time.Second).Do(kaReq); dErr == nil {
			for _, sc := range kaResp.Cookies() {
				if sc.Name == "" || sc.Value == "" {
					continue
				}
				switch strings.ToLower(sc.Name) {
				case "websid", "sid":
					newWebSID = sc.Value
				case "kw_token", "hm_token":
					newKWToken = sc.Value
				}
			}
			if len(kaResp.Cookies()) > 0 {
				var parts []string
				seen := map[string]bool{}
				for _, sc := range kaResp.Cookies() {
					if sc.Name != "" && sc.Value != "" {
						parts = append(parts, sc.Name+"="+sc.Value)
						seen[strings.ToLower(sc.Name)] = true
					}
				}
				for _, seg := range strings.Split(ck, ";") {
					kv := strings.SplitN(strings.TrimSpace(seg), "=", 2)
					if len(kv) == 2 && !seen[strings.ToLower(strings.TrimSpace(kv[0]))] {
						parts = append(parts, strings.TrimSpace(kv[0])+"="+strings.TrimSpace(kv[1]))
					}
				}
				newCookie = strings.Join(parts, "; ")
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(kaResp.Body, 128*1024))
			kaResp.Body.Close()
		}
	}

	verified, vErr := c.VerifyAccount(ctx, userID, newWebSID, existingNickname)
	if vErr != nil {
		msg := vErr.Error()
		expired := strings.Contains(msg, "已失效") || strings.Contains(msg, "缺少 websid") || strings.Contains(msg, "格式异常")
		return AccountStatus{}, newWebSID, newKWToken, newCookie, expired, vErr
	}
	return verified, newWebSID, newKWToken, newCookie, false, nil
}

// =============================================================================
// Kuwo Personal & Public Playlists
// =============================================================================

func (c *Client) GetUserPlaylists(ctx context.Context, userID, webSID string) ([]RemotePlaylist, error) {
	userID = strings.TrimSpace(userID)
	webSID = strings.TrimSpace(webSID)
	if userID == "" || webSID == "" {
		return nil, errors.New("请先登录酷我账号获取 userid 与 websid")
	}
	u := fmt.Sprintf("%s/pl.svc?op=getlist&uid=%s&sid=%s&encode=utf8&keyset=pl2012&identity=kuwo&newver=1", c.plBase(), url.QueryEscape(userID), url.QueryEscape(webSID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://www.kuwo.cn/")
	req.Header.Set("Cookie", fmt.Sprintf("userid=%s; websid=%s; sid=%s", userID, webSID, webSID))
	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		// Kuwo's legacy nplserver/pl.svc?op=getlist returns HTTP 200 with empty body when no playlists are exposed.
		return []RemotePlaylist{}, nil
	}

	var parsed struct {
		Result string `json:"result"`
		Lists  []struct {
			ID       any    `json:"id"`
			Name     string `json:"name"`
			Pic      string `json:"pic"`
			Total    any    `json:"total"`
			SongNum  any    `json:"songnum"`
		} `json:"lists"`
		PlayList []struct {
			ID      any    `json:"id"`
			Name    string `json:"name"`
			Pic     string `json:"pic"`
			Total   any    `json:"total"`
			SongNum any    `json:"songnum"`
		} `json:"playlist"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return nil, err
	}
	if strings.EqualFold(parsed.Result, "fail") {
		return nil, errors.New("酷我登录态已失效，请重新登录")
	}
	out := make([]RemotePlaylist, 0)
	addItem := func(idVal any, name, pic string, totalVal, numVal any) {
		id := formatAnyID(idVal)
		if id == "" || id == "0" {
			return
		}
		cnt, _ := strconv.Atoi(formatAnyID(totalVal))
		if cnt == 0 {
			cnt, _ = strconv.Atoi(formatAnyID(numVal))
		}
		out = append(out, RemotePlaylist{
			ID:        id,
			Name:      html.UnescapeString(strings.TrimSpace(name)),
			CoverURL:  strings.TrimSpace(pic),
			SongCount: cnt,
		})
	}
	for _, it := range parsed.Lists {
		addItem(it.ID, it.Name, it.Pic, it.Total, it.SongNum)
	}
	for _, it := range parsed.PlayList {
		addItem(it.ID, it.Name, it.Pic, it.Total, it.SongNum)
	}
	return out, nil
}

var kwPlaylistIDRe = regexp.MustCompile(`(?:playlist_detail/|pid=|id=)(\d{4,})`)

// GetPublicPlaylist fetches tracks from any Kuwo playlist URL or numeric PID via nplserver.kuwo.cn/pl.svc.
func (c *Client) GetPublicPlaylist(ctx context.Context, input string) (RemotePlaylist, error) {
	pid := strings.TrimSpace(input)
	if m := kwPlaylistIDRe.FindStringSubmatch(pid); len(m) == 2 {
		pid = m[1]
	}
	if _, err := strconv.ParseInt(pid, 10, 64); err != nil {
		return RemotePlaylist{}, errors.New("无法识别酷我歌单 ID，请粘贴完整链接或纯数字歌单 ID")
	}
	u := fmt.Sprintf("http://nplserver.kuwo.cn/pl.svc?op=getlistinfo&pid=%s&pn=0&rn=200&encode=utf8&keyset=pl2012&identity=kuwo&pcmp4=1&vipver=MUSIC_9.0.5.0_W1&newver=1", url.QueryEscape(pid))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return RemotePlaylist{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	resp, err := c.httpClient(12 * time.Second).Do(req)
	if err != nil {
		return RemotePlaylist{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return RemotePlaylist{}, err
	}

	var parsed struct {
		ID        any    `json:"id"`
		Title     string `json:"title"`
		Pic       string `json:"pic"`
		Total     int    `json:"total"`
		MusicList []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Artist   string `json:"artist"`
			Album    string `json:"album"`
			AlbumID  string `json:"albumid"`
			Duration string `json:"duration"`
			Pic      string `json:"pic"`
		} `json:"musiclist"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return RemotePlaylist{}, err
	}
	tracks := make([]domain.Track, 0, len(parsed.MusicList))
	for _, m := range parsed.MusicList {
		rid := strings.TrimPrefix(strings.TrimSpace(m.ID), "MUSIC_")
		if rid == "" {
			continue
		}
		dur, _ := strconv.Atoi(m.Duration)
		artist := html.UnescapeString(strings.ReplaceAll(m.Artist, "&", " / "))
		tr := domain.Track{
			Source:             domain.SourceKW,
			ID:                 rid,
			Mid:                rid,
			Name:               html.UnescapeString(strings.TrimSpace(m.Name)),
			ArtistText:         artist,
			Artists:            strings.Split(artist, " / "),
			Album:              html.UnescapeString(strings.TrimSpace(m.Album)),
			AlbumID:            strings.TrimSpace(m.AlbumID),
			CoverURL:           strings.TrimSpace(m.Pic),
			DurationSeconds:    dur,
			AvailableQualities: []string{"flac", "320k", "128k"},
		}
		tr.EnsureNormalized()
		tracks = append(tracks, tr)
	}
	title := html.UnescapeString(strings.TrimSpace(parsed.Title))
	if title == "" {
		title = "酷我导入歌单 #" + pid
	}
	return RemotePlaylist{
		ID:        pid,
		Name:      title,
		CoverURL:  strings.TrimSpace(parsed.Pic),
		SongCount: len(tracks),
		Tracks:    tracks,
	}, nil
}

func formatAnyID(v any) string {
	switch x := v.(type) {
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case string:
		return strings.TrimSpace(x)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}
