package kugou

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	kugouStdRSAPubPEM = `-----BEGIN PUBLIC KEY-----
MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQDIAG7QOELSYoIJvTFJhMpe1s/gbjDJX51HBNnEl5HXqTW6lQ7LC8jr9fWZTwusknp+sVGzwd40MwP6U5yDE27M/X1+UR4tvOGOqp94TJtQ1EPnWGWXngpeIW5GxoQGao1rmYWAu6oi1z9XkChrsUdC6DJE5E221wf/4WLFxwAtRQIDAQAB
-----END PUBLIC KEY-----`

	kugouLiteRSAPubPEM = `-----BEGIN PUBLIC KEY-----
MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQDECi0Np2UR87scwrvTr72L6oO01rBbbBPriSDFPxr3Z5syug0O24QyQO8bg27+0+4kBzTBTBOZ/WWU0WryL1JSXRTXLgFVxtzIY41Pe7lPOgsfTCn5kZcvKhYKJesKnnJDNr5/abvTGf+rHG3YRwsCHcQ08/q6ifSioBszvb3QiwIDAQAB
-----END PUBLIC KEY-----`

	kgLiteT1Key = "5e4ef500e9597fe004bd09a46d8add98"
	kgLiteT1IV  = "04bd09a46d8add98"
	kgLiteT2Key = "fd14b35e3f81af3817a20ae7adae7020"
	kgLiteT2IV  = "17a20ae7adae7020"
)

// SMSLoginResult represents a successful Kugou mobile SMS login or token refresh.
type SMSLoginResult struct {
	UserID    string
	Token     string
	AppID     string
	T1        string
	DFID      string
	Dev       string
	Nickname  string
	AvatarURL string
	VIPLevel  int
	VIPLabel  string
	MID       string
}

func kgMD5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - (len(data) % blockSize)
	out := make([]byte, len(data)+pad)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func pkcs7Unpad(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty decrypted payload")
	}
	pad := int(data[len(data)-1])
	if pad <= 0 || pad > len(data) || pad > aes.BlockSize {
		return nil, errors.New("invalid pkcs7 padding")
	}
	return data[:len(data)-pad], nil
}

func kgAESEncryptHex(plain []byte) (cipherHex, tempKey string, err error) {
	tempKey = randomHex(8) // 16 lowercase hex chars
	keyStr := kgMD5Hex(tempKey)
	ivStr := keyStr[len(keyStr)-16:]
	block, err := aes.NewCipher([]byte(keyStr))
	if err != nil {
		return "", "", err
	}
	padded := pkcs7Pad(plain, aes.BlockSize)
	dst := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(ivStr)).CryptBlocks(dst, padded)
	return hex.EncodeToString(dst), tempKey, nil
}

func kgAESDecryptHex(cipherHex, tempKey string) ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(cipherHex))
	if err != nil || len(raw) == 0 || len(raw)%aes.BlockSize != 0 {
		return nil, errors.New("无效的酷狗加密响应")
	}
	keyStr := kgMD5Hex(tempKey)
	ivStr := keyStr[len(keyStr)-16:]
	block, err := aes.NewCipher([]byte(keyStr))
	if err != nil {
		return nil, err
	}
	dst := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, []byte(ivStr)).CryptBlocks(dst, raw)
	return pkcs7Unpad(dst)
}

func kgRSARawEncryptHexWithPEM(plain []byte, pubPEM string) (string, error) {
	block, _ := pem.Decode([]byte(pubPEM))
	if block == nil {
		return "", errors.New("无法解析酷狗 RSA 公钥")
	}
	pubAny, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return "", err
	}
	pub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return "", errors.New("无效的酷狗 RSA 公钥类型")
	}
	keyLen := (pub.N.BitLen() + 7) / 8
	if len(plain) > keyLen {
		return "", errors.New("明文超出 RSA 密钥长度")
	}
	padded := make([]byte, keyLen)
	copy(padded, plain)
	m := new(big.Int).SetBytes(padded)
	e := big.NewInt(int64(pub.E))
	c := new(big.Int).Exp(m, e, pub.N)
	hexStr := c.Text(16)
	if len(hexStr) < keyLen*2 {
		hexStr = strings.Repeat("0", keyLen*2-len(hexStr)) + hexStr
	}
	return strings.ToUpper(hexStr), nil
}

func kgRSARawEncryptHex(plain []byte) (string, error) {
	return kgRSARawEncryptHexWithPEM(plain, kugouStdRSAPubPEM)
}

func kgSignParamsKeyForApp(appID string, tsMs int64) string {
	useApp, useVer, useSalt, _ := normalizeKugouApp(appID)
	return kgMD5Hex(useApp + useSalt + useVer + strconv.FormatInt(tsMs, 10))
}

func kgSignParamsKey(tsMs int64) string {
	return kgSignParamsKeyForApp(kgAppID, tsMs)
}

// smsDeviceCtx persists the exact device identity (mid/guid/dev/dfid) between
// send_mobile_code and login_by_verifycode so Kugou does not reject mismatched MIDs.
type smsDeviceCtx struct {
	MID       string
	GUID      string
	Dev       string
	DFID      string
	CreatedAt time.Time
}

// calculateKugouMid computes Kugou's decimal MID string from a device GUID (MD5 hex -> decimal BigInt),
// matching MakcRe/KuGouMusicApi/util/util.js calculateMid.
func calculateKugouMid(guid string) string {
	digest := kgMD5Hex(guid)
	n, ok := new(big.Int).SetString(digest, 16)
	if !ok {
		return digest
	}
	return n.String()
}

func (c *Client) getOrCreateSMSDevice(mobile, appID string, createNew bool) smsDeviceCtx {
	key := strings.TrimSpace(appID) + ":" + strings.TrimSpace(mobile)
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.smsSessions == nil {
		c.smsSessions = map[string]smsDeviceCtx{}
	}
	for k, v := range c.smsSessions {
		if now.Sub(v.CreatedAt) > 15*time.Minute {
			delete(c.smsSessions, k)
		}
	}
	if !createNew {
		if existing, ok := c.smsSessions[key]; ok {
			return existing
		}
	}
	guid := randomHex(16)
	ctx := smsDeviceCtx{
		MID:       calculateKugouMid(guid),
		GUID:      guid,
		Dev:       strings.ToUpper(randomHex(5)),
		DFID:      "-",
		CreatedAt: now,
	}
	c.smsSessions[key] = ctx
	return ctx
}

// extractKugouErrorMessage extracts Kugou's real error string even when `data` is a JSON string
// (e.g. {"data":"验证码过期","status":0,"error_code":20020}) instead of an object.
func extractKugouErrorMessage(errCode int, errMsg, errField string, rawData json.RawMessage, ssaCode string) string {
	msg := strings.TrimSpace(errMsg)
	if msg == "" {
		msg = strings.TrimSpace(errField)
	}
	if msg == "" && len(rawData) > 0 {
		var dataStr string
		if json.Unmarshal(rawData, &dataStr) == nil && strings.TrimSpace(dataStr) != "" {
			msg = strings.TrimSpace(dataStr)
		} else {
			var obj map[string]any
			if json.Unmarshal(rawData, &obj) == nil {
				for _, k := range []string{"errmsg", "error_msg", "error", "msg", "message"} {
					if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
						msg = strings.TrimSpace(v)
						break
					}
				}
			}
		}
	}
	if strings.TrimSpace(ssaCode) != "" {
		if msg == "" {
			msg = "触发酷狗二次安全验证（ssa-code），请改用「酷狗概念版 App 扫码」登录"
		} else {
			msg += "（触发酷狗安全验证 ssa-code，建议改用酷狗概念版 App 扫码登录）"
		}
	}
	if msg == "" {
		return fmt.Sprintf("error_code=%d", errCode)
	}
	if errCode != 0 && !strings.Contains(msg, strconv.Itoa(errCode)) {
		return fmt.Sprintf("%s (error_code=%d)", msg, errCode)
	}
	return msg
}

func (c *Client) smsSendBaseURL() string {
	if strings.TrimSpace(c.loginBaseURL) != "" {
		return strings.TrimRight(c.loginBaseURL, "/")
	}
	return "http://login.user.kugou.com"
}

func (c *Client) smsLoginBaseURL() string {
	if strings.TrimSpace(c.loginBaseURL) != "" {
		return strings.TrimRight(c.loginBaseURL, "/")
	}
	return "https://loginserviceretry.kugou.com"
}

func (c *Client) tokenRefreshBaseURL() string {
	if strings.TrimSpace(c.loginBaseURL) != "" {
		return strings.TrimRight(c.loginBaseURL, "/")
	}
	return "http://login.user.kugou.com"
}

// SendSMSCode requests an official Kugou Lite (appid=3116) mobile SMS verification code by default.
func (c *Client) SendSMSCode(ctx context.Context, mobile string) error {
	return c.SendSMSCodeWithMode(ctx, mobile, true)
}

// SendSMSCodeWithMode requests an official Kugou mobile SMS verification code for Lite (3116) or Standard (1005).
func (c *Client) SendSMSCodeWithMode(ctx context.Context, mobile string, lite bool) error {
	mobile = strings.TrimSpace(mobile)
	if mobile == "" {
		return errors.New("请输入手机号")
	}
	appID := kgAppID
	if lite {
		appID = kgYouthAppID
	}
	useApp, useVer, _, _ := normalizeKugouApp(appID)
	devCtx := c.getOrCreateSMSDevice(mobile, useApp, true)
	tsSec := strconv.FormatInt(time.Now().Unix(), 10)
	bodyBytes, _ := json.Marshal(map[string]any{
		"businessid": 5,
		"mobile":     mobile,
		"plat":       3,
	})
	bodyStr := string(bodyBytes)
	params := map[string]string{
		"appid":      useApp,
		"clienttime": tsSec,
		"clientver":  useVer,
		"dfid":       devCtx.DFID,
		"mid":        devCtx.MID,
		"uuid":       "-",
	}
	params["signature"] = SignAndroidParamsForApp(useApp, params, bodyStr)
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	endpoint := c.smsSendBaseURL() + "/v7/send_mobile_code?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "Android16-1070-11440-130-0-LOGIN-wifi")
	req.Header.Set("dfid", devCtx.DFID)
	req.Header.Set("mid", devCtx.MID)
	req.Header.Set("clienttime", tsSec)
	req.Header.Set("kg-rc", "1")
	req.Header.Set("kg-thash", "5d816a0")
	req.Header.Set("kg-rec", "1")
	req.Header.Set("kg-rf", "B9EDA08A64250DEFFBCADDEE00F8F25F")

	resp, err := c.httpClient(12 * time.Second).Do(req)
	if err != nil {
		return fmt.Errorf("请求酷狗短信验证码失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var parsed struct {
		Status    int             `json:"status"`
		ErrorCode int             `json:"error_code"`
		Data      json.RawMessage `json:"data"`
		ErrMsg    string          `json:"errmsg"`
		Error     string          `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("解析酷狗短信响应失败: %w", err)
	}
	if parsed.Status == 1 {
		return nil
	}
	return errors.New("酷狗发送短信失败: " + extractKugouErrorMessage(parsed.ErrorCode, parsed.ErrMsg, parsed.Error, parsed.Data, resp.Header.Get("ssa-code")))
}

// LoginBySMS authenticates a Kugou Lite (appid=3116) account via mobile + SMS verification code by default.
func (c *Client) LoginBySMS(ctx context.Context, mobile, code string) (SMSLoginResult, error) {
	return c.LoginBySMSWithMode(ctx, mobile, code, true)
}

// LoginBySMSWithMode authenticates a Kugou account via mobile number + SMS code for Lite (3116) or Standard (1005).
func (c *Client) LoginBySMSWithMode(ctx context.Context, mobile, code string, lite bool) (SMSLoginResult, error) {
	mobile = strings.TrimSpace(mobile)
	code = strings.TrimSpace(code)
	if mobile == "" || code == "" {
		return SMSLoginResult{}, errors.New("请输入手机号与短信验证码")
	}
	appID := kgAppID
	if lite {
		appID = kgYouthAppID
	}
	useApp, useVer, _, isLite := normalizeKugouApp(appID)
	devCtx := c.getOrCreateSMSDevice(mobile, useApp, false)
	mid := devCtx.MID
	dfid := devCtx.DFID
	dev := devCtx.Dev
	guid := devCtx.GUID
	tsMs := time.Now().UnixMilli()
	tsSec := strconv.FormatInt(tsMs/1000, 10)
	rsaPEM := kugouStdRSAPubPEM
	bodyDFID := dfid
	if isLite {
		rsaPEM = kugouLiteRSAPubPEM
		bodyDFID = randomHex(12)
	}

	innerPlain, _ := json.Marshal(map[string]string{
		"mobile": mobile,
		"code":   code,
	})
	encParams, tempKey, err := kgAESEncryptHex(innerPlain)
	if err != nil {
		return SMSLoginResult{}, err
	}
	pkPlain, _ := json.Marshal(map[string]any{
		"clienttime_ms": tsMs,
		"key":           tempKey,
	})
	pkHex, err := kgRSARawEncryptHexWithPEM(pkPlain, rsaPEM)
	if err != nil {
		return SMSLoginResult{}, err
	}
	masked := mobile
	if len(mobile) >= 11 {
		masked = mobile[:2] + "*****" + mobile[len(mobile)-1:]
	}
	bodyMap := map[string]any{
		"plat":          1,
		"support_multi": 1,
		"clienttime_ms": tsMs,
		"mobile":        masked,
		"key":           kgSignParamsKeyForApp(useApp, tsMs),
		"pk":            pkHex,
		"params":        encParams,
	}
	if isLite {
		t1Enc, t1Err := kgAESEncryptFixedHex([]byte("|"+strconv.FormatInt(tsMs, 10)), kgLiteT1Key, kgLiteT1IV)
		if t1Err != nil {
			return SMSLoginResult{}, t1Err
		}
		t2Raw := fmt.Sprintf("%s|0f607264fc6318a92b9e13c65db7cd3c|02:00:00:00:00:00|%s|%d", guid, dev, tsMs)
		t2Enc, t2Err := kgAESEncryptFixedHex([]byte(t2Raw), kgLiteT2Key, kgLiteT2IV)
		if t2Err != nil {
			return SMSLoginResult{}, t2Err
		}
		bodyMap["t1"] = t1Enc
		bodyMap["t2"] = t2Enc
		bodyMap["dfid"] = bodyDFID
		bodyMap["dev"] = dev
		bodyMap["gitversion"] = "5f0b7c4"
	} else {
		bodyMap["t1"] = 0
		bodyMap["t2"] = 0
		bodyMap["t3"] = "MCwwLDAsMCwwLDAsMCwwLDA="
	}
	bodyBytes, _ := json.Marshal(bodyMap)
	bodyStr := string(bodyBytes)
	params := map[string]string{
		"appid":      useApp,
		"clienttime": tsSec,
		"clientver":  useVer,
		"dfid":       dfid,
		"mid":        mid,
		"uuid":       "-",
	}
	params["signature"] = SignAndroidParamsForApp(useApp, params, bodyStr)
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	endpoint := c.smsLoginBaseURL() + "/v7/login_by_verifycode?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return SMSLoginResult{}, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "Android16-1070-11440-130-0-LOGIN-wifi")
	req.Header.Set("support-calm", "1")
	req.Header.Set("dfid", dfid)
	req.Header.Set("mid", mid)
	req.Header.Set("clienttime", tsSec)
	req.Header.Set("kg-rc", "1")
	req.Header.Set("kg-thash", "5d816a0")
	req.Header.Set("kg-rec", "1")
	req.Header.Set("kg-rf", "B9EDA08A64250DEFFBCADDEE00F8F25F")

	resp, err := c.httpClient(15 * time.Second).Do(req)
	if err != nil {
		return SMSLoginResult{}, fmt.Errorf("酷狗短信登录请求失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return SMSLoginResult{}, err
	}
	var parsed struct {
		Status    int             `json:"status"`
		ErrorCode int             `json:"error_code"`
		ErrMsg    string          `json:"errmsg"`
		Error     string          `json:"error"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return SMSLoginResult{}, fmt.Errorf("解析酷狗登录响应失败: %w", err)
	}
	if parsed.Status != 1 {
		return SMSLoginResult{}, errors.New("酷狗短信登录失败: " + extractKugouErrorMessage(parsed.ErrorCode, parsed.ErrMsg, parsed.Error, parsed.Data, resp.Header.Get("ssa-code")))
	}
	var data map[string]any
	if len(parsed.Data) > 0 {
		dec := json.NewDecoder(bytes.NewReader(parsed.Data))
		dec.UseNumber()
		_ = dec.Decode(&data)
	}
	if data == nil {
		return SMSLoginResult{}, errors.New("酷狗短信登录响应为空")
	}
	if secu, ok := data["secu_params"].(string); ok && strings.TrimSpace(secu) != "" {
		if plainBytes, dErr := kgAESDecryptHex(secu, tempKey); dErr == nil {
			sDec := json.NewDecoder(bytes.NewReader(plainBytes))
			sDec.UseNumber()
			var secMap map[string]any
			if sDec.Decode(&secMap) == nil {
				for k, v := range secMap {
					data[k] = v
				}
			} else if tokStr := strings.TrimSpace(string(plainBytes)); tokStr != "" {
				data["token"] = tokStr
			}
		}
	}
	uid := strings.TrimSpace(fmt.Sprint(data["userid"]))
	if uid == "<nil>" || uid == "0" {
		uid = ""
	}
	tok := strings.TrimSpace(fmt.Sprint(data["token"]))
	if tok == "<nil>" {
		tok = ""
	}
	if uid == "" || tok == "" {
		return SMSLoginResult{}, errors.New("酷狗短信登录成功但未返回有效 userid/token，请改用酷狗 App 扫码登录")
	}
	nick := strings.TrimSpace(fmt.Sprint(data["nickname"]))
	if nick == "" || nick == "<nil>" {
		nick = "酷狗用户 " + uid
	}
	pic := strings.TrimSpace(fmt.Sprint(data["pic"]))
	if pic == "<nil>" {
		pic = ""
	}
	vipLevel := 0
	vipLabel := "酷狗已授权"
	if isLite {
		vipLabel = "酷狗概念版已授权"
	}
	if vt, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(data["vip_type"]))); err == nil && vt > 0 {
		vipLevel = vt
		vipLabel = "酷狗 VIP"
	}
	t1Val := strings.TrimSpace(fmt.Sprint(data["t1"]))
	if t1Val == "<nil>" {
		t1Val = ""
	}
	return SMSLoginResult{
		UserID:    uid,
		Token:     tok,
		AppID:     useApp,
		T1:        t1Val,
		DFID:      dfid,
		Dev:       dev,
		Nickname:  nick,
		AvatarURL: pic,
		VIPLevel:  vipLevel,
		VIPLabel:  vipLabel,
		MID:       mid,
	}, nil
}

func kgAESEncryptFixedHex(plain []byte, keyStr, ivStr string) (string, error) {
	block, err := aes.NewCipher([]byte(keyStr))
	if err != nil {
		return "", err
	}
	padded := pkcs7Pad(plain, aes.BlockSize)
	dst := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(ivStr)).CryptBlocks(dst, padded)
	return hex.EncodeToString(dst), nil
}

// RefreshToken calls Kugou's official POST http://login.user.kugou.com/v5/login_by_token (standard appid=1005).
func (c *Client) RefreshToken(ctx context.Context, userID, token, t1, existingMID string) (res SMSLoginResult, authExpired bool, err error) {
	return c.RefreshTokenWithApp(ctx, kgAppID, userID, token, t1, existingMID, "-", "")
}

// RefreshTokenWithApp renews a Kugou login token honoring the account's appID (1005 standard or 3116 Lite).
func (c *Client) RefreshTokenWithApp(ctx context.Context, appID, userID, token, t1, existingMID, dfid, dev string) (res SMSLoginResult, authExpired bool, err error) {
	userID = strings.TrimSpace(userID)
	token = strings.TrimSpace(token)
	if userID == "" || token == "" {
		return SMSLoginResult{}, true, errors.New("酷狗凭据缺少 userid 或 token")
	}
	useApp, useVer, _, isLite := normalizeKugouApp(appID)
	mid := strings.TrimSpace(existingMID)
	if mid == "" {
		mid = randomHex(16)
	}
	dfid = strings.TrimSpace(dfid)
	if dfid == "" {
		dfid = "-"
	}
	dev = strings.TrimSpace(dev)
	if isLite && dev == "" {
		dev = strings.ToUpper(randomHex(5))
	}
	tsMs := time.Now().UnixMilli()
	tsSec := tsMs / 1000
	tsSecStr := strconv.FormatInt(tsSec, 10)

	p3Plain, _ := json.Marshal(map[string]any{
		"clienttime": tsSec,
		"token":      token,
	})
	p3Key, p3IV := "90b8382a1bb4ccdcf063102053fd75b8", "f063102053fd75b8"
	rsaPEM := kugouStdRSAPubPEM
	if isLite {
		p3Key, p3IV = "c24f74ca2820225badc01946dba4fdf7", "adc01946dba4fdf7"
		rsaPEM = kugouLiteRSAPubPEM
	}
	p3Hex, err := kgAESEncryptFixedHex(p3Plain, p3Key, p3IV)
	if err != nil {
		return SMSLoginResult{}, false, err
	}
	encParams, tempKey, err := kgAESEncryptHex([]byte("{}"))
	if err != nil {
		return SMSLoginResult{}, false, err
	}
	pkPlain, _ := json.Marshal(map[string]any{
		"clienttime_ms": tsMs,
		"key":           tempKey,
	})
	pkHex, err := kgRSARawEncryptHexWithPEM(pkPlain, rsaPEM)
	if err != nil {
		return SMSLoginResult{}, false, err
	}

	bodyMap := map[string]any{
		"dfid":          dfid,
		"p3":            p3Hex,
		"plat":          1,
		"t3":            "MCwwLDAsMCwwLDAsMCwwLDA=",
		"pk":            pkHex,
		"params":        encParams,
		"userid":        userID,
		"clienttime_ms": tsMs,
	}
	if isLite {
		t1Plain := "|" + strconv.FormatInt(tsMs, 10)
		if strings.TrimSpace(t1) != "" {
			t1Plain = strings.TrimSpace(t1) + "|" + strconv.FormatInt(tsMs, 10)
		}
		t1Enc, _ := kgAESEncryptFixedHex([]byte(t1Plain), kgLiteT1Key, kgLiteT1IV)
		t2Raw := fmt.Sprintf("%s|0f607264fc6318a92b9e13c65db7cd3c|02:00:00:00:00:00|%s|%d", randomHex(16), dev, tsMs)
		t2Enc, _ := kgAESEncryptFixedHex([]byte(t2Raw), kgLiteT2Key, kgLiteT2IV)
		bodyMap["t1"] = t1Enc
		bodyMap["t2"] = t2Enc
		bodyMap["dev"] = dev
	} else {
		bodyMap["t1"] = 0
		bodyMap["t2"] = 0
	}
	bodyBytes, _ := json.Marshal(bodyMap)
	bodyStr := string(bodyBytes)
	params := map[string]string{
		"appid":      useApp,
		"clienttime": tsSecStr,
		"clientver":  useVer,
		"dfid":       dfid,
		"mid":        mid,
		"uuid":       "-",
	}
	params["signature"] = SignAndroidParamsForApp(useApp, params, bodyStr)
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	endpoint := c.tokenRefreshBaseURL() + "/v5/login_by_token?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return SMSLoginResult{}, false, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "Android16-1070-11440-130-0-LOGIN-wifi")
	req.Header.Set("dfid", dfid)
	req.Header.Set("mid", mid)
	req.Header.Set("clienttime", tsSecStr)
	req.Header.Set("kg-rc", "1")
	req.Header.Set("kg-thash", "5d816a0")
	req.Header.Set("kg-rec", "1")
	req.Header.Set("kg-rf", "B9EDA08A64250DEFFBCADDEE00F8F25F")

	resp, err := c.httpClient(12 * time.Second).Do(req)
	if err != nil {
		return SMSLoginResult{}, false, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return SMSLoginResult{}, false, err
	}
	var parsed struct {
		Status    int             `json:"status"`
		ErrorCode int             `json:"error_code"`
		ErrMsg    string          `json:"errmsg"`
		Error     string          `json:"error"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return SMSLoginResult{}, false, err
	}
	if parsed.Status != 1 {
		detail := extractKugouErrorMessage(parsed.ErrorCode, parsed.ErrMsg, parsed.Error, parsed.Data, resp.Header.Get("ssa-code"))
		// Explicit invalid-token error codes from Kugou login server.
		if parsed.ErrorCode == 20010 || parsed.ErrorCode == 20011 || parsed.ErrorCode == 20018 || parsed.ErrorCode == 20006 {
			return SMSLoginResult{}, true, fmt.Errorf("酷狗登录态已失效: %s", detail)
		}
		return SMSLoginResult{}, false, fmt.Errorf("酷狗自动续签返回异常: %s", detail)
	}
	var data map[string]any
	if len(parsed.Data) > 0 {
		dec := json.NewDecoder(bytes.NewReader(parsed.Data))
		dec.UseNumber()
		_ = dec.Decode(&data)
	}
	if data == nil {
		data = map[string]any{}
	}
	if secu, ok := data["secu_params"].(string); ok && strings.TrimSpace(secu) != "" {
		if plainBytes, dErr := kgAESDecryptHex(secu, tempKey); dErr == nil {
			sDec := json.NewDecoder(bytes.NewReader(plainBytes))
			sDec.UseNumber()
			var secMap map[string]any
			if sDec.Decode(&secMap) == nil {
				for k, v := range secMap {
					data[k] = v
				}
			} else if tokStr := strings.TrimSpace(string(plainBytes)); tokStr != "" {
				data["token"] = tokStr
			}
		}
	}
	newToken := strings.TrimSpace(fmt.Sprint(data["token"]))
	if newToken == "" || newToken == "<nil>" {
		newToken = token
	}
	newT1 := strings.TrimSpace(fmt.Sprint(data["t1"]))
	if newT1 == "" || newT1 == "<nil>" {
		newT1 = t1
	}
	nick := strings.TrimSpace(fmt.Sprint(data["nickname"]))
	if nick == "<nil>" {
		nick = ""
	}
	pic := strings.TrimSpace(fmt.Sprint(data["pic"]))
	if pic == "<nil>" {
		pic = ""
	}
	vipLevel := 0
	vipLabel := "酷狗已认证"
	if isLite {
		vipLabel = "酷狗概念版已认证"
	}
	if vt, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(data["vip_type"]))); err == nil && vt > 0 {
		vipLevel = vt
		vipLabel = "酷狗 VIP"
	}
	return SMSLoginResult{
		UserID:    userID,
		Token:     newToken,
		AppID:     useApp,
		T1:        newT1,
		DFID:      dfid,
		Dev:       dev,
		Nickname:  nick,
		AvatarURL: pic,
		VIPLevel:  vipLevel,
		VIPLabel:  vipLabel,
		MID:       mid,
	}, false, nil
}
