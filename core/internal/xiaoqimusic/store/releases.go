package store

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// AppRelease stores XiaoQiMusic Flutter client release metadata & mirror URLs.
type AppRelease struct {
	ID          int64    `json:"id"`
	Platform    string   `json:"platform"` // macos | windows | android
	Version     string   `json:"version"`
	BuildNumber int      `json:"buildNumber"`
	Notes       string   `json:"notes"`
	URLs        []string `json:"urls"`
	PublishedAt int64    `json:"publishedAt"`
	CreatedAt   int64    `json:"createdAt"`
}

// ForDownload filters retired custom mirrors without modifying admin history.
// Apply it only after selecting the newest build so old builds stay retired.
func (r AppRelease) ForDownload() (AppRelease, bool) {
	switch strings.ToLower(strings.TrimSpace(r.Platform)) {
	case "android-custom", "ios-custom":
	default:
		return r, true
	}
	links := make([]string, 0, len(r.URLs))
	for _, raw := range r.URLs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		s, _, _ = strings.Cut(s, "?")
		s, _, _ = strings.Cut(s, "#")
		if !strings.Contains(s, "://") && !strings.HasPrefix(s, "/") {
			s = "//" + s
		}
		u, err := url.Parse(s)
		if err == nil && strings.EqualFold(strings.TrimRight(u.Hostname(), "."), "down.szputy.com") {
			continue
		}
		links = append(links, raw)
	}
	r.URLs = links
	return r, len(links) > 0
}

func (st *Store) CreateAppRelease(ctx context.Context, rel AppRelease) (AppRelease, error) {
	rel.Platform = strings.ToLower(strings.TrimSpace(rel.Platform))
	rel.Version = strings.TrimSpace(rel.Version)
	if rel.Platform == "" || rel.Version == "" || rel.BuildNumber <= 0 || len(rel.URLs) == 0 {
		return AppRelease{}, fmt.Errorf("platform, version, positive buildNumber, and at least one url are required")
	}
	if public, ok := rel.ForDownload(); !ok || len(public.URLs) != len(rel.URLs) {
		return AppRelease{}, fmt.Errorf("定制版下载地址不能为空或使用已停用的下载域名")
	}
	now := time.Now().Unix()
	if rel.PublishedAt == 0 {
		rel.PublishedAt = now
	}
	urlsJSON, _ := json.Marshal(rel.URLs)
	tbl := st.table("music_app_releases")
	res, err := st.db.ExecContext(ctx,
		`INSERT INTO `+tbl+` (platform, version, build_number, notes, urls_json, published_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		rel.Platform, rel.Version, rel.BuildNumber, rel.Notes, string(urlsJSON), rel.PublishedAt, now,
	)
	if err != nil {
		return AppRelease{}, err
	}
	rel.ID, _ = res.LastInsertId()
	rel.CreatedAt = now
	return rel, nil
}

func (st *Store) ListAppReleases(ctx context.Context, platform string) ([]AppRelease, error) {
	q := `SELECT id, platform, version, build_number, notes, urls_json, published_at, created_at FROM ` + st.table("music_app_releases")
	var args []any
	if strings.TrimSpace(platform) != "" {
		q += ` WHERE platform=?`
		args = append(args, strings.ToLower(strings.TrimSpace(platform)))
	}
	q += ` ORDER BY platform ASC, build_number DESC, id DESC`
	rows, err := st.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AppRelease, 0)
	for rows.Next() {
		var r AppRelease
		var urlsJSON string
		if err := rows.Scan(&r.ID, &r.Platform, &r.Version, &r.BuildNumber, &r.Notes, &urlsJSON, &r.PublishedAt, &r.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(urlsJSON), &r.URLs)
		if r.URLs == nil {
			r.URLs = []string{}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (st *Store) LatestAppRelease(ctx context.Context, platform string, currentBuild int) (AppRelease, bool, error) {
	var r AppRelease
	var urlsJSON string
	err := st.db.QueryRowContext(ctx,
		`SELECT id, platform, version, build_number, notes, urls_json, published_at, created_at FROM `+st.table("music_app_releases")+` WHERE platform=? AND build_number>? ORDER BY build_number DESC LIMIT 1`,
		strings.ToLower(strings.TrimSpace(platform)), currentBuild,
	).Scan(&r.ID, &r.Platform, &r.Version, &r.BuildNumber, &r.Notes, &urlsJSON, &r.PublishedAt, &r.CreatedAt)
	if err != nil {
		if isNoRows(err) {
			return AppRelease{}, false, nil
		}
		return AppRelease{}, false, err
	}
	_ = json.Unmarshal([]byte(urlsJSON), &r.URLs)
	public, ok := r.ForDownload()
	return public, ok, nil
}

func (st *Store) DeleteAppRelease(ctx context.Context, id int64) error {
	_, err := st.db.ExecContext(ctx, `DELETE FROM `+st.table("music_app_releases")+` WHERE id=?`, id)
	return err
}
