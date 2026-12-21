package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/presets"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func TestBuiltinManifestMatchesRepoConfigAndCoversSixPlatforms(t *testing.T) {
	repoFile := filepath.Join("..", "..", "..", "..", "config", "zero_js_sources.json")
	repoBytes, err := os.ReadFile(repoFile)
	if err != nil {
		t.Fatalf("read repo config/zero_js_sources.json failed: %v", err)
	}
	embeddedBytes := presets.BuiltinZeroJSRaw()
	if sha256.Sum256(bytes.ReplaceAll(repoBytes, []byte("\r\n"), []byte("\n"))) !=
		sha256.Sum256(bytes.ReplaceAll(embeddedBytes, []byte("\r\n"), []byte("\n"))) {
		t.Fatalf("config/zero_js_sources.json drifted from core/internal/xiaoqimusic/presets/zero_js_sources.json")
	}

	manifest, err := presets.BuiltinZeroJSManifest()
	if err != nil {
		t.Fatalf("parse builtin manifest failed: %v", err)
	}
	if len(manifest.Sources) != 12 {
		t.Fatalf("expected 12 healthy zero-JS sources, got %d", len(manifest.Sources))
	}
	covered := map[string]bool{}
	for idx, spec := range manifest.Sources {
		node, err := spec.ToSourceNode((idx + 1) * 10)
		if err != nil {
			t.Fatalf("source %d (%s) invalid: %v", idx, spec.Name, err)
		}
		if node.Secret != "" {
			t.Fatalf("public manifest must never include secrets")
		}
		for _, p := range node.Platforms {
			covered[p] = true
		}
	}
	for _, reqPlat := range []string{"kw", "tx", "wy", "kg", "mg", "qs"} {
		if !covered[reqPlat] {
			t.Fatalf("missing platform %s in builtin zero-JS manifest", reqPlat)
		}
	}
}

func TestNormalizeZeroJSSyncURL(t *testing.T) {
	got, err := NormalizeZeroJSSyncURL("https://github.com/suxinwl/XiaoQiMusic_BD/blob/main/config/zero_js_sources.json")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	want := "https://raw.githubusercontent.com/suxinwl/XiaoQiMusic_BD/main/config/zero_js_sources.json"
	if got != want {
		t.Fatalf("blob normalization mismatch: got=%s want=%s", got, want)
	}

	if _, err := NormalizeZeroJSSyncURL("file:///etc/passwd"); err == nil {
		t.Fatalf("expected file:// scheme rejection")
	}
	if _, err := NormalizeZeroJSSyncURL("javascript:alert(1)"); err == nil {
		t.Fatalf("expected javascript: scheme rejection")
	}
}

func TestSyncZeroJSSourcesMergeReplaceExportAndSeed(t *testing.T) {
	_, st := setupTestAPI(t)
	ctx := context.Background()

	// 1. Fresh install seed runs once and adds 12 nodes
	seeded, err := SeedBuiltinZeroJSSourcesIfEmpty(ctx, st)
	if err != nil || seeded != 12 {
		t.Fatalf("expected 12 seeded nodes, got %d (err=%v)", seeded, err)
	}
	// Delete one node and re-run seed -> should NOT re-add because ZeroJSBuiltinSeeded=true
	nodes, _ := st.ListSourceNodes(ctx, false)
	_ = st.DeleteSourceNode(ctx, nodes[0].ID)
	seededAgain, err := SeedBuiltinZeroJSSourcesIfEmpty(ctx, st)
	if err != nil || seededAgain != 0 {
		t.Fatalf("expected 0 seeded on second run, got %d (err=%v)", seededAgain, err)
	}

	// Add a custom user http_template node with a private secret + an external lxserver node
	customHTTP, err := st.SaveSourceNode(ctx, store.SourceNode{
		Name:           "我的自建私有源",
		Kind:           store.SourceKindHTTPTemplate,
		Mode:           store.SourceModePlaybackOnly,
		BaseURL:        "https://private.example.com",
		Secret:         "super-private-api-key-999",
		Platforms:      []string{"tx"},
		AllowedDomains: []string{"private.example.com"},
		Priority:       5,
		Enabled:        true,
		Template: &store.HTTPTemplateConfig{
			Method:          "GET",
			URLTemplate:     "https://private.example.com/url?id={songId}&k={apiKey}",
			Headers:         map[string]string{"Authorization": "Bearer hardcoded-secret", "X-Api-Key": "{apiKey}", "Referer": "https://music.example.com/"},
			ResponseURLPath: "data.url",
		},
	}, true)
	if err != nil {
		t.Fatalf("save custom http node failed: %v", err)
	}
	if _, err := st.SaveSourceNode(ctx, store.SourceNode{
		Name:      "外部 LXServer",
		Kind:      store.SourceKindLXServerREST,
		Mode:      store.SourceModeMetadataAndPlayback,
		BaseURL:   "https://lx.example.com",
		Platforms: []string{"tx"},
		Priority:  99,
		Enabled:   true,
	}, true); err != nil {
		t.Fatalf("save lxserver node failed: %v", err)
	}

	// 2. Serve remote JSON via httptest.Server (including updated custom node name without secret)
	remotePayload := map[string]any{
		"schemaVersion": 1,
		"updatedAt":     "2026-12-21T14:00:00+08:00",
		"sources": []map[string]any{
			{
				"name":           "我的自建私有源",
				"kind":           "http_template",
				"platforms":      []string{"tx", "wy"},
				"allowedDomains": []string{"private.example.com"},
				"priority":       6,
				"template": map[string]any{
					"method":          "GET",
					"urlTemplate":     "https://private.example.com/v2/url?id={songId}&k={apiKey}",
					"responseUrlPath": "data.url",
				},
			},
			{
				"name":           "远端新增测试源",
				"kind":           "http_template",
				"platforms":      []string{"kw"},
				"allowedDomains": []string{"remote.example.com"},
				"priority":       15,
				"template": map[string]any{
					"method":          "GET",
					"urlTemplate":     "https://remote.example.com/play?id={songId}",
					"responseUrlPath": "url",
				},
			},
		},
	}
	remoteBytes, _ := json.Marshal(remotePayload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(remoteBytes)
	}))
	defer srv.Close()

	netPool := media.NewTransportPool(store.ProxyConfig{})
	netPool.SetAllowLoopbackForTest(true)

	// 3. Merge sync: updates existing node (preserving secret!) + inserts 1 new, keeps other 11 + lxserver
	mergeRes, err := SyncZeroJSSources(ctx, st, netPool, ZeroJSSyncOptions{
		URL:     srv.URL + "/zero_js_sources.json",
		Mode:    "merge",
		SaveURL: true,
	})
	if err != nil {
		t.Fatalf("merge sync failed: %v", err)
	}
	if mergeRes.Inserted != 1 || mergeRes.Updated != 1 || mergeRes.Removed != 0 {
		t.Fatalf("unexpected merge counts: %+v", mergeRes)
	}
	reloadedCustom, err := st.GetSourceNodeByID(ctx, customHTTP.ID)
	if err != nil || reloadedCustom.Secret != "super-private-api-key-999" {
		t.Fatalf("merge sync must preserve existing node secret! got=%q err=%v", reloadedCustom.Secret, err)
	}
	cfg, _ := st.GetSettings(ctx)
	if cfg.ZeroJSSyncURL != srv.URL+"/zero_js_sources.json" {
		t.Fatalf("expected custom URL persisted, got %q", cfg.ZeroJSSyncURL)
	}

	// 4. Replace sync: keeps only remote 2 http_template nodes, deletes old 11 http_template, preserves lxserver!
	repRes, err := SyncZeroJSSources(ctx, st, netPool, ZeroJSSyncOptions{
		URL:  srv.URL + "/zero_js_sources.json",
		Mode: "replace",
	})
	if err != nil {
		t.Fatalf("replace sync failed: %v", err)
	}
	if repRes.Removed != 11 || repRes.Updated != 2 || repRes.Inserted != 0 {
		t.Fatalf("unexpected replace counts: inserted=%d updated=%d removed=%d", repRes.Inserted, repRes.Updated, repRes.Removed)
	}
	allAfter, _ := st.ListSourceNodes(ctx, false)
	if len(allAfter) != 3 { // 2 http_template + 1 lxserver_rest preserved
		t.Fatalf("expected 3 total nodes (2 http + 1 lxserver), got %d", len(allAfter))
	}

	// 5. Export strips secrets & hardcoded Authorization headers while keeping safe Referer and {apiKey}
	// Restore hardcoded Authorization on custom node to test export redaction
	reloadedCustom.Template.Headers = map[string]string{
		"Authorization": "Bearer super-secret-leak",
		"X-Api-Key":     "{apiKey}",
		"Referer":       "https://music.example.com/",
	}
	_, _ = st.SaveSourceNode(ctx, reloadedCustom, false)

	exported, err := ExportZeroJSManifest(ctx, st)
	if err != nil {
		t.Fatalf("export failed: %v", err)
	}
	rawExport, _ := json.Marshal(exported)
	if strings.Contains(string(rawExport), "super-private-api-key-999") || strings.Contains(string(rawExport), "super-secret-leak") {
		t.Fatalf("export leaked secret! %s", string(rawExport))
	}
	if !strings.Contains(string(rawExport), "{apiKey}") || !strings.Contains(string(rawExport), "https://music.example.com/") {
		t.Fatalf("export stripped safe headers/template placeholders: %s", string(rawExport))
	}
}
