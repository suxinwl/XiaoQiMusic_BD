package kuwo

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

func (c *Client) nmobiBase() string {
	if strings.TrimSpace(c.nmobiBaseURL) != "" {
		return strings.TrimRight(c.nmobiBaseURL, "/")
	}
	if strings.TrimSpace(c.antiBaseURL) != "" {
		return strings.TrimRight(c.antiBaseURL, "/")
	}
	return "https://nmobi.kuwo.cn"
}

func mapQualityToKuwoBR(quality string) string {
	switch domain.NormalizeQuality(quality) {
	case "master", "flac24bit", "flac":
		return "2000kflac"
	case "320k":
		return "320kmp3"
	default:
		return "128kmp3"
	}
}

func buildKuwoPlaybackCookie(userID, webSID, kwToken, rawCookie string) (cookieHeader, csrf string) {
	parts := make([]string, 0, 6)
	seen := map[string]bool{}
	add := func(k, v string) {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || v == "" {
			return
		}
		kl := strings.ToLower(k)
		if seen[kl] {
			return
		}
		seen[kl] = true
		parts = append(parts, k+"="+v)
	}
	if strings.TrimSpace(rawCookie) != "" {
		for _, seg := range strings.Split(rawCookie, ";") {
			kv := strings.SplitN(strings.TrimSpace(seg), "=", 2)
			if len(kv) == 2 {
				k := strings.TrimSpace(kv[0])
				v := strings.TrimSpace(kv[1])
				add(k, v)
				if strings.EqualFold(k, "kw_token") && csrf == "" {
					csrf = v
				}
			}
		}
	}
	if strings.TrimSpace(userID) != "" {
		add("userid", userID)
	}
	if strings.TrimSpace(webSID) != "" {
		add("websid", webSID)
		add("sid", webSID)
	}
	if strings.TrimSpace(kwToken) != "" {
		add("kw_token", kwToken)
		if csrf == "" {
			csrf = strings.TrimSpace(kwToken)
		}
	}
	return strings.Join(parts, "; "), csrf
}

// ResolvePlaybackWithAccount resolves a Kuwo track playback URL using an optional VIP pool account.
// It tries Kuwo's official authenticated playUrl endpoint first when credentials are provided,
// then falls back to antiserver convert_url3.
func (c *Client) ResolvePlaybackWithAccount(
	ctx context.Context,
	track domain.Track,
	quality, userID, webSID, kwToken, rawCookie string,
) (cand *provider.PlaybackCandidate, isTrial bool, authExpired bool, err error) {
	rid := strings.TrimSpace(track.Mid)
	if rid == "" {
		rid = strings.TrimSpace(track.ID)
	}
	rid = strings.TrimPrefix(rid, "MUSIC_")
	if rid == "" {
		return nil, false, false, errors.New("缺少酷我歌曲 rid")
	}
	normQ := domain.NormalizeQuality(quality)
	br := mapQualityToKuwoBR(normQ)
	cookieHdr, csrf := buildKuwoPlaybackCookie(userID, webSID, kwToken, rawCookie)

	// 1. Authenticated official web playUrl endpoint (honors VIP userid + websid + kw_token).
	if cookieHdr != "" {
		endpoint := fmt.Sprintf("%s/api/v1/www/music/playUrl?mid=%s&type=music&httpsStatus=1&br=%s",
			c.wwwBase(), url.QueryEscape(rid), url.QueryEscape(br))
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if reqErr == nil {
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
			req.Header.Set("Referer", "https://www.kuwo.cn/play_detail/"+url.PathEscape(rid))
			req.Header.Set("Accept", "application/json")
			req.Header.Set("Cookie", cookieHdr)
			if csrf != "" {
				req.Header.Set("csrf", csrf)
			}
			if resp, doErr := c.httpClient(6 * time.Second).Do(req); doErr == nil {
				raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
				resp.Body.Close()
				var doc struct {
					Code int    `json:"code"`
					Msg  string `json:"msg"`
					Data struct {
						URL string `json:"url"`
					} `json:"data"`
				}
				if json.Unmarshal(raw, &doc) == nil {
					if doc.Code == 401 || doc.Code == 403 || strings.Contains(doc.Msg, "登录") {
						authExpired = true
					}
					if u := strings.TrimSpace(doc.Data.URL); (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) && !isKuwoNoticeAudio(u) {
						trial := isLikelyKuwoTrial(u)
						return &provider.PlaybackCandidate{
							ProviderName: "kuwo-pool",
							Source:       domain.SourceKW,
							Quality:      normQ,
							URL:          u,
							Referer:      "https://www.kuwo.cn/",
						}, trial, false, nil
					}
				}
			}
		}
	}

	// 2. Fallback: Kuwo nmobi convert_url_with_sign endpoint.
	// Note: Kuwo deprecated antiserver.kuwo.cn/anti.s?type=convert_url3 into a fixed 181 KB voice
	// warning stub (588957081.mp3: "当前歌曲仅在酷我音乐手机端最新版播放…"), whereas nmobi returns
	// genuine full-length 128k/320k/2000kflac audio streams.
	fallbackURL := fmt.Sprintf(
		"%s/mobi.s?f=web&user=0&source=kwplayerhd_ar_4.3.0.8_tianbao_T1A_qirui.apk&type=convert_url_with_sign&rid=%s&br=%s",
		c.nmobiBase(), url.QueryEscape(rid), url.QueryEscape(br),
	)
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, fallbackURL, nil)
	if reqErr != nil {
		return nil, false, authExpired, reqErr
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Referer", "https://www.kuwo.cn/")
	if cookieHdr != "" {
		req.Header.Set("Cookie", cookieHdr)
	}
	resp, doErr := c.httpClient(6 * time.Second).Do(req)
	if doErr != nil {
		return nil, false, authExpired, doErr
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var doc struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		URL  string `json:"url"`
		Data struct {
			URL      string `json:"url"`
			Duration int    `json:"duration"`
			Format   string `json:"format"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, false, authExpired, fmt.Errorf("解析酷我播放地址失败: %w", err)
	}
	u := strings.TrimSpace(doc.Data.URL)
	if u == "" {
		u = strings.TrimSpace(doc.URL)
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		if isKuwoNoticeAudio(u) {
			return nil, false, authExpired, errors.New("酷我上游返回客户端限制语音提示占位音频")
		}
		trial := isLikelyKuwoTrial(u)
		return &provider.PlaybackCandidate{
			ProviderName: "kuwo-pool",
			Source:       domain.SourceKW,
			Quality:      normQ,
			URL:          u,
			Referer:      "https://www.kuwo.cn/",
		}, trial, false, nil
	}
	if strings.TrimSpace(doc.Msg) != "" {
		return nil, false, authExpired, errors.New(doc.Msg)
	}
	return nil, false, authExpired, errors.New("酷我号池未返回可播地址")
}

// isKuwoNoticeAudio detects Kuwo's fixed spoken notice MP3 (181,521 bytes: "当前歌曲仅在酷我音乐手机端最新版播放…")
// returned by deprecated endpoints such as antiserver convert_url3.
func isKuwoNoticeAudio(u string) bool {
	lower := strings.ToLower(strings.TrimSpace(u))
	return strings.Contains(lower, "/588957081.mp3") ||
		strings.Contains(lower, "/nf/resource/n1/69/32/588957081")
}

func isLikelyKuwoTrial(u string) bool {
	lower := strings.ToLower(u)
	return strings.Contains(lower, "trial") || strings.Contains(lower, "-ts/") || strings.Contains(lower, "freetrial")
}
