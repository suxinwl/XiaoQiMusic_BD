package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// Canonical platform codes shared across XiaoQiMusic, lxserver, and local core.
const (
	SourceTX = "tx" // QQ Music (alias: qq)
	SourceWY = "wy" // NetEase Cloud Music (alias: netease)
	SourceKG = "kg" // Kugou Music
	SourceKW = "kw" // Kuwo Music
	SourceMG = "mg" // Migu Music
	SourceQS = "qs" // Soda / Qishui Music (汽水音乐)
)

// AllSources lists supported platforms in default priority order.
var AllSources = []string{SourceWY, SourceTX, SourceKW, SourceKG, SourceMG, SourceQS}

// NormalizeSource maps user/client aliases into canonical 2-letter platform codes.
func NormalizeSource(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "qq", "tx", "qqmusic", "qq_music":
		return SourceTX
	case "netease", "wy", "163", "cloudmusic":
		return SourceWY
	case "kg", "kugou":
		return SourceKG
	case "kw", "kuwo":
		return SourceKW
	case "mg", "migu":
		return SourceMG
	case "qs", "qishui", "soda", "douyin", "luna":
		return SourceQS
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// IsValidSource checks whether the normalized source is a supported music platform.
func IsValidSource(raw string) bool {
	switch NormalizeSource(raw) {
	case SourceTX, SourceWY, SourceKG, SourceKW, SourceMG, SourceQS:
		return true
	default:
		return false
	}
}

// ToClientSource converts canonical source back to XiaoQiMusic Flutter client names.
func ToClientSource(raw string) string {
	switch NormalizeSource(raw) {
	case SourceTX:
		return "qq"
	case SourceWY:
		return "netease"
	default:
		return NormalizeSource(raw)
	}
}

// SourceDisplayName returns the Chinese display label for UI badges.
func SourceDisplayName(raw string) string {
	switch NormalizeSource(raw) {
	case SourceTX:
		return "QQ音乐"
	case SourceWY:
		return "网易云音乐"
	case SourceKG:
		return "酷狗音乐"
	case SourceKW:
		return "酷我音乐"
	case SourceMG:
		return "咪咕音乐"
	case SourceQS:
		return "汽水音乐"
	default:
		return raw
	}
}

// QualityOrder defines descending audio quality priority for fallback cascades.
var QualityOrder = []string{
	"master",
	"atmos_plus",
	"atmos",
	"hires",
	"flac24bit",
	"flac",
	"320k",
	"192k",
	"128k",
	"96aac",
}

// NormalizeQuality harmonizes XiaoQiMusic client and lxserver quality tokens.
func NormalizeQuality(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "standard", "128mp3", "128k", "128":
		return "128k"
	case "96aac", "aac", "96k":
		return "96aac"
	case "higher", "192mp3", "192k", "192":
		return "192k"
	case "exhigh", "320mp3", "320k", "320", "hq":
		return "320k"
	case "lossless", "flac", "sq":
		return "flac"
	case "flac24bit", "hr":
		return "flac24bit"
	case "hires", "hi-res":
		return "hires"
	case "atmos", "dolby":
		return "atmos"
	case "atmos_plus":
		return "atmos_plus"
	case "master", "jymaster":
		return "master"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// ToClientQuality converts canonical quality to XiaoQiMusic Flutter client identifiers.
func ToClientQuality(raw string) string {
	switch NormalizeQuality(raw) {
	case "master", "atmos_plus", "atmos", "hires":
		return "master"
	case "flac24bit", "flac":
		return "flac"
	case "320k":
		return "320mp3"
	case "192k":
		return "192mp3"
	case "128k":
		return "128mp3"
	case "96aac":
		return "96aac"
	default:
		return raw
	}
}

// QualityBitrateKbps returns an approximate bitrate cap used by Subsonic maxBitRate filtering.
func QualityBitrateKbps(q string) int {
	switch NormalizeQuality(q) {
	case "96aac":
		return 96
	case "128k":
		return 128
	case "192k":
		return 192
	case "320k":
		return 320
	case "flac":
		return 1000
	case "flac24bit", "hires":
		return 2400
	case "atmos", "atmos_plus", "master":
		return 3200
	default:
		return 320
	}
}

// QualityFallbackChain returns candidate qualities starting from target downwards.
func QualityFallbackChain(target string, allowFallback bool) []string {
	norm := NormalizeQuality(target)
	if !allowFallback {
		return []string{norm}
	}
	idx := -1
	for i, q := range QualityOrder {
		if q == norm {
			idx = i
			break
		}
	}
	if idx < 0 {
		return []string{norm, "flac", "320k", "128k"}
	}
	out := make([]string, 0, len(QualityOrder)-idx)
	out = append(out, QualityOrder[idx:]...)
	return out
}

// Track is the canonical cross-platform music representation.
type Track struct {
	Source             string            `json:"source"`
	ID                 string            `json:"id"`
	NumericID          int64             `json:"numericId,omitempty"`
	Mid                string            `json:"mid,omitempty"`
	Name               string            `json:"name"`
	Artists            []string          `json:"artists"`
	ArtistText         string            `json:"artistText,omitempty"`
	Album              string            `json:"album,omitempty"`
	AlbumID            string            `json:"albumId,omitempty"`
	AlbumMid           string            `json:"albumMid,omitempty"`
	CoverURL           string            `json:"coverUrl,omitempty"`
	DurationSeconds    int               `json:"durationSeconds"`
	HasMV              bool              `json:"hasMv"`
	MvID               string            `json:"mvVid,omitempty"`
	AvailableQualities []string          `json:"availableQualities,omitempty"`
	Meta               map[string]string `json:"meta,omitempty"`
}

// MediaKey returns a globally unique composite key for deduplication across sources.
func (t Track) MediaKey() string {
	return NormalizeSource(t.Source) + ":" + strings.TrimSpace(t.ID)
}

// EffectiveArtist returns a clean joined artist display string.
func (t Track) EffectiveArtist() string {
	if len(t.Artists) > 0 {
		return strings.Join(t.Artists, " / ")
	}
	return strings.TrimSpace(t.ArtistText)
}

// EnsureNormalized fills derived fields cleanly.
func (t *Track) EnsureNormalized() {
	t.Source = NormalizeSource(t.Source)
	t.ID = strings.TrimSpace(t.ID)
	if t.ID == "" && t.NumericID > 0 {
		t.ID = strconv.FormatInt(t.NumericID, 10)
	}
	if t.NumericID == 0 && t.ID != "" {
		if n, err := strconv.ParseInt(t.ID, 10, 64); err == nil && n > 0 {
			t.NumericID = n
		}
	}
	if t.ArtistText == "" && len(t.Artists) > 0 {
		t.ArtistText = strings.Join(t.Artists, " / ")
	} else if len(t.Artists) == 0 && t.ArtistText != "" {
		t.Artists = SplitSingers(t.ArtistText)
	}
	if len(t.AvailableQualities) == 0 {
		t.AvailableQualities = []string{"flac", "320k", "128k"}
	}
}

// SearchResult represents a paginated search response.
type SearchResult struct {
	Source   string  `json:"source"`
	Query    string  `json:"query"`
	Page     int     `json:"page"`
	PageSize int     `json:"pageSize"`
	Total    int     `json:"total"`
	HasMore  bool    `json:"hasMore"`
	Items    []Track `json:"items"`
}

// LyricWord represents a single word timing for karaoke word-by-word rendering.
type LyricWord struct {
	StartMs    int    `json:"startMs"`
	DurationMs int    `json:"durationMs"`
	Text       string `json:"text"`
}

// LyricLine represents a parsed synchronized lyric line.
type LyricLine struct {
	TimeMs       int         `json:"timeMs"`
	DurationMs   int         `json:"durationMs,omitempty"`
	Text         string      `json:"text"`
	Translation  string      `json:"translation,omitempty"`
	Romanization string      `json:"romanization,omitempty"`
	Words        []LyricWord `json:"words,omitempty"`
}

// Lyrics carries both raw lyric strings and parsed structured lines.
type Lyrics struct {
	Source       string      `json:"source"`
	TrackID      string      `json:"trackId"`
	SongMid      string      `json:"songMid,omitempty"`
	Title        string      `json:"title,omitempty"`
	Artist       string      `json:"artist,omitempty"`
	Lyric        string      `json:"lyric"`
	Translation  string      `json:"translation,omitempty"`
	Romanization string      `json:"romanization,omitempty"`
	WordByWord   string      `json:"wordByWord,omitempty"`
	Lines        []LyricLine `json:"lines,omitempty"`
}

// MVInfo describes an available music video stream.
type MVInfo struct {
	Source          string `json:"source"`
	TrackID         string `json:"trackId,omitempty"`
	VID             string `json:"vid"`
	Available       bool   `json:"available"`
	URL             string `json:"url,omitempty"`
	ProxyURL        string `json:"proxyUrl,omitempty"`
	Name            string `json:"name,omitempty"`
	Description     string `json:"description,omitempty"`
	CoverURL        string `json:"coverUrl,omitempty"`
	DurationSeconds int    `json:"durationSeconds,omitempty"`
	FileType        string `json:"fileType,omitempty"`
	Bitrate         int    `json:"bitrate,omitempty"`
	FileSize        int64  `json:"fileSize,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

// PlaybackRequest encapsulates all inputs needed to resolve a playable stream.
type PlaybackRequest struct {
	Track               Track    `json:"track"`
	Quality             string   `json:"quality"`
	AllowFallback       bool     `json:"allowFallback"`
	AllowCrossSource    bool     `json:"allowCrossSource"`
	ExcludeProviders    []string `json:"excludeProviders,omitempty"`
	MaxBitrateKbps      int      `json:"maxBitrateKbps,omitempty"`
	PreferCache         bool     `json:"preferCache"`
	PreferAppleFLACMP4  bool     `json:"-"`
	RequestClientOrigin string   `json:"-"`
}

// PlaybackAttempt records one step in the multi-tier resolution pipeline for diagnostics.
type PlaybackAttempt struct {
	Provider   string `json:"provider"`
	Source     string `json:"source"`
	Quality    string `json:"quality"`
	Stage      string `json:"stage"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	LatencyMs  int64  `json:"latencyMs,omitempty"`
	CrossMatch bool   `json:"crossMatch,omitempty"`
}

// PlaybackResult is the resolved playable stream response.
type PlaybackResult struct {
	Source             string            `json:"source"`
	TrackID            string            `json:"trackId"`
	Available          bool              `json:"available"`
	URL                string            `json:"url,omitempty"`
	ProxyURL           string            `json:"proxyUrl,omitempty"`
	DownloadURL        string            `json:"downloadUrl,omitempty"`
	Quality            string            `json:"quality,omitempty"`
	ResolvedSource     string            `json:"resolvedSource,omitempty"`
	ResolvedProvider   string            `json:"resolvedProvider,omitempty"`
	MatchedCrossSource bool              `json:"matchedCrossSource,omitempty"`
	FromCache          bool              `json:"fromCache,omitempty"`
	ProbeState         string            `json:"probeState,omitempty"`
	ContentLength      int64             `json:"contentLength,omitempty"`
	Headers            map[string]string `json:"headers,omitempty"`
	Reason             string            `json:"reason,omitempty"`
	Attempts           []PlaybackAttempt `json:"attempts,omitempty"`
	LatencyMs          int64             `json:"latencyMs,omitempty"`
}

// Discovery types for leaderboards, song lists, hot search, artists, albums.
type Leaderboard struct {
	Source   string `json:"source"`
	ID       string `json:"id"`
	BangID   string `json:"bangId"`
	Name     string `json:"name"`
	CoverURL string `json:"coverUrl,omitempty"`
	Update   string `json:"updateFrequency,omitempty"`
}

type SongListSummary struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Author    string `json:"author,omitempty"`
	CoverURL  string `json:"coverUrl,omitempty"`
	PlayCount string `json:"playCount,omitempty"`
	Total     int    `json:"total,omitempty"`
	Desc      string `json:"desc,omitempty"`
}

type SongListDetail struct {
	SongListSummary
	Tracks []Track `json:"tracks"`
}

type ArtistDetail struct {
	Source     string `json:"source"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	AvatarURL  string `json:"avatarUrl,omitempty"`
	Desc       string `json:"desc,omitempty"`
	SongCount  int    `json:"songCount,omitempty"`
	AlbumCount int    `json:"albumCount,omitempty"`
}

type AlbumDetail struct {
	Source      string  `json:"source"`
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Artist      string  `json:"artist,omitempty"`
	CoverURL    string  `json:"coverUrl,omitempty"`
	PublishTime string  `json:"publishTime,omitempty"`
	Desc        string  `json:"desc,omitempty"`
	Tracks      []Track `json:"tracks,omitempty"`
}

// FormatDuration formats seconds as MM:SS.
func FormatDuration(sec int) string {
	if sec < 0 {
		sec = 0
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}
