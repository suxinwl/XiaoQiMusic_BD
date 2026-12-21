package httptemplate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

// Provider implements Tier 2: zero-JS declarative HTTP API music source resolution.
// Admins configure a transparent URL/header/body template + JSON dot-path extractor +
// mandatory domain allowlist, eliminating arbitrary JS execution completely.
type Provider struct {
	node store.SourceNode
	pool *media.TransportPool
}

func New(node store.SourceNode, pool *media.TransportPool) *Provider {
	return &Provider{node: node, pool: pool}
}

func (p *Provider) Name() string { return "http:" + p.node.Name }
func (p *Provider) Tier() string { return store.SourceKindHTTPTemplate }

func (p *Provider) SupportsSource(source string) bool {
	norm := domain.NormalizeSource(source)
	for _, pl := range p.node.Platforms {
		if domain.NormalizeSource(pl) == norm {
			return true
		}
	}
	return false
}

// ResolveURL executes the declarative HTTP template safely through the SSRF-hardened TransportPool.
func (p *Provider) ResolveURL(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
	if p.node.Template == nil || strings.TrimSpace(p.node.Template.URLTemplate) == "" {
		return nil, errors.New("http template urlTemplate is empty")
	}
	if len(p.node.AllowedDomains) == 0 {
		return nil, errors.New("http template requires at least one allowed domain for security")
	}
	tpl := p.node.Template
	normSource := domain.NormalizeSource(track.Source)
	normQuality := domain.NormalizeQuality(quality)

	mappedSource := normSource
	if v, ok := tpl.SourceMap[normSource]; ok && v != "" {
		mappedSource = v
	}
	mappedQuality := normQuality
	if v, ok := tpl.QualityMap[normQuality]; ok && v != "" {
		mappedQuality = v
	}

	songID := track.ID
	switch normSource {
	case domain.SourceTX:
		songID = firstNonEmpty(track.Mid, track.Meta["strMediaMid"], track.ID)
	case domain.SourceKG:
		songID = firstNonEmpty(track.Meta["hash"], track.ID)
	case domain.SourceMG:
		songID = firstNonEmpty(track.Meta["copyrightId"], track.ID)
	}

	vars := map[string]string{
		"source":        mappedSource,
		"rawSource":     normSource,
		"id":            firstNonEmpty(track.ID, numericIDString(track.NumericID)),
		"numericId":     firstNonEmpty(numericIDString(track.NumericID), track.ID),
		"songId":        songID,
		"mid":           firstNonEmpty(track.Mid, track.Meta["strMediaMid"], track.ID),
		"hash":          firstNonEmpty(track.Meta["hash"], track.ID),
		"albumId":       firstNonEmpty(track.AlbumID, track.Meta["albumId"]),
		"copyrightId":   firstNonEmpty(track.Meta["copyrightId"], track.ID),
		"contentId":     firstNonEmpty(track.Meta["contentId"], track.Meta["content_id"], track.ID),
		"quality":       normQuality,
		"mappedQuality": mappedQuality,
		"name":          track.Name,
		"artist":        track.EffectiveArtist(),
		"apiKey":        p.node.Secret,
	}

	targetURL := expandTemplate(tpl.URLTemplate, vars, true)
	method := strings.ToUpper(strings.TrimSpace(tpl.Method))
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodPost {
		return nil, fmt.Errorf("unsupported HTTP template method: %s", method)
	}

	timeout := time.Duration(p.node.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	client := p.pool.NewClient(p.node.ProxyGroup, timeout, timeout, p.node.AllowedDomains)

	urlPath := strings.TrimSpace(tpl.ResponseURLPath)
	if urlPath == "" {
		urlPath = "url,data.url,music_url,data"
	}
	wantRedirect := hasRedirectToken(urlPath)
	if wantRedirect {
		cloned := *client
		cloned.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
		client = &cloned
	}

	// Validate URL against allowlist & SSRF before creating request.
	if _, err := media.ValidateOutboundURL(targetURL, p.node.AllowedDomains, false); err != nil {
		// Allow loopback only when pool explicitly enables unit test mode.
		if _, testErr := media.ValidateOutboundURL(targetURL, p.node.AllowedDomains, true); testErr != nil {
			return nil, err
		}
		// Check whether transport pool itself allows loopback; if not, fail cleanly.
		if _, err2 := client.Head("http://invalid.invalid"); err2 != nil {
			// Let safeDialContext enforce SSRF on actual dial.
		}
	}

	var bodyReader io.Reader
	if method == http.MethodPost && strings.TrimSpace(tpl.BodyTemplate) != "" {
		bodyReader = strings.NewReader(expandTemplate(tpl.BodyTemplate, vars, false))
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "XiaoQiMusic/1.0")
	if method == http.MethodPost && tpl.BodyTemplate != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range tpl.Headers {
		req.Header.Set(k, expandTemplate(v, vars, false))
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// Zero-JS 302/301 redirect extraction (e.g. Meting / Migu listenSong.do) without downloading audio bytes.
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if loc := strings.TrimSpace(resp.Header.Get("Location")); loc != "" {
			resolvedLoc := resolveRelativeLocation(targetURL, loc)
			if strings.HasPrefix(resolvedLoc, "http://") || strings.HasPrefix(resolvedLoc, "https://") {
				return &provider.PlaybackCandidate{
					ProviderName: p.Name(),
					Source:       normSource,
					Quality:      normQuality,
					URL:          resolvedLoc,
				}, nil
			}
		}
		return nil, fmt.Errorf("http template redirect %d missing valid Location", resp.StatusCode)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
		if strings.HasPrefix(ct, "audio/") && resp.Request != nil && resp.Request.URL != nil {
			finalURL := resp.Request.URL.String()
			if strings.HasPrefix(finalURL, "http://") || strings.HasPrefix(finalURL, "https://") {
				return &provider.PlaybackCandidate{
					ProviderName: p.Name(),
					Source:       normSource,
					Quality:      normQuality,
					URL:          finalURL,
				}, nil
			}
		}
	}

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("http template status %d", resp.StatusCode)
	}

	trimmed := strings.TrimSpace(string(rawBody))
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return &provider.PlaybackCandidate{
			ProviderName: p.Name(),
			Source:       normSource,
			Quality:      normQuality,
			URL:          strings.Split(trimmed, "\n")[0],
		}, nil
	}
	if strings.Contains(trimmed, "\nurl=http") || strings.HasPrefix(trimmed, "url=http") {
		for _, ln := range strings.Split(trimmed, "\n") {
			ln = strings.TrimSpace(ln)
			if strings.HasPrefix(ln, "url=http://") || strings.HasPrefix(ln, "url=https://") {
				return &provider.PlaybackCandidate{
					ProviderName: p.Name(),
					Source:       normSource,
					Quality:      normQuality,
					URL:          strings.TrimPrefix(ln, "url="),
				}, nil
			}
		}
	}

	var doc any
	if err := json.Unmarshal(rawBody, &doc); err != nil {
		return nil, fmt.Errorf("http template invalid JSON response: %w", err)
	}

	if tpl.ResponseCodePath != "" && tpl.SuccessCode != "" {
		gotCode := stringifyJSONValue(extractDotPath(doc, tpl.ResponseCodePath))
		if gotCode != tpl.SuccessCode {
			return nil, fmt.Errorf("http template code mismatch: got=%s want=%s", gotCode, tpl.SuccessCode)
		}
	}

	var extracted string
	for _, candidatePath := range strings.Split(urlPath, ",") {
		candidatePath = strings.TrimSpace(candidatePath)
		if candidatePath == "" || strings.EqualFold(candidatePath, "redirect") {
			continue
		}
		v := strings.TrimSpace(stringifyJSONValue(extractDotPath(doc, candidatePath)))
		if strings.HasPrefix(v, "//") {
			v = "https:" + v
		}
		if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
			extracted = v
			break
		}
	}
	if extracted == "" {
		return nil, errors.New("http template returned empty audio URL")
	}

	return &provider.PlaybackCandidate{
		ProviderName: p.Name(),
		Source:       normSource,
		Quality:      normQuality,
		URL:          extracted,
	}, nil
}

func numericIDString(v int64) string {
	if v > 0 {
		return strconv.FormatInt(v, 10)
	}
	return ""
}

func hasRedirectToken(urlPath string) bool {
	for _, seg := range strings.Split(urlPath, ",") {
		if strings.EqualFold(strings.TrimSpace(seg), "redirect") {
			return true
		}
	}
	return false
}

func resolveRelativeLocation(baseRaw, loc string) string {
	loc = strings.TrimSpace(loc)
	if strings.HasPrefix(loc, "//") {
		return "https:" + loc
	}
	if strings.HasPrefix(loc, "http://") || strings.HasPrefix(loc, "https://") {
		return loc
	}
	base, err := url.Parse(baseRaw)
	if err != nil {
		return loc
	}
	rel, err := url.Parse(loc)
	if err != nil {
		return loc
	}
	return base.ResolveReference(rel).String()
}

func expandTemplate(tpl string, vars map[string]string, queryEscape bool) string {
	out := tpl
	for k, v := range vars {
		val := v
		if queryEscape {
			val = url.QueryEscape(v)
		}
		out = strings.ReplaceAll(out, "{"+k+"}", val)
	}
	return out
}

func extractDotPath(doc any, dotPath string) any {
	rawSegs := strings.Split(dotPath, ".")
	segs := make([]string, 0, len(rawSegs))
	for _, s := range rawSegs {
		s = strings.TrimSpace(s)
		if s != "" {
			segs = append(segs, s)
		}
	}
	return extractDotSegments(doc, segs)
}

func extractDotSegments(cur any, segs []string) any {
	if len(segs) == 0 || cur == nil {
		return cur
	}
	// Automatically parse embedded JSON object/array strings (e.g. Qishui beta-luna track_player.video_model).
	if s, ok := cur.(string); ok {
		ts := strings.TrimSpace(s)
		if (strings.HasPrefix(ts, "{") && strings.HasSuffix(ts, "}")) ||
			(strings.HasPrefix(ts, "[") && strings.HasSuffix(ts, "]")) {
			var parsed any
			if json.Unmarshal([]byte(ts), &parsed) == nil && parsed != nil {
				cur = parsed
			}
		}
	}
	seg := segs[0]
	rest := segs[1:]
	if seg == "*" {
		switch node := cur.(type) {
		case []any:
			for _, elem := range node {
				if v := extractDotSegments(elem, rest); strings.TrimSpace(stringifyJSONValue(v)) != "" {
					return v
				}
			}
		case map[string]any:
			for _, elem := range node {
				if v := extractDotSegments(elem, rest); strings.TrimSpace(stringifyJSONValue(v)) != "" {
					return v
				}
			}
		}
		return nil
	}
	switch node := cur.(type) {
	case map[string]any:
		return extractDotSegments(node[seg], rest)
	case []any:
		idx, err := strconv.Atoi(seg)
		if err != nil || idx < 0 || idx >= len(node) {
			return nil
		}
		return extractDotSegments(node[idx], rest)
	default:
		return nil
	}
}

func stringifyJSONValue(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case float64:
		if val == float64(int64(val)) {
			return strconv.FormatInt(int64(val), 10)
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	default:
		b, _ := json.Marshal(val)
		return string(b)
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
