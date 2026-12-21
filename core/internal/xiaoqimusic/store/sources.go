package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SourceNodeKind defines the supported external/declarative source types.
const (
	SourceKindHTTPTemplate     = "http_template"     // Tier 2: Zero-JS declarative HTTP API source (SAFEST!)
	SourceKindLXServerREST     = "lxserver_rest"     // Tier 4: Upstream lxserver native REST API
	SourceKindLXServerSubsonic = "lxserver_subsonic" // Tier 4: Upstream lxserver Subsonic /rest API
)

// SourceNodeMode controls whether an lxserver node is used for metadata only or metadata + playback.
const (
	SourceModeMetadataOnly        = "metadata_only"
	SourceModeMetadataAndPlayback = "metadata_and_playback"
	SourceModePlaybackOnly        = "playback_only"
)

// HTTPTemplateConfig defines a zero-JS declarative HTTP music source template.
// Placeholders supported in URLTemplate/Headers/BodyTemplate:
// {source}, {id}, {mid}, {hash}, {albumId}, {copyrightId}, {quality}, {mappedQuality}, {name}, {artist}, {apiKey}
type HTTPTemplateConfig struct {
	Method           string            `json:"method"`                     // GET or POST
	URLTemplate      string            `json:"urlTemplate"`                // e.g. https://api.example.com/url?source={source}&id={id}&br={mappedQuality}
	Headers          map[string]string `json:"headers,omitempty"`          // Static or templated headers
	BodyTemplate     string            `json:"bodyTemplate,omitempty"`     // Optional POST JSON/form body template
	QualityMap       map[string]string `json:"qualityMap,omitempty"`       // e.g. {"128k":"128","320k":"320","flac":"flac"}
	SourceMap        map[string]string `json:"sourceMap,omitempty"`        // e.g. {"tx":"qq","wy":"netease"}
	ResponseURLPath  string            `json:"responseUrlPath"`            // Dot path e.g. "data.url" or "url"
	ResponseCodePath string            `json:"responseCodePath,omitempty"` // Optional e.g. "code"
	SuccessCode      string            `json:"successCode,omitempty"`      // Optional e.g. "0" or "200"
}

// SourceNode represents a configured declarative HTTP source or external lxserver upstream node.
type SourceNode struct {
	ID             int64               `json:"id"`
	Name           string              `json:"name"`
	Kind           string              `json:"kind"` // http_template | lxserver_rest | lxserver_subsonic
	Mode           string              `json:"mode"` // metadata_only | metadata_and_playback | playback_only
	BaseURL        string              `json:"baseUrl"`
	Username       string              `json:"username"`
	Secret         string              `json:"-"` // Decrypted API key / x-user-token / subsonic password
	HasSecret      bool                `json:"hasSecret"`
	MaskedSecret   string              `json:"maskedSecret"`
	Platforms      []string            `json:"platforms"`
	AllowedDomains []string            `json:"allowedDomains"` // Mandatory SSRF domain allowlist for http_template
	Template       *HTTPTemplateConfig `json:"template,omitempty"`
	Priority       int                 `json:"priority"`
	Enabled        bool                `json:"enabled"`
	TimeoutMs      int                 `json:"timeoutMs"`
	ProxyGroup     string              `json:"proxyGroup"` // source | music | app | direct
	HealthStatus   string              `json:"healthStatus"`
	LastLatencyMs  int                 `json:"lastLatencyMs"`
	LastCheckedAt  int64               `json:"lastCheckedAt"`
	LastError      string              `json:"lastError"`
	CreatedAt      int64               `json:"createdAt"`
	UpdatedAt      int64               `json:"updatedAt"`
}

// ScriptAuditFinding describes one security check outcome from static auditing of an LX JS script.
type ScriptAuditFinding struct {
	Severity string `json:"severity"` // block | warn | info
	Rule     string `json:"rule"`
	Message  string `json:"message"`
}

// ScriptAuditReport summarizes the static safety analysis of an imported LX custom source JS script.
type ScriptAuditReport struct {
	Passed             bool                 `json:"passed"`
	Entropy            float64              `json:"entropy"`
	LooksObfuscated    bool                 `json:"looksObfuscated"`
	DetectedDomains    []string             `json:"detectedDomains"`
	Findings           []ScriptAuditFinding `json:"findings"`
	AuditedAt          int64                `json:"auditedAt"`
	ScriptByteLength   int                  `json:"scriptByteLength"`
	BlockedReasonCount int                  `json:"blockedReasonCount"`
}

// LXScript stores metadata & security policy for an embedded Tier 3 pure-Go goja LX v2.0.0 script.
type LXScript struct {
	ID                int64             `json:"id"`
	ScriptKey         string            `json:"scriptKey"`
	Name              string            `json:"name"`
	Version           string            `json:"version"`
	Author            string            `json:"author"`
	Description       string            `json:"description"`
	Homepage          string            `json:"homepage"`
	FilePath          string            `json:"filePath"`
	SHA256            string            `json:"sha256"`
	SupportedSources  []string          `json:"supportedSources"`
	DisabledPlatforms []string          `json:"disabledPlatforms"`
	AllowedDomains    []string          `json:"allowedDomains"`
	AuditStatus       string            `json:"auditStatus"` // passed | warned | blocked
	AuditReport       ScriptAuditReport `json:"auditReport"`
	Priority          int               `json:"priority"`
	Enabled           bool              `json:"enabled"`
	LastError         string            `json:"lastError"`
	CreatedAt         int64             `json:"createdAt"`
	UpdatedAt         int64             `json:"updatedAt"`
}

// SaveSourceNode inserts or updates a SourceNode (preserving existing encrypted secret if new Secret is empty).
func (st *Store) SaveSourceNode(ctx context.Context, node SourceNode, replaceSecret bool) (SourceNode, error) {
	node.Name = strings.TrimSpace(node.Name)
	node.Kind = strings.TrimSpace(node.Kind)
	if node.Name == "" || node.Kind == "" {
		return SourceNode{}, fmt.Errorf("name and kind are required")
	}
	if node.Mode == "" {
		if node.Kind == SourceKindHTTPTemplate {
			node.Mode = SourceModePlaybackOnly
		} else {
			node.Mode = SourceModeMetadataAndPlayback
		}
	}
	if node.TimeoutMs <= 0 {
		node.TimeoutMs = 6000
	}
	if node.ProxyGroup == "" {
		node.ProxyGroup = "source"
	}
	if len(node.Platforms) == 0 {
		node.Platforms = []string{"wy", "tx", "kg", "kw", "mg", "qs"}
	}
	if node.AllowedDomains == nil {
		node.AllowedDomains = []string{}
	}

	platJSON, _ := json.Marshal(node.Platforms)
	domJSON, _ := json.Marshal(node.AllowedDomains)
	tplJSON := "{}"
	if node.Template != nil {
		if b, err := json.Marshal(node.Template); err == nil {
			tplJSON = string(b)
		}
	}

	now := time.Now().Unix()
	tbl := st.table("music_source_nodes")

	if node.ID > 0 {
		existing, err := st.GetSourceNodeByID(ctx, node.ID)
		if err != nil {
			return SourceNode{}, err
		}
		secretPlain := existing.Secret
		if replaceSecret {
			secretPlain = node.Secret
		}
		secEnc, err := st.box.Encrypt(secretPlain)
		if err != nil {
			return SourceNode{}, err
		}
		_, err = st.db.ExecContext(ctx,
			`UPDATE `+tbl+` SET name=?, kind=?, mode=?, base_url=?, username=?, secret_encrypted=?, platforms_json=?, allowed_domains_json=?, template_json=?, priority=?, enabled=?, timeout_ms=?, proxy_group=?, updated_at=? WHERE id=?`,
			node.Name, node.Kind, node.Mode, strings.TrimSpace(node.BaseURL), strings.TrimSpace(node.Username),
			secEnc, string(platJSON), string(domJSON), tplJSON, node.Priority, boolToInt(node.Enabled),
			node.TimeoutMs, node.ProxyGroup, now, node.ID,
		)
		if err != nil {
			return SourceNode{}, err
		}
		return st.GetSourceNodeByID(ctx, node.ID)
	}

	secEnc, err := st.box.Encrypt(node.Secret)
	if err != nil {
		return SourceNode{}, err
	}
	res, err := st.db.ExecContext(ctx,
		`INSERT INTO `+tbl+` (name, kind, mode, base_url, username, secret_encrypted, platforms_json, allowed_domains_json, template_json, priority, enabled, timeout_ms, proxy_group, health_status, last_latency_ms, last_checked_at, last_error, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'unknown', 0, 0, '', ?, ?)`,
		node.Name, node.Kind, node.Mode, strings.TrimSpace(node.BaseURL), strings.TrimSpace(node.Username),
		secEnc, string(platJSON), string(domJSON), tplJSON, node.Priority, boolToInt(node.Enabled),
		node.TimeoutMs, node.ProxyGroup, now, now,
	)
	if err != nil {
		return SourceNode{}, err
	}
	id, _ := res.LastInsertId()
	return st.GetSourceNodeByID(ctx, id)
}

func (st *Store) GetSourceNodeByID(ctx context.Context, id int64) (SourceNode, error) {
	row := st.db.QueryRowContext(ctx, `SELECT id, name, kind, mode, base_url, username, secret_encrypted, platforms_json, allowed_domains_json, template_json, priority, enabled, timeout_ms, proxy_group, health_status, last_latency_ms, last_checked_at, last_error, created_at, updated_at FROM `+st.table("music_source_nodes")+` WHERE id=?`, id)
	return st.scanSourceNode(row)
}

func (st *Store) ListSourceNodes(ctx context.Context, enabledOnly bool) ([]SourceNode, error) {
	q := `SELECT id, name, kind, mode, base_url, username, secret_encrypted, platforms_json, allowed_domains_json, template_json, priority, enabled, timeout_ms, proxy_group, health_status, last_latency_ms, last_checked_at, last_error, created_at, updated_at FROM ` + st.table("music_source_nodes")
	if enabledOnly {
		q += ` WHERE enabled=1`
	}
	q += ` ORDER BY priority ASC, id ASC`
	rows, err := st.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SourceNode, 0)
	for rows.Next() {
		n, err := st.scanSourceNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (st *Store) UpdateSourceNodeHealth(ctx context.Context, id int64, status string, latencyMs int, lastErr string) error {
	now := time.Now().Unix()
	_, err := st.db.ExecContext(ctx,
		`UPDATE `+st.table("music_source_nodes")+` SET health_status=?, last_latency_ms=?, last_checked_at=?, last_error=?, updated_at=? WHERE id=?`,
		status, latencyMs, now, lastErr, now, id,
	)
	return err
}

func (st *Store) ReorderSourceNodes(ctx context.Context, orderedIDs []int64) error {
	now := time.Now().Unix()
	tbl := st.table("music_source_nodes")
	for idx, id := range orderedIDs {
		if _, err := st.db.ExecContext(ctx, `UPDATE `+tbl+` SET priority=?, updated_at=? WHERE id=?`, (idx+1)*10, now, id); err != nil {
			return err
		}
	}
	return nil
}

func (st *Store) DeleteSourceNode(ctx context.Context, id int64) error {
	_, err := st.db.ExecContext(ctx, `DELETE FROM `+st.table("music_source_nodes")+` WHERE id=?`, id)
	return err
}

func (st *Store) scanSourceNode(s rowScanner) (SourceNode, error) {
	var n SourceNode
	var secEnc, platJSON, domJSON, tplJSON string
	var enabled int
	if err := s.Scan(
		&n.ID, &n.Name, &n.Kind, &n.Mode, &n.BaseURL, &n.Username, &secEnc,
		&platJSON, &domJSON, &tplJSON, &n.Priority, &enabled, &n.TimeoutMs,
		&n.ProxyGroup, &n.HealthStatus, &n.LastLatencyMs, &n.LastCheckedAt,
		&n.LastError, &n.CreatedAt, &n.UpdatedAt,
	); err != nil {
		return SourceNode{}, err
	}
	n.Enabled = enabled != 0
	if secEnc != "" {
		if plain, err := st.box.Decrypt(secEnc); err == nil && plain != "" {
			n.Secret = plain
			n.HasSecret = true
			n.MaskedSecret = MaskIdentifier(plain)
		}
	}
	_ = json.Unmarshal([]byte(platJSON), &n.Platforms)
	_ = json.Unmarshal([]byte(domJSON), &n.AllowedDomains)
	if n.Platforms == nil {
		n.Platforms = []string{}
	}
	if n.AllowedDomains == nil {
		n.AllowedDomains = []string{}
	}
	if strings.TrimSpace(tplJSON) != "" && tplJSON != "{}" {
		var tpl HTTPTemplateConfig
		if json.Unmarshal([]byte(tplJSON), &tpl) == nil && tpl.URLTemplate != "" {
			n.Template = &tpl
		}
	}
	return n, nil
}

// =============================================================================
// Tier 3: Embedded LX Script Metadata CRUD
// =============================================================================

func (st *Store) SaveLXScript(ctx context.Context, sc LXScript) (LXScript, error) {
	if sc.ScriptKey == "" {
		k, err := RandomHex(8)
		if err != nil {
			return LXScript{}, err
		}
		sc.ScriptKey = "lx_" + k
	}
	if sc.SupportedSources == nil {
		sc.SupportedSources = []string{}
	}
	if sc.DisabledPlatforms == nil {
		sc.DisabledPlatforms = []string{}
	}
	if sc.AllowedDomains == nil {
		sc.AllowedDomains = []string{}
	}
	supJSON, _ := json.Marshal(sc.SupportedSources)
	disJSON, _ := json.Marshal(sc.DisabledPlatforms)
	domJSON, _ := json.Marshal(sc.AllowedDomains)
	audJSON, _ := json.Marshal(sc.AuditReport)

	now := time.Now().Unix()
	tbl := st.table("music_lx_scripts")
	if sc.ID > 0 {
		_, err := st.db.ExecContext(ctx,
			`UPDATE `+tbl+` SET name=?, version=?, author=?, description=?, homepage=?, file_path=?, sha256=?, supported_sources_json=?, disabled_platforms_json=?, allowed_domains_json=?, audit_status=?, audit_report_json=?, priority=?, enabled=?, last_error=?, updated_at=? WHERE id=?`,
			sc.Name, sc.Version, sc.Author, sc.Description, sc.Homepage, sc.FilePath, sc.SHA256,
			string(supJSON), string(disJSON), string(domJSON), sc.AuditStatus, string(audJSON),
			sc.Priority, boolToInt(sc.Enabled), sc.LastError, now, sc.ID,
		)
		if err != nil {
			return LXScript{}, err
		}
		return st.GetLXScriptByID(ctx, sc.ID)
	}
	res, err := st.db.ExecContext(ctx,
		`INSERT INTO `+tbl+` (script_key, name, version, author, description, homepage, file_path, sha256, supported_sources_json, disabled_platforms_json, allowed_domains_json, audit_status, audit_report_json, priority, enabled, last_error, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sc.ScriptKey, sc.Name, sc.Version, sc.Author, sc.Description, sc.Homepage, sc.FilePath, sc.SHA256,
		string(supJSON), string(disJSON), string(domJSON), sc.AuditStatus, string(audJSON),
		sc.Priority, boolToInt(sc.Enabled), sc.LastError, now, now,
	)
	if err != nil {
		return LXScript{}, err
	}
	id, _ := res.LastInsertId()
	return st.GetLXScriptByID(ctx, id)
}

func (st *Store) GetLXScriptByID(ctx context.Context, id int64) (LXScript, error) {
	row := st.db.QueryRowContext(ctx, `SELECT id, script_key, name, version, author, description, homepage, file_path, sha256, supported_sources_json, disabled_platforms_json, allowed_domains_json, audit_status, audit_report_json, priority, enabled, last_error, created_at, updated_at FROM `+st.table("music_lx_scripts")+` WHERE id=?`, id)
	return st.scanLXScript(row)
}

func (st *Store) ListLXScripts(ctx context.Context, enabledOnly bool) ([]LXScript, error) {
	q := `SELECT id, script_key, name, version, author, description, homepage, file_path, sha256, supported_sources_json, disabled_platforms_json, allowed_domains_json, audit_status, audit_report_json, priority, enabled, last_error, created_at, updated_at FROM ` + st.table("music_lx_scripts")
	if enabledOnly {
		q += ` WHERE enabled=1`
	}
	q += ` ORDER BY priority ASC, id ASC`
	rows, err := st.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]LXScript, 0)
	for rows.Next() {
		sc, err := st.scanLXScript(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (st *Store) DeleteLXScript(ctx context.Context, id int64) error {
	_, err := st.db.ExecContext(ctx, `DELETE FROM `+st.table("music_lx_scripts")+` WHERE id=?`, id)
	return err
}

func (st *Store) scanLXScript(s rowScanner) (LXScript, error) {
	var sc LXScript
	var supJSON, disJSON, domJSON, audJSON string
	var enabled int
	if err := s.Scan(
		&sc.ID, &sc.ScriptKey, &sc.Name, &sc.Version, &sc.Author, &sc.Description, &sc.Homepage,
		&sc.FilePath, &sc.SHA256, &supJSON, &disJSON, &domJSON, &sc.AuditStatus, &audJSON,
		&sc.Priority, &enabled, &sc.LastError, &sc.CreatedAt, &sc.UpdatedAt,
	); err != nil {
		return LXScript{}, err
	}
	sc.Enabled = enabled != 0
	_ = json.Unmarshal([]byte(supJSON), &sc.SupportedSources)
	_ = json.Unmarshal([]byte(disJSON), &sc.DisabledPlatforms)
	_ = json.Unmarshal([]byte(domJSON), &sc.AllowedDomains)
	_ = json.Unmarshal([]byte(audJSON), &sc.AuditReport)
	if sc.SupportedSources == nil {
		sc.SupportedSources = []string{}
	}
	if sc.DisabledPlatforms == nil {
		sc.DisabledPlatforms = []string{}
	}
	if sc.AllowedDomains == nil {
		sc.AllowedDomains = []string{}
	}
	return sc, nil
}
