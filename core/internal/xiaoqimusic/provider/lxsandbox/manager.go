package lxsandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

// Manager manages Tier 3 audited pure-Go goja LX custom source scripts stored under SUXIN_PLUGIN_DATA/lx-scripts.
// Execution is strictly gated by settings.EnableLXSandbox (default FALSE) and per-script AllowedDomains.
type Manager struct {
	st        *store.Store
	pool      *media.TransportPool
	scriptDir string

	mu        sync.RWMutex
	instances map[int64]*ScriptInstance
}

func NewManager(st *store.Store, pool *media.TransportPool, dataDir string) *Manager {
	dir := filepath.Join(dataDir, "lx-scripts")
	_ = os.MkdirAll(dir, 0700)
	return &Manager{
		st:        st,
		pool:      pool,
		scriptDir: dir,
		instances: map[int64]*ScriptInstance{},
	}
}

// Close shuts down all active script VMs cleanly.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, inst := range m.instances {
		inst.Close()
		delete(m.instances, id)
	}
}

// Reload reloads all enabled, audited scripts from DB into memory if global EnableLXSandbox is true.
func (m *Manager) Reload(ctx context.Context) error {
	cfg, err := m.st.GetSettings(ctx)
	if err != nil {
		return err
	}
	m.Close()
	if !cfg.EnableLXSandbox {
		return nil
	}
	scripts, err := m.st.ListLXScripts(ctx, true)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sc := range scripts {
		if sc.AuditStatus == "blocked" || len(sc.AllowedDomains) == 0 {
			continue
		}
		codeBytes, err := os.ReadFile(sc.FilePath)
		if err != nil {
			sc.LastError = "读取脚本文件失败: " + err.Error()
			_, _ = m.st.SaveLXScript(ctx, sc)
			continue
		}
		inst, err := CompileAndLoad(sc, string(codeBytes), m.pool)
		if err != nil {
			sc.LastError = err.Error()
			_, _ = m.st.SaveLXScript(ctx, sc)
			continue
		}
		sc.SupportedSources = inst.SupportedSources()
		sc.LastError = ""
		_, _ = m.st.SaveLXScript(ctx, sc)
		m.instances[sc.ID] = inst
	}
	return nil
}

// ImportScript audits, saves to SUXIN_PLUGIN_DATA/lx-scripts, and persists metadata.
// Scripts are imported DISABLED by default and blocked outright if AuditScript finds malicious patterns.
func (m *Manager) ImportScript(ctx context.Context, filename, code string, allowedDomains []string, enableNow bool) (store.LXScript, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return store.LXScript{}, errors.New("脚本内容不能为空")
	}
	audit := AuditScript(code)
	if !audit.Passed {
		return store.LXScript{AuditStatus: "blocked", AuditReport: audit}, fmt.Errorf("脚本未通过安全审计（命中 %d 项高危规则），已拒绝导入", audit.BlockedReasonCount)
	}
	meta := ExtractMetadata(code)
	name := meta.Name
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	}
	if name == "" {
		name = "LX自定义源"
	}

	key, err := store.RandomHex(8)
	if err != nil {
		return store.LXScript{}, err
	}
	scriptKey := "lx_" + key
	filePath := filepath.Join(m.scriptDir, scriptKey+".js")
	if err := os.WriteFile(filePath, []byte(code), 0600); err != nil {
		return store.LXScript{}, err
	}
	sum := sha256.Sum256([]byte(code))
	auditStatus := "passed"
	if len(audit.Findings) > 0 || audit.LooksObfuscated {
		auditStatus = "warned"
	}

	// Clean domain list.
	cleanedDomains := make([]string, 0, len(allowedDomains))
	for _, d := range allowedDomains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d != "" {
			cleanedDomains = append(cleanedDomains, d)
		}
	}

	sc := store.LXScript{
		ScriptKey:      scriptKey,
		Name:           name,
		Version:        meta.Version,
		Author:         meta.Author,
		Description:    meta.Description,
		Homepage:       meta.Homepage,
		FilePath:       filePath,
		SHA256:         hex.EncodeToString(sum[:]),
		AllowedDomains: cleanedDomains,
		AuditStatus:    auditStatus,
		AuditReport:    audit,
		Priority:       100,
		Enabled:        false,
	}

	// Dry-run compile to discover supportedSources (without making network requests if allowlist empty).
	if inst, err := CompileAndLoad(sc, code, m.pool); err == nil {
		sc.SupportedSources = inst.SupportedSources()
		inst.Close()
	} else {
		sc.LastError = err.Error()
	}

	if enableNow {
		cfg, _ := m.st.GetSettings(ctx)
		if !cfg.EnableLXSandbox {
			return store.LXScript{}, errors.New("系统设置中尚未启用纯 Go LX 沙箱开关，请先在安全设置中显式开启")
		}
		if len(cleanedDomains) == 0 {
			return store.LXScript{}, errors.New("启用 LX 脚本前必须显式配置至少一个允许访问的域名白名单")
		}
		sc.Enabled = true
	}

	saved, err := m.st.SaveLXScript(ctx, sc)
	if err != nil {
		_ = os.Remove(filePath)
		return store.LXScript{}, err
	}
	_ = m.Reload(ctx)
	return saved, nil
}

// ActiveProviders returns currently loaded script instances in priority order.
func (m *Manager) ActiveProviders(ctx context.Context) []provider.PlaybackProvider {
	cfg, err := m.st.GetSettings(ctx)
	if err != nil || !cfg.EnableLXSandbox {
		return nil
	}
	scripts, err := m.st.ListLXScripts(ctx, true)
	if err != nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]provider.PlaybackProvider, 0, len(scripts))
	for _, sc := range scripts {
		if inst := m.instances[sc.ID]; inst != nil {
			out = append(out, inst)
		}
	}
	return out
}

// Delete removes script metadata, unloads VM, and removes the file from disk.
func (m *Manager) Delete(ctx context.Context, id int64) error {
	sc, err := m.st.GetLXScriptByID(ctx, id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if inst := m.instances[id]; inst != nil {
		inst.Close()
		delete(m.instances, id)
	}
	m.mu.Unlock()
	if sc.FilePath != "" {
		_ = os.Remove(sc.FilePath)
	}
	return m.st.DeleteLXScript(ctx, id)
}
