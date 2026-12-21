package netease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// SendSMSCode requests an official NetEase Cloud Music SMS verification code.
// Note: Cloud server IPs may trigger NetEase YiDun risk control (code 460/405/8821);
// callers should surface a clear prompt advising QR login when risk control triggers.
func (c *Client) SendSMSCode(ctx context.Context, phone, countryCode string) error {
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return errors.New("请输入手机号")
	}
	ct := strings.TrimSpace(countryCode)
	if ct == "" {
		ct = "86"
	}
	cookies, err := c.normalizedCookies("")
	if err != nil {
		return err
	}
	res, err := c.doWeapi(ctx, "/api/sms/captcha/sent", map[string]any{
		"cellphone": phone,
		"ctcode":    ct,
	}, cookies)
	if err != nil {
		return err
	}
	if res.Code == http.StatusOK {
		return nil
	}
	if res.Code == 460 || res.Code == 405 || res.Code == 8821 || res.Code == 8810 {
		return fmt.Errorf("网易云短信接口触发易盾风控（code=%d），建议改用网易云 App 扫码登录或粘贴 Cookie", res.Code)
	}
	msg := strings.TrimSpace(res.Message)
	if msg == "" {
		msg = fmt.Sprintf("网易云发送短信验证码失败（code=%d）", res.Code)
	}
	return errors.New(msg)
}

// LoginBySMS authenticates a NetEase account using mobile number + SMS captcha code.
func (c *Client) LoginBySMS(ctx context.Context, phone, captcha, countryCode string) (AccountState, error) {
	phone = strings.TrimSpace(phone)
	captcha = strings.TrimSpace(captcha)
	if phone == "" || captcha == "" {
		return AccountState{}, errors.New("请输入手机号与短信验证码")
	}
	ct := strings.TrimSpace(countryCode)
	if ct == "" {
		ct = "86"
	}
	cookies, err := c.normalizedCookies("")
	if err != nil {
		return AccountState{}, err
	}
	res, err := c.doWeapi(ctx, "/api/login/cellphone", map[string]any{
		"phone":         phone,
		"countrycode":   ct,
		"captcha":       captcha,
		"rememberLogin": "true",
		"type":          "1",
	}, cookies)
	if err != nil {
		return AccountState{}, err
	}
	if res.Code != http.StatusOK {
		if res.Code == 460 || res.Code == 405 || res.Code == 8821 || res.Code == 8810 {
			return AccountState{}, fmt.Errorf("网易云短信登录触发安全风控（code=%d），请改用网易云 App 扫码登录", res.Code)
		}
		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = fmt.Sprintf("网易云短信登录失败（code=%d）", res.Code)
		}
		return AccountState{}, errors.New(msg)
	}
	if !strings.Contains(res.Cookie, "MUSIC_U=") {
		return AccountState{}, errors.New("网易云登录未返回有效 MUSIC_U 凭据，可能触发安全验证，请改用扫码登录")
	}
	var parsed struct {
		Account *struct {
			ID int64 `json:"id"`
		} `json:"account"`
		Profile *struct {
			UserID    int64  `json:"userId"`
			Nickname  string `json:"nickname"`
			AvatarURL string `json:"avatarUrl"`
		} `json:"profile"`
	}
	_ = json.Unmarshal(res.Raw, &parsed)
	uid := int64(0)
	nick := ""
	avatar := ""
	if parsed.Account != nil && parsed.Account.ID > 0 {
		uid = parsed.Account.ID
	}
	if parsed.Profile != nil {
		if uid == 0 && parsed.Profile.UserID > 0 {
			uid = parsed.Profile.UserID
		}
		nick = strings.TrimSpace(parsed.Profile.Nickname)
		avatar = strings.TrimSpace(parsed.Profile.AvatarURL)
	}
	if uid == 0 {
		if checked, chkErr := c.Check(ctx, res.Cookie, ""); chkErr == nil && checked.UID > 0 {
			return checked, nil
		}
		return AccountState{}, errors.New("网易云登录成功但未能获取账号 ID")
	}
	if nick == "" {
		nick = fmt.Sprintf("网易云用户 %d", uid)
	}
	return AccountState{
		UID:       uid,
		Nickname:  nick,
		AvatarURL: avatar,
		Cookie:    res.Cookie,
		ExpiresAt: res.ExpiresAt,
	}, nil
}
