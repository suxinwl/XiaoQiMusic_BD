package netease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	// ErrInvalidInvitationLink indicates the supplied string is not a recognized NetEase VIP invitation/envelope link.
	ErrInvalidInvitationLink = errors.New("无效的网易云黑胶分享/邀请链接")
	// ErrVIPShareUnavailable indicates the NetEase account currently has no shareable VIP envelope/code quota.
	ErrVIPShareUnavailable = errors.New("当前网易云 VIP 账号暂不可通过 Web 协议生成体验卡/红包（可能未达 V2~V7 分享等级、当月额度已用完或仅限 App 端黑胶邀请官生成）")

	urlExtractPattern = regexp.MustCompile(`https?://[A-Za-z0-9._~:/?#\[\]@!$&'()*+,;=%-]+`)
)

const (
	LinkKindInvitation = "wy_invitation"
	LinkKindEnvelope   = "wy_envelope"

	defaultInviteReferer  = "https://y.music.163.com/g/vip-invite-cashier/"
	defaultEnvelopeRef    = "https://music.163.com/prime/m/gift-portal"
	defaultInviteShareURL = "https://y.music.163.com/g/vip-invite-cashier/?token=%s"
)

// InvitationLink holds the normalized target extracted from a NetEase VIP invite/envelope URL or copy-text.
type InvitationLink struct {
	Kind     string // wy_invitation | wy_envelope
	Token    string
	Channel  string
	Referer  string
	ShareURL string
}

// ShareEnvelopeResult describes a VIP share card/envelope issued by an existing NetEase VIP account.
type ShareEnvelopeResult struct {
	Kind      string
	Token     string
	ShareURL  string
	Title     string
	Total     int
	Left      int
	ExpiresAt *time.Time
	Raw       json.RawMessage
}

// EnvelopeDetail summarizes remaining status for a NetEase VIP share envelope.
type EnvelopeDetail struct {
	Token     string
	Title     string
	Total     int
	Left      int
	Expired   bool
	ExpiresAt *time.Time
	Raw       json.RawMessage
}

func isAllowedNetEaseRedirectHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "163cn.tv" ||
		h == "music.163.com" ||
		h == "y.music.163.com" ||
		h == "interface.music.163.com" ||
		strings.HasSuffix(h, ".163.com") ||
		strings.HasSuffix(h, ".126.net")
}

// ExtractFirstURL extracts an embedded http(s) URL from pasted share copy-text if present.
func ExtractFirstURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if m := urlExtractPattern.FindString(raw); m != "" {
		return strings.TrimRight(m, ".,;!?)）】》」'")
	}
	return raw
}

// IsLikelyNetEaseLink reports whether raw text looks like a NetEase VIP invite/envelope link.
func IsLikelyNetEaseLink(raw string) bool {
	u := strings.ToLower(ExtractFirstURL(raw))
	return strings.Contains(u, "163cn.tv/") ||
		strings.Contains(u, "music.163.com/") ||
		strings.Contains(u, "vip-invite-cashier") ||
		strings.Contains(u, "vipenvelope")
}

// ParseInvitationLink parses a NetEase Black Vinyl VIP invitation URL (including 163cn.tv short links)
// or envelope share URL into a canonical InvitationLink.
func ParseInvitationLink(ctx context.Context, httpClient *http.Client, raw string) (InvitationLink, error) {
	candidate := ExtractFirstURL(raw)
	if candidate == "" {
		return InvitationLink{}, ErrInvalidInvitationLink
	}

	if strings.Contains(candidate, "://") {
		parsed, err := url.Parse(candidate)
		if err != nil || parsed.Host == "" {
			return InvitationLink{}, fmt.Errorf("%w: %v", ErrInvalidInvitationLink, err)
		}
		if !strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https") {
			return InvitationLink{}, ErrInvalidInvitationLink
		}
		// Resolve 163cn.tv short links safely with strict host allowlist.
		if strings.EqualFold(parsed.Hostname(), "163cn.tv") {
			resolved, rErr := resolveShortNetEaseURL(ctx, httpClient, candidate)
			if rErr != nil {
				return InvitationLink{}, fmt.Errorf("%w: 解析 163cn.tv 短链失败: %v", ErrInvalidInvitationLink, rErr)
			}
			parsed, err = url.Parse(resolved)
			if err != nil || parsed.Host == "" {
				return InvitationLink{}, ErrInvalidInvitationLink
			}
			candidate = resolved
		}

		q := parsed.Query()
		token := firstNonEmpty(
			q.Get("token"),
			q.Get("inviteToken"),
			q.Get("envelopeToken"),
			q.Get("p"),
		)
		// Also inspect hash fragment query if SPA put params after #.
		if token == "" && strings.Contains(parsed.Fragment, "?") {
			if fragQ, qErr := url.ParseQuery(strings.SplitN(parsed.Fragment, "?", 2)[1]); qErr == nil {
				token = firstNonEmpty(fragQ.Get("token"), fragQ.Get("inviteToken"), fragQ.Get("envelopeToken"), fragQ.Get("p"))
			}
		}
		if token == "" {
			return InvitationLink{}, fmt.Errorf("%w: 链接中缺少 token 参数", ErrInvalidInvitationLink)
		}
		if len(token) > 128 {
			return InvitationLink{}, fmt.Errorf("%w: token 长度超限", ErrInvalidInvitationLink)
		}
		kind := LinkKindInvitation
		if strings.Contains(strings.ToLower(parsed.Path), "envelope") || strings.Contains(strings.ToLower(candidate), "vipenvelope") {
			kind = LinkKindEnvelope
		}
		channel := firstNonEmpty(q.Get("extChannel"), q.Get("refer"), "invite-cashier")
		return InvitationLink{
			Kind:     kind,
			Token:    token,
			Channel:  channel,
			Referer:  candidate,
			ShareURL: candidate,
		}, nil
	}

	// Bare token (caller explicitly chose NetEase source).
	if strings.ContainsAny(candidate, " \t\r\n/?#&") || len(candidate) < 8 || len(candidate) > 128 {
		return InvitationLink{}, ErrInvalidInvitationLink
	}
	shareURL := fmt.Sprintf(defaultInviteShareURL, url.QueryEscape(candidate))
	return InvitationLink{
		Kind:     LinkKindInvitation,
		Token:    candidate,
		Channel:  "invite-cashier",
		Referer:  shareURL,
		ShareURL: shareURL,
	}, nil
}

func resolveShortNetEaseURL(ctx context.Context, baseClient *http.Client, shortURL string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	client := &http.Client{Timeout: 10 * time.Second}
	if baseClient != nil {
		cp := *baseClient
		cp.Timeout = 10 * time.Second
		client = &cp
	}
	finalURL := shortURL
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return http.ErrUseLastResponse
		}
		if !isAllowedNetEaseRedirectHost(req.URL.Hostname()) {
			return errors.New("disallowed redirect host")
		}
		finalURL = req.URL.String()
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, shortURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if loc := strings.TrimSpace(resp.Header.Get("Location")); loc != "" {
		if parsed, pErr := url.Parse(loc); pErr == nil && isAllowedNetEaseRedirectHost(parsed.Hostname()) {
			return loc, nil
		}
	}
	if resp.Request != nil && resp.Request.URL != nil {
		return resp.Request.URL.String(), nil
	}
	return finalURL, nil
}

// CreateVIPEnvelope attempts to generate/retrieve a shareable NetEase Black Vinyl VIP envelope/code
// using verified official H5 endpoints (/api/vipactivity/vipenvelope/token and fallback /api/vipactivity/market/vip/codes/get).
func (c *Client) CreateVIPEnvelope(ctx context.Context, cookie string) (ShareEnvelopeResult, error) {
	cookies, err := c.normalizedCookies(cookie)
	if err != nil {
		return ShareEnvelopeResult{}, err
	}
	if strings.TrimSpace(cookies["MUSIC_U"]) == "" {
		return ShareEnvelopeResult{}, ErrUnauthorized
	}

	// Primary: /api/vipactivity/vipenvelope/token (redpacket.token)
	res, err := c.doAppRequest(ctx, http.MethodGet, "/api/vipactivity/vipenvelope/token", nil, nil, cookies, defaultEnvelopeRef)
	if err != nil {
		return ShareEnvelopeResult{}, err
	}
	if isUnauthorizedCode(res.Code) {
		return ShareEnvelopeResult{}, ErrUnauthorized
	}
	if res.Code == 12208 {
		return ShareEnvelopeResult{}, &InvitationAPIError{Method: "vipenvelope/token", Code: res.Code, Message: res.Message, Err: ErrInvitationRisk}
	}
	if res.Code == 200 {
		if parsed, ok := parseNetEaseSharePayload(res.Raw, LinkKindEnvelope); ok {
			return parsed, nil
		}
	}

	// Fallback: check /api/vipactivity/market/vip/remain & /api/vipactivity/market/vip/codes/get
	remRes, remErr := c.doAppRequest(ctx, http.MethodGet, "/api/vipactivity/market/vip/remain", nil, nil, cookies, defaultEnvelopeRef)
	if remErr == nil && remRes.Code == 200 {
		codeRes, codeErr := c.doAppRequest(ctx, http.MethodGet, "/api/vipactivity/market/vip/codes/get", nil, nil, cookies, defaultEnvelopeRef)
		if codeErr == nil && codeRes.Code == 200 {
			if parsed, ok := parseNetEaseSharePayload(codeRes.Raw, LinkKindInvitation); ok {
				return parsed, nil
			}
		}
	}

	msg := strings.TrimSpace(res.Message)
	if msg == "" {
		msg = fmt.Sprintf("code=%d", res.Code)
	}
	return ShareEnvelopeResult{}, &InvitationAPIError{
		Method:  "vipenvelope/token",
		Code:    res.Code,
		Message: msg,
		Err:     ErrVIPShareUnavailable,
	}
}

func parseNetEaseSharePayload(raw []byte, kind string) (ShareEnvelopeResult, bool) {
	var body struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || len(body.Data) == 0 {
		return ShareEnvelopeResult{}, false
	}
	// data may be a bare string token or a JSON object.
	var directToken string
	if json.Unmarshal(body.Data, &directToken) == nil && strings.TrimSpace(directToken) != "" {
		tok := strings.TrimSpace(directToken)
		return ShareEnvelopeResult{
			Kind:     kind,
			Token:    tok,
			ShareURL: buildNetEaseShareURL(tok, kind),
			Title:    "网易云黑胶 VIP 分享体验卡",
			Total:    1,
			Left:     1,
			Raw:      cloneRaw(raw),
		}, true
	}

	var obj struct {
		Token       string `json:"token"`
		Code        string `json:"code"`
		EnvelopeID  string `json:"envelopeId"`
		ShareURL    string `json:"shareUrl"`
		URL         string `json:"url"`
		Title       string `json:"title"`
		Total       int    `json:"total"`
		TotalCount  int    `json:"totalCount"`
		Remain      int    `json:"remain"`
		RemainCount int    `json:"remainCount"`
		Left        int    `json:"left"`
		ExpireTime  number `json:"expireTime"`
		Codes       []struct {
			Code  string `json:"code"`
			Token string `json:"token"`
		} `json:"codes"`
	}
	if err := json.Unmarshal(body.Data, &obj); err != nil {
		return ShareEnvelopeResult{}, false
	}
	tok := firstNonEmpty(obj.Token, obj.EnvelopeID, obj.Code)
	if tok == "" && len(obj.Codes) > 0 {
		tok = firstNonEmpty(obj.Codes[0].Token, obj.Codes[0].Code)
	}
	if tok == "" {
		return ShareEnvelopeResult{}, false
	}
	shareURL := firstNonEmpty(obj.ShareURL, obj.URL, buildNetEaseShareURL(tok, kind))
	total := obj.Total
	if total <= 0 {
		total = obj.TotalCount
	}
	left := obj.Left
	if left <= 0 {
		left = obj.Remain
	}
	if left <= 0 {
		left = obj.RemainCount
	}
	if left <= 0 && total > 0 {
		left = total
	}
	if total <= 0 && left > 0 {
		total = left
	}
	if left <= 0 {
		left = -1
	}
	title := strings.TrimSpace(obj.Title)
	if title == "" {
		title = "网易云黑胶 VIP 分享体验卡"
	}
	var exp *time.Time
	if ms := obj.ExpireTime.Int64(); ms > 0 {
		if ms < 1e12 {
			ms *= 1000
		}
		t := time.UnixMilli(ms).UTC()
		exp = &t
	}
	return ShareEnvelopeResult{
		Kind:      kind,
		Token:     tok,
		ShareURL:  shareURL,
		Title:     title,
		Total:     total,
		Left:      left,
		ExpiresAt: exp,
		Raw:       cloneRaw(raw),
	}, true
}

func buildNetEaseShareURL(token, kind string) string {
	token = strings.TrimSpace(token)
	if kind == LinkKindEnvelope {
		return "https://music.163.com/prime/m/gift-receive?token=" + url.QueryEscape(token)
	}
	return fmt.Sprintf(defaultInviteShareURL, url.QueryEscape(token))
}

// QueryVIPEnvelope inspects remaining quota and expiry for a NetEase VIP share envelope.
func (c *Client) QueryVIPEnvelope(ctx context.Context, cookie, token string) (EnvelopeDetail, error) {
	cookies, err := c.normalizedCookies(cookie)
	if err != nil {
		return EnvelopeDetail{}, err
	}
	if strings.TrimSpace(cookies["MUSIC_U"]) == "" {
		return EnvelopeDetail{}, ErrUnauthorized
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return EnvelopeDetail{}, ErrInvitationExpired
	}
	q := url.Values{"token": []string{token}}
	res, err := c.doAppRequest(ctx, http.MethodGet, "/api/vipactivity/vipenvelope/query", q, nil, cookies, defaultEnvelopeRef)
	if err != nil {
		return EnvelopeDetail{}, err
	}
	if res.Code == 12208 {
		return EnvelopeDetail{}, &InvitationAPIError{Method: "vipenvelope/query", Code: res.Code, Message: res.Message, Err: ErrInvitationRisk}
	}
	if res.Code != 200 {
		if isUnauthorizedCode(res.Code) {
			return EnvelopeDetail{}, ErrUnauthorized
		}
		var cls error
		if res.Code == 404 || res.Code == 410 {
			cls = ErrInvitationExpired
		}
		return EnvelopeDetail{}, &InvitationAPIError{Method: "vipenvelope/query", Code: res.Code, Message: res.Message, Err: cls}
	}
	var payload struct {
		Data struct {
			Title       string `json:"title"`
			Total       int    `json:"total"`
			TotalCount  int    `json:"totalCount"`
			Remain      int    `json:"remain"`
			RemainCount int    `json:"remainCount"`
			Left        int    `json:"left"`
			Expired     bool   `json:"expired"`
			ExpireTime  number `json:"expireTime"`
		} `json:"data"`
	}
	_ = json.Unmarshal(res.Raw, &payload)
	total := payload.Data.Total
	if total <= 0 {
		total = payload.Data.TotalCount
	}
	left := payload.Data.Left
	if left <= 0 {
		left = payload.Data.Remain
	}
	if left <= 0 {
		left = payload.Data.RemainCount
	}
	detail := EnvelopeDetail{
		Token:   token,
		Title:   strings.TrimSpace(payload.Data.Title),
		Total:   total,
		Left:    left,
		Expired: payload.Data.Expired,
		Raw:     cloneRaw(res.Raw),
	}
	if ms := payload.Data.ExpireTime.Int64(); ms > 0 {
		if ms < 1e12 {
			ms *= 1000
		}
		t := time.UnixMilli(ms).UTC()
		detail.ExpiresAt = &t
		if c.now().UTC().After(t) {
			detail.Expired = true
		}
	}
	return detail, nil
}

// ReceiveVIPEnvelope claims a NetEase VIP share envelope using the supplied account cookie.
func (c *Client) ReceiveVIPEnvelope(ctx context.Context, cookie, token string) (InvitationAcceptResult, error) {
	cookies, err := c.normalizedCookies(cookie)
	if err != nil {
		return InvitationAcceptResult{}, err
	}
	if strings.TrimSpace(cookies["MUSIC_U"]) == "" {
		return InvitationAcceptResult{}, ErrUnauthorized
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return InvitationAcceptResult{}, ErrInvitationExpired
	}
	q := url.Values{"token": []string{token}}
	res, err := c.doAppRequest(ctx, http.MethodGet, "/api/vipactivity/vipenvelope/receive", q, nil, cookies, defaultEnvelopeRef)
	if err != nil {
		return InvitationAcceptResult{}, err
	}
	out := InvitationAcceptResult{Code: res.Code, Message: res.Message, Data: cloneRaw(res.Raw)}
	switch res.Code {
	case 200, 201:
		return out, nil
	case 12208:
		return out, &InvitationAPIError{Method: "vipenvelope/receive", Code: res.Code, Message: res.Message, Err: ErrInvitationRisk}
	}
	if isUnauthorizedCode(res.Code) {
		return out, ErrUnauthorized
	}
	var cls error
	if res.Code == 404 || res.Code == 410 {
		cls = ErrInvitationExpired
	}
	return out, &InvitationAPIError{Method: "vipenvelope/receive", Code: res.Code, Message: res.Message, Err: cls}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
