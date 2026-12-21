package presets

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

const (
	// DefaultRemoteSyncURL is the official GitHub Raw manifest for XiaoQiMusic Local Edition.
	DefaultRemoteSyncURL = "https://raw.githubusercontent.com/suxinwl/XiaoQiMusic_BD/main/config/zero_js_sources.json"
	// DefaultJsDelivrMirrorURL is the jsDelivr CDN mirror of the same repository manifest.
	DefaultJsDelivrMirrorURL = "https://cdn.jsdelivr.net/gh/suxinwl/XiaoQiMusic_BD@main/config/zero_js_sources.json"
)

//go:embed zero_js_sources.json
var builtinZeroJSManifestRaw []byte

// SyncPresetURL defines a named quick-select remote manifest preset shown in the Admin UI.
type SyncPresetURL struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// DefaultRemoteSyncPresets lists built-in one-click URL presets for the Admin Console.
func DefaultRemoteSyncPresets() []SyncPresetURL {
	return []SyncPresetURL{
		{Label: "GitHub Raw（默认）", URL: DefaultRemoteSyncURL},
		{Label: "jsDelivr 加速镜像", URL: DefaultJsDelivrMirrorURL},
	}
}

// ZeroJSManifest is the canonical JSON document format for cross-platform Zero-JS source syncing.
type ZeroJSManifest struct {
	SchemaVersion int                `json:"schemaVersion"`
	UpdatedAt     string             `json:"updatedAt,omitempty"`
	Description   string             `json:"description,omitempty"`
	Sources       []ZeroJSSourceSpec `json:"sources"`
}

// ZeroJSSourceSpec describes one declarative Zero-JS HTTP source entry (strictly secret-free).
type ZeroJSSourceSpec struct {
	Key            string                    `json:"key,omitempty"`
	Name           string                    `json:"name"`
	Kind           string                    `json:"kind,omitempty"`
	Mode           string                    `json:"mode,omitempty"`
	BaseURL        string                    `json:"baseUrl,omitempty"`
	Platforms      []string                  `json:"platforms"`
	AllowedDomains []string                  `json:"allowedDomains,omitempty"`
	Priority       int                       `json:"priority,omitempty"`
	Enabled        *bool                     `json:"enabled,omitempty"`
	TimeoutMs      int                       `json:"timeoutMs,omitempty"`
	ProxyGroup     string                    `json:"proxyGroup,omitempty"`
	Template       *store.HTTPTemplateConfig `json:"template"`
}

// BuiltinZeroJSRaw returns the raw embedded JSON bytes (used by tests to verify zero drift).
func BuiltinZeroJSRaw() []byte {
	out := make([]byte, len(builtinZeroJSManifestRaw))
	copy(out, builtinZeroJSManifestRaw)
	return out
}

// BuiltinZeroJSManifest parses and returns the embedded 6-platform Zero-JS manifest.
func BuiltinZeroJSManifest() (ZeroJSManifest, error) {
	return ParseZeroJSManifest(builtinZeroJSManifestRaw)
}

// ParseZeroJSManifest decodes either a { "sources": [...] } object or a bare JSON array [...].
func ParseZeroJSManifest(raw []byte) (ZeroJSManifest, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return ZeroJSManifest{}, fmt.Errorf("远端零 JS 配置文件为空")
	}
	var manifest ZeroJSManifest
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &manifest.Sources); err != nil {
			return ZeroJSManifest{}, fmt.Errorf("解析零 JS 源数组失败: %w", err)
		}
		manifest.SchemaVersion = 1
	} else {
		if err := json.Unmarshal([]byte(trimmed), &manifest); err != nil {
			return ZeroJSManifest{}, fmt.Errorf("解析零 JS 配置文件失败: %w", err)
		}
	}
	if len(manifest.Sources) == 0 {
		return ZeroJSManifest{}, fmt.Errorf("配置文件中未包含任何零 JS 音源节点（sources 为空）")
	}
	return manifest, nil
}

// ToSourceNode validates and converts a ZeroJSSourceSpec into a store.SourceNode.
func (s ZeroJSSourceSpec) ToSourceNode(defaultPriority int) (store.SourceNode, error) {
	name := strings.TrimSpace(s.Name)
	if name == "" {
		return store.SourceNode{}, fmt.Errorf("节点缺少 name")
	}
	kind := strings.TrimSpace(s.Kind)
	if kind == "" {
		kind = store.SourceKindHTTPTemplate
	}
	if kind != store.SourceKindHTTPTemplate {
		return store.SourceNode{}, fmt.Errorf("节点 %q 类型 %q 非零 JS 声明式 HTTP 源（仅允许 http_template）", name, kind)
	}
	if s.Template == nil || strings.TrimSpace(s.Template.URLTemplate) == "" {
		return store.SourceNode{}, fmt.Errorf("节点 %q 缺少 template.urlTemplate", name)
	}
	tpl := *s.Template
	if strings.TrimSpace(tpl.Method) == "" {
		tpl.Method = "GET"
	} else {
		tpl.Method = strings.ToUpper(strings.TrimSpace(tpl.Method))
	}
	tpl.URLTemplate = strings.TrimSpace(tpl.URLTemplate)
	tpl.ResponseURLPath = strings.TrimSpace(tpl.ResponseURLPath)
	if tpl.ResponseURLPath == "" {
		tpl.ResponseURLPath = "data.url,url"
	}

	parsedTplURL, err := url.Parse(strings.NewReplacer(
		"{source}", "tx",
		"{id}", "1",
		"{songId}", "1",
		"{numericId}", "1",
		"{mid}", "m",
		"{hash}", "h",
		"{albumId}", "a",
		"{copyrightId}", "c",
		"{contentId}", "c",
		"{quality}", "320k",
		"{mappedQuality}", "320k",
		"{name}", "n",
		"{artist}", "a",
		"{apiKey}", "k",
	).Replace(tpl.URLTemplate))
	if err != nil || (parsedTplURL.Scheme != "http" && parsedTplURL.Scheme != "https") || parsedTplURL.Hostname() == "" {
		return store.SourceNode{}, fmt.Errorf("节点 %q 的 urlTemplate 不是合法 HTTP(S) 地址", name)
	}

	baseURL := strings.TrimSpace(s.BaseURL)
	if baseURL == "" {
		baseURL = parsedTplURL.Scheme + "://" + parsedTplURL.Host
	}

	domains := make([]string, 0, len(s.AllowedDomains)+1)
	seenDom := map[string]struct{}{}
	for _, d := range s.AllowedDomains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if _, ok := seenDom[d]; !ok {
			seenDom[d] = struct{}{}
			domains = append(domains, d)
		}
	}
	if len(domains) == 0 {
		host := strings.ToLower(parsedTplURL.Hostname())
		domains = append(domains, host)
	}

	platforms := make([]string, 0, len(s.Platforms))
	seenPlat := map[string]struct{}{}
	for _, p := range s.Platforms {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if _, ok := seenPlat[p]; !ok {
			seenPlat[p] = struct{}{}
			platforms = append(platforms, p)
		}
	}
	if len(platforms) == 0 {
		platforms = []string{"wy", "tx", "kg", "kw", "mg", "qs"}
	}

	mode := strings.TrimSpace(s.Mode)
	if mode == "" {
		mode = store.SourceModePlaybackOnly
	}
	priority := s.Priority
	if priority <= 0 {
		priority = defaultPriority
	}
	timeoutMs := s.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 6000
	}
	proxyGroup := strings.TrimSpace(s.ProxyGroup)
	if proxyGroup == "" {
		proxyGroup = "source"
	}
	enabled := true
	if s.Enabled != nil {
		enabled = *s.Enabled
	}

	return store.SourceNode{
		Name:           name,
		Kind:           store.SourceKindHTTPTemplate,
		Mode:           mode,
		BaseURL:        baseURL,
		Platforms:      platforms,
		AllowedDomains: domains,
		Template:       &tpl,
		Priority:       priority,
		Enabled:        enabled,
		TimeoutMs:      timeoutMs,
		ProxyGroup:     proxyGroup,
	}, nil
}
