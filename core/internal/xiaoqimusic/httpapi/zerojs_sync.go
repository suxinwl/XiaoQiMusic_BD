package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/presets"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

const (
	maxZeroJSManifestBytes = 2 << 20 // 2 MiB safety cap
)

// ZeroJSSyncOptions controls a remote or built-in Zero-JS source synchronization run.
type ZeroJSSyncOptions struct {
	URL        string `json:"url"`
	Mode       string `json:"mode"`       // merge (default) | replace
	SaveURL    bool   `json:"saveUrl"`    // persist custom URL into PluginSettings when true
	UseBuiltin bool   `json:"useBuiltin"` // apply embedded 12-source preset offline
}

// ZeroJSSyncResult summarizes one Zero-JS synchronization run.
type ZeroJSSyncResult struct {
	Origin       string             `json:"origin"` // remote | builtin
	URL          string             `json:"url"`
	ResolvedURL  string             `json:"resolvedUrl"`
	Mode         string             `json:"mode"`
	RemoteCount  int                `json:"remoteCount"`
	Inserted     int                `json:"inserted"`
	Updated      int                `json:"updated"`
	Removed      int                `json:"removed"`
	Skipped      int                `json:"skipped"`
	SkippedNotes []string           `json:"skippedNotes,omitempty"`
	UpdatedAt    string             `json:"updatedAt,omitempty"`
	Description  string             `json:"description,omitempty"`
	SyncedAt     int64              `json:"syncedAt"`
	StatusText   string             `json:"statusText"`
	Nodes        []store.SourceNode `json:"nodes"`
}

// NormalizeZeroJSSyncURL validates an HTTP(S) URL and auto-converts GitHub blob URLs to raw URLs.
func NormalizeZeroJSSyncURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("远端同步地址不能为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("远端同步地址格式无效: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("远端同步地址仅支持 http:// 或 https:// 协议")
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("远端同步地址缺少主机名")
	}
	// Convenience: auto-convert https://github.com/<owner>/<repo>/blob/<ref>/<path>
	// into https://raw.githubusercontent.com/<owner>/<repo>/<ref>/<path>
	if strings.EqualFold(u.Hostname(), "github.com") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 5 && parts[2] == "blob" {
			rawPath := "/" + parts[0] + "/" + parts[1] + "/" + strings.Join(parts[3:], "/")
			return "https://raw.githubusercontent.com" + rawPath, nil
		}
	}
	return u.String(), nil
}

// SeedBuiltinZeroJSSourcesIfEmpty populates the 12 built-in 6-platform Zero-JS sources once on a fresh install.
func SeedBuiltinZeroJSSourcesIfEmpty(ctx context.Context, st *store.Store) (int, error) {
	cfg, err := st.GetSettings(ctx)
	if err != nil {
		return 0, err
	}
	if cfg.ZeroJSBuiltinSeeded {
		return 0, nil
	}
	existing, err := st.ListSourceNodes(ctx, false)
	if err != nil {
		return 0, err
	}
	if len(existing) > 0 {
		cfg.ZeroJSBuiltinSeeded = true
		_ = st.SaveSettings(ctx, cfg)
		return 0, nil
	}
	manifest, err := presets.BuiltinZeroJSManifest()
	if err != nil {
		return 0, err
	}
	res, err := ApplyZeroJSManifest(ctx, st, manifest, "merge", "builtin", "", "")
	if err != nil {
		return 0, err
	}
	cfg, _ = st.GetSettings(ctx)
	cfg.ZeroJSBuiltinSeeded = true
	cfg.ZeroJSSyncLastAt = res.SyncedAt
	cfg.ZeroJSSyncLastStatus = "首次初始化已导入内置 6 平台零 JS 预设（" + fmt.Sprintf("%d 个源", res.Inserted) + "）"
	_ = st.SaveSettings(ctx, cfg)
	return res.Inserted, nil
}

// SyncZeroJSSources fetches a remote manifest (or built-in preset) and writes it idempotently into SQLite.
func SyncZeroJSSources(ctx context.Context, st *store.Store, netPool *media.TransportPool, opts ZeroJSSyncOptions) (ZeroJSSyncResult, error) {
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != "replace" {
		mode = "merge"
	}

	cfg, err := st.GetSettings(ctx)
	if err != nil {
		return ZeroJSSyncResult{}, err
	}

	var manifest presets.ZeroJSManifest
	origin := "remote"
	rawURL := strings.TrimSpace(opts.URL)
	resolvedURL := ""

	if opts.UseBuiltin {
		origin = "builtin"
		manifest, err = presets.BuiltinZeroJSManifest()
		if err != nil {
			return ZeroJSSyncResult{}, err
		}
	} else {
		if rawURL == "" {
			rawURL = cfg.ZeroJSSyncURL
		}
		if rawURL == "" {
			rawURL = presets.DefaultRemoteSyncURL
		}
		resolvedURL, err = NormalizeZeroJSSyncURL(rawURL)
		if err != nil {
			return ZeroJSSyncResult{}, err
		}
		if opts.SaveURL {
			cfg.ZeroJSSyncURL = rawURL
			_ = st.SaveSettings(ctx, cfg)
		}

		body, fetchErr := fetchZeroJSManifest(ctx, netPool, resolvedURL)
		if fetchErr != nil {
			cfg.ZeroJSSyncLastAt = time.Now().Unix()
			cfg.ZeroJSSyncLastStatus = "同步失败：" + fetchErr.Error()
			_ = st.SaveSettings(ctx, cfg)
			return ZeroJSSyncResult{}, fetchErr
		}
		manifest, err = presets.ParseZeroJSManifest(body)
		if err != nil {
			cfg.ZeroJSSyncLastAt = time.Now().Unix()
			cfg.ZeroJSSyncLastStatus = "解析失败：" + err.Error()
			_ = st.SaveSettings(ctx, cfg)
			return ZeroJSSyncResult{}, err
		}
	}

	res, err := ApplyZeroJSManifest(ctx, st, manifest, mode, origin, rawURL, resolvedURL)
	if err != nil {
		return ZeroJSSyncResult{}, err
	}

	cfg, _ = st.GetSettings(ctx)
	if !opts.UseBuiltin && opts.SaveURL && rawURL != "" {
		cfg.ZeroJSSyncURL = rawURL
	}
	cfg.ZeroJSBuiltinSeeded = true
	cfg.ZeroJSSyncLastAt = res.SyncedAt
	cfg.ZeroJSSyncLastStatus = res.StatusText
	_ = st.SaveSettings(ctx, cfg)

	return res, nil
}

func fetchZeroJSManifest(ctx context.Context, netPool *media.TransportPool, targetURL string) ([]byte, error) {
	var cli *http.Client
	if netPool != nil {
		cli = netPool.NewClient("app", 15*time.Second, 10*time.Second, nil)
	} else {
		cli = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造拉取请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", "XiaoQiMusic-Local/1.0")
	req.Header.Set("Cache-Control", "no-cache")

	resp, err := cli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求远端配置失败（如访问 GitHub 受限可切换 jsDelivr 镜像或配置代理）: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("远端返回 HTTP %d（请检查同步路径是否可访问）", resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, maxZeroJSManifestBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("读取远端配置内容失败: %w", err)
	}
	if len(body) > maxZeroJSManifestBytes {
		return nil, fmt.Errorf("远端配置文件超过 2 MiB 安全上限")
	}
	return body, nil
}

func sourceMatchKeyByURL(n store.SourceNode) string {
	tplURL := ""
	if n.Template != nil {
		tplURL = strings.TrimSpace(n.Template.URLTemplate)
	}
	return strings.ToLower(strings.TrimSpace(n.BaseURL)) + "|" + tplURL
}

// ApplyZeroJSManifest writes parsed http_template nodes into store idempotently while preserving user secrets and lxserver nodes.
func ApplyZeroJSManifest(ctx context.Context, st *store.Store, manifest presets.ZeroJSManifest, mode, origin, rawURL, resolvedURL string) (ZeroJSSyncResult, error) {
	existing, err := st.ListSourceNodes(ctx, false)
	if err != nil {
		return ZeroJSSyncResult{}, err
	}

	byName := map[string]store.SourceNode{}
	byURL := map[string]store.SourceNode{}
	existingHTTP := make([]store.SourceNode, 0)
	for _, n := range existing {
		if n.Kind != store.SourceKindHTTPTemplate {
			continue
		}
		existingHTTP = append(existingHTTP, n)
		byName[strings.ToLower(strings.TrimSpace(n.Name))] = n
		if k := sourceMatchKeyByURL(n); k != "|" {
			byURL[k] = n
		}
	}

	// Validate all incoming entries first so a broken manifest never wipes existing sources in replace mode.
	converted := make([]store.SourceNode, 0, len(manifest.Sources))
	skippedNotes := make([]string, 0)
	for idx, spec := range manifest.Sources {
		node, convErr := spec.ToSourceNode((idx + 1) * 10)
		if convErr != nil {
			skippedNotes = append(skippedNotes, convErr.Error())
			continue
		}
		converted = append(converted, node)
	}
	if len(converted) == 0 {
		return ZeroJSSyncResult{}, fmt.Errorf("远端配置中无合法可用的零 JS 音源节点：%s", strings.Join(skippedNotes, "; "))
	}

	res := ZeroJSSyncResult{
		Origin:       origin,
		URL:          rawURL,
		ResolvedURL:  resolvedURL,
		Mode:         mode,
		RemoteCount:  len(manifest.Sources),
		Skipped:      len(skippedNotes),
		SkippedNotes: skippedNotes,
		UpdatedAt:    manifest.UpdatedAt,
		Description:  manifest.Description,
		SyncedAt:     time.Now().Unix(),
	}

	matchedIDs := map[int64]bool{}
	for _, incoming := range converted {
		var match *store.SourceNode
		if n, ok := byName[strings.ToLower(strings.TrimSpace(incoming.Name))]; ok {
			copyN := n
			match = &copyN
		} else if n, ok := byURL[sourceMatchKeyByURL(incoming)]; ok {
			copyN := n
			match = &copyN
		}
		if match != nil {
			incoming.ID = match.ID
			// Preserve any user-configured secret on this node!
			if _, err := st.SaveSourceNode(ctx, incoming, false); err != nil {
				return ZeroJSSyncResult{}, err
			}
			matchedIDs[match.ID] = true
			res.Updated++
		} else {
			if _, err := st.SaveSourceNode(ctx, incoming, false); err != nil {
				return ZeroJSSyncResult{}, err
			}
			res.Inserted++
		}
	}

	if mode == "replace" {
		for _, old := range existingHTTP {
			if !matchedIDs[old.ID] {
				if err := st.DeleteSourceNode(ctx, old.ID); err != nil {
					return ZeroJSSyncResult{}, err
				}
				res.Removed++
			}
		}
	}

	nodes, _ := st.ListSourceNodes(ctx, false)
	res.Nodes = nodes
	res.StatusText = fmt.Sprintf("同步成功（%s）：新增 %d，更新 %d，删除 %d",
		map[string]string{"builtin": "内置预设", "remote": "远端拉取"}[origin],
		res.Inserted, res.Updated, res.Removed,
	)
	return res, nil
}

// ExportZeroJSManifest exports all current local http_template nodes as clean secret-free JSON.
func ExportZeroJSManifest(ctx context.Context, st *store.Store) (presets.ZeroJSManifest, error) {
	list, err := st.ListSourceNodes(ctx, false)
	if err != nil {
		return presets.ZeroJSManifest{}, err
	}
	specs := make([]presets.ZeroJSSourceSpec, 0)
	for _, n := range list {
		if n.Kind != store.SourceKindHTTPTemplate || n.Template == nil {
			continue
		}
		tplCopy := *n.Template
		if len(tplCopy.Headers) > 0 {
			cleanHeaders := make(map[string]string, len(tplCopy.Headers))
			for hk, hv := range tplCopy.Headers {
				hkl := strings.ToLower(hk)
				// Never export hardcoded secrets; preserve {apiKey} templates and safe headers like Referer/User-Agent/channel.
				if (strings.Contains(hkl, "key") || strings.Contains(hkl, "token") || strings.Contains(hkl, "auth") || strings.Contains(hkl, "cookie") || strings.Contains(hkl, "secret")) &&
					!strings.Contains(hv, "{apiKey}") {
					continue
				}
				cleanHeaders[hk] = hv
			}
			tplCopy.Headers = cleanHeaders
		}
		enabled := n.Enabled
		specs = append(specs, presets.ZeroJSSourceSpec{
			Name:           n.Name,
			Kind:           store.SourceKindHTTPTemplate,
			Mode:           n.Mode,
			BaseURL:        n.BaseURL,
			Platforms:      n.Platforms,
			AllowedDomains: n.AllowedDomains,
			Priority:       n.Priority,
			Enabled:        &enabled,
			TimeoutMs:      n.TimeoutMs,
			ProxyGroup:     n.ProxyGroup,
			Template:       &tplCopy,
		})
	}
	return presets.ZeroJSManifest{
		SchemaVersion: 1,
		UpdatedAt:     time.Now().Format(time.RFC3339),
		Description:   "小柒音乐·本地版导出的六平台零 JS 声明式 HTTP 音源配置（已自动脱敏，不含私密密钥）",
		Sources:       specs,
	}, nil
}

// --- HTTP Admin Handlers ---

func (a *API) adminGetZeroJSSyncConfig(r *Request) {
	cfg, err := a.st.GetSettings(r.Context())
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"url":             cfg.ZeroJSSyncURL,
		"defaultUrl":      presets.DefaultRemoteSyncURL,
		"presets":         presets.DefaultRemoteSyncPresets(),
		"autoSyncOnStart": cfg.ZeroJSSyncAutoOnStart,
		"lastSyncedAt":    cfg.ZeroJSSyncLastAt,
		"lastStatus":      cfg.ZeroJSSyncLastStatus,
	})
}

func (a *API) adminSaveZeroJSSyncConfig(r *Request) {
	var req struct {
		URL             string `json:"url"`
		AutoSyncOnStart *bool  `json:"autoSyncOnStart"`
	}
	if err := json.Unmarshal(r.GetBody(), &req); err != nil {
		writeAdminErr(r, http.StatusBadRequest, "参数解析失败: "+err.Error())
		return
	}
	if strings.TrimSpace(req.URL) != "" {
		if _, err := NormalizeZeroJSSyncURL(req.URL); err != nil {
			writeAdminErr(r, http.StatusBadRequest, err.Error())
			return
		}
	}
	cfg, err := a.st.GetSettings(r.Context())
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(req.URL) != "" {
		cfg.ZeroJSSyncURL = strings.TrimSpace(req.URL)
	} else {
		cfg.ZeroJSSyncURL = presets.DefaultRemoteSyncURL
	}
	if req.AutoSyncOnStart != nil {
		cfg.ZeroJSSyncAutoOnStart = *req.AutoSyncOnStart
	}
	if err := a.st.SaveSettings(r.Context(), cfg); err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"url":             cfg.ZeroJSSyncURL,
		"defaultUrl":      presets.DefaultRemoteSyncURL,
		"presets":         presets.DefaultRemoteSyncPresets(),
		"autoSyncOnStart": cfg.ZeroJSSyncAutoOnStart,
		"lastSyncedAt":    cfg.ZeroJSSyncLastAt,
		"lastStatus":      cfg.ZeroJSSyncLastStatus,
	})
}

func (a *API) adminPullZeroJSSources(r *Request) {
	var req ZeroJSSyncOptions
	if body := strings.TrimSpace(string(r.GetBody())); body != "" {
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			writeAdminErr(r, http.StatusBadRequest, "参数解析失败: "+err.Error())
			return
		}
	}
	res, err := SyncZeroJSSources(r.Context(), a.st, a.netPool, req)
	if err != nil {
		writeAdminErr(r, http.StatusBadRequest, err.Error())
		return
	}
	writeAdminOK(r, res)
}

func (a *API) adminExportZeroJSSources(r *Request) {
	manifest, err := ExportZeroJSManifest(r.Context(), a.st)
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	pretty, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		writeAdminErr(r, http.StatusInternalServerError, err.Error())
		return
	}
	writeAdminOK(r, map[string]any{
		"filename": "zero_js_sources.json",
		"count":    len(manifest.Sources),
		"manifest": manifest,
		"json":     string(pretty),
	})
}
