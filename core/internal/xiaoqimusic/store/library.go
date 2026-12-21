package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
)

const (
	PlaylistKindCustom   = "custom"
	PlaylistKindFavorite = "favorite"
	PlaylistKindRecent   = "recent"
)

// Playlist represents a mixed-source cloud playlist owned by a member or guest workspace.
type Playlist struct {
	ID        int64  `json:"id"`
	OwnerType string `json:"ownerType"`
	OwnerID   string `json:"ownerId"`
	Name      string `json:"name"`
	CoverURL  string `json:"coverUrl"`
	Kind      string `json:"kind"`
	SortOrder int    `json:"sortOrder"`
	ItemCount int    `json:"itemCount"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// EnsureBuiltInPlaylists guarantees "我喜欢的音乐" and "最近播放" exist for an owner.
func (st *Store) EnsureBuiltInPlaylists(ctx context.Context, ownerType, ownerID string) (fav Playlist, recent Playlist, err error) {
	fav, err = st.getOrCreateKindPlaylist(ctx, ownerType, ownerID, PlaylistKindFavorite, "我喜欢的音乐", 0)
	if err != nil {
		return Playlist{}, Playlist{}, err
	}
	recent, err = st.getOrCreateKindPlaylist(ctx, ownerType, ownerID, PlaylistKindRecent, "最近播放", 1)
	return fav, recent, err
}

func (st *Store) getOrCreateKindPlaylist(ctx context.Context, ownerType, ownerID, kind, defaultName string, sortOrder int) (Playlist, error) {
	tbl := st.table("music_playlists")
	var pl Playlist
	err := st.db.QueryRowContext(ctx,
		`SELECT id, owner_type, owner_id, name, cover_url, kind, sort_order, created_at, updated_at FROM `+tbl+` WHERE owner_type=? AND owner_id=? AND kind=? LIMIT 1`,
		ownerType, ownerID, kind,
	).Scan(&pl.ID, &pl.OwnerType, &pl.OwnerID, &pl.Name, &pl.CoverURL, &pl.Kind, &pl.SortOrder, &pl.CreatedAt, &pl.UpdatedAt)
	if err == nil {
		return pl, nil
	}
	if !isNoRows(err) {
		return Playlist{}, err
	}
	return st.CreatePlaylist(ctx, ownerType, ownerID, defaultName, kind, sortOrder)
}

// CreatePlaylist creates a new playlist for the owner.
func (st *Store) CreatePlaylist(ctx context.Context, ownerType, ownerID, name, kind string, sortOrder int) (Playlist, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Playlist{}, fmt.Errorf("playlist name is required")
	}
	if kind == "" {
		kind = PlaylistKindCustom
	}
	now := time.Now().Unix()
	tbl := st.table("music_playlists")
	res, err := st.db.ExecContext(ctx,
		`INSERT INTO `+tbl+` (owner_type, owner_id, name, cover_url, kind, sort_order, created_at, updated_at) VALUES (?, ?, ?, '', ?, ?, ?, ?)`,
		ownerType, ownerID, name, kind, sortOrder, now, now,
	)
	if err != nil {
		return Playlist{}, err
	}
	id, _ := res.LastInsertId()
	return Playlist{ID: id, OwnerType: ownerType, OwnerID: ownerID, Name: name, Kind: kind, SortOrder: sortOrder, CreatedAt: now, UpdatedAt: now}, nil
}

// ListPlaylists lists all playlists belonging to an owner with track counts.
func (st *Store) ListPlaylists(ctx context.Context, ownerType, ownerID string) ([]Playlist, error) {
	_, _, _ = st.EnsureBuiltInPlaylists(ctx, ownerType, ownerID)
	plTbl := st.table("music_playlists")
	itTbl := st.table("music_playlist_items")
	rows, err := st.db.QueryContext(ctx,
		`SELECT p.id, p.owner_type, p.owner_id, p.name, p.cover_url, p.kind, p.sort_order, p.created_at, p.updated_at,
		        (SELECT COUNT(1) FROM `+itTbl+` i WHERE i.playlist_id = p.id) AS item_count
		 FROM `+plTbl+` p
		 WHERE p.owner_type=? AND p.owner_id=?
		 ORDER BY CASE p.kind WHEN 'favorite' THEN 0 WHEN 'recent' THEN 1 ELSE 2 END, p.sort_order ASC, p.id ASC`,
		ownerType, ownerID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Playlist, 0)
	for rows.Next() {
		var p Playlist
		if err := rows.Scan(&p.ID, &p.OwnerType, &p.OwnerID, &p.Name, &p.CoverURL, &p.Kind, &p.SortOrder, &p.CreatedAt, &p.UpdatedAt, &p.ItemCount); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPlaylist returns a playlist verifying ownership.
func (st *Store) GetPlaylist(ctx context.Context, id int64, ownerType, ownerID string) (Playlist, error) {
	var p Playlist
	err := st.db.QueryRowContext(ctx,
		`SELECT id, owner_type, owner_id, name, cover_url, kind, sort_order, created_at, updated_at FROM `+st.table("music_playlists")+` WHERE id=? AND owner_type=? AND owner_id=?`,
		id, ownerType, ownerID,
	).Scan(&p.ID, &p.OwnerType, &p.OwnerID, &p.Name, &p.CoverURL, &p.Kind, &p.SortOrder, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

// RenamePlaylist renames a custom playlist.
func (st *Store) RenamePlaylist(ctx context.Context, id int64, ownerType, ownerID, newName string) error {
	pl, err := st.GetPlaylist(ctx, id, ownerType, ownerID)
	if err != nil {
		return err
	}
	if pl.Kind != PlaylistKindCustom {
		return fmt.Errorf("built-in playlists cannot be renamed")
	}
	_, err = st.db.ExecContext(ctx, `UPDATE `+st.table("music_playlists")+` SET name=?, updated_at=? WHERE id=?`, strings.TrimSpace(newName), time.Now().Unix(), id)
	return err
}

// DeletePlaylist deletes a custom playlist and all its items.
func (st *Store) DeletePlaylist(ctx context.Context, id int64, ownerType, ownerID string) error {
	pl, err := st.GetPlaylist(ctx, id, ownerType, ownerID)
	if err != nil {
		return err
	}
	if pl.Kind != PlaylistKindCustom {
		return fmt.Errorf("built-in playlists cannot be deleted")
	}
	_, _ = st.db.ExecContext(ctx, `DELETE FROM `+st.table("music_playlist_items")+` WHERE playlist_id=?`, id)
	_, err = st.db.ExecContext(ctx, `DELETE FROM `+st.table("music_playlists")+` WHERE id=?`, id)
	return err
}

// AddTracksToPlaylist appends mixed-source tracks with deduplication, returning (added, skipped).
func (st *Store) AddTracksToPlaylist(ctx context.Context, playlistID int64, tracks []domain.Track) (int, int, error) {
	itTbl := st.table("music_playlist_items")
	var maxOrder int
	_ = st.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(sort_order), 0) FROM `+itTbl+` WHERE playlist_id=?`, playlistID).Scan(&maxOrder)

	added, skipped := 0, 0
	now := time.Now().Unix()
	var firstCover string
	for _, t := range tracks {
		t.EnsureNormalized()
		if t.Source == "" || t.ID == "" {
			skipped++
			continue
		}
		var exists int
		_ = st.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM `+itTbl+` WHERE playlist_id=? AND source=? AND track_id=?`, playlistID, t.Source, t.ID).Scan(&exists)
		if exists > 0 {
			skipped++
			continue
		}
		maxOrder++
		metaBytes, _ := json.Marshal(t.Meta)
		if len(metaBytes) == 0 || string(metaBytes) == "null" {
			metaBytes = []byte("{}")
		}
		_, err := st.db.ExecContext(ctx,
			`INSERT INTO `+itTbl+` (playlist_id, source, track_id, media_mid, title_snapshot, artist_snapshot, album_snapshot, cover_url, duration_sec, has_mv, mv_vid, meta_json, sort_order, added_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			playlistID, t.Source, t.ID, t.Mid, t.Name, t.EffectiveArtist(), t.Album, t.CoverURL,
			t.DurationSeconds, boolToInt(t.HasMV), t.MvID, string(metaBytes), maxOrder, now,
		)
		if err != nil {
			skipped++
			continue
		}
		added++
		if firstCover == "" && t.CoverURL != "" {
			firstCover = t.CoverURL
		}
	}
	if added > 0 {
		_, _ = st.db.ExecContext(ctx,
			`UPDATE `+st.table("music_playlists")+` SET cover_url=CASE WHEN cover_url='' AND ?!='' THEN ? ELSE cover_url END, updated_at=? WHERE id=?`,
			firstCover, firstCover, now, playlistID,
		)
	}
	return added, skipped, nil
}

// RecordRecentPlay moves the played track to the top/end of the built-in "最近播放" playlist with dedup (capped at 300).
func (st *Store) RecordRecentPlay(ctx context.Context, ownerType, ownerID string, t domain.Track) error {
	_, recent, err := st.EnsureBuiltInPlaylists(ctx, ownerType, ownerID)
	if err != nil {
		return err
	}
	t.EnsureNormalized()
	itTbl := st.table("music_playlist_items")
	_, _ = st.db.ExecContext(ctx, `DELETE FROM `+itTbl+` WHERE playlist_id=? AND source=? AND track_id=?`, recent.ID, t.Source, t.ID)
	_, _, err = st.AddTracksToPlaylist(ctx, recent.ID, []domain.Track{t})
	if err != nil {
		return err
	}
	// Keep most recent 300 entries.
	_, _ = st.db.ExecContext(ctx,
		`DELETE FROM `+itTbl+` WHERE playlist_id=? AND id NOT IN (SELECT id FROM (SELECT id FROM `+itTbl+` WHERE playlist_id=? ORDER BY sort_order DESC LIMIT 300) AS keep_ids)`,
		recent.ID, recent.ID,
	)
	return nil
}

// RemoveTrackFromPlaylist removes one track from a playlist.
func (st *Store) RemoveTrackFromPlaylist(ctx context.Context, playlistID int64, source, trackID string) error {
	_, err := st.db.ExecContext(ctx, `DELETE FROM `+st.table("music_playlist_items")+` WHERE playlist_id=? AND source=? AND track_id=?`, playlistID, domain.NormalizeSource(source), strings.TrimSpace(trackID))
	return err
}

// ReorderPlaylistItems updates sort_order for items identified by "source:trackId" mediaKeys.
func (st *Store) ReorderPlaylistItems(ctx context.Context, playlistID int64, mediaKeys []string) error {
	itTbl := st.table("music_playlist_items")
	for i, key := range mediaKeys {
		parts := strings.SplitN(key, ":", 2)
		if len(parts) != 2 {
			continue
		}
		_, _ = st.db.ExecContext(ctx, `UPDATE `+itTbl+` SET sort_order=? WHERE playlist_id=? AND source=? AND track_id=?`, i+1, playlistID, domain.NormalizeSource(parts[0]), parts[1])
	}
	return nil
}

// GetPlaylistTracks lists tracks in a playlist. For "recent", returns newest first.
func (st *Store) GetPlaylistTracks(ctx context.Context, playlistID int64, newestFirst bool) ([]domain.Track, error) {
	order := "ASC"
	if newestFirst {
		order = "DESC"
	}
	rows, err := st.db.QueryContext(ctx,
		`SELECT source, track_id, media_mid, title_snapshot, artist_snapshot, album_snapshot, cover_url, duration_sec, has_mv, mv_vid, meta_json
		 FROM `+st.table("music_playlist_items")+` WHERE playlist_id=? ORDER BY sort_order `+order+`, id `+order,
		playlistID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Track, 0)
	for rows.Next() {
		var t domain.Track
		var hasMV int
		var metaJSON string
		if err := rows.Scan(&t.Source, &t.ID, &t.Mid, &t.Name, &t.ArtistText, &t.Album, &t.CoverURL, &t.DurationSeconds, &hasMV, &t.MvID, &metaJSON); err != nil {
			return nil, err
		}
		t.HasMV = hasMV != 0
		if strings.TrimSpace(metaJSON) != "" && metaJSON != "{}" {
			_ = json.Unmarshal([]byte(metaJSON), &t.Meta)
		}
		t.EnsureNormalized()
		out = append(out, t)
	}
	return out, rows.Err()
}
