package store

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	// Provision GoSuxin's suxin_member table for dual-track auth tests.
	_, err = db.Exec(`CREATE TABLE suxin_member (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		tenant_id int NOT NULL DEFAULT 1,
		username varchar(32) DEFAULT '',
		name varchar(50) NOT NULL DEFAULT '',
		nickname varchar(50) DEFAULT '',
		remark varchar(255) NOT NULL DEFAULT '',
		password varchar(32) DEFAULT '',
		salt varchar(30) DEFAULT '',
		email varchar(100) DEFAULT '',
		mobile varchar(11) DEFAULT '',
		avatar varchar(255) DEFAULT '',
		level int NOT NULL DEFAULT 0,
		sex int NOT NULL DEFAULT 0,
		money decimal(10,2) NOT NULL DEFAULT 0,
		score int NOT NULL DEFAULT 0,
		successions int NOT NULL DEFAULT 1,
		maxsuccessions int NOT NULL DEFAULT 1,
		prevtime bigint DEFAULT NULL,
		logintime bigint DEFAULT NULL,
		loginip varchar(50) DEFAULT NULL,
		loginfailure int NOT NULL DEFAULT 0,
		status int NOT NULL DEFAULT 0,
		created_at datetime DEFAULT NULL,
		updated_at datetime DEFAULT NULL
	)`)
	if err != nil {
		t.Fatalf("create suxin_member: %v", err)
	}
	st := New(db, DialectSQLite, "suxin_", "test-master-secret-key-123456")
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Verify migration is idempotent.
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	return st
}

func TestStoreAccountsPlaylistsMembersAndLogs(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	// 1. Settings round-trip & zero-JS-first default / legacy migration.
	cfg, err := st.GetSettings(ctx)
	if err != nil || cfg.EnableLXSandbox || cfg.PlaybackPriorityPolicy != "zero_js_first" || len(cfg.ProviderOrder) == 0 || cfg.ProviderOrder[0] != "lxserver" {
		t.Fatalf("expected safe zero_js_first defaults, got %+v err=%v", cfg, err)
	}
	// Simulate legacy untouched DB row (old default order without playbackPriorityPolicy) -> auto-migrates to zero_js_first.
	_, err = st.DB().ExecContext(ctx, `INSERT INTO suxin_music_settings (setting_key, setting_value, updated_at) VALUES ('plugin_settings', '{"providerOrder":["account_pool","http_template","lx_sandbox","lxserver"]}', 1)`)
	if err != nil {
		t.Fatalf("insert legacy settings: %v", err)
	}
	migrated, err := st.GetSettings(ctx)
	if err != nil || migrated.PlaybackPriorityPolicy != "zero_js_first" || migrated.ProviderOrder[0] != "lxserver" {
		t.Fatalf("expected legacy default to migrate to zero_js_first, got %+v err=%v", migrated, err)
	}
	cfg.DefaultTheme = "violet"
	cfg.PublicAPIRequireAuth = true
	if err := st.SaveSettings(ctx, cfg); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	cfg2, _ := st.GetSettings(ctx)
	if cfg2.DefaultTheme != "violet" || !cfg2.PublicAPIRequireAuth || cfg2.PlaybackPriorityPolicy != "zero_js_first" {
		t.Fatalf("classic violet theme should persist natively: %+v", cfg2)
	}
	cfg2.DefaultTheme = "graphite"
	if err := st.SaveSettings(ctx, cfg2); err != nil {
		t.Fatalf("save graphite theme: %v", err)
	}
	cfg3, _ := st.GetSettings(ctx)
	if cfg3.DefaultTheme != "graphite" {
		t.Fatalf("expected Codex-Manager graphite theme to persist, got %+v", cfg3)
	}
	cfg3.DefaultTheme = "cyber"
	if err := st.SaveSettings(ctx, cfg3); err != nil {
		t.Fatalf("save cyber theme: %v", err)
	}
	cfg4, _ := st.GetSettings(ctx)
	if cfg4.DefaultTheme != "cyber" {
		t.Fatalf("expected NekoGravity cyber theme to persist, got %+v", cfg4)
	}

	// 2. Pool account encryption, VIP selection & accessKey verification.
	_, rawKey, err := st.UpsertPoolAccount(ctx, PoolAccount{
		Source:      "qq",
		AccountID:   "123456789",
		Nickname:    "VIP Tester",
		Credential:  PlatformCredential{UIN: "123456789", QMKeyst: "secret-qm-key"},
		VIPLevel:    2,
		VIPExpiresAt: 1999999999,
		LoginValid:  true,
		PoolEnabled: true,
	}, true)
	if err != nil || rawKey == "" {
		t.Fatalf("upsert pool account: %v", err)
	}
	best, ok, err := st.SelectBestPoolAccount(ctx, "tx")
	if err != nil || !ok || best.Credential.QMKeyst != "secret-qm-key" {
		t.Fatalf("select best pool account failed: ok=%v err=%v", ok, err)
	}
	if best.MaskedAccountID == "123456789" {
		t.Fatalf("expected masked account ID, got raw %s", best.MaskedAccountID)
	}
	_, verified, err := st.VerifyClientAccessKey(ctx, "qq", "123456789", rawKey)
	if err != nil || !verified {
		t.Fatalf("expected valid client accessKey")
	}

	// 3. Member registration, login token & Subsonic verification.
	mem, err := st.RegisterMember(ctx, "alice", "secret123", "Alice", "a@example.com")
	if err != nil || mem.ID == 0 {
		t.Fatalf("register member: %v", err)
	}
	_, tok, err := st.AuthenticateMember(ctx, "alice", "secret123", "127.0.0.1")
	if err != nil || tok == "" {
		t.Fatalf("authenticate member: %v", err)
	}
	m2, ok, err := st.VerifyMemberToken(ctx, tok)
	if err != nil || !ok || m2.Username != "alice" {
		t.Fatalf("verify member token failed: ok=%v err=%v", ok, err)
	}
	_, subOK, err := st.VerifySubsonicCredentials(ctx, "alice", "secret123", "", "")
	if err != nil || !subOK {
		t.Fatalf("verify subsonic plain failed: ok=%v err=%v", subOK, err)
	}

	// 4. Mixed-source playlists + dedup + recent plays.
	pl, err := st.CreatePlaylist(ctx, "member", "1", "跨平台歌单", PlaylistKindCustom, 10)
	if err != nil {
		t.Fatalf("create playlist: %v", err)
	}
	added, skipped, err := st.AddTracksToPlaylist(ctx, pl.ID, []domain.Track{
		{Source: "qq", ID: "1001", Name: "晴天", Artists: []string{"周杰伦"}},
		{Source: "kg", ID: "abcdehash", Name: "星辰大海", Artists: []string{"黄霄云"}, Meta: map[string]string{"hash": "abcdehash"}},
		{Source: "tx", ID: "1001", Name: "晴天", Artists: []string{"周杰伦"}}, // duplicate of qq:1001
	})
	if err != nil || added != 2 || skipped != 1 {
		t.Fatalf("expected added=2 skipped=1, got added=%d skipped=%d err=%v", added, skipped, err)
	}
	if err := st.RecordRecentPlay(ctx, "member", "1", domain.Track{Source: "wy", ID: "555", Name: "稻香"}); err != nil {
		t.Fatalf("record recent play: %v", err)
	}
	tracks, err := st.GetPlaylistTracks(ctx, pl.ID, false)
	if err != nil || len(tracks) != 2 || tracks[1].Meta["hash"] != "abcdehash" {
		t.Fatalf("unexpected playlist tracks: %+v err=%v", tracks, err)
	}

	// 5. Resolve telemetry overview.
	_ = st.InsertResolveLog(ctx, ResolveLog{
		Source: "tx", TrackID: "1001", TrackName: "晴天",
		RequestedQuality: "flac", ResolvedProvider: "account_pool", ResolvedSource: "tx", ResolvedQuality: "flac",
		Success: true, LatencyMs: 120,
	})
	ov, err := st.GetResolveOverview(ctx)
	if err != nil || ov.Total24h != 1 || ov.Success24h != 1 {
		t.Fatalf("unexpected overview: %+v err=%v", ov, err)
	}
}
