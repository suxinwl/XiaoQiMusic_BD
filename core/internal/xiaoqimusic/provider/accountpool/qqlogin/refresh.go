package qqlogin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RefreshQQCredential 使用 refresh_token 换发新的 musickey。该请求不依赖旧 key，
// 即使当前 qm_keyst 已过期，只要 60 天授权仍然有效即可恢复。
func (s *Service) RefreshQQCredential(ctx context.Context, input SessionCredential) (SessionCredential, error) {
	openID := strings.TrimSpace(input.OpenID)
	refreshToken := strings.TrimSpace(input.RefreshToken)
	if openID == "" || refreshToken == "" {
		return SessionCredential{}, errors.New("QQ 音乐续期缺少 openid 或 refresh_token")
	}
	uin := normalizeUIN(input.UIN)
	param := map[string]any{
		"openid":        openID,
		"refresh_token": refreshToken,
		"loginMode":     2,
	}
	if id, ok := numericID(uin); ok {
		param["musicid"] = id
		param["str_musicid"] = uin
	}
	if accessToken := strings.TrimSpace(input.AccessToken); accessToken != "" {
		param["access_token"] = accessToken
	}
	if refreshKey := strings.TrimSpace(input.RefreshKey); refreshKey != "" {
		param["refresh_key"] = refreshKey
	}
	comm := map[string]any{
		"ct":           11,
		"cv":           20090008,
		"v":            20090008,
		"chid":         "10003505",
		"tmeAppID":     "qqmusic",
		"tmeLoginType": 2,
		"guid":         stableQQGUID(uin, openID),
	}
	if id, ok := numericID(uin); ok {
		comm["qq"] = strconv.FormatInt(id, 10)
	}
	if key := strings.TrimSpace(input.MusicKey); key != "" {
		comm["authst"] = key
	}
	payload := map[string]any{
		"comm": comm,
		"req_0": map[string]any{
			"module": "music.login.LoginServer",
			"method": "Login",
			"param":  param,
		},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return SessionCredential{}, fmt.Errorf("编码 QQ 音乐续期请求: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoints.musicLogin, strings.NewReader(string(encoded)))
	if err != nil {
		return SessionCredential{}, fmt.Errorf("创建 QQ 音乐续期请求: %w", err)
	}
	setQQMusicAndroidHeaders(request)
	request.Header.Set("Content-Type", "application/json;charset=utf-8")
	request.Header.Set("Cookie", refreshCookieHeader(input, uin))
	response, err := s.httpClient.Do(request)
	if err != nil {
		return SessionCredential{}, fmt.Errorf("请求 QQ 音乐续期服务: %w", err)
	}
	defer response.Body.Close()
	body, err := readLimited(response.Body)
	if err != nil {
		return SessionCredential{}, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return SessionCredential{}, fmt.Errorf("QQ 音乐续期服务返回 HTTP %d", response.StatusCode)
	}
	credential, err := parseLoginCredential(body)
	if err != nil {
		return SessionCredential{}, fmt.Errorf("解析 QQ 音乐续期响应: %w", err)
	}
	if credential.MusicKey == "" {
		return SessionCredential{}, errors.New("QQ 音乐续期响应缺少 musickey")
	}
	if credential.UIN == "" {
		credential.UIN = uin
	}
	if credential.RefreshToken == "" {
		credential.RefreshToken = refreshToken
	}
	if credential.AccessToken == "" {
		credential.AccessToken = input.AccessToken
	}
	if credential.OpenID == "" {
		credential.OpenID = openID
	}
	if credential.UnionID == "" {
		credential.UnionID = input.UnionID
	}
	if credential.RefreshKey == "" {
		credential.RefreshKey = input.RefreshKey
	}
	if credential.LoginType == 0 {
		credential.LoginType = input.LoginType
	}
	if credential.LoginType == 0 {
		credential.LoginType = 2
	}
	if credential.MusickeyCreateTime == 0 {
		credential.MusickeyCreateTime = s.now().UTC().Unix()
	}
	if credential.KeyExpiresIn <= 0 {
		credential.KeyExpiresIn = int64((72 * time.Hour) / time.Second)
	}
	if credential.ExpiredAt == 0 {
		credential.ExpiredAt = input.ExpiredAt
	}
	return credential, nil
}

func setQQMusicAndroidHeaders(request *http.Request) {
	request.Header.Set("User-Agent", "QQMusic 20090008(android 14)")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Origin", "https://y.qq.com")
	request.Header.Set("Referer", "https://y.qq.com/")
}

func refreshCookieHeader(input SessionCredential, uin string) string {
	parts := make([]string, 0, 12)
	if uin != "" {
		parts = append(parts, "uin="+uin, "qqmusic_uin="+uin)
	}
	if openID := strings.TrimSpace(input.OpenID); openID != "" {
		parts = append(parts, "openid="+openID)
	}
	if musicKey := strings.TrimSpace(input.MusicKey); musicKey != "" {
		parts = append(parts, "qm_keyst="+musicKey, "qqmusic_key="+musicKey)
	}
	if refreshToken := strings.TrimSpace(input.RefreshToken); refreshToken != "" {
		parts = append(parts, "refresh_token="+refreshToken)
	}
	if accessToken := strings.TrimSpace(input.AccessToken); accessToken != "" {
		parts = append(parts, "access_token="+accessToken)
	}
	if unionID := strings.TrimSpace(input.UnionID); unionID != "" {
		parts = append(parts, "unionid="+unionID)
	}
	if refreshKey := strings.TrimSpace(input.RefreshKey); refreshKey != "" {
		parts = append(parts, "refresh_key="+refreshKey)
	}
	if input.ExpiredAt > 0 {
		parts = append(parts, "expired_at="+strconv.FormatInt(input.ExpiredAt, 10))
	}
	parts = append(parts, "tmeLoginType=2")
	return strings.Join(parts, "; ")
}

func stableQQGUID(uin, openID string) string {
	sum := sha256.Sum256([]byte("xiaoqi-music:" + uin + ":" + openID))
	value := sum[:]
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	return strings.ToUpper(fmt.Sprintf(
		"%x-%x-%x-%x-%x",
		value[0:4], value[4:6], value[6:8], value[8:10], value[10:16],
	))
}
