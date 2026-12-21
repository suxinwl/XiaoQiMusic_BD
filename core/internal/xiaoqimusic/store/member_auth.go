package store

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// Member represents a listening user backed by GoSuxin's native suxin_member table.
type Member struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Nickname string `json:"nickname"`
	Email    string `json:"email,omitempty"`
	Avatar   string `json:"avatar,omitempty"`
	Level    int    `json:"level"`
	Status   int    `json:"status"`
}

func hashGoSuxinPassword(password, salt string) string {
	sum := md5.Sum([]byte(password + salt))
	return hex.EncodeToString(sum[:])
}

// RegisterMember inserts a new listener account into GoSuxin's suxin_member table
// supplying all MySQL NOT NULL fields explicitly (name, remark, money).
func (st *Store) RegisterMember(ctx context.Context, username, password, nickname, email string) (Member, error) {
	username = strings.TrimSpace(username)
	password = strings.TrimSpace(password)
	nickname = strings.TrimSpace(nickname)
	if len(username) < 3 || len(username) > 32 {
		return Member{}, fmt.Errorf("用户名长度需在 3-32 个字符之间")
	}
	if len(password) < 6 {
		return Member{}, fmt.Errorf("密码长度不能少于 6 位")
	}
	if nickname == "" {
		nickname = username
	}
	tbl := st.table("member")
	var exists int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM `+tbl+` WHERE username=?`, username).Scan(&exists); err != nil {
		return Member{}, err
	}
	if exists > 0 {
		return Member{}, fmt.Errorf("用户名已存在")
	}
	salt, err := RandomHex(6)
	if err != nil {
		return Member{}, err
	}
	pwdHash := hashGoSuxinPassword(password, salt)
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	res, err := st.db.ExecContext(ctx,
		`INSERT INTO `+tbl+` (tenant_id, username, name, nickname, remark, password, salt, email, mobile, avatar, level, sex, money, score, successions, maxsuccessions, loginfailure, status, created_at, updated_at)
		 VALUES (1, ?, ?, ?, 'xiaoqi-music', ?, ?, ?, '', '', 0, 0, 0, 0, 1, 1, 0, 0, ?, ?)`,
		username, nickname, nickname, pwdHash, salt, strings.TrimSpace(email), nowStr, nowStr,
	)
	if err != nil {
		return Member{}, err
	}
	id, _ := res.LastInsertId()
	// Store encrypted subsonic secret (for Subsonic token auth) alongside initial token record.
	_ = st.SaveMemberSubsonicPassword(ctx, id, password)
	return Member{ID: id, Username: username, Nickname: nickname, Email: strings.TrimSpace(email)}, nil
}

// AuthenticateMember verifies username + password against suxin_member and issues an opaque X-Music-Token.
func (st *Store) AuthenticateMember(ctx context.Context, username, password, clientIP string) (Member, string, error) {
	tbl := st.table("member")
	var m Member
	var storedPwd, salt string
	err := st.db.QueryRowContext(ctx,
		`SELECT id, username, nickname, email, avatar, level, status, password, salt FROM `+tbl+` WHERE username=? LIMIT 1`,
		strings.TrimSpace(username),
	).Scan(&m.ID, &m.Username, &m.Nickname, &m.Email, &m.Avatar, &m.Level, &m.Status, &storedPwd, &salt)
	if err != nil {
		if isNoRows(err) {
			return Member{}, "", fmt.Errorf("用户名或密码错误")
		}
		return Member{}, "", err
	}
	if m.Status != 0 {
		return Member{}, "", fmt.Errorf("账号已被禁用")
	}
	want := hashGoSuxinPassword(password, salt)
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(want)), []byte(strings.ToLower(storedPwd))) != 1 {
		return Member{}, "", fmt.Errorf("用户名或密码错误")
	}

	now := time.Now().Unix()
	_, _ = st.db.ExecContext(ctx, `UPDATE `+tbl+` SET prevtime=logintime, logintime=?, loginip=? WHERE id=?`, now, clientIP, m.ID)

	rawToken, err := RandomHex(32)
	if err != nil {
		return Member{}, "", err
	}
	tokenHash := HashToken(rawToken)
	exp := time.Now().Add(30 * 24 * time.Hour).Unix()
	_, err = st.db.ExecContext(ctx,
		`INSERT INTO `+st.table("music_member_tokens")+` (member_id, token_hash, token_label, subsonic_secret_encrypted, expires_at, last_used_at, created_at)
		 VALUES (?, ?, 'session', '', ?, ?, ?)`,
		m.ID, tokenHash, exp, now, now,
	)
	if err != nil {
		return Member{}, "", err
	}
	return m, rawToken, nil
}

// VerifyMemberToken resolves X-Music-Token into a Member.
func (st *Store) VerifyMemberToken(ctx context.Context, rawToken string) (Member, bool, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return Member{}, false, nil
	}
	hash := HashToken(rawToken)
	tokTbl := st.table("music_member_tokens")
	memTbl := st.table("member")
	var m Member
	var expiresAt int64
	err := st.db.QueryRowContext(ctx,
		`SELECT m.id, m.username, m.nickname, m.email, m.avatar, m.level, m.status, t.expires_at
		 FROM `+tokTbl+` t JOIN `+memTbl+` m ON m.id = t.member_id
		 WHERE t.token_hash=? LIMIT 1`, hash,
	).Scan(&m.ID, &m.Username, &m.Nickname, &m.Email, &m.Avatar, &m.Level, &m.Status, &expiresAt)
	if err != nil {
		if isNoRows(err) {
			return Member{}, false, nil
		}
		return Member{}, false, err
	}
	if m.Status != 0 || (expiresAt > 0 && time.Now().Unix() > expiresAt) {
		return Member{}, false, nil
	}
	_, _ = st.db.ExecContext(ctx, `UPDATE `+tokTbl+` SET last_used_at=? WHERE token_hash=?`, time.Now().Unix(), hash)
	return m, true, nil
}

// RevokeMemberToken deletes a session token on logout.
func (st *Store) RevokeMemberToken(ctx context.Context, rawToken string) error {
	if strings.TrimSpace(rawToken) == "" {
		return nil
	}
	_, err := st.db.ExecContext(ctx, `DELETE FROM `+st.table("music_member_tokens")+` WHERE token_hash=?`, HashToken(rawToken))
	return err
}

// UpdateMemberProfile updates nickname and email on GoSuxin's suxin_member table.
func (st *Store) UpdateMemberProfile(ctx context.Context, memberID int64, nickname, email string) (Member, error) {
	nickname = strings.TrimSpace(nickname)
	email = strings.TrimSpace(email)
	if memberID <= 0 {
		return Member{}, fmt.Errorf("无效的会员身份")
	}
	if len(nickname) < 1 || len(nickname) > 40 {
		return Member{}, fmt.Errorf("昵称长度需在 1-40 个字符之间")
	}
	tbl := st.table("member")
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	if _, err := st.db.ExecContext(ctx,
		`UPDATE `+tbl+` SET nickname=?, name=?, email=?, updated_at=? WHERE id=?`,
		nickname, nickname, email, nowStr, memberID,
	); err != nil {
		return Member{}, err
	}
	var m Member
	err := st.db.QueryRowContext(ctx,
		`SELECT id, username, nickname, email, avatar, level, status FROM `+tbl+` WHERE id=? LIMIT 1`,
		memberID,
	).Scan(&m.ID, &m.Username, &m.Nickname, &m.Email, &m.Avatar, &m.Level, &m.Status)
	return m, err
}

// ChangeMemberPassword verifies the current password and updates suxin_member password + salt + Subsonic secret.
func (st *Store) ChangeMemberPassword(ctx context.Context, memberID int64, oldPassword, newPassword string) error {
	oldPassword = strings.TrimSpace(oldPassword)
	newPassword = strings.TrimSpace(newPassword)
	if memberID <= 0 {
		return fmt.Errorf("无效的会员身份")
	}
	if len(newPassword) < 6 || len(newPassword) > 64 {
		return fmt.Errorf("新密码长度需在 6-64 位之间")
	}
	tbl := st.table("member")
	var storedPwd, salt string
	if err := st.db.QueryRowContext(ctx,
		`SELECT password, salt FROM `+tbl+` WHERE id=? LIMIT 1`,
		memberID,
	).Scan(&storedPwd, &salt); err != nil {
		return fmt.Errorf("账号不存在")
	}
	want := hashGoSuxinPassword(oldPassword, salt)
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(want)), []byte(strings.ToLower(storedPwd))) != 1 {
		return fmt.Errorf("原密码错误")
	}
	newSalt, err := RandomHex(6)
	if err != nil {
		return err
	}
	newHash := hashGoSuxinPassword(newPassword, newSalt)
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	if _, err := st.db.ExecContext(ctx,
		`UPDATE `+tbl+` SET password=?, salt=?, updated_at=? WHERE id=?`,
		newHash, newSalt, nowStr, memberID,
	); err != nil {
		return err
	}
	_ = st.SaveMemberSubsonicPassword(ctx, memberID, newPassword)
	return nil
}

// ListMembers returns listener accounts from suxin_member for admin console management.
func (st *Store) ListMembers(ctx context.Context, limit int) ([]Member, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := st.db.QueryContext(ctx,
		`SELECT id, username, nickname, email, avatar, level, status FROM `+st.table("member")+` ORDER BY id DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Member, 0)
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ID, &m.Username, &m.Nickname, &m.Email, &m.Avatar, &m.Level, &m.Status); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetMemberStatus enables (0) or disables (1) a listener account in suxin_member.
func (st *Store) SetMemberStatus(ctx context.Context, id int64, status int) error {
	_, err := st.db.ExecContext(ctx, `UPDATE `+st.table("member")+` SET status=? WHERE id=?`, status, id)
	return err
}

// SaveMemberSubsonicPassword stores an encrypted sync password for Subsonic MD5(pass+salt) verification.
func (st *Store) SaveMemberSubsonicPassword(ctx context.Context, memberID int64, rawPassword string) error {
	enc, err := st.box.Encrypt(rawPassword)
	if err != nil {
		return err
	}
	tbl := st.table("music_member_tokens")
	key := HashToken(fmt.Sprintf("subsonic-cred:%d", memberID))
	now := time.Now().Unix()
	res, err := st.db.ExecContext(ctx, `UPDATE `+tbl+` SET subsonic_secret_encrypted=?, last_used_at=? WHERE token_hash=?`, enc, now, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		_, err = st.db.ExecContext(ctx,
			`INSERT INTO `+tbl+` (member_id, token_hash, token_label, subsonic_secret_encrypted, expires_at, last_used_at, created_at)
			 VALUES (?, ?, 'subsonic', ?, 0, ?, ?)`,
			memberID, key, enc, now, now,
		)
	}
	return err
}

// VerifySubsonicCredentials validates standard Subsonic u + (p or t+s) against suxin_member + encrypted Subsonic secret.
func (st *Store) VerifySubsonicCredentials(ctx context.Context, username, plainPwd, token, salt string) (Member, bool, error) {
	tbl := st.table("member")
	var m Member
	err := st.db.QueryRowContext(ctx,
		`SELECT id, username, nickname, email, avatar, level, status FROM `+tbl+` WHERE username=? LIMIT 1`,
		strings.TrimSpace(username),
	).Scan(&m.ID, &m.Username, &m.Nickname, &m.Email, &m.Avatar, &m.Level, &m.Status)
	if err != nil {
		if isNoRows(err) {
			return Member{}, false, nil
		}
		return Member{}, false, err
	}
	if m.Status != 0 {
		return Member{}, false, nil
	}
	var encSecret string
	key := HashToken(fmt.Sprintf("subsonic-cred:%d", m.ID))
	err = st.db.QueryRowContext(ctx, `SELECT subsonic_secret_encrypted FROM `+st.table("music_member_tokens")+` WHERE token_hash=? LIMIT 1`, key).Scan(&encSecret)
	if err != nil || encSecret == "" {
		// Fallback for plain password verified directly against suxin_member password hash.
		if plainPwd != "" {
			if _, _, authErr := st.AuthenticateMember(ctx, username, plainPwd, "subsonic"); authErr == nil {
				return m, true, nil
			}
		}
		return Member{}, false, nil
	}
	secret, err := st.box.Decrypt(encSecret)
	if err != nil || secret == "" {
		return Member{}, false, nil
	}
	if plainPwd != "" {
		if strings.HasPrefix(plainPwd, "enc:") {
			if dec, err := hex.DecodeString(strings.TrimPrefix(plainPwd, "enc:")); err == nil {
				plainPwd = string(dec)
			}
		}
		if subtle.ConstantTimeCompare([]byte(plainPwd), []byte(secret)) == 1 {
			return m, true, nil
		}
		return Member{}, false, nil
	}
	if token != "" && salt != "" {
		sum := md5.Sum([]byte(secret + salt))
		want := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(token)), []byte(want)) == 1 {
			return m, true, nil
		}
	}
	return Member{}, false, nil
}
