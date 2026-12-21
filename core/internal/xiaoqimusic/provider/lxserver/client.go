package lxserver

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

// Client adapts an external isolated lxserver instance (either REST API or Subsonic /rest)
// into Suxin Music's unified MetadataProvider, DiscoveryProvider, and optional PlaybackProvider.
// Respects node.Mode ("metadata_only" disables playback resolution on this node for maximum safety).
type Client struct {
	node store.SourceNode
	pool *media.TransportPool
}

func New(node store.SourceNode, pool *media.TransportPool) *Client {
	return &Client{node: node, pool: pool}
}

func (c *Client) Name() string { return "lxserver:" + c.node.Name }
func (c *Client) Tier() string { return c.node.Kind }
func (c *Client) Node() store.SourceNode { return c.node }

func (c *Client) SupportsSource(source string) bool {
	norm := domain.NormalizeSource(source)
	for _, p := range c.node.Platforms {
		if domain.NormalizeSource(p) == norm {
			return true
		}
	}
	return false
}

func (c *Client) AllowsPlayback() bool {
	return c.node.Mode == store.SourceModeMetadataAndPlayback || c.node.Mode == store.SourceModePlaybackOnly
}

func (c *Client) AllowsMetadata() bool {
	return c.node.Mode == store.SourceModeMetadataAndPlayback || c.node.Mode == store.SourceModeMetadataOnly
}

func (c *Client) httpClient() *http.Client {
	timeout := time.Duration(c.node.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	return c.pool.NewClient(c.node.ProxyGroup, timeout, timeout, c.node.AllowedDomains)
}

func (c *Client) baseURL() string {
	return strings.TrimRight(strings.TrimSpace(c.node.BaseURL), "/")
}

func (c *Client) applyRESTHeaders(req *http.Request) {
	req.Header.Set("User-Agent", "XiaoQiMusic/1.0")
	if c.node.Username != "" {
		req.Header.Set("x-user-name", c.node.Username)
	}
	if c.node.Secret != "" {
		req.Header.Set("x-user-token", c.node.Secret)
	}
}

// CheckHealth pings the upstream lxserver instance and measures latency.
func (c *Client) CheckHealth(ctx context.Context) (status string, latencyMs int, detail string, err error) {
	start := time.Now()
	if c.node.Kind == store.SourceKindLXServerSubsonic {
		u := c.subsonicURL("ping.view", nil)
		resp, err := c.httpClient().Get(u)
		lat := int(time.Since(start).Milliseconds())
		if err != nil {
			return "unhealthy", lat, "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "unhealthy", lat, "", fmt.Errorf("subsonic ping status %d", resp.StatusCode)
		}
		return "healthy", lat, "Subsonic OK", nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/api/music/config", nil)
	if err != nil {
		return "unhealthy", 0, "", err
	}
	c.applyRESTHeaders(req)
	resp, err := c.httpClient().Do(req)
	lat := int(time.Since(start).Milliseconds())
	if err != nil {
		return "unhealthy", lat, "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return "healthy", lat, fmt.Sprintf("REST HTTP %d", resp.StatusCode), nil
	}
	return "unhealthy", lat, "", fmt.Errorf("lxserver status %d", resp.StatusCode)
}

// Search queries lxserver's GET /api/music/search (always passing explicit limit to avoid 60-page full fetch).
func (c *Client) Search(ctx context.Context, source, query string, page, pageSize int) (domain.SearchResult, error) {
	if !c.AllowsMetadata() {
		return domain.SearchResult{}, errors.New("node is playback_only")
	}
	norm := domain.NormalizeSource(source)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = 20
	}
	if c.node.Kind == store.SourceKindLXServerSubsonic {
		return c.searchSubsonic(ctx, norm, query, page, pageSize)
	}

	params := url.Values{}
	params.Set("name", query)
	params.Set("source", norm)
	params.Set("type", "song")
	params.Set("page", strconv.Itoa(page))
	params.Set("limit", strconv.Itoa(pageSize))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/api/music/search?"+params.Encode(), nil)
	if err != nil {
		return domain.SearchResult{}, err
	}
	c.applyRESTHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return domain.SearchResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return domain.SearchResult{}, fmt.Errorf("lxserver search status %d", resp.StatusCode)
	}
	var payload struct {
		List    []map[string]any `json:"list"`
		Total   int              `json:"total"`
		HasMore bool             `json:"hasMore"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return domain.SearchResult{}, err
	}
	items := make([]domain.Track, 0, len(payload.List))
	for _, raw := range payload.List {
		items = append(items, parseLXSong(norm, raw))
	}
	return domain.SearchResult{
		Source:   norm,
		Query:    query,
		Page:     page,
		PageSize: pageSize,
		Total:    payload.Total,
		HasMore:  payload.HasMore,
		Items:    items,
	}, nil
}

// ResolveURL asks lxserver for a playback URL via POST /api/music/url (or Subsonic stream.view).
func (c *Client) ResolveURL(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
	if !c.AllowsPlayback() {
		return nil, errors.New("lxserver node is restricted to metadata_only")
	}
	norm := domain.NormalizeSource(track.Source)
	q := domain.NormalizeQuality(quality)
	if c.node.Kind == store.SourceKindLXServerSubsonic {
		return c.resolveSubsonicStream(ctx, track, q)
	}

	songInfo := map[string]any{
		"source":      norm,
		"id":          track.ID,
		"songmid":     firstNonEmpty(track.Mid, track.ID),
		"name":        track.Name,
		"singer":      track.EffectiveArtist(),
		"albumName":   track.Album,
		"albumId":     firstNonEmpty(track.AlbumID, track.Meta["albumId"]),
		"albumMid":    firstNonEmpty(track.AlbumMid, track.Meta["albumMid"]),
		"interval":    domain.FormatDuration(track.DurationSeconds),
		"hash":        track.Meta["hash"],
		"strMediaMid": firstNonEmpty(track.Meta["strMediaMid"], track.Mid),
		"copyrightId": track.Meta["copyrightId"],
		"lrcUrl":      track.Meta["lrcUrl"],
		"mrcUrl":      track.Meta["mrcUrl"],
		"trcUrl":      track.Meta["trcUrl"],
		"meta": map[string]any{
			"songId":      track.ID,
			"albumId":     firstNonEmpty(track.AlbumID, track.Meta["albumId"]),
			"albumName":   track.Album,
			"hash":        track.Meta["hash"],
			"strMediaMid": firstNonEmpty(track.Meta["strMediaMid"], track.Mid),
			"albumMid":    firstNonEmpty(track.AlbumMid, track.Meta["albumMid"]),
			"copyrightId": track.Meta["copyrightId"],
		},
	}
	bodyBytes, _ := json.Marshal(map[string]any{
		"songInfo":                  songInfo,
		"quality":                   q,
		"enableAutoSwitchApiSource": true,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/api/music/url", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.applyRESTHeaders(req)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result struct {
		URL        string `json:"url"`
		Type       string `json:"type"`
		SourceName string `json:"sourceName"`
		Error      string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(result.URL) == "" {
		msg := result.Error
		if msg == "" {
			msg = fmt.Sprintf("lxserver url status %d", resp.StatusCode)
		}
		return nil, errors.New(msg)
	}
	resolvedQ := q
	if strings.TrimSpace(result.Type) != "" {
		resolvedQ = domain.NormalizeQuality(result.Type)
	}
	return &provider.PlaybackCandidate{
		ProviderName: c.Name(),
		Source:       norm,
		Quality:      resolvedQ,
		URL:          strings.TrimSpace(result.URL),
	}, nil
}

// GetLyrics fetches lyrics (including translation/romanization/word-by-word) from lxserver.
func (c *Client) GetLyrics(ctx context.Context, track domain.Track) (domain.Lyrics, error) {
	norm := domain.NormalizeSource(track.Source)
	bodyBytes, _ := json.Marshal(map[string]any{
		"songInfo": map[string]any{
			"source":      norm,
			"songmid":     firstNonEmpty(track.Mid, track.ID),
			"songId":      track.ID,
			"name":        track.Name,
			"singer":      track.EffectiveArtist(),
			"hash":        track.Meta["hash"],
			"copyrightId": track.Meta["copyrightId"],
			"lrcUrl":      track.Meta["lrcUrl"],
			"mrcUrl":      track.Meta["mrcUrl"],
			"trcUrl":      track.Meta["trcUrl"],
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/api/music/lyric", bytes.NewReader(bodyBytes))
	if err != nil {
		return domain.Lyrics{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.applyRESTHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return domain.Lyrics{}, err
	}
	defer resp.Body.Close()
	var doc struct {
		Lyric   string `json:"lyric"`
		TLyric  string `json:"tlyric"`
		RLyric  string `json:"rlyric"`
		LxLyric string `json:"lxlyric"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&doc); err != nil {
		return domain.Lyrics{}, err
	}
	lyr := domain.Lyrics{
		Source:       norm,
		TrackID:      track.ID,
		SongMid:      track.Mid,
		Title:        track.Name,
		Artist:       track.EffectiveArtist(),
		Lyric:        doc.Lyric,
		Translation:  doc.TLyric,
		Romanization: doc.RLyric,
		WordByWord:   doc.LxLyric,
	}
	lyr.Lines = domain.ParseStructuredLyrics(lyr.Lyric, lyr.Translation, lyr.Romanization, lyr.WordByWord)
	return lyr, nil
}

// GetHotSearch retrieves platform hot search terms from lxserver.
func (c *Client) GetHotSearch(ctx context.Context, source string) ([]string, error) {
	norm := domain.NormalizeSource(source)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/api/music/hotSearch?source="+url.QueryEscape(norm), nil)
	if err != nil {
		return nil, err
	}
	c.applyRESTHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var doc struct {
		List []any `json:"list"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(doc.List))
	for _, item := range doc.List {
		switch v := item.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				out = append(out, strings.TrimSpace(v))
			}
		case map[string]any:
			if kw := firstNonEmpty(strVal(v["keyword"]), strVal(v["k"]), strVal(v["name"])); kw != "" {
				out = append(out, kw)
			}
		}
	}
	return out, nil
}

// GetTipSearch retrieves search autocomplete suggestions.
func (c *Client) GetTipSearch(ctx context.Context, source, keyword string) ([]string, error) {
	norm := domain.NormalizeSource(source)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/api/music/tipSearch?source="+url.QueryEscape(norm)+"&name="+url.QueryEscape(keyword), nil)
	if err != nil {
		return nil, err
	}
	c.applyRESTHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var doc struct {
		List []string `json:"list"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	return doc.List, nil
}

// GetLeaderboards fetches platform chart list.
func (c *Client) GetLeaderboards(ctx context.Context, source string) ([]domain.Leaderboard, error) {
	norm := domain.NormalizeSource(source)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/api/music/leaderboard/boards?source="+url.QueryEscape(norm), nil)
	if err != nil {
		return nil, err
	}
	c.applyRESTHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var doc struct {
		List []map[string]any `json:"list"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	out := make([]domain.Leaderboard, 0, len(doc.List))
	for _, b := range doc.List {
		out = append(out, domain.Leaderboard{
			Source:   norm,
			ID:       strVal(b["id"]),
			BangID:   firstNonEmpty(strVal(b["bangid"]), strVal(b["id"])),
			Name:     strVal(b["name"]),
			CoverURL: strVal(b["pic"]),
			Update:   strVal(b["update_frequency"]),
		})
	}
	return out, nil
}

// GetLeaderboardTracks fetches songs in a leaderboard.
func (c *Client) GetLeaderboardTracks(ctx context.Context, source, bangID string, page int) (domain.SearchResult, error) {
	norm := domain.NormalizeSource(source)
	if page < 1 {
		page = 1
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/api/music/leaderboard/list?source="+url.QueryEscape(norm)+"&bangid="+url.QueryEscape(bangID)+"&page="+strconv.Itoa(page), nil)
	if err != nil {
		return domain.SearchResult{}, err
	}
	c.applyRESTHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return domain.SearchResult{}, err
	}
	defer resp.Body.Close()
	var doc struct {
		List  []map[string]any `json:"list"`
		Total int              `json:"total"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&doc); err != nil {
		return domain.SearchResult{}, err
	}
	tracks := make([]domain.Track, 0, len(doc.List))
	for _, item := range doc.List {
		tracks = append(tracks, parseLXSong(norm, item))
	}
	return domain.SearchResult{Source: norm, Page: page, PageSize: len(tracks), Total: doc.Total, Items: tracks}, nil
}

// GetSongLists retrieves public playlists square from lxserver.
func (c *Client) GetSongLists(ctx context.Context, source, tagID, sortID string, page int) ([]domain.SongListSummary, error) {
	norm := domain.NormalizeSource(source)
	if page < 1 {
		page = 1
	}
	params := url.Values{"source": {norm}, "page": {strconv.Itoa(page)}}
	if tagID != "" {
		params.Set("tagId", tagID)
	}
	if sortID != "" {
		params.Set("sortId", sortID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/api/music/songList/list?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	c.applyRESTHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var doc struct {
		List []map[string]any `json:"list"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	out := make([]domain.SongListSummary, 0, len(doc.List))
	for _, item := range doc.List {
		out = append(out, domain.SongListSummary{
			Source:    norm,
			ID:        strVal(item["id"]),
			Name:      strVal(item["name"]),
			Author:    strVal(item["author"]),
			CoverURL:  strVal(item["img"]),
			PlayCount: strVal(item["play_count"]),
			Desc:      strVal(item["desc"]),
		})
	}
	return out, nil
}

// GetSongListDetail retrieves songs inside a public playlist.
func (c *Client) GetSongListDetail(ctx context.Context, source, listID string, page int) (domain.SongListDetail, error) {
	norm := domain.NormalizeSource(source)
	if page < 1 {
		page = 1
	}
	params := url.Values{"source": {norm}, "id": {listID}, "page": {strconv.Itoa(page)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/api/music/songList/detail?"+params.Encode(), nil)
	if err != nil {
		return domain.SongListDetail{}, err
	}
	c.applyRESTHeaders(req)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return domain.SongListDetail{}, err
	}
	defer resp.Body.Close()
	var doc struct {
		List  []map[string]any `json:"list"`
		Total int              `json:"total"`
		Info  map[string]any   `json:"info"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&doc); err != nil {
		return domain.SongListDetail{}, err
	}
	detail := domain.SongListDetail{
		SongListSummary: domain.SongListSummary{
			Source:   norm,
			ID:       listID,
			Name:     strVal(doc.Info["name"]),
			Author:   strVal(doc.Info["author"]),
			CoverURL: strVal(doc.Info["img"]),
			Desc:     strVal(doc.Info["desc"]),
			Total:    doc.Total,
		},
		Tracks: make([]domain.Track, 0, len(doc.List)),
	}
	for _, item := range doc.List {
		detail.Tracks = append(detail.Tracks, parseLXSong(norm, item))
	}
	return detail, nil
}

func (c *Client) subsonicURL(endpoint string, extra url.Values) string {
	salt := "sxm" + strconv.FormatInt(time.Now().Unix()%100000, 10)
	sum := md5.Sum([]byte(c.node.Secret + salt))
	q := url.Values{
		"u": {c.node.Username},
		"t": {hex.EncodeToString(sum[:])},
		"s": {salt},
		"v": {"1.16.1"},
		"c": {"xiaoqi-music"},
		"f": {"json"},
	}
	for k, vals := range extra {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	base := c.baseURL()
	if !strings.HasSuffix(base, "/rest") {
		base += "/rest"
	}
	return base + "/" + strings.TrimPrefix(endpoint, "/") + "?" + q.Encode()
}

func (c *Client) searchSubsonic(ctx context.Context, source, query string, page, pageSize int) (domain.SearchResult, error) {
	q := url.Values{
		"query":      {source + ":" + query},
		"songCount":  {strconv.Itoa(pageSize)},
		"songOffset": {strconv.Itoa((page - 1) * pageSize)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.subsonicURL("search3.view", q), nil)
	if err != nil {
		return domain.SearchResult{}, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return domain.SearchResult{}, err
	}
	defer resp.Body.Close()
	var envelope struct {
		SubsonicResponse struct {
			SearchResult3 struct {
				Song []struct {
					ID       string `json:"id"`
					Title    string `json:"title"`
					Artist   string `json:"artist"`
					Album    string `json:"album"`
					Duration int    `json:"duration"`
					CoverArt string `json:"coverArt"`
				} `json:"song"`
			} `json:"searchResult3"`
		} `json:"subsonic-response"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&envelope); err != nil {
		return domain.SearchResult{}, err
	}
	items := make([]domain.Track, 0, len(envelope.SubsonicResponse.SearchResult3.Song))
	for _, s := range envelope.SubsonicResponse.SearchResult3.Song {
		src := source
		tid := s.ID
		if parts := strings.SplitN(s.ID, "_", 2); len(parts) == 2 && domain.IsValidSource(parts[0]) {
			src = domain.NormalizeSource(parts[0])
			tid = parts[1]
		}
		t := domain.Track{
			Source:          src,
			ID:              tid,
			Mid:             tid,
			Name:            s.Title,
			ArtistText:      s.Artist,
			Album:           s.Album,
			DurationSeconds: s.Duration,
			Meta:            map[string]string{"subsonicId": s.ID},
		}
		t.EnsureNormalized()
		items = append(items, t)
	}
	return domain.SearchResult{Source: source, Query: query, Page: page, PageSize: pageSize, Total: len(items), Items: items}, nil
}

func (c *Client) resolveSubsonicStream(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
	subID := firstNonEmpty(track.Meta["subsonicId"], domain.NormalizeSource(track.Source)+"_"+firstNonEmpty(track.Mid, track.ID))
	q := url.Values{"id": {subID}}
	br := domain.QualityBitrateKbps(quality)
	if br > 0 && br <= 320 {
		q.Set("maxBitRate", strconv.Itoa(br))
	}
	streamURL := c.subsonicURL("stream.view", q)

	// Inspect 302 Location without following so our own StreamProxy/Probe can verify the resolved CDN directly.
	client := c.httpClient()
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := noRedirect.Do(req)
	if err != nil {
		return nil, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if loc := strings.TrimSpace(resp.Header.Get("Location")); loc != "" {
			return &provider.PlaybackCandidate{
				ProviderName: c.Name(),
				Source:       domain.NormalizeSource(track.Source),
				Quality:      quality,
				URL:          loc,
			}, nil
		}
	}
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
		return &provider.PlaybackCandidate{
			ProviderName: c.Name(),
			Source:       domain.NormalizeSource(track.Source),
			Quality:      quality,
			URL:          streamURL,
		}, nil
	}
	return nil, fmt.Errorf("subsonic stream returned %d", resp.StatusCode)
}

func parseLXSong(source string, raw map[string]any) domain.Track {
	meta := map[string]string{}
	if m, ok := raw["meta"].(map[string]any); ok {
		for _, k := range []string{"hash", "albumId", "albumMid", "strMediaMid", "copyrightId", "songId", "lrcUrl", "mrcUrl", "trcUrl"} {
			if v := strVal(m[k]); v != "" {
				meta[k] = v
			}
		}
	}
	for _, k := range []string{"hash", "albumId", "albumMid", "strMediaMid", "copyrightId", "lrcUrl", "mrcUrl", "trcUrl"} {
		if v := strVal(raw[k]); v != "" && meta[k] == "" {
			meta[k] = v
		}
	}
	id := firstNonEmpty(strVal(raw["songmid"]), strVal(raw["songId"]), strVal(raw["id"]), meta["hash"], meta["copyrightId"])
	t := domain.Track{
		Source:          source,
		ID:              id,
		Mid:             firstNonEmpty(strVal(raw["songmid"]), meta["strMediaMid"], id),
		Name:            strVal(raw["name"]),
		ArtistText:      strVal(raw["singer"]),
		Album:           firstNonEmpty(strVal(raw["albumName"]), strVal(raw["album"])),
		AlbumID:         firstNonEmpty(strVal(raw["albumId"]), meta["albumId"]),
		AlbumMid:        firstNonEmpty(strVal(raw["albumMid"]), meta["albumMid"]),
		CoverURL:        firstNonEmpty(strVal(raw["img"]), strVal(raw["pic"])),
		DurationSeconds: parseIntervalSeconds(strVal(raw["interval"])),
		Meta:            meta,
	}
	if types, ok := raw["types"].([]any); ok && len(types) > 0 {
		for _, ti := range types {
			if tm, ok := ti.(map[string]any); ok {
				if q := strVal(tm["type"]); q != "" {
					t.AvailableQualities = append(t.AvailableQualities, domain.NormalizeQuality(q))
				}
			}
		}
	}
	t.EnsureNormalized()
	return t
}

func parseIntervalSeconds(interval string) int {
	parts := strings.Split(strings.TrimSpace(interval), ":")
	if len(parts) == 2 {
		m, _ := strconv.Atoi(parts[0])
		s, _ := strconv.Atoi(parts[1])
		return m*60 + s
	}
	n, _ := strconv.Atoi(interval)
	return n
}

func strVal(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
