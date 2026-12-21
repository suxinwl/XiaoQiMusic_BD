package qqlogin

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var (
	// ErrCredentialExpired 表示 refresh_token 或授权已经明确失效。
	ErrCredentialExpired = errors.New("QQ 音乐登录授权已失效")
	// ErrDeviceLimit 表示账号可登录设备数量达到上限。
	ErrDeviceLimit = errors.New("QQ 音乐登录设备数量已达上限")
	// ErrRateLimited 表示 QQ 音乐登录操作过于频繁。
	ErrRateLimited = errors.New("QQ 音乐登录操作过于频繁")
	// ErrAccountRestricted 表示 QQ 音乐账号被限制或封禁。
	ErrAccountRestricted = errors.New("QQ 音乐账号已被限制")
)

// APIError 保留 QQ 音乐登录接口的原始业务码，并按稳定类别供调用方判断。
type APIError struct {
	Code int
}

// Error 实现 error 接口。
func (e *APIError) Error() string {
	if e == nil {
		return "QQ 音乐登录接口失败"
	}
	return fmt.Sprintf("QQ 音乐登录接口返回业务码 %d", e.Code)
}

// Unwrap 返回稳定的错误类别。
func (e *APIError) Unwrap() error {
	if e == nil {
		return nil
	}
	switch e.Code {
	case 1000, 104400, 104401:
		return ErrCredentialExpired
	case 20279:
		return ErrDeviceLimit
	case 104604:
		return ErrRateLimited
	case 20277, 20278, 20450:
		return ErrAccountRestricted
	default:
		return nil
	}
}

type loginCredentialEnvelope struct {
	Code int                  `json:"code"`
	Data loginCredentialData  `json:"data"`
	Req  *loginCredentialPart `json:"req"`
	Req0 *loginCredentialPart `json:"req_0"`
}

type loginCredentialPart struct {
	Code int                 `json:"code"`
	Data loginCredentialData `json:"data"`
}

type loginCredentialData struct {
	MusicID            any    `json:"musicid"`
	StrMusicID         any    `json:"str_musicid"`
	UIN                any    `json:"uin"`
	MusicKey           string `json:"musickey"`
	QQMusicKey         string `json:"qqmusic_key"`
	RefreshToken       string `json:"refresh_token"`
	AccessToken        string `json:"access_token"`
	OpenID             string `json:"openid"`
	UnionID            string `json:"unionid"`
	RefreshKey         string `json:"refresh_key"`
	LoginType          int    `json:"loginType"`
	MusickeyCreateTime int64  `json:"musickeyCreateTime"`
	KeyExpiresIn       int64  `json:"keyExpiresIn"`
	ExpiredAt          int64  `json:"expired_at"`
}

func parseLoginCredential(body []byte) (SessionCredential, error) {
	var envelope loginCredentialEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return SessionCredential{}, err
	}
	code := envelope.Code
	data := envelope.Data
	if envelope.Req != nil {
		code = envelope.Req.Code
		data = envelope.Req.Data
	} else if envelope.Req0 != nil {
		code = envelope.Req0.Code
		data = envelope.Req0.Data
	}
	if code != 0 {
		return SessionCredential{}, &APIError{Code: code}
	}
	credential := SessionCredential{
		UIN:                normalizeUIN(firstText(data.StrMusicID, data.MusicID, data.UIN)),
		MusicKey:           strings.TrimSpace(firstNonEmpty(data.MusicKey, data.QQMusicKey)),
		RefreshToken:       strings.TrimSpace(data.RefreshToken),
		AccessToken:        strings.TrimSpace(data.AccessToken),
		OpenID:             strings.TrimSpace(data.OpenID),
		UnionID:            strings.TrimSpace(data.UnionID),
		RefreshKey:         strings.TrimSpace(data.RefreshKey),
		LoginType:          data.LoginType,
		MusickeyCreateTime: data.MusickeyCreateTime,
		KeyExpiresIn:       data.KeyExpiresIn,
		ExpiredAt:          data.ExpiredAt,
	}
	return credential, nil
}

func firstText(values ...any) string {
	for _, value := range values {
		var text string
		switch typed := value.(type) {
		case float64:
			text = strconv.FormatInt(int64(typed), 10)
		case float32:
			text = strconv.FormatInt(int64(typed), 10)
		case json.Number:
			text = typed.String()
		case nil:
			text = ""
		default:
			text = fmt.Sprint(value)
		}
		text = strings.TrimSpace(text)
		if text != "" && text != "<nil>" && text != "0" {
			return text
		}
	}
	return ""
}

func numericID(value string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	return id, err == nil && id > 0
}
