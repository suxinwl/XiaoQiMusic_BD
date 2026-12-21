package registry

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/kugou"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/kuwo"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/migu"
)

func TestRegistryGetLyrics_DispatchesKugouMiguKuwoAndCrossFallback(t *testing.T) {
	lrcB64 := base64.StdEncoding.EncodeToString([]byte("[00:01.00]酷狗零JS歌词\n"))
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			if r.URL.Query().Get("hash") != "" || strings.Contains(r.URL.Query().Get("keyword"), "跨源歌词测试") {
				_, _ = w.Write([]byte(`{"status":200,"candidates":[{"id":"kg1","accesskey":"ak1","song":"测试歌","singer":"歌手"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":200,"candidates":[]}`))
		case "/download":
			if r.URL.Query().Get("fmt") == "lrc" {
				_, _ = w.Write([]byte(`{"status":200,"content":"` + lrcB64 + `"}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":200,"content":""}`))
		case "/MIGUM2.0/v1.0/content/resourceinfo.do":
			if r.URL.Query().Get("copyrightId") == "6005661L8VU" {
				_, _ = w.Write([]byte(`{"code":"000000","resource":[{"songName":"孤雏","singer":"Aga","lrcUrl":"` + srv.URL + `/migu.lrc"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":"000000","resource":[]}`))
		case "/migu.lrc":
			_, _ = w.Write([]byte("[00:01.00]咪咕零JS歌词\n"))
		case "/openapi/v1/www/lyric/getlyric":
			if r.URL.Query().Get("musicId") == "5886682" {
				_, _ = w.Write([]byte(`{"code":200,"data":{"lrclist":[{"lineLyric":"酷我零JS歌词","time":"1.0"}]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":301,"data":null}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	kgCli := kugou.New(nil)
	kgCli.SetLyricTestServerForTest(srv.URL, srv.Client())
	mgCli := migu.New(nil)
	mgCli.SetLyricTestServerForTest(srv.URL, srv.Client())
	kwCli := kuwo.New(nil)
	kwCli.SetLyricTestServerForTest(srv.URL, srv.Client())

	reg := &Registry{
		kgClient: kgCli,
		mgClient: mgCli,
		kwClient: kwCli,
	}

	// 1. Kugou (kg) native zero-JS lyrics
	lyrKG, err := reg.GetLyrics(context.Background(), domain.Track{Source: "kg", ID: "3B58CEEA200F4E76A325B0497E944FCA"})
	if err != nil || !strings.Contains(lyrKG.Lyric, "酷狗零JS歌词") || lyrKG.Source != domain.SourceKG {
		t.Fatalf("expected kg lyrics, got lyr=%+v err=%v", lyrKG, err)
	}

	// 2. Migu (mg) native zero-JS lyrics
	lyrMG, err := reg.GetLyrics(context.Background(), domain.Track{Source: "mg", ID: "6005661L8VU"})
	if err != nil || !strings.Contains(lyrMG.Lyric, "咪咕零JS歌词") || lyrMG.Source != domain.SourceMG {
		t.Fatalf("expected mg lyrics, got lyr=%+v err=%v", lyrMG, err)
	}

	// 3. Kuwo (kw) native zero-JS lyrics
	lyrKW, err := reg.GetLyrics(context.Background(), domain.Track{Source: "kw", ID: "5886682"})
	if err != nil || !strings.Contains(lyrKW.Lyric, "酷我零JS歌词") || lyrKW.Source != domain.SourceKW {
		t.Fatalf("expected kw lyrics, got lyr=%+v err=%v", lyrKW, err)
	}

	// 4. Cross-platform fallback when Migu has no native lyric for this track but Name is known
	lyrCross, err := reg.GetLyrics(context.Background(), domain.Track{Source: "mg", ID: "NO_LYRIC_CID", Name: "跨源歌词测试", ArtistText: "歌手"})
	if err != nil || !strings.Contains(lyrCross.Lyric, "酷狗零JS歌词") || lyrCross.Source != domain.SourceMG || lyrCross.TrackID != "NO_LYRIC_CID" {
		t.Fatalf("expected cross-platform lyric fallback preserving mg metadata, got lyr=%+v err=%v", lyrCross, err)
	}
}
