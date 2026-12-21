package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func TestLocalEngineLifecycleAuthBackupAndLanIsolation(t *testing.T) {
	dataDir := t.TempDir()
	eng := &Engine{}
	st, err := eng.Start(StartConfig{
		DataDir:          dataDir,
		EnableBackground: false,
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer eng.Stop()

	if !st.OK || !st.Running || st.Port <= 0 || st.AdminToken == "" {
		t.Fatalf("unexpected start status: %+v", st)
	}

	httpClient := &http.Client{Timeout: 5 * time.Second}

	// 1. Public healthz endpoint works without admin token.
	resp, err := httpClient.Get(st.BaseURL + "/healthz")
	if err != nil {
		t.Fatalf("GET healthz failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on healthz, got %d", resp.StatusCode)
	}

	// 2. Admin endpoint MUST reject missing or invalid X-Local-Admin-Token.
	respNoTok, err := httpClient.Get(st.AdminBaseURL + "/overview")
	if err != nil {
		t.Fatalf("GET admin overview without token failed: %v", err)
	}
	respNoTok.Body.Close()
	if respNoTok.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without admin token, got %d", respNoTok.StatusCode)
	}

	// 3. Admin endpoint succeeds with valid X-Local-Admin-Token.
	req, _ := http.NewRequest(http.MethodGet, st.AdminBaseURL+"/overview", nil)
	req.Header.Set(adminTokenHeader, st.AdminToken)
	respOK, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("GET admin overview with token failed: %v", err)
	}
	respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with admin token, got %d", respOK.StatusCode)
	}

	// 4. Seed account + source + settings, export encrypted backup, test wrong passphrase, then import into a fresh engine.
	ctx := context.Background()
	cfg, _ := eng.st.GetSettings(ctx)
	cfg.DefaultQuality = "master"
	cfg.EnableLXSandbox = true
	if err := eng.st.SaveSettings(ctx, cfg); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	_, _, err = eng.st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source:      "tx",
		AccountID:   "1008611",
		Nickname:    "本地测试VIP",
		LoginValid:  true,
		PoolEnabled: true,
		VIPLevel:    2,
		VIPLabel:    "豪华绿钻",
		Credential: store.PlatformCredential{
			UIN:          "1008611",
			QMKeyst:      "secret_keyst_value",
			RefreshToken: "secret_refresh_value",
		},
	}, true)
	if err != nil {
		t.Fatalf("UpsertPoolAccount failed: %v", err)
	}
	_, err = eng.st.SaveSourceNode(ctx, store.SourceNode{
		Name:           "测试零JS音源",
		Kind:           store.SourceKindHTTPTemplate,
		Mode:           store.SourceModePlaybackOnly,
		Platforms:      []string{"tx", "wy"},
		AllowedDomains: []string{"api.example.com"},
		Secret:         "super-secret-api-key",
		Enabled:        true,
		Priority:       10,
		Template: &store.HTTPTemplateConfig{
			Method:          "GET",
			URLTemplate:     "https://api.example.com/url?id={id}&key={apiKey}",
			ResponseURLPath: "data.url",
		},
	}, true)
	if err != nil {
		t.Fatalf("SaveSourceNode failed: %v", err)
	}

	backupBytes, err := eng.ExportEncryptedBackup(ctx, "StrongPass123!")
	if err != nil {
		t.Fatalf("ExportEncryptedBackup failed: %v", err)
	}
	if bytes.Contains(backupBytes, []byte("secret_keyst_value")) || bytes.Contains(backupBytes, []byte("super-secret-api-key")) {
		t.Fatal("backup payload leaked plaintext secret!")
	}

	// Restore into brand-new engine with independent dataDir & SecretBox.
	eng2 := &Engine{}
	st2, err := eng2.Start(StartConfig{
		DataDir:          t.TempDir(),
		EnableBackground: false,
	})
	if err != nil {
		t.Fatalf("Start eng2 failed: %v", err)
	}
	defer eng2.Stop()

	// Wrong passphrase MUST fail.
	if _, err := eng2.ImportEncryptedBackup(ctx, backupBytes, "WrongPass999", "overwrite"); err == nil {
		t.Fatal("expected error with wrong passphrase")
	}

	// Correct passphrase succeeds and preserves decrypted credentials under target SecretBox.
	summary, err := eng2.ImportEncryptedBackup(ctx, backupBytes, "StrongPass123!", "overwrite")
	if err != nil {
		t.Fatalf("ImportEncryptedBackup failed: %v", err)
	}
	if !summary.SettingsRestored || summary.AccountsImported != 1 || summary.SourcesImported != 13 {
		t.Fatalf("unexpected import summary: %+v", summary)
	}
	restoredCfg, _ := eng2.st.GetSettings(ctx)
	if restoredCfg.DefaultQuality != "master" {
		t.Fatalf("expected restored quality master, got %s", restoredCfg.DefaultQuality)
	}
	restoredAcc, err := eng2.st.GetPoolAccountByKey(ctx, "tx", "1008611")
	if err != nil || restoredAcc.Credential.QMKeyst != "secret_keyst_value" {
		t.Fatalf("restored account credential mismatch: err=%v cred=%+v", err, restoredAcc.Credential)
	}
	restoredSources, _ := eng2.st.ListSourceNodes(ctx, false)
	if len(restoredSources) != 13 {
		t.Fatalf("expected 13 restored sources (12 built-in + 1 custom), got %d", len(restoredSources))
	}
	var customID int64
	for _, s := range restoredSources {
		if s.Name == "测试零JS音源" {
			customID = s.ID
			break
		}
	}
	if customID == 0 {
		t.Fatalf("custom TestZeroJS source not found in restored sources")
	}
	fullSrc, _ := eng2.st.GetSourceNodeByID(ctx, customID)
	if fullSrc.Secret != "super-secret-api-key" {
		t.Fatalf("restored source secret mismatch: %q", fullSrc.Secret)
	}

	// 5. Optional LAN server exposes /music/healthz but strictly hides /admin/xiaoqimusic/*.
	lanStatus, err := eng2.SetLanShare(true, 18921)
	if err != nil {
		t.Fatalf("SetLanShare(true) failed: %v", err)
	}
	if !lanStatus.Enabled || lanStatus.Port != 18921 {
		t.Fatalf("unexpected lan status: %+v", lanStatus)
	}
	lanHealth, err := httpClient.Get("http://127.0.0.1:18921/music/healthz")
	if err != nil {
		t.Fatalf("LAN healthz failed: %v", err)
	}
	lanHealth.Body.Close()
	if lanHealth.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on LAN healthz, got %d", lanHealth.StatusCode)
	}
	lanAdminReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:18921/admin/xiaoqimusic/overview", nil)
	lanAdminReq.Header.Set(adminTokenHeader, st2.AdminToken)
	lanAdminResp, err := httpClient.Do(lanAdminReq)
	if err != nil {
		t.Fatalf("LAN admin request failed: %v", err)
	}
	lanAdminResp.Body.Close()
	if lanAdminResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for /admin on LAN server, got %d", lanAdminResp.StatusCode)
	}

	// 6. EnsureListener recovers cleanly even if underlying loopback listener is closed.
	eng2.mu.Lock()
	_ = eng2.loopLn.Close()
	eng2.mu.Unlock()
	recovered, err := eng2.EnsureListener()
	if err != nil || !recovered.OK || recovered.Port <= 0 {
		t.Fatalf("EnsureListener recovery failed: err=%v status=%+v", err, recovered)
	}
	checkResp, err := httpClient.Get(fmt.Sprintf("http://127.0.0.1:%d/music/healthz", recovered.Port))
	if err != nil {
		t.Fatalf("healthz after recovery failed: %v", err)
	}
	var healthBody map[string]any
	_ = json.NewDecoder(checkResp.Body).Decode(&healthBody)
	checkResp.Body.Close()
	if checkResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 after EnsureListener recovery, got %d", checkResp.StatusCode)
	}
}
