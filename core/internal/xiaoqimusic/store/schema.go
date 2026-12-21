package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Dialect represents the active SQL backend (GoSuxin supports SQLite, MySQL 5.7, and MySQL 8.0).
type Dialect string

const (
	DialectSQLite Dialect = "sqlite"
	DialectMySQL  Dialect = "mysql"
)

// Store wraps GoSuxin's shared *sql.DB (or a test SQLite *sql.DB) with dual-dialect migrations
// and encrypted secret storage.
type Store struct {
	db      *sql.DB
	dialect Dialect
	prefix  string
	box     *SecretBox
}

// New creates a Store bound to an existing *sql.DB, SQL dialect, table prefix (default "suxin_"),
// and master secret for encrypting stored credentials.
func New(db *sql.DB, dialect Dialect, prefix, masterSecret string) *Store {
	if strings.TrimSpace(prefix) == "" {
		prefix = "suxin_"
	}
	if dialect == "" {
		dialect = DialectSQLite
	}
	return &Store{
		db:      db,
		dialect: dialect,
		prefix:  prefix,
		box:     NewSecretBox(masterSecret),
	}
}

// DB exposes the underlying *sql.DB.
func (st *Store) DB() *sql.DB { return st.db }

// Dialect returns the active SQL dialect.
func (st *Store) Dialect() Dialect { return st.dialect }

// Box returns the credential SecretBox.
func (st *Store) Box() *SecretBox { return st.box }

func (st *Store) table(name string) string {
	return st.prefix + name
}

func isNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}

func (st *Store) autoIncPK() string {
	if st.dialect == DialectMySQL {
		return "BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY"
	}
	return "INTEGER PRIMARY KEY AUTOINCREMENT"
}

func (st *Store) tableSuffix() string {
	if st.dialect == DialectMySQL {
		return " ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci"
	}
	return ""
}

// Migrate idempotently creates all music_* tables and indexes without ever dropping user data.
func (st *Store) Migrate(ctx context.Context) error {
	pk := st.autoIncPK()
	sfx := st.tableSuffix()

	stmts := []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			tenant_id BIGINT NOT NULL DEFAULT 1,
			username VARCHAR(64) NOT NULL UNIQUE,
			name VARCHAR(128) NOT NULL DEFAULT '',
			nickname VARCHAR(128) NOT NULL DEFAULT '',
			remark VARCHAR(255) NOT NULL DEFAULT '',
			password VARCHAR(128) NOT NULL DEFAULT '',
			salt VARCHAR(32) NOT NULL DEFAULT '',
			email VARCHAR(128) NOT NULL DEFAULT '',
			mobile VARCHAR(32) NOT NULL DEFAULT '',
			avatar VARCHAR(512) NOT NULL DEFAULT '',
			level INT NOT NULL DEFAULT 0,
			sex INT NOT NULL DEFAULT 0,
			money DOUBLE NOT NULL DEFAULT 0,
			score INT NOT NULL DEFAULT 0,
			successions INT NOT NULL DEFAULT 1,
			maxsuccessions INT NOT NULL DEFAULT 1,
			prevtime BIGINT NOT NULL DEFAULT 0,
			logintime BIGINT NOT NULL DEFAULT 0,
			loginip VARCHAR(64) NOT NULL DEFAULT '',
			loginfailure INT NOT NULL DEFAULT 0,
			status INT NOT NULL DEFAULT 0,
			created_at VARCHAR(32) NOT NULL DEFAULT '',
			updated_at VARCHAR(32) NOT NULL DEFAULT ''
		)%s`, st.table("member"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			setting_key VARCHAR(100) NOT NULL PRIMARY KEY,
			setting_value TEXT NOT NULL,
			updated_at BIGINT NOT NULL DEFAULT 0
		)%s`, st.table("music_settings"), sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			source VARCHAR(24) NOT NULL,
			account_id VARCHAR(128) NOT NULL,
			nickname VARCHAR(128) NOT NULL DEFAULT '',
			avatar_url VARCHAR(512) NOT NULL DEFAULT '',
			cred_encrypted TEXT NOT NULL,
			access_key_hash VARCHAR(64) NOT NULL DEFAULT '',
			vip_level INT NOT NULL DEFAULT 0,
			vip_label VARCHAR(64) NOT NULL DEFAULT '',
			vip_expires_at BIGINT NOT NULL DEFAULT 0,
			login_valid INT NOT NULL DEFAULT 1,
			pool_enabled INT NOT NULL DEFAULT 1,
			owner_member_id BIGINT NOT NULL DEFAULT 0,
			last_checked_at BIGINT NOT NULL DEFAULT 0,
			last_refreshed_at BIGINT NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL,
			created_at BIGINT NOT NULL DEFAULT 0,
			updated_at BIGINT NOT NULL DEFAULT 0,
			UNIQUE (source, account_id)
		)%s`, st.table("music_pool_accounts"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			name VARCHAR(128) NOT NULL,
			kind VARCHAR(32) NOT NULL,
			mode VARCHAR(32) NOT NULL DEFAULT 'metadata_and_playback',
			base_url VARCHAR(512) NOT NULL DEFAULT '',
			username VARCHAR(128) NOT NULL DEFAULT '',
			secret_encrypted TEXT NOT NULL,
			platforms_json TEXT NOT NULL,
			allowed_domains_json TEXT NOT NULL,
			template_json TEXT NOT NULL,
			priority INT NOT NULL DEFAULT 100,
			enabled INT NOT NULL DEFAULT 1,
			timeout_ms INT NOT NULL DEFAULT 6000,
			proxy_group VARCHAR(32) NOT NULL DEFAULT 'source',
			health_status VARCHAR(32) NOT NULL DEFAULT 'unknown',
			last_latency_ms INT NOT NULL DEFAULT 0,
			last_checked_at BIGINT NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL,
			created_at BIGINT NOT NULL DEFAULT 0,
			updated_at BIGINT NOT NULL DEFAULT 0
		)%s`, st.table("music_source_nodes"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			script_key VARCHAR(64) NOT NULL UNIQUE,
			name VARCHAR(128) NOT NULL,
			version VARCHAR(64) NOT NULL DEFAULT '',
			author VARCHAR(128) NOT NULL DEFAULT '',
			description VARCHAR(512) NOT NULL DEFAULT '',
			homepage VARCHAR(512) NOT NULL DEFAULT '',
			file_path VARCHAR(512) NOT NULL,
			sha256 VARCHAR(64) NOT NULL DEFAULT '',
			supported_sources_json TEXT NOT NULL,
			disabled_platforms_json TEXT NOT NULL,
			allowed_domains_json TEXT NOT NULL,
			audit_status VARCHAR(32) NOT NULL DEFAULT 'pending',
			audit_report_json TEXT NOT NULL,
			priority INT NOT NULL DEFAULT 100,
			enabled INT NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL,
			created_at BIGINT NOT NULL DEFAULT 0,
			updated_at BIGINT NOT NULL DEFAULT 0
		)%s`, st.table("music_lx_scripts"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			owner_type VARCHAR(24) NOT NULL DEFAULT 'member',
			owner_id VARCHAR(128) NOT NULL,
			name VARCHAR(128) NOT NULL,
			cover_url VARCHAR(512) NOT NULL DEFAULT '',
			kind VARCHAR(24) NOT NULL DEFAULT 'custom',
			sort_order INT NOT NULL DEFAULT 0,
			created_at BIGINT NOT NULL DEFAULT 0,
			updated_at BIGINT NOT NULL DEFAULT 0
		)%s`, st.table("music_playlists"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			playlist_id BIGINT NOT NULL,
			source VARCHAR(24) NOT NULL,
			track_id VARCHAR(128) NOT NULL,
			media_mid VARCHAR(128) NOT NULL DEFAULT '',
			title_snapshot VARCHAR(255) NOT NULL DEFAULT '',
			artist_snapshot VARCHAR(255) NOT NULL DEFAULT '',
			album_snapshot VARCHAR(255) NOT NULL DEFAULT '',
			cover_url VARCHAR(512) NOT NULL DEFAULT '',
			duration_sec INT NOT NULL DEFAULT 0,
			has_mv INT NOT NULL DEFAULT 0,
			mv_vid VARCHAR(128) NOT NULL DEFAULT '',
			meta_json TEXT NOT NULL,
			sort_order INT NOT NULL DEFAULT 0,
			added_at BIGINT NOT NULL DEFAULT 0,
			UNIQUE (playlist_id, source, track_id)
		)%s`, st.table("music_playlist_items"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			platform VARCHAR(32) NOT NULL,
			version VARCHAR(64) NOT NULL,
			build_number INT NOT NULL DEFAULT 0,
			notes TEXT NOT NULL,
			urls_json TEXT NOT NULL,
			published_at BIGINT NOT NULL DEFAULT 0,
			created_at BIGINT NOT NULL DEFAULT 0,
			UNIQUE (platform, build_number)
		)%s`, st.table("music_app_releases"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			source VARCHAR(24) NOT NULL,
			track_id VARCHAR(128) NOT NULL,
			track_name VARCHAR(255) NOT NULL DEFAULT '',
			requested_quality VARCHAR(32) NOT NULL DEFAULT '',
			resolved_provider VARCHAR(64) NOT NULL DEFAULT '',
			resolved_source VARCHAR(24) NOT NULL DEFAULT '',
			resolved_quality VARCHAR(32) NOT NULL DEFAULT '',
			matched_cross_source INT NOT NULL DEFAULT 0,
			from_cache INT NOT NULL DEFAULT 0,
			success INT NOT NULL DEFAULT 0,
			latency_ms BIGINT NOT NULL DEFAULT 0,
			reason VARCHAR(255) NOT NULL DEFAULT '',
			attempts_json TEXT NOT NULL,
			created_at BIGINT NOT NULL DEFAULT 0
		)%s`, st.table("music_resolve_logs"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			member_id BIGINT NOT NULL,
			token_hash VARCHAR(64) NOT NULL UNIQUE,
			token_label VARCHAR(64) NOT NULL DEFAULT 'web',
			subsonic_secret_encrypted TEXT NOT NULL,
			expires_at BIGINT NOT NULL DEFAULT 0,
			last_used_at BIGINT NOT NULL DEFAULT 0,
			created_at BIGINT NOT NULL DEFAULT 0
		)%s`, st.table("music_member_tokens"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			card_id VARCHAR(128) NOT NULL UNIQUE,
			source VARCHAR(16) NOT NULL DEFAULT 'tx',
			card_kind VARCHAR(32) NOT NULL DEFAULT 'qq_free_card',
			issuer_account_id BIGINT NOT NULL DEFAULT 0,
			auto_generated INT NOT NULL DEFAULT 0,
			expires_at BIGINT NOT NULL DEFAULT 0,
			raw_link TEXT NOT NULL,
			source_code INT NOT NULL DEFAULT 0,
			from_label VARCHAR(128) NOT NULL DEFAULT '',
			title VARCHAR(255) NOT NULL DEFAULT '',
			owner_uin VARCHAR(64) NOT NULL DEFAULT '',
			owner_nickname VARCHAR(128) NOT NULL DEFAULT '',
			total_quota INT NOT NULL DEFAULT 0,
			left_quota INT NOT NULL DEFAULT -1,
			status VARCHAR(32) NOT NULL DEFAULT 'active',
			enabled INT NOT NULL DEFAULT 1,
			priority INT NOT NULL DEFAULT 100,
			last_checked_at BIGINT NOT NULL DEFAULT 0,
			last_claimed_at BIGINT NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL,
			created_at BIGINT NOT NULL DEFAULT 0,
			updated_at BIGINT NOT NULL DEFAULT 0
		)%s`, st.table("music_qq_experience_cards"), pk, sfx),

		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			source VARCHAR(16) NOT NULL DEFAULT 'tx',
			card_db_id BIGINT NOT NULL DEFAULT 0,
			card_id VARCHAR(128) NOT NULL,
			account_db_id BIGINT NOT NULL,
			account_uin VARCHAR(64) NOT NULL,
			account_nickname VARCHAR(128) NOT NULL DEFAULT '',
			claim_month VARCHAR(7) NOT NULL,
			status VARCHAR(32) NOT NULL,
			trigger_mode VARCHAR(24) NOT NULL DEFAULT 'manual',
			vip_expires_at BIGINT NOT NULL DEFAULT 0,
			error_code INT NOT NULL DEFAULT 0,
			message TEXT NOT NULL,
			created_at BIGINT NOT NULL DEFAULT 0
		)%s`, st.table("music_qq_experience_claims"), pk, sfx),
	}

	for _, stmt := range stmts {
		if _, err := st.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrate xiaoqi-music schema: %w", err)
		}
	}

	// Best-effort idempotent column additions for upgrades from v1.3.4 (ignore duplicate column errors).
	alters := []string{
		fmt.Sprintf("ALTER TABLE %s ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT 'tx'", st.table("music_qq_experience_cards")),
		fmt.Sprintf("ALTER TABLE %s ADD COLUMN card_kind VARCHAR(32) NOT NULL DEFAULT 'qq_free_card'", st.table("music_qq_experience_cards")),
		fmt.Sprintf("ALTER TABLE %s ADD COLUMN issuer_account_id BIGINT NOT NULL DEFAULT 0", st.table("music_qq_experience_cards")),
		fmt.Sprintf("ALTER TABLE %s ADD COLUMN auto_generated INT NOT NULL DEFAULT 0", st.table("music_qq_experience_cards")),
		fmt.Sprintf("ALTER TABLE %s ADD COLUMN expires_at BIGINT NOT NULL DEFAULT 0", st.table("music_qq_experience_cards")),
		fmt.Sprintf("ALTER TABLE %s ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT 'tx'", st.table("music_qq_experience_claims")),
	}
	for _, alt := range alters {
		_, _ = st.db.ExecContext(ctx, alt)
	}

	// Best-effort secondary indexes (ignore already-exists errors across MySQL 5.7/8.0 & SQLite).
	indexes := []string{
		fmt.Sprintf("CREATE INDEX idx_music_pool_rank ON %s (source, login_valid, pool_enabled, vip_level, vip_expires_at)", st.table("music_pool_accounts")),
		fmt.Sprintf("CREATE INDEX idx_music_pl_owner ON %s (owner_type, owner_id, kind)", st.table("music_playlists")),
		fmt.Sprintf("CREATE INDEX idx_music_pli_pl ON %s (playlist_id, sort_order)", st.table("music_playlist_items")),
		fmt.Sprintf("CREATE INDEX idx_music_rlog_time ON %s (created_at, success)", st.table("music_resolve_logs")),
		fmt.Sprintf("CREATE INDEX idx_music_mtok_member ON %s (member_id)", st.table("music_member_tokens")),
		fmt.Sprintf("CREATE INDEX idx_music_qq_exp_claim_acct ON %s (account_db_id, claim_month, status)", st.table("music_qq_experience_claims")),
		fmt.Sprintf("CREATE INDEX idx_music_qq_exp_claim_time ON %s (created_at)", st.table("music_qq_experience_claims")),
		fmt.Sprintf("CREATE INDEX idx_music_exp_cards_src ON %s (source, enabled, status)", st.table("music_qq_experience_cards")),
		fmt.Sprintf("CREATE INDEX idx_music_exp_cards_issuer ON %s (issuer_account_id, source)", st.table("music_qq_experience_cards")),
	}
	for _, idx := range indexes {
		_, _ = st.db.ExecContext(ctx, idx)
	}
	return nil
}
