package kuwo

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
)

func TestSendSMSAndLoginByMobilePayload(t *testing.T) {
	t.Run("SendSMS preserves string and large integer tm without scientific notation", func(t *testing.T) {
		cases := []struct {
			name     string
			rawResp  string
			wantTM   string
			wantFail bool
		}{
			{
				name:    "opaque string tm",
				rawResp: `{"code":200,"msg":"success","data":{"tm":"9f2b1c8e7d6a543210abcdef12345678"}}`,
				wantTM:  "9f2b1c8e7d6a543210abcdef12345678",
			},
			{
				name:    "13-digit numeric timestamp tm",
				rawResp: `{"code":200,"msg":"success","data":{"tm":1795848284849}}`,
				wantTM:  "1795848284849",
			},
			{
				name:     "null tm rejected clearly",
				rawResp:  `{"code":200,"msg":"success","data":{"tm":null}}`,
				wantFail: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/api/sms/mobileLoginCode" {
						t.Fatalf("unexpected path: %s", r.URL.Path)
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.rawResp))
				}))
				defer srv.Close()

				c := &Client{wwwBaseURL: srv.URL, testClient: srv.Client()}
				got, err := c.SendSMS(context.Background(), "13800138000", "tok-1", "ABCD")
				if tc.wantFail {
					if err == nil {
						t.Fatalf("expected error, got tm=%q", got)
					}
					return
				}
				if err != nil {
					t.Fatalf("SendSMS error: %v", err)
				}
				if got != tc.wantTM {
					t.Fatalf("tm mismatch: got %q, want %q", got, tc.wantTM)
				}
			})
		}
	})

	t.Run("LoginByMobile sends official smsCode field and preserves numeric userid", func(t *testing.T) {
		var captured map[string]string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/www/login/loginByMobile" {
				t.Fatalf("unexpected path: %s", r.URL.Path)
			}
			if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"cookies":{"userid":1234567890,"websid":"sid_xyz","kw_token":"tok_abc","uname":"测试酷我"}}}`))
		}))
		defer srv.Close()

		c := &Client{wapiBaseURL: srv.URL, testClient: srv.Client()}
		res, err := c.LoginByMobile(context.Background(), "13800138000", "654321", "tm_token_123")
		if err != nil {
			t.Fatalf("LoginByMobile error: %v", err)
		}
		if captured["smsCode"] != "654321" {
			t.Fatalf("expected official JSON field smsCode=654321, got payload=%v", captured)
		}
		if _, hasLegacy := captured["code"]; hasLegacy {
			t.Fatalf("must not send legacy 'code' field: %v", captured)
		}
		if captured["mobile"] != "13800138000" || captured["tm"] != "tm_token_123" {
			t.Fatalf("unexpected mobile/tm in payload: %v", captured)
		}
		if res.UserID != "1234567890" {
			t.Fatalf("numeric userid should not use scientific notation, got %q", res.UserID)
		}
		if res.WebSID != "sid_xyz" || res.KWToken != "tok_abc" || res.Nickname != "测试酷我" {
			t.Fatalf("unexpected login result: %+v", res)
		}
	})

	t.Run("LoginByMobile rejects empty tm clearly before hitting upstream", func(t *testing.T) {
		c := &Client{}
		if _, err := c.LoginByMobile(context.Background(), "13800138000", "654321", ""); err == nil {
			t.Fatal("expected error when tm is empty")
		}
	})

	t.Run("LoginByMobile extracts Kuwo web cookie fields uname3, pic3, and prefers websid over sid", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"cookies":{"userid":504336924,"sid":"short_sid","websid":"real_websid","uname3":"%E5%B0%8F%E6%9F%92%E9%9F%B3%E4%B9%90","pic3":"https%3A%2F%2Fimg.kuwo.cn%2Fa.jpg"}}}`))
		}))
		defer srv.Close()

		c := &Client{wapiBaseURL: srv.URL, testClient: srv.Client()}
		res, err := c.LoginByMobile(context.Background(), "13800138000", "654321", "tm_1")
		if err != nil {
			t.Fatalf("LoginByMobile error: %v", err)
		}
		if res.UserID != "504336924" || res.WebSID != "real_websid" {
			t.Fatalf("expected userid=504336924 websid=real_websid, got %+v", res)
		}
		if res.Nickname != "小柒音乐" || res.AvatarURL != "https://img.kuwo.cn/a.jpg" {
			t.Fatalf("expected decoded uname3/pic3, got nick=%q avatar=%q", res.Nickname, res.AvatarURL)
		}
	})

	t.Run("VerifyAccount succeeds on empty nplserver 200 body and parses VIP expiry", func(t *testing.T) {
		vipSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"vipLuxuryExpire":"1999999999000","vipExpire":"0","svipExpire":"0","time":"1795860871599"},"meta":{"code":200,"desc":"成功"}}`))
		}))
		defer vipSrv.Close()
		plSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK) // empty body like live nplserver.kuwo.cn/pl.svc?op=getlist
		}))
		defer plSrv.Close()

		c := &Client{vipBaseURL: vipSrv.URL, plBaseURL: plSrv.URL, testClient: vipSrv.Client()}
		st, err := c.VerifyAccount(context.Background(), "504336924", "real_websid", "小柒音乐")
		if err != nil {
			t.Fatalf("VerifyAccount error: %v", err)
		}
		if !st.Valid || st.VIPLevel != 2 || st.VIPLabel != "豪华VIP" || st.Nickname != "小柒音乐" {
			t.Fatalf("unexpected AccountStatus: %+v", st)
		}
	})

	t.Run("VerifyAccount rejects corrupted scientific-notation uid and explicit fail", func(t *testing.T) {
		c := &Client{}
		if st, err := c.VerifyAccount(context.Background(), "6.26873976e+08", "sid", ""); err == nil || st.Valid {
			t.Fatalf("expected error for scientific-notation uid, got st=%+v err=%v", st, err)
		}

		vipSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"time":"1795860871599"},"meta":{"code":200,"desc":"成功"}}`))
		}))
		defer vipSrv.Close()
		plSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":"fail"}`))
		}))
		defer plSrv.Close()
		c2 := &Client{vipBaseURL: vipSrv.URL, plBaseURL: plSrv.URL, testClient: vipSrv.Client()}
		if st, err := c2.VerifyAccount(context.Background(), "504336924", "expired_sid", ""); err == nil || st.Valid {
			t.Fatalf("expected expired error on result=fail, got st=%+v err=%v", st, err)
		}
	})

	t.Run("ResolvePlaybackWithAccount prefers authenticated playUrl, falls back to nmobi, and rejects voice notice stub", func(t *testing.T) {
		wwwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/www/music/playUrl" && strings.Contains(r.Header.Get("Cookie"), "websid=vip_sid") && r.Header.Get("csrf") == "kw_tok_1" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"code":200,"data":{"url":"https://cdn.kuwo.cn/vip-full.flac"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":401,"msg":"登录已过期"}`))
		}))
		defer wwwSrv.Close()
		var seenNmobiType string
		nmobiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seenNmobiType = r.URL.Query().Get("type")
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("rid") == "notice999" {
				_, _ = w.Write([]byte(`{"code":200,"data":{"url":"https://kw-bj.kuwo.cn/abc/123/nf/resource/n1/69/32/588957081.mp3"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":200,"data":{"url":"http://car-lv.kuwo.cn/full-track.flac","duration":207,"format":"flac"}}`))
		}))
		defer nmobiSrv.Close()

		c := &Client{wwwBaseURL: wwwSrv.URL, nmobiBaseURL: nmobiSrv.URL, testClient: wwwSrv.Client()}
		cand, isTrial, authExp, err := c.ResolvePlaybackWithAccount(context.Background(), domain.Track{Source: "kw", ID: "123456"}, "flac", "504336924", "vip_sid", "kw_tok_1", "")
		if err != nil || isTrial || authExp || cand == nil || cand.URL != "https://cdn.kuwo.cn/vip-full.flac" {
			t.Fatalf("unexpected vip resolve: cand=%+v trial=%v authExp=%v err=%v", cand, isTrial, authExp, err)
		}
		cand2, _, _, err := c.ResolvePlaybackWithAccount(context.Background(), domain.Track{Source: "kw", ID: "123456"}, "flac", "", "", "", "")
		if err != nil || cand2 == nil || cand2.URL != "http://car-lv.kuwo.cn/full-track.flac" || seenNmobiType != "convert_url_with_sign" {
			t.Fatalf("unexpected nmobi fallback resolve: cand=%+v type=%q err=%v", cand2, seenNmobiType, err)
		}
		cand3, _, _, err := c.ResolvePlaybackWithAccount(context.Background(), domain.Track{Source: "kw", ID: "notice999"}, "flac", "", "", "", "")
		if err == nil || cand3 != nil {
			t.Fatalf("expected Kuwo 588957081.mp3 voice notice to be rejected, got cand=%+v err=%v", cand3, err)
		}
	})
}

func TestKuwoGetLyrics_ThreeTierCascade(t *testing.T) {
	gbText, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("[00:00.00]晴天 - 周杰伦\n[00:28.50]故事的小黄花\n"))
	if err != nil {
		t.Fatal(err)
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(gbText)
	_ = zw.Close()
	binResp := append([]byte("tp=content\r\nscore=5\r\n\r\n"), zbuf.Bytes()...)

	t.Run("prefers openapi getlyric", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/openapi/v1/www/lyric/getlyric" {
				_, _ = w.Write([]byte(`{"code":200,"data":{"lrclist":[{"lineLyric":"海阔天空","time":"0.0"}]}}`))
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()
		c := &Client{wwwBaseURL: srv.URL, mBaseURL: srv.URL, newLyricBaseURL: srv.URL, testClient: srv.Client()}
		lyr, err := c.GetLyrics(context.Background(), "5886682")
		if err != nil || !strings.Contains(lyr.Lyric, "海阔天空") || len(lyr.Lines) != 1 {
			t.Fatalf("unexpected primary kuwo lyric: lyr=%+v err=%v", lyr, err)
		}
	})

	t.Run("falls back to m.kuwo.cn with Chrome UA then newlyric GB18030", func(t *testing.T) {
		var sawChromeUA bool
		mode := "m_ok"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/openapi/v1/www/lyric/getlyric":
				_, _ = w.Write([]byte(`{"code":301,"data":null}`))
			case "/newh5/singles/songinfoandlrc":
				if strings.Contains(r.Header.Get("User-Agent"), "Chrome/") {
					sawChromeUA = true
				}
				if mode == "m_ok" {
					_, _ = w.Write([]byte(`{"status":200,"data":{"lrclist":[{"lineLyric":"m端兜底歌词","time":"1.5"}]}}`))
				} else {
					_, _ = w.Write([]byte(`{"status":301,"msg":"音乐查询失败","data":null}`))
				}
			case "/newlyric.lrc":
				_, _ = w.Write(binResp)
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := &Client{wwwBaseURL: srv.URL, mBaseURL: srv.URL, newLyricBaseURL: srv.URL, testClient: srv.Client()}
		lyr1, err := c.GetLyrics(context.Background(), "324937")
		if err != nil || !strings.Contains(lyr1.Lyric, "m端兜底歌词") || !sawChromeUA {
			t.Fatalf("expected m.kuwo.cn fallback with Chrome UA, got sawChromeUA=%v lyr=%+v err=%v", sawChromeUA, lyr1, err)
		}

		mode = "m_301"
		lyr2, err := c.GetLyrics(context.Background(), "324937")
		if err != nil || !strings.Contains(lyr2.Lyric, "故事的小黄花") || len(lyr2.Lines) < 2 {
			t.Fatalf("expected newlyric GB18030 fallback, got lyr=%+v err=%v", lyr2, err)
		}
	})
}
