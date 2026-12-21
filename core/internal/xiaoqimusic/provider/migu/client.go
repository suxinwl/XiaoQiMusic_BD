package migu

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
)

const (
	// Migu official v5 web SDK (@migusdk) sourceid used by https://music.migu.cn/v5/.
	DefaultSourceID = "220029"
	defaultUA       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var allowedDomains = []string{
	"passport.migu.cn",
	"c.musicapp.migu.cn",
	"d.musicapp.migu.cn",
	"app.c.nf.migu.cn",
	"music.migu.cn",
	"m.music.migu.cn",
	"pd.musicapp.migu.cn",
	"tyh5.migu.cn",
	"*.migu.cn",
}

// CaptchaInfo represents Migu Passport's official graph captcha bound to a passport session cookie.
type CaptchaInfo struct {
	SessionID   string `json:"sessionId"`
	ImageURL    string `json:"imageUrl"`
	GraphType   string `json:"graphType"`
	ImgCodeType int    `json:"imgcodeType"` // 1=password, 2=sms
}

// SMSResult describes the outcome of requesting a Migu login SMS code.
type SMSResult struct {
	SessionID       string `json:"sessionId"`
	Sent            bool   `json:"sent"`
	CaptchaID       string `json:"captchaId,omitempty"`
	NeedCaptcha     bool   `json:"needCaptcha,omitempty"`
	CaptchaImageURL string `json:"captchaImageUrl,omitempty"`
	Message         string `json:"message"`
}

// CaptchaRequiredError is returned when Migu risk control requires the user to fill an official graph captcha.
type CaptchaRequiredError struct {
	SessionID       string
	CaptchaImageURL string
	Status          int
	Message         string
}

func (e *CaptchaRequiredError) Error() string {
	if strings.TrimSpace(e.Message) != "" {
		return e.Message
	}
	return "触发安全风控，请填写官方图形验证码后重试"
}

// LoginResult carries verified Migu v5 credentials (pacmtoken + user profile + renewal tokens).
type LoginResult struct {
	UserID         string
	Token          string // v5 pacmtoken
	USessionID     string // mg_auth_sid / usessionId for /user/h5/token/v1.0 re-issue
	PassportCookie string // passport.migu.cn SSO cookies for silent passive re-auth
	Cookie         string
	Nickname       string
	AvatarURL      string
	VIPLevel       int
	VIPLabel       string
}

// RemotePlaylist represents a Migu personal or public playlist.
type RemotePlaylist struct {
	ID        string
	Name      string
	CoverURL  string
	SongCount int
	Tracks    []domain.Track
}

type passportSession struct {
	id          string
	jar         *cookiejar.Jar
	fingerPrint string
	initialized bool
	expiresAt   time.Time
}

// Client implements pure-Go Migu Music v5 authentication (sourceid=220029 SMS / password + official
// risk graph captcha / Cookie-pacmtoken import), token-validate/v3.0 exchange, v5 user-info validation,
// v5 personal playlists, public playlist import, and public search (zero JS).
type Client struct {
	pool            *media.TransportPool
	passportBaseURL string // optional test override (default https://passport.migu.cn)
	cappBaseURL     string // optional test override (default https://c.musicapp.migu.cn)
	nfBaseURL       string // optional test override (default https://app.c.nf.migu.cn)
	testClient      *http.Client

	mu       sync.Mutex
	sessions map[string]*passportSession
}

func New(pool *media.TransportPool) *Client {
	return &Client{
		pool:     pool,
		sessions: map[string]*passportSession{},
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Client) passportBase() string {
	if strings.TrimSpace(c.passportBaseURL) != "" {
		return strings.TrimRight(c.passportBaseURL, "/")
	}
	return "https://passport.migu.cn"
}

func (c *Client) cappBase() string {
	if strings.TrimSpace(c.cappBaseURL) != "" {
		return strings.TrimRight(c.cappBaseURL, "/")
	}
	return "https://c.musicapp.migu.cn"
}

func (c *Client) nfBase() string {
	if strings.TrimSpace(c.nfBaseURL) != "" {
		return strings.TrimRight(c.nfBaseURL, "/")
	}
	return "https://app.c.nf.migu.cn"
}

// SetLyricTestServerForTest configures local httptest endpoints for unit tests.
func (c *Client) SetLyricTestServerForTest(baseURL string, hc *http.Client) {
	c.cappBaseURL = baseURL
	c.nfBaseURL = baseURL
	c.testClient = hc
}

func (c *Client) httpClient(timeout time.Duration) *http.Client {
	if c.testClient != nil {
		return c.testClient
	}
	return c.pool.NewClient("music", timeout, timeout, allowedDomains)
}

func (c *Client) sessionHTTPClient(timeout time.Duration, jar *cookiejar.Jar) *http.Client {
	base := c.httpClient(timeout)
	cp := *base
	cp.Jar = jar
	cp.Timeout = timeout
	return &cp
}

func (c *Client) getOrCreateSession(sessionID string) *passportSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.sessions {
		if now.After(v.expiresAt) {
			delete(c.sessions, k)
		}
	}
	id := strings.TrimSpace(sessionID)
	if id != "" {
		if s, ok := c.sessions[id]; ok && now.Before(s.expiresAt) {
			s.expiresAt = now.Add(10 * time.Minute)
			return s
		}
	}
	jar, _ := cookiejar.New(nil)
	s := &passportSession{
		id:          "mg_" + randomHex(12),
		jar:         jar,
		fingerPrint: "migu_v5_" + randomHex(12),
		expiresAt:   now.Add(10 * time.Minute),
	}
	c.sessions[s.id] = s
	return s
}

func (c *Client) ensurePassportSession(ctx context.Context, sessionID string) (*passportSession, error) {
	sess := c.getOrCreateSession(sessionID)
	if sess.initialized {
		return sess, nil
	}
	cli := c.sessionHTTPClient(10*time.Second, sess.jar)
	u := c.passportBase() + "/login?sourceid=" + DefaultSourceID
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", c.passportBase()+"/")
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 256*1024))
	resp.Body.Close()
	sess.initialized = true
	return sess, nil
}

// =============================================================================
// Migu Passport Official v5 Login (sourceid=220029): RSA + Graph Captcha + SMS / Password
// =============================================================================

func (c *Client) fetchPublicKey(ctx context.Context, sess *passportSession) (*rsa.PublicKey, error) {
	cli := c.sessionHTTPClient(10*time.Second, sess.jar)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.passportBase()+"/password/publickey", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", c.passportBase()+"/login?sourceid="+DefaultSourceID)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Status  int    `json:"status"`
		Message string `json:"message"`
		Result  struct {
			Modulus        string `json:"modulus"`
			PublicExponent string `json:"publicExponent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return nil, fmt.Errorf("咪咕公钥解析失败: %w", err)
	}
	if parsed.Status != 2000 || strings.TrimSpace(parsed.Result.Modulus) == "" || strings.TrimSpace(parsed.Result.PublicExponent) == "" {
		return nil, fmt.Errorf("咪咕获取加密公钥失败 (status=%d %s)", parsed.Status, parsed.Message)
	}
	n := new(big.Int)
	if _, ok := n.SetString(strings.TrimSpace(parsed.Result.Modulus), 16); !ok || n.Sign() <= 0 {
		return nil, errors.New("咪咕 RSA modulus 格式无效")
	}
	e64, err := strconv.ParseInt(strings.TrimSpace(parsed.Result.PublicExponent), 16, 64)
	if err != nil || e64 <= 1 {
		return nil, errors.New("咪咕 RSA publicExponent 格式无效")
	}
	return &rsa.PublicKey{N: n, E: int(e64)}, nil
}

// rsaEncryptHex matches passport.migu.cn/js/lib/rsa/rsa.js RSAEncrypt:
// PKCS#1 v1.5 (pkcs1pad2) encrypted bytes encoded as even-length lowercase hex.
func rsaEncryptHex(pub *rsa.PublicKey, plain string) (string, error) {
	cipherBytes, err := rsa.EncryptPKCS1v15(rand.Reader, pub, []byte(plain))
	if err != nil {
		return "", err
	}
	h := new(big.Int).SetBytes(cipherBytes).Text(16)
	if len(h)%2 == 1 {
		h = "0" + h
	}
	return h, nil
}

// GetCaptcha initializes/reuses a Migu Passport session and fetches an official graph captcha image
// for human entry (mode: "sms" -> imgcodeType=2, "password" -> imgcodeType=1).
func (c *Client) GetCaptcha(ctx context.Context, sessionID, mode string, showType int) (CaptchaInfo, error) {
	sess, err := c.ensurePassportSession(ctx, sessionID)
	if err != nil {
		return CaptchaInfo{}, err
	}
	imgCodeType := 2
	if strings.EqualFold(strings.TrimSpace(mode), "password") {
		imgCodeType = 1
	}
	if showType != 1 {
		showType = 0
	}
	return c.fetchGraphCaptcha(ctx, sess, imgCodeType, showType)
}

func (c *Client) fetchGraphCaptcha(ctx context.Context, sess *passportSession, imgCodeType, showType int) (CaptchaInfo, error) {
	cli := c.sessionHTTPClient(10*time.Second, sess.jar)
	u := fmt.Sprintf(
		"%s/captcha/graph/risk?imgcodeType=%d&showType=%d&sourceid=%s&_=%d",
		c.passportBase(), imgCodeType, showType, DefaultSourceID, time.Now().UnixMilli(),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return CaptchaInfo{}, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", c.passportBase()+"/login?sourceid="+DefaultSourceID)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := cli.Do(req)
	if err != nil {
		return CaptchaInfo{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return CaptchaInfo{}, err
	}
	var parsed struct {
		Status  int    `json:"status"`
		Message string `json:"message"`
		Result  struct {
			GraphType  string `json:"graphtype"`
			CaptchaURL string `json:"captchaurl"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return CaptchaInfo{}, fmt.Errorf("咪咕图形验证码解析失败: %w", err)
	}
	img := strings.TrimSpace(parsed.Result.CaptchaURL)
	if parsed.Status != 2000 || img == "" {
		return CaptchaInfo{}, fmt.Errorf("咪咕获取官方图形验证码失败 (status=%d %s)", parsed.Status, parsed.Message)
	}
	if !strings.HasPrefix(img, "data:image") {
		img = "data:image/jpeg;base64," + img
	}
	return CaptchaInfo{
		SessionID:   sess.id,
		ImageURL:    img,
		GraphType:   strings.TrimSpace(parsed.Result.GraphType),
		ImgCodeType: imgCodeType,
	}, nil
}

func (c *Client) buildCaptchaRequiredError(ctx context.Context, sess *passportSession, imgCodeType, status int, upstreamMsg string) error {
	showType := 0
	if status == 4045 {
		showType = 1
	}
	msg := strings.TrimSpace(upstreamMsg)
	switch status {
	case 4002:
		if msg == "" {
			msg = "图形验证码错误或已失效，请重新输入"
		}
	case 4044, 4045:
		if msg == "" {
			msg = "触发咪咕安全风控，请输入官方图形验证码后重试"
		}
	}
	info, err := c.fetchGraphCaptcha(ctx, sess, imgCodeType, showType)
	if err != nil {
		return fmt.Errorf("%s（获取验证码失败: %v）", msg, err)
	}
	return &CaptchaRequiredError{
		SessionID:       info.SessionID,
		CaptchaImageURL: info.ImageURL,
		Status:          status,
		Message:         msg,
	}
}

// SendSMS requests a Migu official SMS login code (sourceid=220029).
// If Migu risk control returns 4044/4045/4002, returns *CaptchaRequiredError carrying a fresh official captcha image.
func (c *Client) SendSMS(ctx context.Context, sessionID, mobile, captchaCode string) (SMSResult, error) {
	mobile = strings.TrimSpace(mobile)
	captchaCode = strings.TrimSpace(captchaCode)
	if mobile == "" {
		return SMSResult{}, errors.New("请输入 11 位中国大陆手机号")
	}
	sess, err := c.ensurePassportSession(ctx, sessionID)
	if err != nil {
		return SMSResult{}, err
	}
	pub, err := c.fetchPublicKey(ctx, sess)
	if err != nil {
		return SMSResult{}, err
	}
	encPhone, err := rsaEncryptHex(pub, mobile)
	if err != nil {
		return SMSResult{}, err
	}
	encFP, err := rsaEncryptHex(pub, sess.fingerPrint)
	if err != nil {
		return SMSResult{}, err
	}

	q := url.Values{
		"isAsync":           {"true"},
		"msisdn":            {encPhone},
		"captcha":           {captchaCode},
		"sourceID":          {DefaultSourceID},
		"imgcodeType":       {"2"},
		"fingerPrint":       {encFP},
		"fingerPrintDetail": {sess.fingerPrint},
	}
	u := c.passportBase() + "/login/dynamicpassword?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return SMSResult{}, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", c.passportBase()+"/login?sourceid="+DefaultSourceID)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")

	resp, err := c.sessionHTTPClient(12*time.Second, sess.jar).Do(req)
	if err != nil {
		return SMSResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return SMSResult{}, err
	}
	var parsed struct {
		Status  int            `json:"status"`
		Message string         `json:"message"`
		Result  map[string]any `json:"result"`
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return SMSResult{}, fmt.Errorf("咪咕短信接口返回格式异常: %w", err)
	}
	switch parsed.Status {
	case 2000:
		msg := strings.TrimSpace(parsed.Message)
		if msg == "" {
			msg = "短信验证码已发送，请查收"
		}
		return SMSResult{
			SessionID: sess.id,
			Sent:      true,
			CaptchaID: stringField(parsed.Result, "captchaId"),
			Message:   msg,
		}, nil
	case 4044, 4045, 4002:
		return SMSResult{}, c.buildCaptchaRequiredError(ctx, sess, 2, parsed.Status, parsed.Message)
	case 6123:
		return SMSResult{}, errors.New("触发咪咕滑块安全风控，请稍后重试或改用「Cookie / pacmtoken 导入」登录")
	default:
		msg := strings.TrimSpace(parsed.Message)
		if msg == "" {
			msg = "发送短信验证码失败"
		}
		return SMSResult{}, fmt.Errorf("咪咕发送短信失败: %s (status=%d)", msg, parsed.Status)
	}
}

// LoginBySMS submits Migu SMS login (POST /authn/dynamicpassword) and exchanges the passport token
// via c.musicapp.migu.cn/user/h5/token-validate/v3.0 for a real v5 pacmtoken.
func (c *Client) LoginBySMS(ctx context.Context, sessionID, mobile, smsCode, captchaCode string) (LoginResult, error) {
	mobile = strings.TrimSpace(mobile)
	smsCode = strings.TrimSpace(smsCode)
	captchaCode = strings.TrimSpace(captchaCode)
	if mobile == "" || smsCode == "" {
		return LoginResult{}, errors.New("请输入手机号与短信验证码")
	}
	sess, err := c.ensurePassportSession(ctx, sessionID)
	if err != nil {
		return LoginResult{}, err
	}
	pub, err := c.fetchPublicKey(ctx, sess)
	if err != nil {
		return LoginResult{}, err
	}
	encPhone, err := rsaEncryptHex(pub, mobile)
	if err != nil {
		return LoginResult{}, err
	}
	encCode, err := rsaEncryptHex(pub, smsCode)
	if err != nil {
		return LoginResult{}, err
	}
	encFP, err := rsaEncryptHex(pub, sess.fingerPrint)
	if err != nil {
		return LoginResult{}, err
	}

	form := url.Values{
		"sourceID":          {DefaultSourceID},
		"appType":           {"0"},
		"relayState":        {""},
		"isAsync":           {"true"},
		"msisdn":            {encPhone},
		"dynamicPassword":   {encCode},
		"fingerPrint":       {encFP},
		"fingerPrintDetail": {sess.fingerPrint},
	}
	if captchaCode != "" {
		form.Set("captcha", captchaCode)
	}
	return c.postPassportAuth(ctx, sess, "/authn/dynamicpassword", 2, form)
}

// LoginByPassword submits Migu account/password login (POST /authn) with RSA encryption and
// official risk graph captcha support, then exchanges the passport token via token-validate/v3.0.
func (c *Client) LoginByPassword(ctx context.Context, sessionID, account, password, captchaCode string) (LoginResult, error) {
	account = strings.TrimSpace(account)
	captchaCode = strings.TrimSpace(captchaCode)
	if account == "" || strings.TrimSpace(password) == "" {
		return LoginResult{}, errors.New("请输入咪咕账号（手机号/邮箱/用户名）与密码")
	}
	sess, err := c.ensurePassportSession(ctx, sessionID)
	if err != nil {
		return LoginResult{}, err
	}
	pub, err := c.fetchPublicKey(ctx, sess)
	if err != nil {
		return LoginResult{}, err
	}
	encAcc, err := rsaEncryptHex(pub, account)
	if err != nil {
		return LoginResult{}, err
	}
	encPwd, err := rsaEncryptHex(pub, password)
	if err != nil {
		return LoginResult{}, err
	}
	encFP, err := rsaEncryptHex(pub, sess.fingerPrint)
	if err != nil {
		return LoginResult{}, err
	}

	form := url.Values{
		"sourceID":          {DefaultSourceID},
		"appType":           {"0"},
		"relayState":        {""},
		"isAsync":           {"true"},
		"loginID":           {encAcc},
		"enpassword":        {encPwd},
		"fingerPrint":       {encFP},
		"fingerPrintDetail": {sess.fingerPrint},
	}
	if captchaCode != "" {
		form.Set("captcha", captchaCode)
	}
	return c.postPassportAuth(ctx, sess, "/authn", 1, form)
}

func (c *Client) postPassportAuth(ctx context.Context, sess *passportSession, path string, imgCodeType int, form url.Values) (LoginResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.passportBase()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return LoginResult{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", c.passportBase()+"/login?sourceid="+DefaultSourceID)
	req.Header.Set("Origin", c.passportBase())
	req.Header.Set("X-Requested-With", "XMLHttpRequest")

	resp, err := c.sessionHTTPClient(12*time.Second, sess.jar).Do(req)
	if err != nil {
		return LoginResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return LoginResult{}, err
	}
	var parsed struct {
		Status  int            `json:"status"`
		Message string         `json:"message"`
		Result  map[string]any `json:"result"`
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return LoginResult{}, fmt.Errorf("咪咕登录响应解析失败: %w", err)
	}
	switch parsed.Status {
	case 2000:
		passportToken := stringField(parsed.Result, "token", "userToken", "miguToken")
		if passportToken == "" {
			return LoginResult{}, errors.New("咪咕通行证登录成功但未返回 token")
		}
		res, exErr := c.ExchangeToken(ctx, passportToken)
		if exErr != nil {
			return LoginResult{}, exErr
		}
		// Preserve Passport SSO cookies so background auto-renewal can passively re-issue tokens if needed.
		if pURL, pErr := url.Parse(c.passportBase()); pErr == nil && sess.jar != nil {
			var pParts []string
			for _, ck := range sess.jar.Cookies(pURL) {
				if ck.Name != "" && ck.Value != "" {
					pParts = append(pParts, ck.Name+"="+ck.Value)
				}
			}
			if len(pParts) > 0 {
				res.PassportCookie = strings.Join(pParts, "; ")
			}
		}
		return res, nil
	case 4044, 4045, 4002:
		return LoginResult{}, c.buildCaptchaRequiredError(ctx, sess, imgCodeType, parsed.Status, parsed.Message)
	case 4005:
		return LoginResult{}, errors.New("短信验证码错误或已失效，请重新输入")
	case 6123:
		return LoginResult{}, errors.New("触发咪咕滑块安全风控，请稍后重试或改用「Cookie / pacmtoken 导入」登录")
	case 6103, 6118, 6119:
		return LoginResult{}, errors.New("该账号需要短信/语音二次验证或绑定手机号，建议直接使用「短信验证码」或「Cookie / pacmtoken」登录")
	default:
		msg := strings.TrimSpace(parsed.Message)
		if msg == "" {
			msg = "登录失败"
		}
		return LoginResult{}, fmt.Errorf("咪咕登录失败: %s (status=%d)", msg, parsed.Status)
	}
}

// =============================================================================
// Migu Music v5 Token Exchange (token-validate/v3.0), Account Verification & Personal Playlists
// =============================================================================

// ExchangeToken exchanges a Passport login token (sourceid=220029) at
// c.musicapp.migu.cn/user/h5/token-validate/v3.0 for a real v5 pacmtoken and user profile.
func (c *Client) ExchangeToken(ctx context.Context, passportToken string) (LoginResult, error) {
	passportToken = strings.TrimSpace(passportToken)
	if passportToken == "" {
		return LoginResult{}, errors.New("咪咕通行证 token 不能为空")
	}
	u := fmt.Sprintf(
		"%s/user/h5/token-validate/v3.0?token=%s&type=2&sourceId=%s",
		c.cappBase(), url.QueryEscape(passportToken), DefaultSourceID,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return LoginResult{}, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", "https://music.migu.cn/v5/")
	req.Header.Set("Origin", "https://music.migu.cn")
	req.Header.Set("deviceId", randomHex(16))

	resp, err := c.httpClient(12 * time.Second).Do(req)
	if err != nil {
		return LoginResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return LoginResult{}, err
	}

	var parsed struct {
		Code string         `json:"code"`
		Info string         `json:"info"`
		Data map[string]any `json:"data"`
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return LoginResult{}, fmt.Errorf("咪咕 v5 换票响应解析失败: %w", err)
	}
	if parsed.Code != "000000" {
		msg := strings.TrimSpace(parsed.Info)
		if msg == "" {
			msg = "token-validate 认证失败"
		}
		return LoginResult{}, fmt.Errorf("咪咕 v5 换票失败: %s (code=%s)", msg, parsed.Code)
	}

	pacmToken := strings.TrimSpace(resp.Header.Get("pacmtoken"))
	if pacmToken == "" {
		pacmToken = stringField(parsed.Data, "pacmtoken", "pacMtoken", "token")
	}
	var cookieParts []string
	for _, ck := range resp.Cookies() {
		if ck.Name == "" || ck.Value == "" {
			continue
		}
		cookieParts = append(cookieParts, ck.Name+"="+ck.Value)
		if pacmToken == "" && strings.EqualFold(ck.Name, "pacmtoken") {
			pacmToken = strings.TrimSpace(ck.Value)
		}
	}
	if pacmToken == "" {
		return LoginResult{}, errors.New("咪咕 v5 换票响应缺少 pacmtoken")
	}

	userMap := extractUserMap(parsed.Data)
	uid := stringField(userMap, "userId", "uid", "passid", "msisdn")
	uSessionID := stringField(parsed.Data, "usessionId", "uSessionId", "sessionId")
	if uSessionID == "" {
		uSessionID = stringField(userMap, "usessionId", "uSessionId")
	}
	nick := stringField(userMap, "nickName", "nickname", "userName")
	avatar := stringField(userMap, "smallIcon", "avatar", "headImg", "bigIcon")
	vipLevel, vipLabel := parseMiguVIP(userMap)

	hasPacmCookie := false
	for _, p := range cookieParts {
		lower := strings.ToLower(p)
		if strings.HasPrefix(lower, "pacmtoken=") {
			hasPacmCookie = true
		}
		if uSessionID == "" && (strings.HasPrefix(lower, "mg_auth_sid=") || strings.HasPrefix(lower, "migu-utoken-sessionid=")) {
			if kv := strings.SplitN(p, "=", 2); len(kv) == 2 {
				uSessionID = strings.TrimSpace(kv[1])
			}
		}
	}
	if !hasPacmCookie {
		cookieParts = append([]string{"pacmtoken=" + pacmToken}, cookieParts...)
	}
	if uSessionID != "" {
		cookieParts = append(cookieParts, "mg_auth_sid="+uSessionID)
	}
	if uid != "" {
		cookieParts = append(cookieParts, "migu_uid="+uid)
	}
	cookieStr := strings.Join(cookieParts, "; ")

	// Enrich profile & VIP details via v5 user-info/v1.0 if available.
	if vUID, vNick, vAv, vLvl, vLab, ok, _ := c.VerifyAccount(ctx, uid, cookieStr, pacmToken); ok {
		if vUID != "" {
			uid = vUID
		}
		if vNick != "" {
			nick = vNick
		}
		if vAv != "" {
			avatar = vAv
		}
		if vLvl > vipLevel || (vipLabel == "" && vLab != "") {
			vipLevel = vLvl
			vipLabel = vLab
		}
	}
	if uid == "" {
		uid = "mg_" + randomHex(6)
	}
	if nick == "" {
		nick = "咪咕用户 " + uid
	}
	if vipLabel == "" {
		vipLabel = "咪咕已授权"
	}
	return LoginResult{
		UserID:     uid,
		Token:      pacmToken,
		USessionID: uSessionID,
		Cookie:     cookieStr,
		Nickname:   nick,
		AvatarURL:  avatar,
		VIPLevel:   vipLevel,
		VIPLabel:   vipLabel,
	}, nil
}

// ParseCookieOrToken validates a pasted browser Cookie or pacmtoken (or raw Passport token)
// against Migu v5 APIs and returns a normalized LoginResult.
func (c *Client) ParseCookieOrToken(ctx context.Context, rawCookie, explicitUID, explicitToken string) (LoginResult, error) {
	rawCookie = strings.TrimSpace(rawCookie)
	explicitUID = strings.TrimSpace(explicitUID)
	explicitToken = strings.TrimSpace(explicitToken)

	pacmToken, uid, extraCookie := extractMiguCredentials(rawCookie, explicitUID, explicitToken)
	if pacmToken == "" && extraCookie == "" {
		return LoginResult{}, errors.New("请提供咪咕 Cookie 或 pacmtoken（可从 music.migu.cn/v5 浏览器请求头/Cookie 复制）")
	}

	vUID, nick, avatar, vipLevel, vipLabel, valid, vErr := c.VerifyAccount(ctx, uid, extraCookie, pacmToken)
	if !valid && pacmToken != "" && !strings.Contains(rawCookie, "=") {
		// Convenience: if the user pasted a raw passport token directly, try token-validate/v3.0 exchange.
		if exchanged, exErr := c.ExchangeToken(ctx, pacmToken); exErr == nil {
			return exchanged, nil
		}
	}
	if !valid {
		if vErr != nil {
			return LoginResult{}, vErr
		}
		return LoginResult{}, errors.New("咪咕 Cookie / pacmtoken 无效或已失效，请重新登录")
	}
	if vUID != "" {
		uid = vUID
	}
	if uid == "" {
		uid = "mg_" + randomHex(6)
	}
	if nick == "" {
		nick = "咪咕用户 " + uid
	}
	cookieOut := extraCookie
	if cookieOut == "" && pacmToken != "" {
		cookieOut = fmt.Sprintf("pacmtoken=%s; migu_uid=%s", pacmToken, uid)
	}
	return LoginResult{
		UserID:    uid,
		Token:     pacmToken,
		Cookie:    cookieOut,
		Nickname:  nick,
		AvatarURL: avatar,
		VIPLevel:  vipLevel,
		VIPLabel:  vipLabel,
	}, nil
}

func extractMiguCredentials(rawCookie, explicitUID, explicitToken string) (pacmToken, uid, cookie string) {
	pacmToken = strings.TrimSpace(explicitToken)
	uid = strings.TrimSpace(explicitUID)
	raw := strings.TrimSpace(rawCookie)

	// Allow pasting bare pacmtoken directly into the Cookie box.
	if raw != "" && !strings.Contains(raw, "=") {
		if pacmToken == "" {
			pacmToken = raw
		}
		return pacmToken, uid, ""
	}
	cookie = raw
	for _, part := range strings.Split(raw, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		if v == "" {
			continue
		}
		switch k {
		case "pacmtoken", "migu_token":
			if pacmToken == "" {
				pacmToken = v
			}
		case "migu_uid", "uid", "userid":
			if uid == "" {
				uid = v
			}
		}
	}
	return pacmToken, uid, cookie
}

func cookieValue(rawCookie, key string) string {
	for _, part := range strings.Split(rawCookie, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), key) {
			return strings.TrimSpace(kv[1])
		}
	}
	return ""
}

// VerifyAccount verifies a Migu v5 credential via c.musicapp.migu.cn/user/h5/user-info/v1.0.
func (c *Client) VerifyAccount(ctx context.Context, userID, cookie, token string) (resolvedUID, nickname, avatar string, vipLevel int, vipLabel string, valid bool, err error) {
	pacmToken, uid, normCookie := extractMiguCredentials(cookie, userID, token)
	ce := cookieValue(normCookie, "ce")
	bver := cookieValue(normCookie, "bversionid")
	if pacmToken == "" && ce == "" && bver == "" {
		return "", "", "", 0, "", false, errors.New("咪咕凭据缺少 pacmtoken，请使用短信/密码重新登录或粘贴含 pacmtoken 的 Cookie")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cappBase()+"/user/h5/user-info/v1.0", nil)
	if err != nil {
		return "", "", "", 0, "", false, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", "https://music.migu.cn/v5/")
	req.Header.Set("Origin", "https://music.migu.cn")
	if pacmToken != "" {
		req.Header.Set("pacmtoken", pacmToken)
	}
	if uid != "" {
		req.Header.Set("uid", uid)
	}
	if ce != "" {
		req.Header.Set("ce", ce)
	} else if bver != "" {
		req.Header.Set("bversionid", bver)
	}
	if normCookie != "" {
		req.Header.Set("Cookie", normCookie)
	}

	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return "", "", "", 0, "", false, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", "", "", 0, "", false, err
	}

	var parsed struct {
		Code string         `json:"code"`
		Info string         `json:"info"`
		Data map[string]any `json:"data"`
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return "", "", "", 0, "", false, fmt.Errorf("咪咕 v5 用户信息接口返回异常: %w", err)
	}
	if parsed.Code != "000000" {
		msg := strings.TrimSpace(parsed.Info)
		if msg == "" {
			msg = "咪咕登录态已失效"
		}
		return "", "", "", 0, "", false, fmt.Errorf("%s (code=%s)", msg, parsed.Code)
	}

	userMap := extractUserMap(parsed.Data)
	resolvedUID = stringField(userMap, "userId", "uid", "passid", "msisdn")
	if resolvedUID == "" {
		resolvedUID = uid
	}
	nickname = stringField(userMap, "nickName", "nickname", "userName")
	if nickname == "" && resolvedUID != "" {
		nickname = "咪咕用户 " + resolvedUID
	}
	avatar = stringField(userMap, "smallIcon", "avatar", "headImg", "bigIcon")
	vipLevel, vipLabel = parseMiguVIP(userMap)
	if vipLabel == "" {
		vipLabel = "咪咕已授权"
	}
	return resolvedUID, nickname, avatar, vipLevel, vipLabel, true, nil
}

// CheckAndRotatePacMtoken calls Migu's official @migusdk keep-alive & token rotation endpoint
// GET /mgateway/api/checkPacMtoken. When valid (code=000000), Migu extends the sliding TTL and may
// issue a fresh pacmtoken in the response header.
func (c *Client) CheckAndRotatePacMtoken(ctx context.Context, pacmToken string) (newToken string, valid bool, authExpired bool, err error) {
	pacmToken = strings.TrimSpace(pacmToken)
	if pacmToken == "" {
		return "", false, true, errors.New("咪咕凭据缺少 pacmtoken")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cappBase()+"/mgateway/api/checkPacMtoken", nil)
	if err != nil {
		return "", false, false, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", "https://music.migu.cn/v5/")
	req.Header.Set("Origin", "https://music.migu.cn")
	req.Header.Set("pacmtoken", pacmToken)

	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return "", false, false, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return "", false, false, err
	}
	var parsed struct {
		Code string `json:"code"`
		Info string `json:"info"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return "", false, false, err
	}
	if parsed.Code == "000000" {
		rotated := strings.TrimSpace(resp.Header.Get("pacmtoken"))
		if rotated == "" {
			rotated = pacmToken
		}
		return rotated, true, false, nil
	}
	if parsed.Code == "290001" || parsed.Code == "850001" || parsed.Code == "850002" || parsed.Code == "850003" {
		msg := strings.TrimSpace(parsed.Info)
		if msg == "" {
			msg = "咪咕 pacmtoken 已过期"
		}
		return "", false, true, fmt.Errorf("%s (code=%s)", msg, parsed.Code)
	}
	return "", false, false, fmt.Errorf("咪咕保活接口返回 %s (code=%s)", parsed.Info, parsed.Code)
}

func (c *Client) exchangeViaUSessionID(ctx context.Context, pacmToken, uSessionID string) (LoginResult, error) {
	uSessionID = strings.TrimSpace(uSessionID)
	if uSessionID == "" {
		return LoginResult{}, errors.New("缺少 usessionId")
	}
	u := fmt.Sprintf("%s/user/h5/token/v1.0?uSessionId=%s&_t=%d", c.cappBase(), url.QueryEscape(uSessionID), time.Now().UnixMilli())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return LoginResult{}, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", "https://music.migu.cn/v5/")
	if strings.TrimSpace(pacmToken) != "" {
		req.Header.Set("pacmtoken", strings.TrimSpace(pacmToken))
	}
	resp, err := c.httpClient(10 * time.Second).Do(req)
	if err != nil {
		return LoginResult{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return LoginResult{}, err
	}
	var parsed struct {
		Code string `json:"code"`
		Info string `json:"info"`
		Data any    `json:"data"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return LoginResult{}, err
	}
	if parsed.Code != "000000" {
		return LoginResult{}, fmt.Errorf("获取 utoken 失败: %s (code=%s)", parsed.Info, parsed.Code)
	}
	utoken := ""
	switch v := parsed.Data.(type) {
	case string:
		utoken = strings.TrimSpace(v)
	case map[string]any:
		utoken = stringField(v, "utoken", "token")
	}
	if utoken == "" {
		return LoginResult{}, errors.New("utoken 响应为空")
	}
	return c.ExchangeToken(ctx, utoken)
}

func (c *Client) exchangeViaPassportSSO(ctx context.Context, passportCookie string) (LoginResult, error) {
	passportCookie = strings.TrimSpace(passportCookie)
	if passportCookie == "" {
		return LoginResult{}, errors.New("缺少 Passport SSO Cookie")
	}
	u := c.passportBase() + "/login?sourceid=" + DefaultSourceID + "&isPassive=true&callbackURL=" + url.QueryEscape("https://music.migu.cn/v5/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return LoginResult{}, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", "https://music.migu.cn/v5/")
	req.Header.Set("Cookie", passportCookie)

	cli := *c.httpClient(10 * time.Second)
	cli.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := cli.Do(req)
	if err != nil {
		return LoginResult{}, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 128*1024))
	loc := strings.TrimSpace(resp.Header.Get("Location"))
	if loc == "" {
		return LoginResult{}, errors.New("Passport 静默续签未返回重定向票据")
	}
	parsedLoc, err := url.Parse(loc)
	if err != nil {
		return LoginResult{}, err
	}
	freshToken := strings.TrimSpace(parsedLoc.Query().Get("token"))
	if freshToken == "" {
		freshToken = strings.TrimSpace(parsedLoc.Query().Get("utoken"))
	}
	if freshToken == "" {
		return LoginResult{}, errors.New("Passport 静默续签未携带新 token")
	}
	res, err := c.ExchangeToken(ctx, freshToken)
	if err != nil {
		return LoginResult{}, err
	}
	res.PassportCookie = mergeCookieString(passportCookie, resp.Cookies())
	return res, nil
}

func mergeCookieString(existing string, updates []*http.Cookie) string {
	m := map[string]string{}
	order := []string{}
	add := func(k, v string) {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || v == "" {
			return
		}
		if _, ok := m[k]; !ok {
			order = append(order, k)
		}
		m[k] = v
	}
	for _, part := range strings.Split(existing, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 {
			add(kv[0], kv[1])
		}
	}
	for _, ck := range updates {
		if ck != nil && ck.Name != "" && ck.Value != "" {
			add(ck.Name, ck.Value)
		}
	}
	parts := make([]string, 0, len(order))
	for _, k := range order {
		parts = append(parts, k+"="+m[k])
	}
	return strings.Join(parts, "; ")
}

func replaceCookiePair(rawCookie, key, value string) string {
	return mergeCookieString(rawCookie, []*http.Cookie{{Name: key, Value: value}})
}

// RenewSession executes Migu v5's 3-layer automatic renewal chain:
// 1. Sliding keep-alive & pacmtoken rotation via /mgateway/api/checkPacMtoken
// 2. Re-exchange via uSessionId (/user/h5/token/v1.0 -> token-validate/v3.0)
// 3. Passive Passport SSO re-issue using stored passport.migu.cn cookies
// Finally validates profile/VIP via /user/h5/user-info/v1.0 and distinguishes authExpired vs transient error.
func (c *Client) RenewSession(ctx context.Context, userID, cookie, token, uSessionID, passportCookie string) (res LoginResult, authExpired bool, err error) {
	pacmToken, uid, normCookie := extractMiguCredentials(cookie, userID, token)
	if uSessionID == "" {
		uSessionID = cookieValue(normCookie, "mg_auth_sid")
	}
	if uSessionID == "" {
		uSessionID = cookieValue(normCookie, "migu-utoken-sessionid")
	}

	// Layer 1: Sliding keepalive & rotation via /mgateway/api/checkPacMtoken.
	if pacmToken != "" {
		if rotated, ok, _, kErr := c.CheckAndRotatePacMtoken(ctx, pacmToken); kErr == nil && ok {
			if rotated != "" && rotated != pacmToken {
				pacmToken = rotated
				normCookie = replaceCookiePair(normCookie, "pacmtoken", rotated)
			}
		}
	}

	// Verify active pacmtoken via user-info/v1.0.
	vUID, nick, avatar, vipLvl, vipLab, valid, vErr := c.VerifyAccount(ctx, uid, normCookie, pacmToken)
	if valid {
		if vUID != "" {
			uid = vUID
		}
		return LoginResult{
			UserID:         uid,
			Token:          pacmToken,
			USessionID:     uSessionID,
			PassportCookie: passportCookie,
			Cookie:         normCookie,
			Nickname:       nick,
			AvatarURL:      avatar,
			VIPLevel:       vipLvl,
			VIPLabel:       vipLab,
		}, false, nil
	}

	// Layer 2: Re-issue via uSessionId -> /user/h5/token/v1.0 -> token-validate/v3.0.
	if uSessionID != "" {
		if ex, exErr := c.exchangeViaUSessionID(ctx, pacmToken, uSessionID); exErr == nil && ex.Token != "" {
			if ex.PassportCookie == "" {
				ex.PassportCookie = passportCookie
			}
			return ex, false, nil
		}
	}

	// Layer 3: Passive Passport SSO re-login via saved passport.migu.cn cookies.
	if strings.TrimSpace(passportCookie) != "" {
		if ex, exErr := c.exchangeViaPassportSSO(ctx, passportCookie); exErr == nil && ex.Token != "" {
			return ex, false, nil
		}
	}

	if vErr != nil {
		msg := vErr.Error()
		expired := strings.Contains(msg, "290001") || strings.Contains(msg, "请先登录") || strings.Contains(msg, "已失效") || strings.Contains(msg, "缺少 pacmtoken")
		return LoginResult{}, expired, vErr
	}
	return LoginResult{}, true, errors.New("咪咕登录态已失效，请重新登录")
}

// GetUserPlaylists fetches personal (created + collected) playlists via Migu v5
// app.c.nf.migu.cn/pc/user/home-page/trust-uid/v1.0.
func (c *Client) GetUserPlaylists(ctx context.Context, userID, cookie, token string) ([]RemotePlaylist, error) {
	pacmToken, uid, normCookie := extractMiguCredentials(cookie, userID, token)
	if pacmToken == "" && normCookie == "" {
		return nil, errors.New("请先登录咪咕音乐（短信/密码或 pacmtoken）")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.nfBase()+"/pc/user/home-page/trust-uid/v1.0", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", "https://music.migu.cn/v5/")
	req.Header.Set("Origin", "https://music.migu.cn")
	req.Header.Set("test", "00")
	req.Header.Set("channel", "0146921")
	req.Header.Set("subchannel", "0146921")
	req.Header.Set("platform", "H5")
	req.Header.Set("version", "6.8.8")
	req.Header.Set("IMEI", "h5page")
	req.Header.Set("IMSI", "h5page")
	req.Header.Set("deviceId", randomHex(16))
	if pacmToken != "" {
		req.Header.Set("pacmtoken", pacmToken)
	}
	if uid != "" {
		req.Header.Set("uid", uid)
	}
	if normCookie != "" {
		req.Header.Set("Cookie", normCookie)
	}

	resp, err := c.httpClient(12 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	type v5PlaylistItem struct {
		MusicListID string `json:"musicListId"`
		PlayListID  string `json:"playListId"`
		ID          string `json:"id"`
		Title       string `json:"title"`
		Name        string `json:"playListName"`
		NameAlt     string `json:"name"`
		ImgURL      string `json:"imgUrl"`
		Image       string `json:"image"`
		ImgItem     *struct {
			Img string `json:"img"`
		} `json:"imgItem"`
		MusicNum  any `json:"musicNum"`
		SongCount any `json:"songCount"`
	}
	var parsed struct {
		Code string `json:"code"`
		Info string `json:"info"`
		Data struct {
			MyCreatedMusicLists struct {
				CreatedMusicLists []v5PlaylistItem `json:"createdMusicLists"`
			} `json:"myCreatedMusicLists"`
			MyCollectedMusicLists struct {
				CollectMusicLists []v5PlaylistItem `json:"collectMusicLists"`
			} `json:"myCollectedMusicLists"`
		} `json:"data"`
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return nil, errors.New("咪咕 v5 个人歌单解析失败（可尝试直接使用公开歌单链接导入）")
	}
	if parsed.Code != "000000" {
		if parsed.Code == "290001" {
			return nil, errors.New("咪咕登录态已失效，请重新登录")
		}
		return nil, fmt.Errorf("咪咕获取个人歌单失败: %s (code=%s)", parsed.Info, parsed.Code)
	}

	seen := map[string]bool{}
	out := make([]RemotePlaylist, 0)
	appendItems := func(items []v5PlaylistItem) {
		for _, it := range items {
			id := firstNonEmpty(it.MusicListID, it.PlayListID, it.ID)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			name := firstNonEmpty(it.Title, it.Name, it.NameAlt)
			if name == "" {
				name = "咪咕歌单 #" + id
			}
			cover := firstNonEmpty(it.ImgURL, it.Image)
			if cover == "" && it.ImgItem != nil {
				cover = strings.TrimSpace(it.ImgItem.Img)
			}
			cnt := parseAnyInt(it.MusicNum)
			if cnt == 0 {
				cnt = parseAnyInt(it.SongCount)
			}
			out = append(out, RemotePlaylist{
				ID:        id,
				Name:      name,
				CoverURL:  cover,
				SongCount: cnt,
			})
		}
	}
	appendItems(parsed.Data.MyCreatedMusicLists.CreatedMusicLists)
	appendItems(parsed.Data.MyCollectedMusicLists.CollectMusicLists)
	return out, nil
}

func extractUserMap(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	for _, nestedKey := range []string{"userInfo", "userInfoItem", "user"} {
		if nested, ok := data[nestedKey].(map[string]any); ok && len(nested) > 0 {
			merged := make(map[string]any, len(data)+len(nested))
			for k, v := range data {
				merged[k] = v
			}
			for k, v := range nested {
				merged[k] = v
			}
			return merged
		}
	}
	return data
}

func parseMiguVIP(userMap map[string]any) (int, string) {
	if userMap == nil {
		return 0, "咪咕已授权"
	}
	if memberName := stringField(userMap, "memberTypeName", "vipName", "vipLevelName"); memberName != "" {
		return 1, memberName
	}
	vipType := strings.ToLower(stringField(userMap, "vipType", "isVip", "memberType"))
	switch vipType {
	case "1", "2", "3", "true", "vip", "platinum", "svip":
		return 1, "咪咕VIP"
	default:
		return 0, "咪咕已授权"
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func parseAnyInt(v any) int {
	switch val := v.(type) {
	case nil:
		return 0
	case json.Number:
		n, _ := val.Int64()
		return int(n)
	case float64:
		return int(val)
	case int:
		return val
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(val))
		return n
	default:
		n, _ := strconv.Atoi(strings.TrimSpace(fmt.Sprint(val)))
		return n
	}
}

func stringField(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch val := v.(type) {
			case string:
				if s := strings.TrimSpace(val); s != "" {
					return s
				}
			case json.Number:
				if s := strings.TrimSpace(val.String()); s != "" {
					return s
				}
			case float64:
				return strconv.FormatFloat(val, 'f', -1, 64)
			default:
				s := strings.TrimSpace(fmt.Sprint(val))
				if s != "" && s != "<nil>" {
					return s
				}
			}
		}
	}
	return ""
}

var mgPlaylistIDRe = regexp.MustCompile(`(?:playlist/|playlistId=|id=)(\d{5,})`)

// GetPublicPlaylist fetches tracks from a Migu playlist via app.c.nf.migu.cn/MIGUM3.0/resource/playlist/song/v2.0.
func (c *Client) GetPublicPlaylist(ctx context.Context, input string) (RemotePlaylist, error) {
	pid := strings.TrimSpace(input)
	if m := mgPlaylistIDRe.FindStringSubmatch(pid); len(m) == 2 {
		pid = m[1]
	}
	if _, err := strconv.ParseInt(pid, 10, 64); err != nil {
		return RemotePlaylist{}, errors.New("无法识别咪咕歌单 ID，请粘贴完整链接或纯数字歌单 ID")
	}
	u := fmt.Sprintf("%s/MIGUM3.0/resource/playlist/song/v2.0?playlistId=%s&pageNo=1&pageSize=200", c.nfBase(), url.QueryEscape(pid))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return RemotePlaylist{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://h5.nf.migu.cn/")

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
		Code string `json:"code"`
		Info string `json:"info"`
		Data struct {
			TotalCount int `json:"totalCount"`
			SongList   []struct {
				SongID      string `json:"songId"`
				CopyrightID string `json:"copyrightId"`
				ContentID   string `json:"contentId"`
				SongName    string `json:"songName"`
				Singer      string `json:"singer"`
				Album       string `json:"album"`
				AlbumID     string `json:"albumId"`
				Length      string `json:"length"`
				ImgItems    []struct {
					Img string `json:"img"`
				} `json:"imgItems"`
				LyricURL    string `json:"lyricUrl"`
				LrcURL      string `json:"lrcUrl"`
				TrcURL      string `json:"trcUrl"`
				MrcURL      string `json:"mrcurl"`
			} `json:"songList"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return RemotePlaylist{}, err
	}
	if parsed.Code != "000000" {
		return RemotePlaylist{}, fmt.Errorf("咪咕歌单获取失败: %s", parsed.Info)
	}
	tracks := make([]domain.Track, 0, len(parsed.Data.SongList))
	for _, s := range parsed.Data.SongList {
		cid := strings.TrimSpace(s.CopyrightID)
		if cid == "" {
			cid = strings.TrimSpace(s.SongID)
		}
		if cid == "" {
			continue
		}
		cover := ""
		if len(s.ImgItems) > 0 {
			cover = s.ImgItems[0].Img
		}
		meta := map[string]string{"copyrightId": cid, "contentId": s.ContentID, "songId": s.SongID}
		if u := firstNonEmptyStr(s.LyricURL, s.LrcURL); u != "" {
			meta["lyricUrl"] = u
		}
		if u := strings.TrimSpace(s.TrcURL); u != "" {
			meta["trcUrl"] = u
		}
		if u := strings.TrimSpace(s.MrcURL); u != "" {
			meta["mrcUrl"] = u
		}
		tr := domain.Track{
			Source:             domain.SourceMG,
			ID:                 cid,
			Mid:                cid,
			Name:               strings.TrimSpace(s.SongName),
			ArtistText:         strings.TrimSpace(s.Singer),
			Artists:            domain.SplitSingers(s.Singer),
			Album:              strings.TrimSpace(s.Album),
			AlbumID:            strings.TrimSpace(s.AlbumID),
			CoverURL:           cover,
			DurationSeconds:    parseMiguDuration(s.Length),
			AvailableQualities: []string{"flac", "320k", "128k"},
			Meta:               meta,
		}
		tr.EnsureNormalized()
		tracks = append(tracks, tr)
	}
	return RemotePlaylist{
		ID:        pid,
		Name:      "咪咕导入歌单 #" + pid,
		SongCount: len(tracks),
		Tracks:    tracks,
	}, nil
}

func parseMiguDuration(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if n, err := strconv.Atoi(raw); err == nil {
		return n
	}
	parts := strings.Split(raw, ":")
	if len(parts) == 2 {
		m, _ := strconv.Atoi(parts[0])
		s, _ := strconv.Atoi(parts[1])
		return m*60 + s
	}
	if len(parts) == 3 {
		h, _ := strconv.Atoi(parts[0])
		m, _ := strconv.Atoi(parts[1])
		s, _ := strconv.Atoi(parts[2])
		return h*3600 + m*60 + s
	}
	return 0
}

// Search performs zero-JS pure-Go Migu public song search.
func (c *Client) Search(ctx context.Context, query string, page, pageSize int) (domain.SearchResult, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = 20
	}
	u := fmt.Sprintf(
		"https://pd.musicapp.migu.cn/MIGUM3.0/v1.0/content/search_all.do?text=%s&pageNo=%d&pageSize=%d&isCopyright=1&sort=1&searchSwitch=%%7B%%22song%%22%%3A1%%7D",
		url.QueryEscape(strings.TrimSpace(query)), page, pageSize,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return domain.SearchResult{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://m.music.migu.cn/")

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
		SongResultData struct {
			TotalCount string `json:"totalCount"`
			Result     []struct {
				ID          string `json:"id"`
				CopyrightID string `json:"copyrightId"`
				ContentID   string `json:"contentId"`
				Name        string `json:"name"`
				Singers     []struct {
					Name string `json:"name"`
				} `json:"singers"`
				Albums []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"albums"`
				ImgItems []struct {
					Img string `json:"img"`
				} `json:"imgItems"`
				LyricURL string `json:"lyricUrl"`
				LrcURL   string `json:"lrcUrl"`
				TrcURL   string `json:"trcUrl"`
				MrcURL   string `json:"mrcurl"`
			} `json:"result"`
		} `json:"songResultData"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.SearchResult{}, err
	}
	total, _ := strconv.Atoi(parsed.SongResultData.TotalCount)
	items := make([]domain.Track, 0, len(parsed.SongResultData.Result))
	for _, s := range parsed.SongResultData.Result {
		cid := strings.TrimSpace(s.CopyrightID)
		if cid == "" {
			cid = strings.TrimSpace(s.ID)
		}
		if cid == "" {
			continue
		}
		artists := make([]string, 0, len(s.Singers))
		for _, sg := range s.Singers {
			if n := strings.TrimSpace(sg.Name); n != "" {
				artists = append(artists, n)
			}
		}
		alb, albID := "", ""
		if len(s.Albums) > 0 {
			alb, albID = s.Albums[0].Name, s.Albums[0].ID
		}
		cover := ""
		if len(s.ImgItems) > 0 {
			cover = s.ImgItems[0].Img
		}
		meta := map[string]string{"copyrightId": cid, "contentId": s.ContentID, "songId": s.ID}
		if u := firstNonEmptyStr(s.LyricURL, s.LrcURL); u != "" {
			meta["lyricUrl"] = u
		}
		if u := strings.TrimSpace(s.TrcURL); u != "" {
			meta["trcUrl"] = u
		}
		if u := strings.TrimSpace(s.MrcURL); u != "" {
			meta["mrcUrl"] = u
		}
		tr := domain.Track{
			Source:             domain.SourceMG,
			ID:                 cid,
			Mid:                cid,
			Name:               strings.TrimSpace(s.Name),
			Artists:            artists,
			ArtistText:         strings.Join(artists, " / "),
			Album:              strings.TrimSpace(alb),
			AlbumID:            strings.TrimSpace(albID),
			CoverURL:           cover,
			AvailableQualities: []string{"flac", "320k", "128k"},
			Meta:               meta,
		}
		tr.EnsureNormalized()
		items = append(items, tr)
	}
	return domain.SearchResult{
		Source:   domain.SourceMG,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  page*pageSize < total,
		Items:    items,
	}, nil
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func normalizeMiguResourceURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	if strings.HasPrefix(u, "http://") && strings.Contains(strings.ToLower(u), ".migu.cn/") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

func (c *Client) fetchPlainLyricURL(ctx context.Context, rawURL string) (string, error) {
	u := normalizeMiguResourceURL(rawURL)
	if u == "" {
		return "", errors.New("empty migu lyric url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", "https://music.migu.cn/")

	resp, err := c.httpClient(6 * time.Second).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("migu lyric url HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	text := strings.TrimPrefix(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\ufeff")
	text = strings.ReplaceAll(text, "\r", "\n")
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	if trimmed == "" || strings.HasPrefix(lower, "<!doctype") || strings.HasPrefix(lower, "<html") {
		return "", errors.New("migu lyric url returned empty or html")
	}
	return trimmed, nil
}

// GetLyrics fetches zero-JS Migu lyrics (LRC + optional translation + MRC decrypt fallback)
// using cached Meta lyric URLs or official c.musicapp.migu.cn resourceinfo.do by copyrightId.
func (c *Client) GetLyrics(ctx context.Context, track domain.Track) (domain.Lyrics, error) {
	cid := firstNonEmptyStr(track.Meta["copyrightId"], track.ID, track.Mid)
	lrcURL := firstNonEmptyStr(track.Meta["lyricUrl"], track.Meta["lrcUrl"])
	trcURL := strings.TrimSpace(track.Meta["trcUrl"])
	mrcURL := firstNonEmptyStr(track.Meta["mrcUrl"], track.Meta["mrcurl"])
	title := strings.TrimSpace(track.Name)
	artist := strings.TrimSpace(track.EffectiveArtist())

	if lrcURL == "" && mrcURL == "" && cid != "" {
		u := fmt.Sprintf("%s/MIGUM2.0/v1.0/content/resourceinfo.do?copyrightId=%s&resourceType=2",
			c.cappBase(), url.QueryEscape(cid))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return domain.Lyrics{}, err
		}
		req.Header.Set("User-Agent", defaultUA)
		req.Header.Set("Referer", "https://music.migu.cn/")

		resp, err := c.httpClient(6 * time.Second).Do(req)
		if err != nil {
			return domain.Lyrics{}, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return domain.Lyrics{}, err
		}
		var info struct {
			Resource []struct {
				SongName string `json:"songName"`
				Singer   string `json:"singer"`
				LrcURL   string `json:"lrcUrl"`
				LyricURL string `json:"lyricUrl"`
				TrcURL   string `json:"trcUrl"`
				MrcURL   string `json:"mrcUrl"`
				MrcURL2  string `json:"mrcurl"`
			} `json:"resource"`
		}
		if err := json.Unmarshal(bytes.TrimSpace(raw), &info); err == nil && len(info.Resource) > 0 {
			res := info.Resource[0]
			lrcURL = firstNonEmptyStr(res.LrcURL, res.LyricURL)
			trcURL = strings.TrimSpace(res.TrcURL)
			mrcURL = firstNonEmptyStr(res.MrcURL, res.MrcURL2)
			if title == "" {
				title = strings.TrimSpace(res.SongName)
			}
			if artist == "" {
				artist = strings.TrimSpace(res.Singer)
			}
		}
	}

	var rawLRC, rawTrans, wordByWord string
	if lrcURL != "" {
		if txt, err := c.fetchPlainLyricURL(ctx, lrcURL); err == nil {
			rawLRC = txt
		}
	}
	if trcURL != "" {
		if txt, err := c.fetchPlainLyricURL(ctx, trcURL); err == nil {
			rawTrans = txt
		}
	}
	if rawLRC == "" && mrcURL != "" {
		if hexPayload, err := c.fetchPlainLyricURL(ctx, mrcURL); err == nil {
			decoded := strings.TrimSpace(domain.DecodeMRC(hexPayload))
			if decoded != "" && decoded != hexPayload {
				wordByWord = decoded
				if plain := domain.ExtractPlainLRCFromWordByWord(decoded); plain != "" {
					rawLRC = plain
				} else {
					rawLRC = decoded
				}
			}
		}
	}

	trackID := firstNonEmptyStr(track.ID, cid)
	lyr := domain.Lyrics{
		Source:      domain.SourceMG,
		TrackID:     trackID,
		SongMid:     cid,
		Title:       title,
		Artist:      artist,
		Lyric:       rawLRC,
		Translation: rawTrans,
		WordByWord:  wordByWord,
	}
	if rawLRC != "" || wordByWord != "" {
		lyr.Lines = domain.ParseStructuredLyrics(rawLRC, rawTrans, "", wordByWord)
	}
	return lyr, nil
}
