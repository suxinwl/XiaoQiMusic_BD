package subsonic

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/registry"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/resolver"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

// Handler exposes a Subsonic / OpenSubsonic v1.16.1 API at /rest/* for third-party clients
// (Yinliu/音流, Feishin, Symfonium, Amperfy, etc.). Authentication uses query params (u/t/s or u/p),
// cleanly bypassing GoSuxin's Authorization/Cookie header stripping.
type Handler struct {
	st          *store.Store
	registry    *registry.Registry
	res         *resolver.Resolver
	streamProxy *media.StreamProxy
	coverProxy  *media.CoverProxy

	mu        sync.RWMutex
	songCache map[string]domain.Track // key: "source_id"
}

func NewHandler(st *store.Store, reg *registry.Registry, res *resolver.Resolver, sp *media.StreamProxy, cp *media.CoverProxy) *Handler {
	return &Handler{
		st:          st,
		registry:    reg,
		res:         res,
		streamProxy: sp,
		coverProxy:  cp,
		songCache:   map[string]domain.Track{},
	}
}

func (h *Handler) rememberTrack(t domain.Track) string {
	t.EnsureNormalized()
	key := t.Source + "_" + t.ID
	h.mu.Lock()
	if len(h.songCache) > 4000 {
		h.songCache = map[string]domain.Track{}
	}
	h.songCache[key] = t
	h.mu.Unlock()
	return key
}

func (h *Handler) lookupTrack(id string) (domain.Track, bool) {
	h.mu.RLock()
	t, ok := h.songCache[id]
	h.mu.RUnlock()
	if ok {
		return t, true
	}
	if parts := strings.SplitN(id, "_", 2); len(parts) == 2 && domain.IsValidSource(parts[0]) {
		t := domain.Track{Source: parts[0], ID: parts[1], Mid: parts[1]}
		t.EnsureNormalized()
		return t, true
	}
	return domain.Track{}, false
}

// ServeHTTP dispatches /rest/<method>[.view] requests.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cfg, err := h.st.GetSettings(r.Context())
	if err == nil && !cfg.EnableSubsonic {
		writeSubsonicError(w, r, 50, "Subsonic service is disabled")
		return
	}

	// Authenticate via Subsonic query parameters u + (p or t+s).
	q := r.URL.Query()
	member, ok, err := h.st.VerifySubsonicCredentials(r.Context(), q.Get("u"), q.Get("p"), q.Get("t"), q.Get("s"))
	if err != nil {
		writeSubsonicError(w, r, 0, "Authentication error")
		return
	}
	if !ok {
		writeSubsonicError(w, r, 40, "Wrong username or password")
		return
	}

	endpoint := r.URL.Path
	if idx := strings.Index(endpoint, "/rest/"); idx >= 0 {
		endpoint = endpoint[idx+len("/rest/"):]
	} else {
		endpoint = strings.TrimPrefix(endpoint, "/rest/")
	}
	endpoint = strings.TrimSuffix(strings.Trim(endpoint, "/"), ".view")

	switch endpoint {
	case "ping":
		writeSubsonicOK(w, r, nil)
	case "getLicense":
		writeSubsonicOK(w, r, map[string]any{"license": map[string]any{"valid": true, "email": member.Email}})
	case "getOpenSubsonicExtensions":
		writeSubsonicOK(w, r, map[string]any{"openSubsonicExtensions": []map[string]any{
			{"name": "songLyrics", "versions": []int{1}},
		}})
	case "search3", "search2":
		h.handleSearch3(w, r, member)
	case "getPlaylists":
		h.handleGetPlaylists(w, r, member)
	case "getPlaylist":
		h.handleGetPlaylist(w, r, member)
	case "getSong":
		h.handleGetSong(w, r)
	case "stream", "download":
		h.handleStream(w, r, endpoint == "download", cfg)
	case "getCoverArt":
		h.handleCoverArt(w, r)
	case "getLyricsBySongId", "getLyrics":
		h.handleLyrics(w, r)
	case "star":
		h.handleStar(w, r, member, true)
	case "unstar":
		h.handleStar(w, r, member, false)
	case "getStarred2", "getStarred":
		h.handleGetStarred(w, r, member)
	case "getMusicFolders":
		writeSubsonicOK(w, r, map[string]any{"musicFolders": map[string]any{"musicFolder": []map[string]any{{"id": 1, "name": "小柒音乐"}}}})
	default:
		writeSubsonicOK(w, r, nil)
	}
}

func (h *Handler) handleSearch3(w http.ResponseWriter, r *http.Request, _ store.Member) {
	q := strings.TrimSpace(r.URL.Query().Get("query"))
	q = strings.Trim(q, `"`)
	count, _ := strconv.Atoi(r.URL.Query().Get("songCount"))
	if count <= 0 || count > 50 {
		count = 20
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("songOffset"))
	page := (offset / count) + 1

	var sr domain.SearchResult
	var err error
	if q == "" {
		sr = domain.SearchResult{Items: []domain.Track{}}
	} else if parts := strings.SplitN(q, ":", 2); len(parts) == 2 && domain.IsValidSource(parts[0]) {
		sr, err = h.registry.SearchPlatform(r.Context(), parts[0], strings.TrimSpace(parts[1]), page, count)
	} else {
		sr, err = h.registry.SearchAll(r.Context(), q, page, count)
	}
	if err != nil {
		writeSubsonicOK(w, r, map[string]any{"searchResult3": map[string]any{"song": []any{}, "artist": []any{}, "album": []any{}}})
		return
	}
	songs := make([]map[string]any, 0, len(sr.Items))
	for _, t := range sr.Items {
		songs = append(songs, h.toSubsonicSong(t))
	}
	writeSubsonicOK(w, r, map[string]any{
		"searchResult3": map[string]any{"song": songs, "artist": []any{}, "album": []any{}},
	})
}

func (h *Handler) handleGetPlaylists(w http.ResponseWriter, r *http.Request, member store.Member) {
	ownerID := strconv.FormatInt(member.ID, 10)
	pls, err := h.st.ListPlaylists(r.Context(), "member", ownerID)
	if err != nil {
		writeSubsonicError(w, r, 0, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(pls))
	for _, pl := range pls {
		out = append(out, map[string]any{
			"id":        strconv.FormatInt(pl.ID, 10),
			"name":      pl.Name,
			"owner":     member.Username,
			"public":    false,
			"songCount": pl.ItemCount,
			"duration":  pl.ItemCount * 210,
		})
	}
	writeSubsonicOK(w, r, map[string]any{"playlists": map[string]any{"playlist": out}})
}

func (h *Handler) handleGetPlaylist(w http.ResponseWriter, r *http.Request, member store.Member) {
	plID, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	ownerID := strconv.FormatInt(member.ID, 10)
	pl, err := h.st.GetPlaylist(r.Context(), plID, "member", ownerID)
	if err != nil {
		writeSubsonicError(w, r, 70, "Playlist not found")
		return
	}
	tracks, _ := h.st.GetPlaylistTracks(r.Context(), pl.ID, pl.Kind == store.PlaylistKindRecent)
	entries := make([]map[string]any, 0, len(tracks))
	totalDur := 0
	for _, t := range tracks {
		entries = append(entries, h.toSubsonicSong(t))
		totalDur += t.DurationSeconds
	}
	writeSubsonicOK(w, r, map[string]any{
		"playlist": map[string]any{
			"id":        strconv.FormatInt(pl.ID, 10),
			"name":      pl.Name,
			"owner":     member.Username,
			"public":    false,
			"songCount": len(entries),
			"duration":  totalDur,
			"entry":     entries,
		},
	})
}

func (h *Handler) handleGetSong(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	t, ok := h.lookupTrack(id)
	if !ok {
		writeSubsonicError(w, r, 70, "Song not found")
		return
	}
	writeSubsonicOK(w, r, map[string]any{"song": h.toSubsonicSong(t)})
}

func (h *Handler) handleStream(w http.ResponseWriter, r *http.Request, isDownload bool, cfg store.PluginSettings) {
	id := r.URL.Query().Get("id")
	track, ok := h.lookupTrack(id)
	if !ok {
		http.Error(w, "song not found", http.StatusNotFound)
		return
	}
	maxBR, _ := strconv.Atoi(r.URL.Query().Get("maxBitRate"))
	quality := cfg.DefaultQuality
	if maxBR > 0 {
		switch {
		case maxBR <= 128:
			quality = "128k"
		case maxBR <= 192:
			quality = "192k"
		case maxBR <= 320:
			quality = "320k"
		default:
			quality = "flac"
		}
	}

	res := h.res.Resolve(r.Context(), domain.PlaybackRequest{
		Track:            track,
		Quality:          quality,
		AllowFallback:    true,
		AllowCrossSource: cfg.AllowCrossSourceMatch,
		MaxBitrateKbps:   maxBR,
		PreferCache:      true,
	})
	if !res.Available {
		http.Error(w, "audio unavailable: "+res.Reason, http.StatusNotFound)
		return
	}
	// If proxyUrl is available, delegate directly into StreamProxy with its capability token.
	if res.ProxyURL != "" && h.streamProxy != nil {
		if parsed, err := url.Parse(res.ProxyURL); err == nil {
			r2 := r.Clone(r.Context())
			q := r2.URL.Query()
			q.Set("tk", parsed.Query().Get("tk"))
			if isDownload {
				q.Set("download", "1")
			}
			r2.URL.RawQuery = q.Encode()
			h.streamProxy.ServeStream(w, r2, "stream", cfg.EnableCacheOnPlay)
			return
		}
	}
	http.Redirect(w, r, res.URL, http.StatusFound)
}

func (h *Handler) handleCoverArt(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	t, ok := h.lookupTrack(id)
	if !ok || t.CoverURL == "" {
		http.NotFound(w, r)
		return
	}
	r2 := r.Clone(r.Context())
	q := url.Values{"url": {t.CoverURL}}
	if sz := r.URL.Query().Get("size"); sz != "" {
		q.Set("size", sz)
	}
	r2.URL.RawQuery = q.Encode()
	h.coverProxy.ServeCover(w, r2)
}

func (h *Handler) handleLyrics(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	t, ok := h.lookupTrack(id)
	if !ok {
		writeSubsonicOK(w, r, map[string]any{"lyricsList": map[string]any{"structuredLyrics": []any{}}})
		return
	}
	lyr, _ := h.registry.GetLyrics(r.Context(), t)
	lines := make([]map[string]any, 0, len(lyr.Lines))
	for _, l := range lyr.Lines {
		val := l.Text
		if l.Translation != "" {
			val += "\n" + l.Translation
		}
		lines = append(lines, map[string]any{"start": l.TimeMs, "value": val})
	}
	writeSubsonicOK(w, r, map[string]any{
		"lyricsList": map[string]any{
			"structuredLyrics": []map[string]any{{
				"displayArtist": t.EffectiveArtist(),
				"displayTitle":  t.Name,
				"lang":          "zh",
				"synced":        len(lines) > 0,
				"line":          lines,
			}},
		},
	})
}

func (h *Handler) handleStar(w http.ResponseWriter, r *http.Request, member store.Member, add bool) {
	ownerID := strconv.FormatInt(member.ID, 10)
	fav, _, err := h.st.EnsureBuiltInPlaylists(r.Context(), "member", ownerID)
	if err != nil {
		writeSubsonicError(w, r, 0, err.Error())
		return
	}
	for _, id := range r.URL.Query()["id"] {
		if t, ok := h.lookupTrack(id); ok {
			if add {
				_, _, _ = h.st.AddTracksToPlaylist(r.Context(), fav.ID, []domain.Track{t})
			} else {
				_ = h.st.RemoveTrackFromPlaylist(r.Context(), fav.ID, t.Source, t.ID)
			}
		}
	}
	writeSubsonicOK(w, r, nil)
}

func (h *Handler) handleGetStarred(w http.ResponseWriter, r *http.Request, member store.Member) {
	ownerID := strconv.FormatInt(member.ID, 10)
	fav, _, _ := h.st.EnsureBuiltInPlaylists(r.Context(), "member", ownerID)
	tracks, _ := h.st.GetPlaylistTracks(r.Context(), fav.ID, false)
	songs := make([]map[string]any, 0, len(tracks))
	for _, t := range tracks {
		songs = append(songs, h.toSubsonicSong(t))
	}
	writeSubsonicOK(w, r, map[string]any{
		"starred2": map[string]any{"song": songs, "artist": []any{}, "album": []any{}},
	})
}

func (h *Handler) toSubsonicSong(t domain.Track) map[string]any {
	sid := h.rememberTrack(t)
	return map[string]any{
		"id":          sid,
		"parent":      "1",
		"isDir":       false,
		"title":       t.Name,
		"album":       t.Album,
		"artist":      t.EffectiveArtist(),
		"duration":    t.DurationSeconds,
		"coverArt":    sid,
		"suffix":      "mp3",
		"contentType": "audio/mpeg",
		"type":        "music",
	}
}

func writeSubsonicOK(w http.ResponseWriter, r *http.Request, extra map[string]any) {
	body := map[string]any{
		"status":        "ok",
		"version":       "1.16.1",
		"type":          "xiaoqi-music",
		"serverVersion": "1.1.0",
		"openSubsonic":  true,
	}
	for k, v := range extra {
		body[k] = v
	}
	writeSubsonicPayload(w, r, body)
}

func writeSubsonicError(w http.ResponseWriter, r *http.Request, code int, msg string) {
	writeSubsonicPayload(w, r, map[string]any{
		"status":        "failed",
		"version":       "1.16.1",
		"type":          "xiaoqi-music",
		"serverVersion": "1.1.0",
		"error":         map[string]any{"code": code, "message": msg},
	})
}

func writeSubsonicPayload(w http.ResponseWriter, r *http.Request, body map[string]any) {
	f := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("f")))
	if f == "json" || f == "jsonp" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		b, _ := json.Marshal(map[string]any{"subsonic-response": body})
		if f == "jsonp" {
			cb := r.URL.Query().Get("callback")
			if cb == "" {
				cb = "callback"
			}
			_, _ = w.Write([]byte(cb + "(" + string(b) + ");"))
			return
		}
		_, _ = w.Write(b)
		return
	}
	// Minimal XML envelope for legacy Subsonic clients.
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	status, _ := body["status"].(string)
	if errObj, ok := body["error"].(map[string]any); ok {
		type xmlErr struct {
			Code int    `xml:"code,attr"`
			Msg  string `xml:"message,attr"`
		}
		type xmlResp struct {
			XMLName xml.Name `xml:"subsonic-response"`
			Xmlns   string   `xml:"xmlns,attr"`
			Status  string   `xml:"status,attr"`
			Version string   `xml:"version,attr"`
			Error   xmlErr   `xml:"error"`
		}
		out, _ := xml.Marshal(xmlResp{
			Xmlns: "http://subsonic.org/restapi", Status: "failed", Version: "1.16.1",
			Error: xmlErr{Code: errObj["code"].(int), Msg: fmt.Sprint(errObj["message"])},
		})
		_, _ = w.Write([]byte(xml.Header))
		_, _ = w.Write(out)
		return
	}
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><subsonic-response xmlns="http://subsonic.org/restapi" status="%s" version="1.16.1" type="xiaoqi-music" openSubsonic="true"/>`, status)
}
