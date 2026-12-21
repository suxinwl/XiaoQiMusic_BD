package provider

import (
	"context"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
)

// PlaybackCandidate represents a raw resolved stream URL returned by any playback tier
// before passing through trial-clip filtering and Range: bytes=0-0 liveness probing.
type PlaybackCandidate struct {
	ProviderName string            `json:"providerName"`
	Source       string            `json:"source"`
	Quality      string            `json:"quality"`
	URL          string            `json:"url"`
	Headers      map[string]string `json:"headers,omitempty"`
	Referer      string            `json:"referer,omitempty"`
	Size         int64             `json:"size,omitempty"`
}

// PlaybackProvider resolves playable stream URLs for one or more platforms.
type PlaybackProvider interface {
	Name() string
	Tier() string // account_pool | http_template | lx_sandbox | lxserver
	SupportsSource(source string) bool
	ResolveURL(ctx context.Context, track domain.Track, quality string) (*PlaybackCandidate, error)
}

// MetadataProvider provides track search, details, lyrics, and optional MV.
type MetadataProvider interface {
	Name() string
	SupportsSource(source string) bool
	Search(ctx context.Context, source, query string, page, pageSize int) (domain.SearchResult, error)
	GetTracks(ctx context.Context, source string, ids []string) ([]domain.Track, error)
	GetLyrics(ctx context.Context, track domain.Track) (domain.Lyrics, error)
	GetMV(ctx context.Context, source, trackID, vid string) (domain.MVInfo, error)
}

// DiscoveryProvider supplies hot searches, search suggestions, leaderboards, song lists, artist/album pages.
type DiscoveryProvider interface {
	GetHotSearch(ctx context.Context, source string) ([]string, error)
	GetTipSearch(ctx context.Context, source, keyword string) ([]string, error)
	GetLeaderboards(ctx context.Context, source string) ([]domain.Leaderboard, error)
	GetLeaderboardTracks(ctx context.Context, source, bangID string, page int) (domain.SearchResult, error)
	GetSongLists(ctx context.Context, source, tagID, sortID string, page int) ([]domain.SongListSummary, error)
	GetSongListDetail(ctx context.Context, source, listID string, page int) (domain.SongListDetail, error)
	GetArtistDetail(ctx context.Context, source, artistID string) (domain.ArtistDetail, []domain.Track, error)
	GetAlbumDetail(ctx context.Context, source, albumID string) (domain.AlbumDetail, error)
}
