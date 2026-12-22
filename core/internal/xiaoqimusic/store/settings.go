package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// ProxyProfile defines one outbound proxy channel (music, source, or app).
type ProxyProfile struct {
	Enabled bool   `json:"enabled"`
	Direct  bool   `json:"direct"` // Explicit direct bypass even if fallback is enabled
	URL     string `json:"url"`    // http://..., https://..., socks5://...
}

// ProxyConfig implements lxserver's 3-category independent outbound proxy routing.
type ProxyConfig struct {
	Fallback ProxyProfile `json:"fallback"`
	Music    ProxyProfile `json:"music"`  // Official QQ/NetEase protocol calls
	Source   ProxyProfile `json:"source"` // Declarative HTTP / LX sandbox / lxserver upstream calls
	App      ProxyProfile `json:"app"`    // Covers, downloads, updates
}

// PluginSettings holds all admin-configurable runtime policies persisted in suxin_music_settings.
type PluginSettings struct {
	// Branding & UI
	SiteTitle         string `json:"siteTitle"`
	DefaultTheme      string `json:"defaultTheme"`      // NekoGravity(8) | Codex-Manager(8) | XiaoQi Classic(8)
	DefaultAppearance string `json:"defaultAppearance"` // system | light | dark
	EnableStandalone  bool   `json:"enableStandalone"`  // Allow standalone admin & direct player entry
	EnableWebPlayer   bool   `json:"enableWebPlayer"`   // Serve built-in Web Player PWA at /music/

	// Auth & Security Policies
	PublicAPIRequireAuth bool   `json:"publicApiRequireAuth"` // client API authentication switch
	PlayerAuthMode       string `json:"playerAuthMode"`       // open | passcode | member
	PlayerPasscodeHash   string `json:"playerPasscodeHash,omitempty"`
	AllowMemberRegister  bool   `json:"allowMemberRegister"`
	EnableSubsonic       bool   `json:"enableSubsonic"`
	EnableLXSandbox      bool   `json:"enableLxSandbox"` // Default FALSE for security!

	// Playback Resolver Strategy
	DefaultQuality         string   `json:"defaultQuality"`         // flac | 320k | 128k | master
	PlaybackPriorityPolicy string   `json:"playbackPriorityPolicy"` // zero_js_first | http_first | pool_first | custom
	ProviderOrder          []string `json:"providerOrder"`          // default: ["lxserver", "http_template", "account_pool", "lx_sandbox"]
	ResolveBudgetMs        int      `json:"resolveBudgetMs"`
	ProbeTimeoutMs         int      `json:"probeTimeoutMs"`
	AllowQualityFallback   bool     `json:"allowQualityFallback"`
	AllowCrossSourceMatch  bool     `json:"allowCrossSourceMatch"`
	CrossSourceOrder       []string `json:"crossSourceOrder"` // ["wy","tx","kw","kg","mg","qs"]
	QishuiXHelios          string   `json:"qishuiXHelios,omitempty"`
	QishuiXMedusa          string   `json:"qishuiXMedusa,omitempty"`
	EnableStreamProxy      bool     `json:"enableStreamProxy"`
	StreamTokenTTLMinutes  int      `json:"streamTokenTtlMinutes"`
	EnableCacheOnPlay      bool     `json:"enableCacheOnPlay"`
	CacheMaxSizeMB         int      `json:"cacheMaxSizeMb"`
	CoverConcurrencyLimit  int      `json:"coverConcurrencyLimit"`
	EnableExperienceCard        bool     `json:"enableExperienceCard"`        // Opt-in only (default false)
	ExperienceCardAutoIssue     bool     `json:"experienceCardAutoIssue"`     // Opt-in auto-generate cards from existing VIPs (default false)
	ExperienceCardAutoRelay     bool     `json:"experienceCardAutoRelay"`     // Opt-in background relay (default false)
	ExperienceCardMinActiveVIPs int      `json:"experienceCardMinActiveVips"` // Minimum healthy VIPs per platform to maintain (1..10)
	ExperienceCardLeadHours     int      `json:"experienceCardLeadHours"`     // Pre-expiry relay lead window in hours (0..72)
	KugouAutoDailyVIP           bool     `json:"kugouAutoDailyVip"`           // Opt-in daily 1-day Kugou Lite VIP auto-claim (default false)
	DailyCheckHour              int      `json:"dailyCheckHour"`
	AlertEmailRecipients   []string    `json:"alertEmailRecipients"`
	EnableEmailAlert       bool        `json:"enableEmailAlert"`
	ZeroJSSyncURL          string      `json:"zeroJsSyncUrl"`
	ZeroJSSyncAutoOnStart  bool        `json:"zeroJsSyncAutoOnStart"`
	ZeroJSSyncLastAt       int64       `json:"zeroJsSyncLastAt"`
	ZeroJSSyncLastStatus   string      `json:"zeroJsSyncLastStatus"`
	ZeroJSBuiltinSeeded    bool        `json:"zeroJsBuiltinSeeded"`
	Proxies                ProxyConfig `json:"proxies"`
}

// DefaultSettings returns secure, balanced defaults for first installation.
func DefaultSettings() PluginSettings {
	return PluginSettings{
		SiteTitle:             "小柒音乐",
		DefaultTheme:          "gemini",
		DefaultAppearance:     "dark",
		EnableStandalone:      true,
		EnableWebPlayer:       true,
		PublicAPIRequireAuth:  false,
		PlayerAuthMode:        "open",
		AllowMemberRegister:   true,
		EnableSubsonic:        true,
		EnableLXSandbox:       false, // Safe by default; super admin must explicitly opt in
		DefaultQuality:         "flac",
		PlaybackPriorityPolicy: "zero_js_first",
		ProviderOrder:          []string{"lxserver", "http_template", "account_pool", "lx_sandbox"},
		ResolveBudgetMs:       8000,
		ProbeTimeoutMs:        2500,
		AllowQualityFallback:  true,
		AllowCrossSourceMatch: true,
		CrossSourceOrder:      []string{"wy", "tx", "kw", "kg", "mg", "qs"},
		EnableStreamProxy:     true,
		StreamTokenTTLMinutes: 120,
		EnableCacheOnPlay:     false,
		CacheMaxSizeMB:        2048,
		CoverConcurrencyLimit:       12,
		EnableExperienceCard:        false,
		ExperienceCardAutoIssue:     false,
		ExperienceCardAutoRelay:     false,
		ExperienceCardMinActiveVIPs: 1,
		ExperienceCardLeadHours:     6,
		KugouAutoDailyVIP:           false,
		DailyCheckHour:              11,
		AlertEmailRecipients:        []string{},
		EnableEmailAlert:            false,
		ZeroJSSyncURL:               "https://raw.githubusercontent.com/suxinwl/XiaoQiMusic_BD/main/config/zero_js_sources.json",
		ZeroJSSyncAutoOnStart:       false,
	}
}

// ProviderOrderForPolicy returns the canonical tier priority slice for a named playback policy.
func ProviderOrderForPolicy(policy string) []string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "http_first":
		return []string{"http_template", "lxserver", "account_pool", "lx_sandbox"}
	case "pool_first":
		return []string{"account_pool", "lxserver", "http_template", "lx_sandbox"}
	default:
		return []string{"lxserver", "http_template", "account_pool", "lx_sandbox"}
	}
}

func isLegacyDefaultProviderOrder(order []string) bool {
	legacy := []string{"account_pool", "http_template", "lx_sandbox", "lxserver"}
	if len(order) != len(legacy) {
		return false
	}
	for i := range legacy {
		if strings.ToLower(strings.TrimSpace(order[i])) != legacy[i] {
			return false
		}
	}
	return true
}

// Sanitize clamps numeric fields and normalizes enums safely.
func (s *PluginSettings) Sanitize() {
	def := DefaultSettings()
	if strings.TrimSpace(s.SiteTitle) == "" {
		s.SiteTitle = def.SiteTitle
	}
	switch strings.ToLower(strings.TrimSpace(s.DefaultTheme)) {
	case "gemini", "white", "pink", "cream", "dark", "cyber", "orange", "matcha",
		"tech", "cyberpunk", "orbit", "paper", "graphite", "grove", "iris", "mono",
		"aurora", "emerald", "blue", "amber", "violet", "rose", "classic_white", "black":
		s.DefaultTheme = strings.ToLower(strings.TrimSpace(s.DefaultTheme))
	case "light":
		s.DefaultTheme = "pink"
	case "dark-one":
		s.DefaultTheme = "graphite"
	case "business", "sunset":
		s.DefaultTheme = "paper"
	case "mint", "forest":
		s.DefaultTheme = "grove"
	case "grape":
		s.DefaultTheme = "iris"
	case "slate":
		s.DefaultTheme = "mono"
	case "ocean":
		s.DefaultTheme = "tech"
	default:
		s.DefaultTheme = def.DefaultTheme
	}
	switch s.DefaultAppearance {
	case "system", "light", "dark":
	default:
		s.DefaultAppearance = def.DefaultAppearance
	}
	switch s.PlayerAuthMode {
	case "open", "passcode", "member":
	default:
		s.PlayerAuthMode = def.PlayerAuthMode
	}
	policy := strings.ToLower(strings.TrimSpace(s.PlaybackPriorityPolicy))
	switch policy {
	case "zero_js_first", "http_first", "pool_first":
		s.PlaybackPriorityPolicy = policy
		s.ProviderOrder = ProviderOrderForPolicy(policy)
	case "custom":
		s.PlaybackPriorityPolicy = "custom"
		if len(s.ProviderOrder) == 0 {
			s.ProviderOrder = def.ProviderOrder
		}
	default:
		// Legacy rows without playbackPriorityPolicy: seamlessly migrate untouched legacy default
		// ["account_pool","http_template","lx_sandbox","lxserver"] to zero_js_first across all 6 platforms.
		if len(s.ProviderOrder) == 0 || isLegacyDefaultProviderOrder(s.ProviderOrder) {
			s.PlaybackPriorityPolicy = "zero_js_first"
			s.ProviderOrder = ProviderOrderForPolicy("zero_js_first")
		} else {
			s.PlaybackPriorityPolicy = "custom"
		}
	}
	if len(s.CrossSourceOrder) == 0 {
		s.CrossSourceOrder = def.CrossSourceOrder
	}
	if s.ResolveBudgetMs < 2000 || s.ResolveBudgetMs > 30000 {
		s.ResolveBudgetMs = def.ResolveBudgetMs
	}
	if s.ProbeTimeoutMs < 800 || s.ProbeTimeoutMs > 10000 {
		s.ProbeTimeoutMs = def.ProbeTimeoutMs
	}
	if s.StreamTokenTTLMinutes < 5 || s.StreamTokenTTLMinutes > 1440 {
		s.StreamTokenTTLMinutes = def.StreamTokenTTLMinutes
	}
	if s.CacheMaxSizeMB < 64 || s.CacheMaxSizeMB > 102400 {
		s.CacheMaxSizeMB = def.CacheMaxSizeMB
	}
	if s.CoverConcurrencyLimit < 1 || s.CoverConcurrencyLimit > 16 {
		s.CoverConcurrencyLimit = def.CoverConcurrencyLimit
	}
	if s.ExperienceCardMinActiveVIPs < 1 || s.ExperienceCardMinActiveVIPs > 10 {
		s.ExperienceCardMinActiveVIPs = def.ExperienceCardMinActiveVIPs
	}
	if s.ExperienceCardLeadHours < 0 || s.ExperienceCardLeadHours > 72 {
		s.ExperienceCardLeadHours = def.ExperienceCardLeadHours
	}
	if !s.EnableExperienceCard {
		s.ExperienceCardAutoRelay = false
	}
	if s.DailyCheckHour < 0 || s.DailyCheckHour > 23 {
		s.DailyCheckHour = def.DailyCheckHour
	}
	if s.AlertEmailRecipients == nil {
		s.AlertEmailRecipients = []string{}
	}
	if strings.TrimSpace(s.ZeroJSSyncURL) == "" {
		s.ZeroJSSyncURL = def.ZeroJSSyncURL
	} else {
		s.ZeroJSSyncURL = strings.TrimSpace(s.ZeroJSSyncURL)
	}
}

// GetSettings loads PluginSettings from gf_music_settings, filling missing fields with defaults.
func (st *Store) GetSettings(ctx context.Context) (PluginSettings, error) {
	cfg := DefaultSettings()
	var raw string
	err := st.db.QueryRowContext(ctx, "SELECT setting_value FROM "+st.table("music_settings")+" WHERE setting_key = ?", "plugin_settings").Scan(&raw)
	if err != nil {
		if isNoRows(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if strings.TrimSpace(raw) != "" {
		// Clear policy sentinel before unmarshaling so Sanitize distinguishes legacy rows
		// (without playbackPriorityPolicy) from explicitly saved policies.
		cfg.PlaybackPriorityPolicy = ""
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return DefaultSettings(), err
		}
	}
	cfg.Sanitize()
	return cfg, nil
}

// SaveSettings persists PluginSettings atomically.
func (st *Store) SaveSettings(ctx context.Context, cfg PluginSettings) error {
	cfg.Sanitize()
	payload, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	tbl := st.table("music_settings")
	res, err := st.db.ExecContext(ctx, "UPDATE "+tbl+" SET setting_value = ?, updated_at = ? WHERE setting_key = ?", string(payload), now, "plugin_settings")
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		_, err = st.db.ExecContext(ctx, "INSERT INTO "+tbl+" (setting_key, setting_value, updated_at) VALUES (?, ?, ?)", "plugin_settings", string(payload), now)
		if err != nil {
			// Concurrent insert fallback.
			_, err = st.db.ExecContext(ctx, "UPDATE "+tbl+" SET setting_value = ?, updated_at = ? WHERE setting_key = ?", string(payload), now, "plugin_settings")
		}
	}
	return err
}
