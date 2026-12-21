package runtime

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/lxsandbox"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

const (
	backupFormatVersion = 1
	backupEnvelopeMagic = "XIAOQI_LOCAL_BACKUP_V1"
	pbkdf2Iterations    = 200000
	pbkdf2KeyLen        = 32
)

// EncryptedBackupEnvelope is the portable .xqbackup JSON file format encrypted with a user passphrase.
type EncryptedBackupEnvelope struct {
	Magic      string `json:"magic"`
	Version    int    `json:"version"`
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
	CreatedAt  int64  `json:"createdAt"`
}

type backupPayload struct {
	Version         int                      `json:"version"`
	ExportedAt      int64                    `json:"exportedAt"`
	Settings        store.PluginSettings     `json:"settings"`
	Accounts        []backupAccountItem      `json:"accounts"`
	Sources         []backupSourceItem       `json:"sources"`
	LXScripts       []backupLXScriptItem     `json:"lxScripts"`
	ExperienceCards []store.QQExperienceCard `json:"experienceCards"`
}

type backupAccountItem struct {
	Source          string                   `json:"source"`
	AccountID       string                   `json:"accountId"`
	Nickname        string                   `json:"nickname"`
	AvatarURL       string                   `json:"avatarUrl"`
	Credential      store.PlatformCredential `json:"credential"`
	VIPLevel        int                      `json:"vipLevel"`
	VIPLabel        string                   `json:"vipLabel"`
	VIPExpiresAt    int64                    `json:"vipExpiresAt"`
	LoginValid      bool                     `json:"loginValid"`
	PoolEnabled     bool                     `json:"poolEnabled"`
	LastCheckedAt   int64                    `json:"lastCheckedAt"`
	LastRefreshedAt int64                    `json:"lastRefreshedAt"`
}

type backupSourceItem struct {
	Node   store.SourceNode `json:"node"`
	Secret string           `json:"secret,omitempty"`
}

type backupLXScriptItem struct {
	Filename          string   `json:"filename"`
	Code              string   `json:"code"`
	AllowedDomains    []string `json:"allowedDomains"`
	DisabledPlatforms []string `json:"disabledPlatforms"`
	Priority          int      `json:"priority"`
	Enabled           bool     `json:"enabled"`
}

// BackupImportSummary reports what was restored during an import.
type BackupImportSummary struct {
	Mode              string   `json:"mode"`
	SettingsRestored  bool     `json:"settingsRestored"`
	AccountsImported  int      `json:"accountsImported"`
	SourcesImported   int      `json:"sourcesImported"`
	ScriptsImported   int      `json:"scriptsImported"`
	CardsImported     int      `json:"cardsImported"`
	Warnings          []string `json:"warnings,omitempty"`
}

// ExportEncryptedBackup serializes and encrypts all local backend config (settings, accounts,
// credentials, source nodes, LX scripts, and VIP experience cards) using PBKDF2-SHA256 + AES-256-GCM.
func (e *Engine) ExportEncryptedBackup(ctx context.Context, passphrase string) ([]byte, error) {
	pass := strings.TrimSpace(passphrase)
	if len(pass) < 6 {
		return nil, errors.New("备份加密口令至少需要 6 位字符")
	}

	cfg, err := e.st.GetSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	accounts, err := e.st.ListPoolAccounts(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("读取号池账号失败: %w", err)
	}
	accItems := make([]backupAccountItem, 0, len(accounts))
	for _, acc := range accounts {
		full, gErr := e.st.GetPoolAccountByID(ctx, acc.ID)
		if gErr != nil {
			continue
		}
		accItems = append(accItems, backupAccountItem{
			Source:          full.Source,
			AccountID:       full.AccountID,
			Nickname:        full.Nickname,
			AvatarURL:       full.AvatarURL,
			Credential:      full.Credential,
			VIPLevel:        full.VIPLevel,
			VIPLabel:        full.VIPLabel,
			VIPExpiresAt:    full.VIPExpiresAt,
			LoginValid:      full.LoginValid,
			PoolEnabled:     full.PoolEnabled,
			LastCheckedAt:   full.LastCheckedAt,
			LastRefreshedAt: full.LastRefreshedAt,
		})
	}

	sources, err := e.st.ListSourceNodes(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("读取音源节点失败: %w", err)
	}
	srcItems := make([]backupSourceItem, 0, len(sources))
	for _, s := range sources {
		full, gErr := e.st.GetSourceNodeByID(ctx, s.ID)
		if gErr != nil {
			continue
		}
		srcItems = append(srcItems, backupSourceItem{
			Node:   full,
			Secret: full.Secret,
		})
	}

	scripts, err := e.st.ListLXScripts(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("读取 LX 脚本失败: %w", err)
	}
	scriptItems := make([]backupLXScriptItem, 0, len(scripts))
	for _, sc := range scripts {
		rawCode, rErr := os.ReadFile(sc.FilePath)
		if rErr != nil || len(rawCode) == 0 {
			continue
		}
		scriptItems = append(scriptItems, backupLXScriptItem{
			Filename:          filepath.Base(sc.FilePath),
			Code:              string(rawCode),
			AllowedDomains:    sc.AllowedDomains,
			DisabledPlatforms: sc.DisabledPlatforms,
			Priority:          sc.Priority,
			Enabled:           sc.Enabled,
		})
	}

	cards, err := e.st.ListQQExperienceCards(ctx, false)
	if err != nil {
		cards = nil
	}

	payload := backupPayload{
		Version:         backupFormatVersion,
		ExportedAt:      time.Now().Unix(),
		Settings:        cfg,
		Accounts:        accItems,
		Sources:         srcItems,
		LXScripts:       scriptItems,
		ExperienceCards: cards,
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	key := pbkdf2.Key([]byte(pass), salt, pbkdf2Iterations, pbkdf2KeyLen, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, plain, []byte(backupEnvelopeMagic))

	env := EncryptedBackupEnvelope{
		Magic:      backupEnvelopeMagic,
		Version:    backupFormatVersion,
		KDF:        "pbkdf2-sha256",
		Iterations: pbkdf2Iterations,
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
		CreatedAt:  time.Now().Unix(),
	}
	return json.MarshalIndent(env, "", "  ")
}

// ImportEncryptedBackup decrypts a .xqbackup envelope and restores configuration into local SQLite.
// mode must be "merge" (default) or "overwrite".
func (e *Engine) ImportEncryptedBackup(ctx context.Context, rawEnvelope []byte, passphrase, mode string) (BackupImportSummary, error) {
	pass := strings.TrimSpace(passphrase)
	if pass == "" {
		return BackupImportSummary{}, errors.New("请输入备份解密口令")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "overwrite" {
		mode = "merge"
	}

	var env EncryptedBackupEnvelope
	if err := json.Unmarshal(rawEnvelope, &env); err != nil {
		return BackupImportSummary{}, fmt.Errorf("备份文件格式无效: %w", err)
	}
	if env.Magic != backupEnvelopeMagic || env.Version != backupFormatVersion {
		return BackupImportSummary{}, errors.New("不支持的备份文件格式或版本")
	}
	if env.Iterations < 10000 || env.Iterations > 2000000 {
		return BackupImportSummary{}, errors.New("备份加密参数异常")
	}
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil || len(salt) < 8 {
		return BackupImportSummary{}, errors.New("备份盐值无效")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return BackupImportSummary{}, errors.New("备份随机数无效")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return BackupImportSummary{}, errors.New("备份密文无效")
	}

	key := pbkdf2.Key([]byte(pass), salt, env.Iterations, pbkdf2KeyLen, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return BackupImportSummary{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return BackupImportSummary{}, err
	}
	if len(nonce) != gcm.NonceSize() {
		return BackupImportSummary{}, errors.New("备份 Nonce 长度无效")
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(backupEnvelopeMagic))
	if err != nil {
		return BackupImportSummary{}, errors.New("口令错误或备份文件已损坏")
	}

	var payload backupPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return BackupImportSummary{}, fmt.Errorf("解析备份明文失败: %w", err)
	}

	summary := BackupImportSummary{Mode: mode}

	if mode == "overwrite" {
		if existingAccounts, err := e.st.ListPoolAccounts(ctx, ""); err == nil {
			for _, acc := range existingAccounts {
				_ = e.st.DeletePoolAccount(ctx, acc.ID)
			}
		}
		if existingSources, err := e.st.ListSourceNodes(ctx, false); err == nil {
			for _, s := range existingSources {
				_ = e.st.DeleteSourceNode(ctx, s.ID)
			}
		}
		if existingScripts, err := e.st.ListLXScripts(ctx, false); err == nil {
			for _, sc := range existingScripts {
				_ = e.lxMgr.Delete(ctx, sc.ID)
			}
		}
		if existingCards, err := e.st.ListQQExperienceCards(ctx, false); err == nil {
			for _, card := range existingCards {
				_ = e.st.DeleteQQExperienceCard(ctx, card.ID)
			}
		}
	}

	// 1. Settings
	cfg := payload.Settings
	cfg.Sanitize()
	if err := e.st.SaveSettings(ctx, cfg); err != nil {
		summary.Warnings = append(summary.Warnings, "恢复系统设置失败: "+err.Error())
	} else {
		summary.SettingsRestored = true
		e.netPool.UpdateConfig(cfg.Proxies)
		if e.cacheMgr != nil {
			e.cacheMgr.SetMaxSizeMB(cfg.CacheMaxSizeMB)
		}
	}

	// 2. Accounts (re-encrypted by target device's local SecretBox)
	for _, acc := range payload.Accounts {
		_, _, uErr := e.st.UpsertPoolAccount(ctx, store.PoolAccount{
			Source:          acc.Source,
			AccountID:       acc.AccountID,
			Nickname:        acc.Nickname,
			AvatarURL:       acc.AvatarURL,
			Credential:      acc.Credential,
			VIPLevel:        acc.VIPLevel,
			VIPLabel:        acc.VIPLabel,
			VIPExpiresAt:    acc.VIPExpiresAt,
			LoginValid:      acc.LoginValid,
			PoolEnabled:     acc.PoolEnabled,
			LastCheckedAt:   acc.LastCheckedAt,
			LastRefreshedAt: acc.LastRefreshedAt,
		}, false)
		if uErr != nil {
			summary.Warnings = append(summary.Warnings, fmt.Sprintf("恢复账号 %s/%s 失败: %v", acc.Source, acc.AccountID, uErr))
			continue
		}
		summary.AccountsImported++
	}

	// 3. Source Nodes (merge deduplicates by kind+name)
	existingSourceByKey := map[string]int64{}
	if existingSources, err := e.st.ListSourceNodes(ctx, false); err == nil {
		for _, s := range existingSources {
			existingSourceByKey[s.Kind+"|"+s.Name] = s.ID
		}
	}
	for _, item := range payload.Sources {
		node := item.Node
		node.ID = existingSourceByKey[node.Kind+"|"+node.Name]
		node.Secret = item.Secret
		if _, sErr := e.st.SaveSourceNode(ctx, node, true); sErr != nil {
			summary.Warnings = append(summary.Warnings, fmt.Sprintf("恢复音源 %s 失败: %v", node.Name, sErr))
			continue
		}
		summary.SourcesImported++
	}

	// 4. LX Scripts (re-audited & persisted into local lx-scripts directory)
	existingBySHA := map[string]store.LXScript{}
	if existingScripts, err := e.st.ListLXScripts(ctx, false); err == nil {
		for _, sc := range existingScripts {
			if sc.SHA256 != "" {
				existingBySHA[sc.SHA256] = sc
			}
		}
	}
	for _, item := range payload.LXScripts {
		sum := sha256.Sum256([]byte(item.Code))
		hexSum := fmt.Sprintf("%x", sum[:])
		if prev, exists := existingBySHA[hexSum]; exists {
			prev.AllowedDomains = item.AllowedDomains
			prev.DisabledPlatforms = item.DisabledPlatforms
			prev.Priority = item.Priority
			prev.Enabled = item.Enabled && cfg.EnableLXSandbox && prev.AuditStatus != "blocked" && len(item.AllowedDomains) > 0
			if _, err := e.st.SaveLXScript(ctx, prev); err == nil {
				summary.ScriptsImported++
			}
			continue
		}
		audit := lxsandbox.AuditScript(item.Code)
		if !audit.Passed {
			summary.Warnings = append(summary.Warnings, fmt.Sprintf("跳过未通过安全审计的 LX 脚本: %s", item.Filename))
			continue
		}
		enableNow := item.Enabled && cfg.EnableLXSandbox && len(item.AllowedDomains) > 0
		sc, iErr := e.lxMgr.ImportScript(ctx, item.Filename, item.Code, item.AllowedDomains, enableNow)
		if iErr != nil {
			summary.Warnings = append(summary.Warnings, fmt.Sprintf("导入 LX 脚本 %s 失败: %v", item.Filename, iErr))
			continue
		}
		sc.DisabledPlatforms = item.DisabledPlatforms
		if item.Priority > 0 {
			sc.Priority = item.Priority
		}
		_, _ = e.st.SaveLXScript(ctx, sc)
		summary.ScriptsImported++
	}
	_ = e.lxMgr.Reload(ctx)

	// 5. VIP Experience Cards
	for _, card := range payload.ExperienceCards {
		card.ID = 0
		if _, cErr := e.st.UpsertQQExperienceCard(ctx, card); cErr != nil {
			summary.Warnings = append(summary.Warnings, fmt.Sprintf("恢复体验卡 %s 失败: %v", card.CardID, cErr))
			continue
		}
		summary.CardsImported++
	}

	return summary, nil
}
