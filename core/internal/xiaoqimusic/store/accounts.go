package store

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
)

// PlatformCredential holds the decrypted secret fields for all 5 supported music platforms.
type PlatformCredential struct {
	// QQ Music (tx)
	UIN          string `json:"uin,omitempty"`
	QMKeyst      string `json:"qmKeyst,omitempty"`
	OpenID       string `json:"openId,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	MusicID      string `json:"musicId,omitempty"`
	// NetEase (wy) / shared cookie
	Cookie string `json:"cookie,omitempty"`
	MusicU string `json:"musicU,omitempty"`
	// Kugou (kg) / Migu (mg) / Kuwo (kw)
	UserID    string `json:"userId,omitempty"`
	Token     string `json:"token,omitempty"`
	AppID     string `json:"appId,omitempty"`
	DFID      string `json:"dfid,omitempty"`
	Dev       string `json:"dev,omitempty"`
	T1        string `json:"t1,omitempty"`
	MID       string `json:"mid,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	WebSID    string `json:"webSid,omitempty"`
	KWToken   string `json:"kwToken,omitempty"`
}

// PoolAccount represents a bound multi-platform account (tx|wy|kg|mg|kw) in gf_music_pool_accounts.
type PoolAccount struct {
	ID              int64              `json:"id"`
	Source          string             `json:"source"` // canonical: tx | wy
	AccountID       string             `json:"accountId"`
	MaskedAccountID string             `json:"maskedAccountId"`
	Nickname        string             `json:"nickname"`
	AvatarURL       string             `json:"avatarUrl"`
	Credential      PlatformCredential `json:"-"` // NEVER serialized in HTTP JSON!
	HasCredential   bool               `json:"hasCredential"`
	HasRefreshToken bool               `json:"hasRefreshToken"`
	RenewStrategy   string             `json:"renewStrategy"`
	AccessKeyHash   string             `json:"-"`
	VIPLevel        int                `json:"vipLevel"` // 3=Super, 2=Huge, 1=VIP, 0=None
	VIPLabel        string             `json:"vipLabel"`
	VIPExpiresAt    int64              `json:"vipExpiresAt"`
	LoginValid      bool               `json:"loginValid"`
	PoolEnabled     bool               `json:"poolEnabled"`
	OwnerMemberID   int64              `json:"ownerMemberId"`
	LastCheckedAt   int64              `json:"lastCheckedAt"`
	LastRefreshedAt int64              `json:"lastRefreshedAt"`
	LastError       string             `json:"lastError"`
	CreatedAt       int64              `json:"createdAt"`
	UpdatedAt       int64              `json:"updatedAt"`
}

// UpsertPoolAccount inserts or updates an account and returns the stored row plus any newly issued raw accessKey.
func (st *Store) UpsertPoolAccount(ctx context.Context, acc PoolAccount, issueNewAccessKey bool) (PoolAccount, string, error) {
	acc.Source = domain.NormalizeSource(acc.Source)
	acc.AccountID = strings.TrimSpace(acc.AccountID)
	if acc.Source == "" || acc.AccountID == "" {
		return PoolAccount{}, "", fmt.Errorf("source and accountId are required")
	}

	credJSON, err := json.Marshal(acc.Credential)
	if err != nil {
		return PoolAccount{}, "", err
	}
	credEnc, err := st.box.Encrypt(string(credJSON))
	if err != nil {
		return PoolAccount{}, "", err
	}

	rawAccessKey := ""
	accessHash := acc.AccessKeyHash
	if issueNewAccessKey || accessHash == "" {
		rawAccessKey, err = RandomHex(32)
		if err != nil {
			return PoolAccount{}, "", err
		}
		accessHash = HashToken(rawAccessKey)
	}

	now := time.Now().Unix()
	tbl := st.table("music_pool_accounts")
	existing, err := st.GetPoolAccountByKey(ctx, acc.Source, acc.AccountID)
	if err == nil {
		if !issueNewAccessKey && existing.AccessKeyHash != "" {
			accessHash = existing.AccessKeyHash
			rawAccessKey = ""
		}
		_, err = st.db.ExecContext(ctx,
			`UPDATE `+tbl+` SET nickname=?, avatar_url=?, cred_encrypted=?, access_key_hash=?, vip_level=?, vip_label=?, vip_expires_at=?, login_valid=?, pool_enabled=?, owner_member_id=?, last_checked_at=?, last_refreshed_at=?, last_error=?, updated_at=? WHERE id=?`,
			acc.Nickname, acc.AvatarURL, credEnc, accessHash, acc.VIPLevel, acc.VIPLabel, acc.VIPExpiresAt,
			boolToInt(acc.LoginValid), boolToInt(acc.PoolEnabled), acc.OwnerMemberID,
			acc.LastCheckedAt, acc.LastRefreshedAt, acc.LastError, now, existing.ID,
		)
		if err != nil {
			return PoolAccount{}, "", err
		}
		updated, err := st.GetPoolAccountByID(ctx, existing.ID)
		return updated, rawAccessKey, err
	}
	if !isNoRows(err) {
		return PoolAccount{}, "", err
	}

	res, err := st.db.ExecContext(ctx,
		`INSERT INTO `+tbl+` (source, account_id, nickname, avatar_url, cred_encrypted, access_key_hash, vip_level, vip_label, vip_expires_at, login_valid, pool_enabled, owner_member_id, last_checked_at, last_refreshed_at, last_error, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		acc.Source, acc.AccountID, acc.Nickname, acc.AvatarURL, credEnc, accessHash,
		acc.VIPLevel, acc.VIPLabel, acc.VIPExpiresAt, boolToInt(acc.LoginValid), boolToInt(acc.PoolEnabled),
		acc.OwnerMemberID, acc.LastCheckedAt, acc.LastRefreshedAt, acc.LastError, now, now,
	)
	if err != nil {
		return PoolAccount{}, "", err
	}
	id, _ := res.LastInsertId()
	created, err := st.GetPoolAccountByID(ctx, id)
	return created, rawAccessKey, err
}

// GetPoolAccountByID loads a single account by primary key.
func (st *Store) GetPoolAccountByID(ctx context.Context, id int64) (PoolAccount, error) {
	row := st.db.QueryRowContext(ctx, `SELECT id, source, account_id, nickname, avatar_url, cred_encrypted, access_key_hash, vip_level, vip_label, vip_expires_at, login_valid, pool_enabled, owner_member_id, last_checked_at, last_refreshed_at, last_error, created_at, updated_at FROM `+st.table("music_pool_accounts")+` WHERE id=?`, id)
	return st.scanPoolAccount(row)
}

// GetPoolAccountByKey loads a single account by (source, account_id).
func (st *Store) GetPoolAccountByKey(ctx context.Context, source, accountID string) (PoolAccount, error) {
	row := st.db.QueryRowContext(ctx, `SELECT id, source, account_id, nickname, avatar_url, cred_encrypted, access_key_hash, vip_level, vip_label, vip_expires_at, login_valid, pool_enabled, owner_member_id, last_checked_at, last_refreshed_at, last_error, created_at, updated_at FROM `+st.table("music_pool_accounts")+` WHERE source=? AND account_id=?`, domain.NormalizeSource(source), strings.TrimSpace(accountID))
	return st.scanPoolAccount(row)
}

// VerifyClientAccessKey authenticates an XiaoQiMusic Flutter client using (source, accountId, accessKey).
func (st *Store) VerifyClientAccessKey(ctx context.Context, source, accountID, accessKey string) (PoolAccount, bool, error) {
	acc, err := st.GetPoolAccountByKey(ctx, source, accountID)
	if err != nil {
		if isNoRows(err) {
			return PoolAccount{}, false, nil
		}
		return PoolAccount{}, false, err
	}
	if acc.AccessKeyHash == "" || strings.TrimSpace(accessKey) == "" {
		return PoolAccount{}, false, nil
	}
	gotHash := HashToken(accessKey)
	if subtle.ConstantTimeCompare([]byte(gotHash), []byte(acc.AccessKeyHash)) != 1 {
		return PoolAccount{}, false, nil
	}
	return acc, true, nil
}

// VerifyAnySourceClientAccessKey authenticates an XiaoQiMusic Flutter client across
// any music platform (used for policy-controlled media endpoints when a user has
// bound at least one platform account and searches source=all or plays another source).
func (st *Store) VerifyAnySourceClientAccessKey(ctx context.Context, accountID, accessKey string) (PoolAccount, bool, error) {
	accID := strings.TrimSpace(accountID)
	rawKey := strings.TrimSpace(accessKey)
	if accID == "" || rawKey == "" {
		return PoolAccount{}, false, nil
	}
	rows, err := st.db.QueryContext(ctx, `SELECT id, source, account_id, nickname, avatar_url, cred_encrypted, access_key_hash, vip_level, vip_label, vip_expires_at, login_valid, pool_enabled, owner_member_id, last_checked_at, last_refreshed_at, last_error, created_at, updated_at FROM `+st.table("music_pool_accounts")+` WHERE account_id=?`, accID)
	if err != nil {
		return PoolAccount{}, false, err
	}
	defer rows.Close()
	gotHash := HashToken(rawKey)
	for rows.Next() {
		acc, err := st.scanPoolAccount(rows)
		if err != nil {
			return PoolAccount{}, false, err
		}
		if acc.AccessKeyHash != "" && subtle.ConstantTimeCompare([]byte(gotHash), []byte(acc.AccessKeyHash)) == 1 {
			return acc, true, nil
		}
	}
	return PoolAccount{}, false, rows.Err()
}

// IsVIPActiveAt reports whether the account currently has an unexpired VIP membership at nowUnix.
func (a PoolAccount) IsVIPActiveAt(nowUnix int64) bool {
	if !a.LoginValid || a.VIPLevel <= 0 {
		return false
	}
	if a.VIPExpiresAt > 0 && a.VIPExpiresAt <= nowUnix {
		return false
	}
	return true
}

// ListPoolAccounts returns accounts ordered by active VIP priority (unexpired VIP first, then vip_level DESC, vip_expires_at DESC, id ASC).
func (st *Store) ListPoolAccounts(ctx context.Context, source string) ([]PoolAccount, error) {
	now := time.Now().Unix()
	query := `SELECT id, source, account_id, nickname, avatar_url, cred_encrypted, access_key_hash, vip_level, vip_label, vip_expires_at, login_valid, pool_enabled, owner_member_id, last_checked_at, last_refreshed_at, last_error, created_at, updated_at FROM ` + st.table("music_pool_accounts")
	var args []any
	if strings.TrimSpace(source) != "" {
		query += ` WHERE source=?`
		args = append(args, domain.NormalizeSource(source))
	}
	query += ` ORDER BY login_valid DESC, pool_enabled DESC, CASE WHEN vip_level > 0 AND (vip_expires_at = 0 OR vip_expires_at > ?) THEN vip_level ELSE 0 END DESC, vip_expires_at DESC, id ASC`
	args = append(args, now)
	rows, err := st.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PoolAccount, 0)
	for rows.Next() {
		acc, err := st.scanPoolAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, acc)
	}
	return out, rows.Err()
}

// ListActivePoolAccounts returns all valid, pool-enabled accounts for a source,
// ordering active unexpired VIP accounts ahead of non-VIP/expired accounts.
func (st *Store) ListActivePoolAccounts(ctx context.Context, source string) ([]PoolAccount, error) {
	now := time.Now().Unix()
	rows, err := st.db.QueryContext(ctx,
		`SELECT id, source, account_id, nickname, avatar_url, cred_encrypted, access_key_hash, vip_level, vip_label, vip_expires_at, login_valid, pool_enabled, owner_member_id, last_checked_at, last_refreshed_at, last_error, created_at, updated_at
		 FROM `+st.table("music_pool_accounts")+`
		 WHERE source=? AND login_valid=1 AND pool_enabled=1
		 ORDER BY CASE WHEN vip_level > 0 AND (vip_expires_at = 0 OR vip_expires_at > ?) THEN vip_level ELSE 0 END DESC, vip_expires_at DESC, id ASC`,
		domain.NormalizeSource(source), now,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PoolAccount, 0)
	for rows.Next() {
		acc, err := st.scanPoolAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, acc)
	}
	return out, rows.Err()
}

// SelectBestPoolAccount picks the top valid, pool-enabled account for a given source
// (preferring active unexpired VIP accounts over expired or non-VIP accounts).
func (st *Store) SelectBestPoolAccount(ctx context.Context, source string) (PoolAccount, bool, error) {
	now := time.Now().Unix()
	row := st.db.QueryRowContext(ctx,
		`SELECT id, source, account_id, nickname, avatar_url, cred_encrypted, access_key_hash, vip_level, vip_label, vip_expires_at, login_valid, pool_enabled, owner_member_id, last_checked_at, last_refreshed_at, last_error, created_at, updated_at
		 FROM `+st.table("music_pool_accounts")+`
		 WHERE source=? AND login_valid=1 AND pool_enabled=1
		 ORDER BY CASE WHEN vip_level > 0 AND (vip_expires_at = 0 OR vip_expires_at > ?) THEN vip_level ELSE 0 END DESC, vip_expires_at DESC, id ASC LIMIT 1`,
		domain.NormalizeSource(source), now,
	)
	acc, err := st.scanPoolAccount(row)
	if err != nil {
		if isNoRows(err) {
			return PoolAccount{}, false, nil
		}
		return PoolAccount{}, false, err
	}
	return acc, true, nil
}

// UpdatePoolAccountCredential updates only the encrypted credential & marks login_valid=1.
func (st *Store) UpdatePoolAccountCredential(ctx context.Context, id int64, cred PlatformCredential) error {
	credJSON, err := json.Marshal(cred)
	if err != nil {
		return err
	}
	credEnc, err := st.box.Encrypt(string(credJSON))
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	_, err = st.db.ExecContext(ctx,
		`UPDATE `+st.table("music_pool_accounts")+` SET cred_encrypted=?, login_valid=1, last_refreshed_at=?, last_error='', updated_at=? WHERE id=?`,
		credEnc, now, now, id,
	)
	return err
}

// TouchPoolAccountRefreshed advances last_refreshed_at after a successful keep-alive/renewal.
func (st *Store) TouchPoolAccountRefreshed(ctx context.Context, id int64) error {
	now := time.Now().Unix()
	_, err := st.db.ExecContext(ctx,
		`UPDATE `+st.table("music_pool_accounts")+` SET last_refreshed_at=?, updated_at=? WHERE id=?`,
		now, now, id,
	)
	return err
}

// UpdatePoolAccountStatus updates health/VIP status after refresh or daily check.
func (st *Store) UpdatePoolAccountStatus(ctx context.Context, id int64, nickname, avatarURL string, vipLevel int, vipLabel string, vipExpiresAt int64, loginValid bool, lastErr string) error {
	now := time.Now().Unix()
	_, err := st.db.ExecContext(ctx,
		`UPDATE `+st.table("music_pool_accounts")+` SET nickname=CASE WHEN ?!='' THEN ? ELSE nickname END, avatar_url=CASE WHEN ?!='' THEN ? ELSE avatar_url END, vip_level=?, vip_label=?, vip_expires_at=?, login_valid=?, last_checked_at=?, last_error=?, updated_at=? WHERE id=?`,
		nickname, nickname, avatarURL, avatarURL, vipLevel, vipLabel, vipExpiresAt, boolToInt(loginValid), now, lastErr, now, id,
	)
	return err
}

// SetPoolAccountEnabled toggles whether an existing bound account participates in the shared playback/relay pool.
// Credentials and VIP metadata are preserved intact.
func (st *Store) SetPoolAccountEnabled(ctx context.Context, id int64, enabled bool) (PoolAccount, error) {
	now := time.Now().Unix()
	res, err := st.db.ExecContext(ctx,
		`UPDATE `+st.table("music_pool_accounts")+` SET pool_enabled=?, updated_at=? WHERE id=?`,
		boolToInt(enabled), now, id,
	)
	if err != nil {
		return PoolAccount{}, err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		if _, err := st.GetPoolAccountByID(ctx, id); err != nil {
			return PoolAccount{}, err
		}
	}
	return st.GetPoolAccountByID(ctx, id)
}

// DeletePoolAccount removes a bound platform account.
func (st *Store) DeletePoolAccount(ctx context.Context, id int64) error {
	_, err := st.db.ExecContext(ctx, `DELETE FROM `+st.table("music_pool_accounts")+` WHERE id=?`, id)
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (st *Store) scanPoolAccount(s rowScanner) (PoolAccount, error) {
	var acc PoolAccount
	var credEnc string
	var loginValid, poolEnabled int
	if err := s.Scan(
		&acc.ID, &acc.Source, &acc.AccountID, &acc.Nickname, &acc.AvatarURL,
		&credEnc, &acc.AccessKeyHash, &acc.VIPLevel, &acc.VIPLabel, &acc.VIPExpiresAt,
		&loginValid, &poolEnabled, &acc.OwnerMemberID,
		&acc.LastCheckedAt, &acc.LastRefreshedAt, &acc.LastError,
		&acc.CreatedAt, &acc.UpdatedAt,
	); err != nil {
		return PoolAccount{}, err
	}
	acc.LoginValid = loginValid != 0
	acc.PoolEnabled = poolEnabled != 0
	acc.MaskedAccountID = MaskIdentifier(acc.AccountID)
	if credEnc != "" {
		if plain, err := st.box.Decrypt(credEnc); err == nil && plain != "" {
			_ = json.Unmarshal([]byte(plain), &acc.Credential)
			acc.HasCredential = acc.Credential.QMKeyst != "" ||
				acc.Credential.Cookie != "" ||
				acc.Credential.MusicU != "" ||
				acc.Credential.Token != "" ||
				acc.Credential.WebSID != "" ||
				acc.Credential.KWToken != ""
			acc.HasRefreshToken = acc.Credential.RefreshToken != ""
		}
	}
	switch acc.Source {
	case domain.SourceTX:
		if acc.Credential.RefreshToken != "" && acc.Credential.OpenID != "" {
			acc.RenewStrategy = "自动续签 (12h · RefreshToken)"
		} else {
			acc.RenewStrategy = "自动保活 (6h · 状态巡检)"
		}
	case domain.SourceWY:
		acc.RenewStrategy = "自动续签 (6h · Token刷新)"
	case domain.SourceKG:
		acc.RenewStrategy = "自动续签 (6h · Token换票)"
	case domain.SourceMG:
		acc.RenewStrategy = "自动续签 (30m · PacMtoken保活)"
	case domain.SourceKW:
		acc.RenewStrategy = "自动续签 (2h · Session保活)"
	case domain.SourceQS:
		acc.RenewStrategy = "自动续签 (2h · Session保活)"
	default:
		acc.RenewStrategy = "自动保活"
	}
	return acc, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
