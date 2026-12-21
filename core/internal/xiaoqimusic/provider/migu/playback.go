package migu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
)

func mapQualityToMiguTone(quality string) string {
	switch domain.NormalizeQuality(quality) {
	case "master", "flac24bit":
		return "ZQ"
	case "flac":
		return "SQ"
	case "320k":
		return "HQ"
	default:
		return "PQ"
	}
}

func mapMiguToneToQuality(tone, fallback string) string {
	switch strings.ToUpper(strings.TrimSpace(tone)) {
	case "ZQ":
		return "flac24bit"
	case "SQ":
		return "flac"
	case "HQ":
		return "320k"
	case "PQ":
		return "128k"
	default:
		return domain.NormalizeQuality(fallback)
	}
}

func (c *Client) fetchContentID(ctx context.Context, copyrightID string) string {
	endpoint := fmt.Sprintf("%s/MIGUM2.0/v1.0/content/resourceinfo.do?copyrightId=%s&resourceType=2",
		c.cappBase(), url.QueryEscape(copyrightID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", "https://music.migu.cn/")
	resp, err := c.httpClient(4 * time.Second).Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var doc struct {
		Resource []struct {
			ContentID string `json:"contentId"`
		} `json:"resource"`
	}
	if json.Unmarshal(raw, &doc) == nil && len(doc.Resource) > 0 {
		return strings.TrimSpace(doc.Resource[0].ContentID)
	}
	return ""
}

// ResolvePlaybackWithAccount resolves a Migu Music stream URL via MIGUM2.0/strategy/listen-url/v2.4
// using an optional VIP pool account's pacmtoken / userId / Cookie.
func (c *Client) ResolvePlaybackWithAccount(
	ctx context.Context,
	track domain.Track,
	quality, userID, rawCookie, pacmToken string,
) (cand *provider.PlaybackCandidate, isTrial bool, authExpired bool, err error) {
	copyrightID := ""
	contentID := ""
	if track.Meta != nil {
		copyrightID = strings.TrimSpace(track.Meta["copyrightId"])
		contentID = strings.TrimSpace(track.Meta["contentId"])
	}
	if copyrightID == "" {
		copyrightID = firstNonEmpty(track.ID, track.Mid)
	}
	if copyrightID == "" {
		return nil, false, false, errors.New("缺少咪咕歌曲 copyrightId")
	}
	if contentID == "" {
		contentID = c.fetchContentID(ctx, copyrightID)
	}

	normQ := domain.NormalizeQuality(quality)
	tone := mapQualityToMiguTone(normQ)
	q := url.Values{
		"copyrightId":  {copyrightID},
		"resourceType": {"2"},
		"toneFlag":     {tone},
		"netType":      {"01"},
	}
	if contentID != "" {
		q.Set("contentId", contentID)
		q.Set("lowerQualityContentId", contentID)
	}

	endpoint := c.nfBase() + "/MIGUM2.0/strategy/listen-url/v2.4?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, false, err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Referer", "https://music.migu.cn/")
	req.Header.Set("channel", "0146921")
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(pacmToken) != "" {
		req.Header.Set("token", strings.TrimSpace(pacmToken))
	}
	if strings.TrimSpace(userID) != "" {
		req.Header.Set("userId", strings.TrimSpace(userID))
	}
	if strings.TrimSpace(rawCookie) != "" {
		req.Header.Set("Cookie", strings.TrimSpace(rawCookie))
	}

	resp, err := c.httpClient(6 * time.Second).Do(req)
	if err != nil {
		return nil, false, false, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var doc struct {
		Code string `json:"code"`
		Info string `json:"info"`
		Data struct {
			URL             string `json:"url"`
			FormatType      string `json:"formatType"`
			AudioFormatType string `json:"audioFormatType"`
			FreeListen      bool   `json:"freeListen"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, false, false, fmt.Errorf("解析咪咕播放地址失败: %w", err)
	}
	if doc.Code == "100001" || doc.Code == "000001" || doc.Code == "401" || strings.Contains(strings.ToLower(doc.Info), "token") || strings.Contains(doc.Info, "登录") {
		authExpired = true
	}
	playURL := strings.TrimSpace(doc.Data.URL)
	if strings.HasPrefix(playURL, "//") {
		playURL = "https:" + playURL
	}
	if strings.HasPrefix(playURL, "http://") || strings.HasPrefix(playURL, "https://") {
		resolvedQ := mapMiguToneToQuality(firstNonEmpty(doc.Data.AudioFormatType, doc.Data.FormatType), normQ)
		trial := doc.Data.FreeListen || strings.Contains(strings.ToLower(playURL), "trial")
		return &provider.PlaybackCandidate{
			ProviderName: "migu-pool",
			Source:       domain.SourceMG,
			Quality:      resolvedQ,
			URL:          playURL,
			Referer:      "https://music.migu.cn/",
		}, trial, false, nil
	}
	if strings.TrimSpace(doc.Info) != "" {
		return nil, false, authExpired, errors.New(doc.Info)
	}
	return nil, false, authExpired, errors.New("咪咕号池未返回可播地址")
}
