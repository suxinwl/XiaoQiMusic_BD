package kugou

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
)

func TestSignWebParamsDeterministic(t *testing.T) {
	params := map[string]string{
		"appid": "1001",
		"mid":   "abcd",
		"plat":  "4",
	}
	got := SignWebParams(params, "")
	wantRaw := webSignSalt + "appid=1001mid=abcdplat=4" + webSignSalt
	sum := md5.Sum([]byte(wantRaw))
	want := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("SignWebParams mismatch: got %s want %s", got, want)
	}
}

func TestSignAndroidParamsDeterministic(t *testing.T) {
	params := map[string]string{
		"userid": "12345",
		"appid":  "1005",
	}
	body := `{"a":1}`
	got := SignAndroidParams(params, body)
	wantRaw := androidSignSalt + "appid=1005userid=12345" + body + androidSignSalt
	sum := md5.Sum([]byte(wantRaw))
	want := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("SignAndroidParams mismatch: got %s want %s", got, want)
	}
}

func TestKugouResolvePlaybackWithAccount(t *testing.T) {
	gwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v5/url" || r.URL.Query().Get("signature") == "" {
			http.Error(w, "bad gateway req", http.StatusBadRequest)
			return
		}
		if r.URL.Query().Get("userid") == "vip_u" {
			_, _ = w.Write([]byte(`{"status":1,"url":["https://cdn.kugou.com/vip-sq.flac"],"fileSize":25000000,"is_free_part":0}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":1,"url":["https://cdn.kugou.com/trial.mp3"],"fileSize":150000,"is_free_part":1}`))
	}))
	defer gwSrv.Close()

	c := &Client{gatewayBaseURL: gwSrv.URL, webPlayBaseURL: gwSrv.URL, testClient: gwSrv.Client()}
	track := domain.Track{
		Source: "kg", ID: "abc123", DurationSeconds: 240,
		Meta: map[string]string{"hash": "abc123", "sqHash": "sq999", "albumId": "42"},
	}
	cand, isTrial, authExp, err := c.ResolvePlaybackWithAccount(context.Background(), track, "flac", "vip_u", "vip_tok", "mid1", "-")
	if err != nil || isTrial || authExp || cand == nil || cand.URL != "https://cdn.kugou.com/vip-sq.flac" {
		t.Fatalf("expected VIP flac stream, got cand=%+v trial=%v authExp=%v err=%v", cand, isTrial, authExp, err)
	}
	candTrial, isTrial2, _, err := c.ResolvePlaybackWithAccount(context.Background(), track, "flac", "free_u", "free_tok", "mid2", "-")
	if err != nil || !isTrial2 || candTrial == nil {
		t.Fatalf("expected trial flag on is_free_part=1, got cand=%+v trial=%v err=%v", candTrial, isTrial2, err)
	}
}

func TestKugouUnionVIPAndDailyYouthVIPClaim(t *testing.T) {
	mode := "ok"
	reportedListen := false
	gwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("appid") != kgYouthAppID || r.URL.Query().Get("signature") == "" {
			http.Error(w, "missing youth signature", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/youth/v1/recharge/receive_vip_listen_song":
			if r.URL.Query().Get("receive_day") == "" || r.URL.Query().Get("source_id") != "90139" {
				http.Error(w, "receive_day/source_id must be in query params", http.StatusBadRequest)
				return
			}
			rawBody, _ := io.ReadAll(r.Body)
			if len(rawBody) != 0 {
				http.Error(w, "expected empty POST body", http.StatusBadRequest)
				return
			}
			switch mode {
			case "ok":
				_, _ = w.Write([]byte(`{"status":1,"error_code":0,"data":{"day":1}}`))
			case "dup":
				_, _ = w.Write([]byte(`{"status":0,"error_code":131001,"error_msg":"今日已领取"}`))
			case "risk":
				_, _ = w.Write([]byte(`{"status":0,"error_code":20028,"error_msg":"账号异常风控"}`))
			case "mismatch":
				_, _ = w.Write([]byte(`{"status":0,"error_code":51002,"error_msg":""}`))
			case "need_listen":
				if !reportedListen {
					_, _ = w.Write([]byte(`{"status":0,"error_code":52001,"error_msg":"今日未听歌，请先听歌"}`))
				} else {
					_, _ = w.Write([]byte(`{"status":1,"error_code":0,"data":{"day":1}}`))
				}
			}
		case "/youth/v2/report/listen_song":
			reportedListen = true
			_, _ = w.Write([]byte(`{"status":1,"error_code":0}`))
		case "/youth/v1/listen_song/upgrade_vip_reward":
			if r.URL.Query().Get("kugouid") != "10086" || r.URL.Query().Get("ad_type") != "1" {
				http.Error(w, "missing upgrade query params", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"status":1,"error_code":0}`))
		case "/v1/get_union_vip":
			if r.URL.Query().Get("busi_type") != "concept" {
				http.Error(w, "missing busi_type=concept", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"status":1,"error_code":0,"data":{"is_vip":1,"vip_type":6,"busi_vip":[{"is_vip":1,"product_type":"tvip","vip_end_time":"2099-12-31 23:59:59"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gwSrv.Close()

	c := &Client{gatewayBaseURL: gwSrv.URL, vipBaseURL: gwSrv.URL, testClient: gwSrv.Client()}
	res, err := c.ClaimDailyYouthVIP(context.Background(), "10086", "tok1", "mid1", "-")
	if err != nil || !res.Claimed || !res.Upgraded || !res.VIPStatus.Active || res.VIPStatus.ExpiresAt <= 0 {
		t.Fatalf("unexpected youth VIP claim result: %+v err=%v", res, err)
	}

	mode = "need_listen"
	reportedListen = false
	resListen, err := c.ClaimDailyYouthVIP(context.Background(), "10086", "tok1", "mid1", "-")
	if err != nil || !reportedListen || !resListen.Claimed {
		t.Fatalf("expected auto listen_song report + retry claim success, got reported=%v res=%+v err=%v", reportedListen, resListen, err)
	}

	mode = "dup"
	resDup, err := c.ClaimDailyYouthVIP(context.Background(), "10086", "tok1", "mid1", "-")
	if err != nil || !resDup.AlreadyClaimedToday {
		t.Fatalf("expected AlreadyClaimedToday on 131001, got %+v err=%v", resDup, err)
	}

	mode = "mismatch"
	_, err = c.ClaimDailyYouthVIP(context.Background(), "10086", "tok1", "mid1", "-")
	if !errors.Is(err, ErrKugouAppIDMismatch) {
		t.Fatalf("expected ErrKugouAppIDMismatch on 51002, got %v", err)
	}

	mode = "risk"
	_, err = c.ClaimDailyYouthVIP(context.Background(), "10086", "tok1", "mid1", "-")
	if err == nil {
		t.Fatalf("expected error on 20028 risk control")
	}
}

func TestKugouSMSReusesMidAndHandlesStringErrorData(t *testing.T) {
	var sendMID, loginMID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v7/send_mobile_code":
			sendMID = r.URL.Query().Get("mid")
			_, _ = w.Write([]byte(`{"status":1,"error_code":0,"data":""}`))
		case "/v7/login_by_verifycode":
			loginMID = r.URL.Query().Get("mid")
			// Simulate Kugou returning string data on error (previously crashed json.Unmarshal).
			_, _ = w.Write([]byte(`{"data":"验证码过期","status":0,"error_code":20020}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{loginBaseURL: srv.URL, testClient: srv.Client()}
	if err := c.SendSMSCodeWithMode(context.Background(), "13800138000", true); err != nil {
		t.Fatalf("SendSMSCodeWithMode failed: %v", err)
	}
	_, err := c.LoginBySMSWithMode(context.Background(), "13800138000", "123456", true)
	if err == nil {
		t.Fatal("expected error for expired verification code")
	}
	if !strings.Contains(err.Error(), "验证码过期") || !strings.Contains(err.Error(), "20020") {
		t.Fatalf("expected clean string data error, got: %v", err)
	}
	if sendMID == "" || sendMID != loginMID {
		t.Fatalf("expected identical decimal mid across SMS send & login, got send=%q login=%q", sendMID, loginMID)
	}
}

func TestKugouImportPublicPlaylistByKugouCodePaginated(t *testing.T) {
	const totalSongs = 405
	var cmdCalls, listCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/command/":
			cmdCalls++
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			// Regression check: Kugou /command/ requires raw string data (NOT object) and fixed clienttime/key tuple.
			codeStr, ok := req["data"].(string)
			if !ok || codeStr != "40532997" {
				_, _ = w.Write([]byte(`{"status":0,"err_code":20010,"error":"invalid syntax","data":[]}`))
				return
			}
			if int(req["clienttime"].(float64)) != 640612895 || req["key"] != "36164c4015e704673c588ee202b9ecb8" {
				_, _ = w.Write([]byte(`{"status":0,"err_code":20011,"error":"bad signature","data":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"status": 1,
				"err_code": 0,
				"data": {
					"info": {
						"name": "Snoopy喜欢的音乐",
						"img_size": "http://imge.kugou.com/stdmusic/{size}/cover.jpg",
						"count": 405,
						"id": "2",
						"userid": "2017282654",
						"global_collection_id": "collection_3_2017282654_2_0"
					},
					"list": []
				}
			}`))
		case "/pubsongs/v2/get_other_list_file_nofilt":
			listCalls++
			if r.URL.Query().Get("global_collection_id") != "collection_3_2017282654_2_0" {
				http.Error(w, "wrong gid", http.StatusBadRequest)
				return
			}
			if r.URL.Query().Get("signature") == "" {
				http.Error(w, "missing signature", http.StatusBadRequest)
				return
			}
			beginIdx, _ := strconv.Atoi(r.URL.Query().Get("begin_idx"))
			pageSize, _ := strconv.Atoi(r.URL.Query().Get("pagesize"))
			endIdx := beginIdx + pageSize
			if endIdx > totalSongs {
				endIdx = totalSongs
			}
			songs := make([]map[string]any, 0, max(0, endIdx-beginIdx))
			for i := beginIdx; i < endIdx; i++ {
				h := fmt.Sprintf("HASH%04d", i)
				songs = append(songs, map[string]any{
					"hash":     h,
					"name":     fmt.Sprintf("歌手%d - 歌曲%d", i, i),
					"album_id": fmt.Sprintf("%d", 1000+i),
					"albuminfo": map[string]any{
						"id":   1000 + i,
						"name": fmt.Sprintf("专辑%d", i),
					},
					"timelen": 215000,
					"cover":   "http://imge.kugou.com/stdmusic/{size}/song.jpg",
					"singerinfo": []map[string]any{
						{"name": fmt.Sprintf("歌手%d", i)},
					},
					"relate_goods": []map[string]any{
						{"hash": h, "bitrate": 128, "level": 2},
						{"hash": h + "_320", "bitrate": 320, "level": 4},
						{"hash": h + "_FLAC", "bitrate": 950, "level": 5},
					},
				})
			}
			resp := map[string]any{
				"status": 1,
				"data": map[string]any{
					"count": totalSongs,
					"list_info": map[string]any{
						"name":  "Snoopy喜欢的音乐",
						"pic":   "http://imge.kugou.com/stdmusic/{size}/cover.jpg",
						"count": totalSongs,
					},
					"songs": songs,
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{
		gatewayBaseURL: srv.URL,
		commandBaseURL: srv.URL,
		testClient:     srv.Client(),
	}

	pl, err := c.ImportPublicPlaylist(context.Background(), "40532997")
	if err != nil {
		t.Fatalf("ImportPublicPlaylist failed: %v", err)
	}
	if cmdCalls != 1 || listCalls != 3 {
		t.Fatalf("expected 1 command call and 3 paginated list calls, got cmd=%d list=%d", cmdCalls, listCalls)
	}
	if pl.Name != "Snoopy喜欢的音乐" {
		t.Fatalf("expected playlist name Snoopy喜欢的音乐, got %q", pl.Name)
	}
	if pl.CoverURL != "http://imge.kugou.com/stdmusic/400/cover.jpg" {
		t.Fatalf("unexpected cover url: %q", pl.CoverURL)
	}
	if len(pl.Tracks) != totalSongs {
		t.Fatalf("expected %d tracks across 3 pages, got %d", totalSongs, len(pl.Tracks))
	}
	if pl.Tracks[0].Meta["hqHash"] != "HASH0000_320" || pl.Tracks[0].Meta["sqHash"] != "HASH0000_FLAC" {
		t.Fatalf("expected hqHash & sqHash populated from relate_goods, got %+v", pl.Tracks[0].Meta)
	}
	if pl.Tracks[0].Name != "歌曲0" || pl.Tracks[0].ArtistText != "歌手0" || pl.Tracks[0].DurationSeconds != 215 {
		t.Fatalf("unexpected track0 metadata: %+v", pl.Tracks[0])
	}

	// Verify share-text extraction ("酷狗码：40532997")
	plText, err := c.ImportPublicPlaylist(context.Background(), "分享Snoopy的歌单，复制酷狗码：40532997 打开酷狗")
	if err != nil || len(plText.Tracks) != totalSongs || plText.Name != "Snoopy喜欢的音乐" {
		t.Fatalf("share text Kugou code import failed: pl=%+v err=%v", plText.Name, err)
	}

	// Verify strict ImportByKugouCode rejects invalid code cleanly (including array `data: []` response)
	if _, err := c.ImportByKugouCode(context.Background(), "99999999"); err == nil {
		t.Fatal("expected ImportByKugouCode to fail on unknown code")
	}
}

func TestKugouDecodeGCIDAndShareURLFallback(t *testing.T) {
	got, ok := decodeKugouGCID("gcid_3z1f5drp1z3z080")
	if !ok || got != "collection_3_2634188201_3_0" {
		t.Fatalf("decodeKugouGCID mismatch: got=(%q, %v) want=(collection_3_2634188201_3_0, true)", got, ok)
	}

	// Test direct gcid_ URL decoded into collection_3_2634188201_3_0 -> gateway fetch
	gwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pubsongs/v2/get_other_list_file_nofilt" && r.URL.Query().Get("global_collection_id") == "collection_3_2634188201_3_0" {
			_, _ = w.Write([]byte(`{
				"status": 1,
				"data": {
					"count": 1,
					"list_info": {"name": "888", "pic": "http://c1.kgimg.com/stdmusic/{size}/a.jpg", "count": 1},
					"songs": [{"hash": "C1AE623A", "name": "周杰伦 - 稻香", "album_id": "101", "albuminfo": {"id": 101, "name": "魔杰座"}, "timelen": 223000, "singerinfo": [{"name": "周杰伦"}]}]
				}
			}`))
			return
		}
		// Simulate window.$output SSR page fallback for unknown gcid_
		if strings.HasPrefix(r.URL.Path, "/songlist/") {
			_, _ = w.Write([]byte(`<html><script>window.$output = {"encode_gic":"gcid_unknown","info":{"listinfo":{"name":"SSR歌单","pic":"http://c1.kgimg.com/stdmusic/{size}/b.jpg","count":1},"songs":[{"hash":"AABBCCDD","name":"林俊杰 - 江南","album_id":"202","albuminfo":{"id":202,"name":"第二天堂"},"timelen":267000,"singerinfo":[{"name":"林俊杰"}]}]}};</script></html>`))
			return
		}
		_, _ = w.Write([]byte(`{"status":0,"data":{"songs":[]}}`))
	}))
	defer gwSrv.Close()

	c := &Client{gatewayBaseURL: gwSrv.URL, commandBaseURL: gwSrv.URL, testClient: gwSrv.Client()}
	shareText := "发现一个很不错的歌单哦《888》你也来听听吧!（来自 @酷狗音乐 海量曲库，极致音质）https://m.kugou.com/songlist/gcid_3z1f5drp1z3z080/?src_cid=3z1f5drp1z3z080&uid=2634188201&chl=message&iszlist=1"
	pl, err := c.ImportPublicPlaylist(context.Background(), shareText)
	if err != nil || pl.Name != "888" || len(pl.Tracks) != 1 || pl.Tracks[0].Name != "稻香" {
		t.Fatalf("gcid share text import failed: pl=%+v err=%v", pl, err)
	}

	// Verify window.$output SSR HTML extraction helper
	ssrRes, _ := c.resolveKugouShareURL(context.Background(), gwSrv.URL+"/songlist/gcid_unknown/")
	if ssrRes.Name != "SSR歌单" || len(ssrRes.DirectTracks) != 1 || ssrRes.DirectTracks[0].Name != "江南" {
		t.Fatalf("window.$output SSR fallback failed: %+v", ssrRes)
	}
}

func TestKugouGetLyrics_KRCAndLRCAndKeywordFallback(t *testing.T) {
	makeKRCBase64 := func(plain string) string {
		var zbuf bytes.Buffer
		zw := zlib.NewWriter(&zbuf)
		_, _ = zw.Write([]byte(plain))
		_ = zw.Close()
		key := [16]byte{0x40, 0x47, 0x61, 0x77, 0x5e, 0x32, 0x74, 0x47, 0x51, 0x36, 0x31, 0x2d, 0xce, 0xd2, 0x6e, 0x69}
		out := make([]byte, len(zbuf.Bytes())+4)
		copy(out[:4], []byte("krc1"))
		for i, b := range zbuf.Bytes() {
			out[i+4] = b ^ key[i%len(key)]
		}
		return base64.StdEncoding.EncodeToString(out)
	}

	krcPayload := makeKRCBase64("[id:$00000000]\n[1000,2000]<0,500,0>故事的<500,500,0>小黄花\n")
	lrcPayload := base64.StdEncoding.EncodeToString([]byte("[00:01.00]兜底LRC歌词\n"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			h := r.URL.Query().Get("hash")
			kw := r.URL.Query().Get("keyword")
			switch {
			case strings.EqualFold(h, "3B58CEEA200F4E76A325B0497E944FCA"):
				_, _ = w.Write([]byte(`{"status":200,"candidates":[{"id":"101","accesskey":"KRCKEY","song":"晴天","singer":"周杰伦"}]}`))
			case strings.EqualFold(h, "9EFB35E43458CC33FA6D8602D3347F0E"):
				_, _ = w.Write([]byte(`{"status":200,"candidates":[{"id":"102","accesskey":"LRCKEY","song":"测试","singer":"歌手"}]}`))
			case h == "" && strings.Contains(kw, "关键词歌"):
				_, _ = w.Write([]byte(`{"status":200,"candidates":[{"id":"102","accesskey":"LRCKEY","song":"关键词歌","singer":"歌手"}]}`))
			default:
				_, _ = w.Write([]byte(`{"status":200,"candidates":[]}`))
			}
		case "/download":
			id := r.URL.Query().Get("id")
			f := r.URL.Query().Get("fmt")
			if id == "101" && f == "krc" {
				_, _ = fmt.Fprintf(w, `{"status":200,"content":%q}`, krcPayload)
				return
			}
			if id == "102" && f == "lrc" {
				_, _ = fmt.Fprintf(w, `{"status":200,"content":%q}`, lrcPayload)
				return
			}
			_, _ = w.Write([]byte(`{"status":200,"content":""}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{krcSearchBaseURL: srv.URL, lyricDownBaseURL: srv.URL, testClient: srv.Client()}

	// 1. KRC happy path (hash only, like Flutter GET /api/lyrics)
	lyr1, err := c.GetLyrics(context.Background(), domain.Track{Source: "kg", ID: "3B58CEEA200F4E76A325B0497E944FCA"})
	if err != nil || !strings.Contains(lyr1.Lyric, "故事的小黄花") || len(lyr1.Lines) != 1 || len(lyr1.Lines[0].Words) != 2 {
		t.Fatalf("expected KRC lyrics decoded with words, got lyr=%+v err=%v", lyr1, err)
	}

	// 2. KRC empty -> automatic LRC fallback
	lyr2, err := c.GetLyrics(context.Background(), domain.Track{Source: "kg", ID: "9EFB35E43458CC33FA6D8602D3347F0E"})
	if err != nil || !strings.Contains(lyr2.Lyric, "兜底LRC歌词") || len(lyr2.Lines) != 1 {
		t.Fatalf("expected LRC fallback, got lyr=%+v err=%v", lyr2, err)
	}

	// 3. Unknown hash -> keyword fallback
	lyr3, err := c.GetLyrics(context.Background(), domain.Track{Source: "kg", ID: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", Name: "关键词歌", ArtistText: "歌手"})
	if err != nil || !strings.Contains(lyr3.Lyric, "兜底LRC歌词") {
		t.Fatalf("expected keyword fallback, got lyr=%+v err=%v", lyr3, err)
	}
}
