package httptemplate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func TestResolveURL_RedirectAndContentIDAndEmbeddedJSONWildcard(t *testing.T) {
	pool := media.NewTransportPool(store.ProxyConfig{})
	pool.SetAllowLoopbackForTest(true)

	t.Run("302 redirect Location extraction without downloading body", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("server") != "netease" || r.URL.Query().Get("id") != "1363948882" {
				t.Errorf("unexpected query: %s", r.URL.RawQuery)
			}
			w.Header().Set("Location", "https://m701.music.126.net/test-song.mp3")
			w.WriteHeader(http.StatusFound)
		}))
		defer srv.Close()
		u, _ := url.Parse(srv.URL)
		p := New(store.SourceNode{
			Name:           "MetingRedirectTest",
			Kind:           store.SourceKindHTTPTemplate,
			Platforms:      []string{"wy"},
			AllowedDomains: []string{u.Hostname()},
			Template: &store.HTTPTemplateConfig{
				Method:          "GET",
				URLTemplate:     srv.URL + "/meting/?type=url&server={source}&id={songId}",
				SourceMap:       map[string]string{"wy": "netease"},
				ResponseURLPath: "redirect,url,data.url",
			},
		}, pool)

		cand, err := p.ResolveURL(context.Background(), domain.Track{Source: "wy", ID: "1363948882"}, "320k")
		if err != nil {
			t.Fatalf("ResolveURL failed: %v", err)
		}
		if cand.URL != "https://m701.music.126.net/test-song.mp3" {
			t.Fatalf("unexpected URL: %q", cand.URL)
		}
	})

	t.Run("contentId placeholder expansion for Migu", func(t *testing.T) {
		var gotCopyright, gotContent string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotCopyright = r.URL.Query().Get("copyrightId")
			gotContent = r.URL.Query().Get("contentId")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": "000000",
				"data": map[string]any{"url": "//freetyst.nf.migu.cn/demo.mp3"},
			})
		}))
		defer srv.Close()
		u, _ := url.Parse(srv.URL)
		p := New(store.SourceNode{
			Name:           "MiguContentIDTest",
			Kind:           store.SourceKindHTTPTemplate,
			Platforms:      []string{"mg"},
			AllowedDomains: []string{u.Hostname()},
			Template: &store.HTTPTemplateConfig{
				Method:           "GET",
				URLTemplate:      srv.URL + "/listen?copyrightId={copyrightId}&contentId={contentId}",
				ResponseCodePath: "code",
				SuccessCode:      "000000",
				ResponseURLPath:  "data.url",
			},
		}, pool)

		cand, err := p.ResolveURL(context.Background(), domain.Track{
			Source: "mg",
			ID:     "13557600749",
			Meta:   map[string]string{"copyrightId": "13557600749", "contentId": "600930000008487572"},
		}, "128k")
		if err != nil {
			t.Fatalf("ResolveURL failed: %v", err)
		}
		if gotCopyright != "13557600749" || gotContent != "600930000008487572" {
			t.Fatalf("placeholders not expanded: copyright=%q content=%q", gotCopyright, gotContent)
		}
		if cand.URL != "https://freetyst.nf.migu.cn/demo.mp3" {
			t.Fatalf("unexpected protocol-relative URL normalization: %q", cand.URL)
		}
	})

	t.Run("embedded JSON string and wildcard dot-path for Qishui beta-luna", func(t *testing.T) {
		embeddedVideoModel, _ := json.Marshal(map[string]any{
			"video_list": []map[string]any{
				{"main_url": "https://v11-luna.douyinvod.com/track-a.mp4"},
			},
		})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"track_player": map[string]any{
					"video_model": string(embeddedVideoModel),
				},
			})
		}))
		defer srv.Close()
		u, _ := url.Parse(srv.URL)
		p := New(store.SourceNode{
			Name:           "QishuiBetaLunaTest",
			Kind:           store.SourceKindHTTPTemplate,
			Platforms:      []string{"qs"},
			AllowedDomains: []string{u.Hostname()},
			Template: &store.HTTPTemplateConfig{
				Method:          "GET",
				URLTemplate:     srv.URL + "/luna/h5/seo_track?track_id={songId}",
				ResponseURLPath: "track_player.video_model.video_list.*.main_url,track_player.video_model.video_list.*.backup_url",
			},
		}, pool)

		cand, err := p.ResolveURL(context.Background(), domain.Track{Source: "qs", ID: "7079108541549643812"}, "320k")
		if err != nil {
			t.Fatalf("ResolveURL failed: %v", err)
		}
		if cand.URL != "https://v11-luna.douyinvod.com/track-a.mp4" {
			t.Fatalf("unexpected Qishui URL: %q", cand.URL)
		}
	})
}
