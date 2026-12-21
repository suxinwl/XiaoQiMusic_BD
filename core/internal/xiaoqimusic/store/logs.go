package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
)

// ResolveLog captures playback resolution telemetry for the admin dashboard.
type ResolveLog struct {
	ID                 int64                    `json:"id"`
	Source             string                   `json:"source"`
	TrackID            string                   `json:"trackId"`
	TrackName          string                   `json:"trackName"`
	RequestedQuality   string                   `json:"requestedQuality"`
	ResolvedProvider   string                   `json:"resolvedProvider"`
	ResolvedSource     string                   `json:"resolvedSource"`
	ResolvedQuality    string                   `json:"resolvedQuality"`
	MatchedCrossSource bool                     `json:"matchedCrossSource"`
	FromCache          bool                     `json:"fromCache"`
	Success            bool                     `json:"success"`
	LatencyMs          int64                    `json:"latencyMs"`
	Reason             string                   `json:"reason"`
	Attempts           []domain.PlaybackAttempt `json:"attempts"`
	CreatedAt          int64                    `json:"createdAt"`
}

// ResolveOverview aggregates 24h playback statistics for the admin console dashboard.
type ResolveOverview struct {
	Total24h          int64            `json:"total24h"`
	Success24h        int64            `json:"success24h"`
	SuccessRate       float64          `json:"successRate"`
	AvgLatencyMs      int64            `json:"avgLatencyMs"`
	CrossSource24h    int64            `json:"crossSource24h"`
	CacheHit24h       int64            `json:"cacheHit24h"`
	ProviderBreakdown map[string]int64 `json:"providerBreakdown"`
	HourlyBuckets     []HourlyBucket   `json:"hourlyBuckets"`
}

type HourlyBucket struct {
	Hour    string `json:"hour"`
	Success int64  `json:"success"`
	Failed  int64  `json:"failed"`
}

func (st *Store) InsertResolveLog(ctx context.Context, entry ResolveLog) error {
	now := time.Now().Unix()
	if entry.CreatedAt == 0 {
		entry.CreatedAt = now
	}
	attemptsJSON, _ := json.Marshal(entry.Attempts)
	if len(attemptsJSON) == 0 || string(attemptsJSON) == "null" {
		attemptsJSON = []byte("[]")
	}
	_, err := st.db.ExecContext(ctx,
		`INSERT INTO `+st.table("music_resolve_logs")+` (source, track_id, track_name, requested_quality, resolved_provider, resolved_source, resolved_quality, matched_cross_source, from_cache, success, latency_ms, reason, attempts_json, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.Source, entry.TrackID, entry.TrackName, entry.RequestedQuality,
		entry.ResolvedProvider, entry.ResolvedSource, entry.ResolvedQuality,
		boolToInt(entry.MatchedCrossSource), boolToInt(entry.FromCache), boolToInt(entry.Success),
		entry.LatencyMs, entry.Reason, string(attemptsJSON), entry.CreatedAt,
	)
	return err
}

func (st *Store) ListResolveLogs(ctx context.Context, limit int) ([]ResolveLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := st.db.QueryContext(ctx,
		`SELECT id, source, track_id, track_name, requested_quality, resolved_provider, resolved_source, resolved_quality, matched_cross_source, from_cache, success, latency_ms, reason, attempts_json, created_at
		 FROM `+st.table("music_resolve_logs")+` ORDER BY id DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ResolveLog, 0)
	for rows.Next() {
		var r ResolveLog
		var cross, cache, ok int
		var attemptsJSON string
		if err := rows.Scan(&r.ID, &r.Source, &r.TrackID, &r.TrackName, &r.RequestedQuality, &r.ResolvedProvider, &r.ResolvedSource, &r.ResolvedQuality, &cross, &cache, &ok, &r.LatencyMs, &r.Reason, &attemptsJSON, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.MatchedCrossSource = cross != 0
		r.FromCache = cache != 0
		r.Success = ok != 0
		_ = json.Unmarshal([]byte(attemptsJSON), &r.Attempts)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (st *Store) GetResolveOverview(ctx context.Context) (ResolveOverview, error) {
	since := time.Now().Add(-24 * time.Hour).Unix()
	tbl := st.table("music_resolve_logs")
	ov := ResolveOverview{
		ProviderBreakdown: map[string]int64{},
		HourlyBuckets:     make([]HourlyBucket, 0, 12),
	}

	var avgLat float64
	_ = st.db.QueryRowContext(ctx,
		`SELECT COUNT(1), COALESCE(SUM(success),0), COALESCE(AVG(latency_ms),0), COALESCE(SUM(matched_cross_source),0), COALESCE(SUM(from_cache),0)
		 FROM `+tbl+` WHERE created_at >= ?`, since,
	).Scan(&ov.Total24h, &ov.Success24h, &avgLat, &ov.CrossSource24h, &ov.CacheHit24h)
	ov.AvgLatencyMs = int64(avgLat)
	if ov.Total24h > 0 {
		ov.SuccessRate = float64(ov.Success24h) * 100.0 / float64(ov.Total24h)
	}

	rows, err := st.db.QueryContext(ctx, `SELECT resolved_provider, COUNT(1) FROM `+tbl+` WHERE created_at >= ? AND success=1 GROUP BY resolved_provider`, since)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var p string
			var cnt int64
			if rows.Scan(&p, &cnt) == nil && p != "" {
				ov.ProviderBreakdown[p] = cnt
			}
		}
	}

	// Build 12 two-hour buckets for dashboard chart.
	now := time.Now().Truncate(time.Hour)
	for i := 11; i >= 0; i-- {
		end := now.Add(-time.Duration(i*2) * time.Hour)
		start := end.Add(-2 * time.Hour)
		var succ, fail int64
		_ = st.db.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(CASE WHEN success=1 THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN success=0 THEN 1 ELSE 0 END),0)
			 FROM `+tbl+` WHERE created_at >= ? AND created_at < ?`, start.Unix(), end.Unix(),
		).Scan(&succ, &fail)
		ov.HourlyBuckets = append(ov.HourlyBuckets, HourlyBucket{
			Hour:    start.Format("15:04"),
			Success: succ,
			Failed:  fail,
		})
	}
	return ov, nil
}

// PruneOldResolveLogs retains the most recent 14 days of resolution telemetry.
func (st *Store) PruneOldResolveLogs(ctx context.Context) error {
	cutoff := time.Now().Add(-14 * 24 * time.Hour).Unix()
	_, err := st.db.ExecContext(ctx, `DELETE FROM `+st.table("music_resolve_logs")+` WHERE created_at < ?`, cutoff)
	return err
}
