package qishui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
)

func TestExtractIDsAndRouterData(t *testing.T) {
	if got := ExtractTrackID("https://music.douyin.com/qishui/share/track?track_id=7079108541549643812"); got != "7079108541549643812" {
		t.Fatalf("unexpected track id: %q", got)
	}
	if got := ExtractPlaylistID("https://music.douyin.com/qishui/share/playlist?playlist_id=7096700219496368135"); got != "7096700219496368135" {
		t.Fatalf("unexpected playlist id: %q", got)
	}
	html := `<html><script>_ROUTER_DATA = {"loaderData":{"track_page":{"audioWithLyricsOption":{"trackName":"小半","url":"https://v5.douyinvod.com/a.m4a"}}}};</script></html>`
	rd, err := ExtractRouterData(html)
	if err != nil {
		t.Fatalf("ExtractRouterData failed: %v", err)
	}
	opt := findAudioWithLyricsOption(rd)
	if opt == nil || opt["trackName"] != "小半" {
		t.Fatalf("unexpected audioWithLyricsOption: %#v", opt)
	}
}

func TestParseSodaLyricContent(t *testing.T) {
	raw := "[60,1470]<0,350,0>不<400,340,0>敢<740,330,0>回<1120,350,0>看\n[2260,3270]<0,350,0>左<360,260,0>顾"
	lrc, lines := ParseSodaLyricContent(raw)
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}
	if lines[0].Text != "不敢回看" || len(lines[0].Words) != 4 {
		t.Fatalf("unexpected line 0: %+v", lines[0])
	}
	if lrc != "[00:00.06]不敢回看\n[00:02.26]左顾" {
		t.Fatalf("unexpected LRC: %q", lrc)
	}
}

func TestNormalizeSessionCookie(t *testing.T) {
	ck, sid := NormalizeSessionCookie("abcdef123456")
	if sid != "abcdef123456" || ck != "sessionid=abcdef123456;" {
		t.Fatalf("unexpected raw sid normalize: ck=%q sid=%q", ck, sid)
	}
	ck2, sid2 := NormalizeSessionCookie("foo=1; sessionid=xyz999; bar=2")
	if sid2 != "xyz999" || ck2 == "" {
		t.Fatalf("unexpected cookie normalize: ck=%q sid=%q", ck2, sid2)
	}
}

func TestDecryptSpadeAValidation(t *testing.T) {
	if _, err := media.DecryptSpadeA(""); err == nil {
		t.Fatal("expected error for empty spade_a")
	}
	if !media.IsValidAES128HexKey("00112233445566778899aabbccddeeff") {
		t.Fatal("expected valid 32-char hex key")
	}
	if media.IsValidAES128HexKey("short") {
		t.Fatal("expected invalid short key")
	}
}

func TestQRLoginCSRFAndRedirect302CookieCapture(t *testing.T) {
	pollStep := 0
	var gotCSRFHeader string
	var gotIsFrontier string
	var gotSSStub string
	var gotVersionCode string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/passport/web/get_qrcode/":
			if r.URL.Query().Get("version_code") != passportPCVersion {
				t.Errorf("expected version_code=%s, got %q", passportPCVersion, r.URL.Query().Get("version_code"))
			}
			http.SetCookie(w, &http.Cookie{Name: "passport_csrf_token", Value: "csrf_tok_999"})
			http.SetCookie(w, &http.Cookie{Name: "reg-store-region", Value: "", MaxAge: -1})
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message": "success",
				"data": map[string]any{
					"token":            "qr_tok_abc",
					"is_frontier":      true,
					"qrcode_index_url": "https://bff-pc.qishui.com/ucenter_web/app/sdk-next?token=qr_tok_abc&uc_sdk=scan-auth",
				},
			})
		case "/passport/web/check_qrconnect/":
			_ = r.ParseForm()
			gotCSRFHeader = r.Header.Get("x-tt-passport-csrf-token")
			gotSSStub = r.Header.Get("x-ss-stub")
			gotVersionCode = r.URL.Query().Get("version_code")
			gotIsFrontier = r.PostForm.Get("is_frontier")
			if strings.Contains(r.Header.Get("Cookie"), "reg-store-region=") {
				t.Errorf("expired empty cookie must not be forwarded: %s", r.Header.Get("Cookie"))
			}
			pollStep++
			w.Header().Set("Content-Type", "application/json")
			if pollStep == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"message": "success",
					"data":    map[string]any{"status": "scanned", "scan_app_id": 386088},
				})
				return
			}
			// Simulate ByteDance returning confirmed + redirect_url WITHOUT direct Set-Cookie on check_qrconnect.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message": "success",
				"data": map[string]any{
					"status":       "confirmed",
					"redirect_url": srv.URL + "/passport/web/sso/callback?ticket=ok",
				},
			})
		case "/passport/web/sso/callback":
			// Intermediate 302 hop sets sessionid and redirects to final landing page with no Set-Cookie!
			http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "qs_sid_from_302_hop"})
			http.SetCookie(w, &http.Cookie{Name: "uid_tt", Value: "u_999"})
			w.Header().Set("Location", srv.URL+"/landing")
			w.WriteHeader(http.StatusFound)
		case "/landing":
			w.WriteHeader(http.StatusNotFound)
		case "/luna/h5/me":
			if !strings.Contains(r.Header.Get("Cookie"), "sessionid=qs_sid_from_302_hop") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status_code": 0,
				"user_info": map[string]any{
					"id":        "778899",
					"nickname":  "汽水测试用户",
					"is_vip":    true,
					"vip_stage": "vip",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New(nil)
	c.pcHost = srv.URL
	c.testClient = srv.Client()

	sess, err := c.StartQRLogin(context.Background())
	if err != nil {
		t.Fatalf("StartQRLogin failed: %v", err)
	}
	if !strings.Contains(sess.Message, "汽水音乐 App") {
		t.Fatalf("expected Qishui App prompt, got %q", sess.Message)
	}
	if sess.CSRFToken != "csrf_tok_999" {
		t.Fatalf("expected CSRF token captured, got %q", sess.CSRFToken)
	}

	st1, err := c.PollQRLogin(context.Background(), sess.ID)
	if err != nil || st1.Status != "scanned" {
		t.Fatalf("expected scanned on poll 1, got %+v err=%v", st1, err)
	}
	if gotCSRFHeader != "csrf_tok_999" || gotIsFrontier != "true" || len(gotSSStub) != 32 || gotVersionCode != passportPCVersion {
		t.Fatalf("expected csrf + is_frontier=true + x-ss-stub + version_code=%s, got csrf=%q is_frontier=%q stub=%q ver=%q",
			passportPCVersion, gotCSRFHeader, gotIsFrontier, gotSSStub, gotVersionCode)
	}

	st2, err := c.PollQRLogin(context.Background(), sess.ID)
	if err != nil || st2.Status != "completed" {
		t.Fatalf("expected completed on poll 2 via 302 redirect cookie capture, got %+v err=%v", st2, err)
	}
	if st2.SessionID != "qs_sid_from_302_hop" || st2.UserID != "778899" || st2.VIPLevel != 1 {
		t.Fatalf("unexpected completed profile: %+v", st2)
	}
}

func TestVerifyAccountMultiEndpointFallback(t *testing.T) {
	t.Run("luna/h5/me primary succeeds with user_info and avatar object", func(t *testing.T) {
		var sawSidTT bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/luna/h5/me" {
				sawSidTT = strings.Contains(r.Header.Get("Cookie"), "sid_tt=bare_sid_123")
				http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "rotated_sid_456"})
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status_code": 0,
					"user_info": map[string]any{
						"id":        "10203040",
						"nickname":  "汽水H5用户",
						"is_vip":    false,
						"vip_stage": "free",
						"medium_avatar_url": map[string]any{
							"uri":  "aweme-avatar/test",
							"urls": []string{"https://p3.douyinpic.com/aweme-avatar/test.jpeg"},
						},
					},
				})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		c := New(nil)
		c.pcHost = srv.URL
		c.testClient = srv.Client()

		prof, expired, err := c.RefreshSession(context.Background(), "bare_sid_123")
		if err != nil || expired {
			t.Fatalf("expected RefreshSession success, got expired=%v err=%v", expired, err)
		}
		if !sawSidTT {
			t.Fatal("expected bare sessionid to be expanded with sid_tt on outbound request")
		}
		if prof.UserID != "10203040" || prof.Nickname != "汽水H5用户" || prof.SessionID != "rotated_sid_456" {
			t.Fatalf("unexpected profile: %+v", prof)
		}
		if prof.AvatarURL != "https://p3.douyinpic.com/aweme-avatar/test.jpeg" {
			t.Fatalf("unexpected avatar URL: %q", prof.AvatarURL)
		}
	})

	t.Run("falls back to passport/web/account/info when luna endpoints forbid unsigned requests", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/luna/h5/me", "/luna/pc/me":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status_code": 1000006,
					"status_info": map[string]any{"status_msg": "ERR_REQUEST_FORBIDDEN"},
				})
			case "/passport/web/account/info/":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"message": "success",
					"data": map[string]any{
						"user_id_str": "88990011",
						"screen_name": "抖音音乐用户",
						"avatar_url":  "https://p3.douyinpic.com/avatar.jpeg",
					},
				})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		c := New(nil)
		c.pcHost = srv.URL
		c.testClient = srv.Client()

		prof, err := c.VerifyAccount(context.Background(), "Cookie: sessionid=douyin_sid_xyz")
		if err != nil {
			t.Fatalf("expected passport fallback success, got err=%v", err)
		}
		if prof.UserID != "88990011" || prof.Nickname != "抖音音乐用户" || prof.SessionID != "douyin_sid_xyz" {
			t.Fatalf("unexpected passport fallback profile: %+v", prof)
		}
	})

	t.Run("returns explicit authExpired with upstream diagnostic when all probes reject", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/luna/h5/me":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status_code": 1000004,
					"status_info": map[string]any{"status_msg": "ERR_INVALID_PARAM"},
				})
			case "/luna/pc/me":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status_code": 1000016,
					"status_info": map[string]any{"status_msg": "登录状态已失效"},
				})
			case "/passport/web/account/info/":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"message": "error",
					"data":    map[string]any{"name": "session_expired", "description": "会话过期，请重新登录"},
				})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		c := New(nil)
		c.pcHost = srv.URL
		c.testClient = srv.Client()

		_, expired, err := c.RefreshSession(context.Background(), "expired_sid")
		if err == nil || !expired {
			t.Fatalf("expected authExpired=true + error, got expired=%v err=%v", expired, err)
		}
		if !strings.Contains(err.Error(), "1000004") {
			t.Fatalf("expected diagnostic upstream code in error, got %q", err.Error())
		}
	})
}

func TestQRLoginViaLocalSignerBridge(t *testing.T) {
	closedCh := make(chan string, 1)
	pollStep := 0
	var gotSessionKey string

	// Mock API server (for VerifyAccount after QR confirmation)
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/luna/h5/me" && strings.Contains(r.Header.Get("Cookie"), "sessionid=signer_sid_999") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status_code": 0,
				"user_info": map[string]any{
					"id":        "556677",
					"nickname":  "签名器扫码用户",
					"is_vip":    true,
					"vip_stage": "vip",
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer apiSrv.Close()

	// Mock local qishui-signer server
	signerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/close":
			var body struct {
				SessionKey string `json:"sessionKey"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			select {
			case closedCh <- body.SessionKey:
			default:
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "closed": true})
		case "/request":
			var req struct {
				SessionKey    string `json:"sessionKey"`
				Method        string `json:"method"`
				URL           string `json:"url"`
				RequireABogus bool   `json:"requireABogus"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if gotSessionKey == "" {
				gotSessionKey = req.SessionKey
			} else if gotSessionKey != req.SessionKey {
				t.Errorf("expected consistent sessionKey %q, got %q", gotSessionKey, req.SessionKey)
			}
			switch {
			case strings.Contains(req.URL, "/passport/web/get_qrcode/"):
				if !req.RequireABogus {
					t.Error("expected requireABogus=true for get_qrcode")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":        true,
					"status":    200,
					"aBogusLen": 200,
					"cookies":   []map[string]string{{"name": "passport_csrf_token", "value": "csrf_signer"}},
					"body":      `{"message":"success","data":{"token":"tok_signer","is_frontier":false,"qrcode_index_url":"https://bff-pc.qishui.com/ucenter_web/app/sdk-next?token=tok_signer&uc_sdk=scan-auth"}}`,
				})
			case strings.Contains(req.URL, "/passport/web/check_qrconnect/"):
				pollStep++
				if pollStep == 1 {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"ok":        true,
						"status":    200,
						"aBogusLen": 200,
						"cookies":   []map[string]string{{"name": "passport_csrf_token", "value": "csrf_signer"}},
						"body":      `{"message":"success","data":{"status":"scanned","scan_app_id":386088}}`,
					})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":        true,
					"status":    200,
					"aBogusLen": 200,
					"cookies":   []map[string]string{{"name": "passport_csrf_token", "value": "csrf_signer"}},
					"body":      `{"message":"success","data":{"status":"confirmed","redirect_url":"https://api.qishui.com/passport/sso/done"}}`,
				})
			case strings.Contains(req.URL, "/passport/sso/done"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":     true,
					"status": 200,
					"cookies": []map[string]string{
						{"name": "sessionid", "value": "signer_sid_999"},
						{"name": "sid_tt", "value": "signer_sid_999"},
					},
					"body": `{}`,
				})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer signerSrv.Close()

	c := New(nil)
	c.pcHost = apiSrv.URL
	c.signerURL = signerSrv.URL
	c.testClient = signerSrv.Client()

	sess, err := c.StartQRLogin(context.Background())
	if err != nil {
		t.Fatalf("StartQRLogin via signer failed: %v", err)
	}
	if !sess.ViaSigner || sess.SessionKey == "" {
		t.Fatalf("expected ViaSigner=true and SessionKey set, got %+v", sess)
	}

	st1, err := c.PollQRLogin(context.Background(), sess.ID)
	if err != nil || st1.Status != "scanned" {
		t.Fatalf("expected scanned on poll 1, got %+v err=%v", st1, err)
	}

	st2, err := c.PollQRLogin(context.Background(), sess.ID)
	if err != nil || st2.Status != "completed" {
		t.Fatalf("expected completed on poll 2 via signer redirect harvest, got %+v err=%v", st2, err)
	}
	if st2.SessionID != "signer_sid_999" || st2.UserID != "556677" || st2.Nickname != "签名器扫码用户" || st2.VIPLevel != 1 {
		t.Fatalf("unexpected completed profile: %+v", st2)
	}
	closedKey := <-closedCh
	if closedKey != gotSessionKey {
		t.Fatalf("expected signer context %q to be closed, got %q", gotSessionKey, closedKey)
	}
}

func TestQRLoginSecondVerify2046ClosedLoop(t *testing.T) {
	closedCh := make(chan string, 1)
	checkCalls := 0
	var gotResendQuery bool
	var gotBizTicket string
	var proxiedPack bool

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/luna/h5/me" && strings.Contains(r.Header.Get("Cookie"), "sessionid=sid_after_2046") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status_code": 0,
				"user_info":   map[string]any{"id": "2046001", "nickname": "二次验证通过用户", "is_vip": true, "vip_stage": "vip"},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer apiSrv.Close()

	signerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/close":
			var body struct {
				SessionKey string `json:"sessionKey"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			select {
			case closedCh <- body.SessionKey:
			default:
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "closed": true})
		case "/request":
			var req struct {
				SessionKey string `json:"sessionKey"`
				Method     string `json:"method"`
				URL        string `json:"url"`
				Body       string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch {
			case strings.Contains(req.URL, "/passport/web/get_qrcode/"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true, "status": 200, "aBogusLen": 200,
					"cookies": []map[string]string{{"name": "passport_csrf_token", "value": "csrf_2046"}},
					"body":    `{"message":"success","data":{"token":"tok_2046","is_frontier":false,"qrcode_index_url":"https://bff-pc.qishui.com/ucenter_web/app/sdk-next?token=tok_2046&uc_sdk=scan-auth"}}`,
				})
			case strings.Contains(req.URL, "/passport/web/check_qrconnect/"):
				checkCalls++
				if checkCalls == 1 {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"ok": true, "status": 200, "aBogusLen": 200,
						"body": `{"message":"error","data":{"error_code":2046,"verify_from":"verify_center","verify_ticket":"vt_abc","biz_params":"{\"verify_ticket\":\"vt_abc\",\"scene\":\"qr_login\"}"}}`,
					})
					return
				}
				gotResendQuery = strings.Contains(req.URL, "isResend=true")
				if strings.Contains(req.Body, "verify_ticket=vt_abc") {
					gotBizTicket = "vt_abc"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true, "status": 200, "aBogusLen": 200,
					"cookies": []map[string]string{{"name": "sessionid", "value": "sid_after_2046"}},
					"body":    `{"message":"success","data":{"status":"confirmed"}}`,
				})
			case strings.Contains(req.URL, "/passport/safe/pack_verify_ways_data/"):
				proxiedPack = true
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true, "status": 200, "headers": "content-type: application/json\r\n",
					"responseURL": req.URL,
					"body":        `{"message":"success","data":{"url":"https://lf-ucenter-web.yhgfb-cn-static.com/verify.js"}}`,
				})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer signerSrv.Close()

	c := New(nil)
	c.pcHost = apiSrv.URL
	c.signerURL = signerSrv.URL
	c.testClient = signerSrv.Client()

	sess, err := c.StartQRLogin(context.Background())
	if err != nil {
		t.Fatalf("StartQRLogin failed: %v", err)
	}
	st1, err := c.PollQRLogin(context.Background(), sess.ID)
	if err != nil || st1.Status != "second_verify" {
		t.Fatalf("expected second_verify on 2046, got %+v err=%v", st1, err)
	}
	// Polling while user is completing verification must NOT hit check_qrconnect again.
	stPaused, err := c.PollQRLogin(context.Background(), sess.ID)
	if err != nil || stPaused.Status != "second_verify" || checkCalls != 1 {
		t.Fatalf("expected paused poll during second_verify (calls=%d), got %+v err=%v", checkCalls, stPaused, err)
	}
	dec, gen, err := c.GetSecondVerifyBootstrap(sess.ID)
	if err != nil || cleanAnyStr(dec["verify_ticket"]) != "vt_abc" || gen["aid"] != passportAID {
		t.Fatalf("unexpected second verify bootstrap: dec=%v gen=%v err=%v", dec, gen, err)
	}
	// SSRF guard: disallow arbitrary hosts.
	if _, _, _, _, err := c.ProxySecondVerifyRequest(context.Background(), sess.ID, "GET", "https://evil.example.com/steal", nil, ""); err == nil {
		t.Fatal("expected disallowed host to be rejected")
	}
	code, respBody, _, _, err := c.ProxySecondVerifyRequest(
		context.Background(), sess.ID, "POST", "https://api.qishui.com/passport/safe/pack_verify_ways_data/?aid=386088",
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "aid=386088",
	)
	if err != nil || code != 200 || !proxiedPack || !strings.Contains(respBody, "verify.js") {
		t.Fatalf("unexpected proxy result: code=%d proxied=%v body=%q err=%v", code, proxiedPack, respBody, err)
	}
	done, err := c.CompleteSecondVerify(context.Background(), sess.ID)
	if err != nil || done.Status != "completed" {
		t.Fatalf("expected completed after CompleteSecondVerify, got %+v err=%v", done, err)
	}
	if !gotResendQuery || gotBizTicket != "vt_abc" || done.UserID != "2046001" || done.VIPLevel != 1 {
		t.Fatalf("expected isResend=true + biz_params forwarded + profile verified, got resend=%v ticket=%q done=%+v", gotResendQuery, gotBizTicket, done)
	}
	if closedKey := <-closedCh; closedKey != sess.SessionKey {
		t.Fatalf("expected signer session closed after completion, got %q", closedKey)
	}
}
