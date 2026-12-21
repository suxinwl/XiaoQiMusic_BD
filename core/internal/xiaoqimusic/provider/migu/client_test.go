package migu

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
)

func TestMiguV5LoginExchangeVerifyAndPlaylists(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	modHex := privKey.PublicKey.N.Text(16)
	expHex := strconv.FormatInt(int64(privKey.PublicKey.E), 16)

	decryptHex := func(h string) string {
		raw, err := hex.DecodeString(h)
		if err != nil {
			t.Fatalf("decode hex: %v", err)
		}
		plain, err := rsa.DecryptPKCS1v15(rand.Reader, privKey, raw)
		if err != nil {
			t.Fatalf("rsa decrypt: %v", err)
		}
		return string(plain)
	}

	var seenCookies int
	passportSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			if r.URL.Query().Get("sourceid") != DefaultSourceID {
				t.Fatalf("expected sourceid=%s, got %q", DefaultSourceID, r.URL.Query().Get("sourceid"))
			}
			http.SetCookie(w, &http.Cookie{Name: "mgnd_session_id", Value: "SESS12345", Path: "/"})
			_, _ = w.Write([]byte("<html>login</html>"))
		case "/password/publickey":
			if ck, err := r.Cookie("mgnd_session_id"); err == nil && ck.Value == "SESS12345" {
				seenCookies++
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": 2000,
				"result": map[string]string{
					"modulus":        modHex,
					"publicExponent": expHex,
				},
			})
		case "/captcha/graph/risk":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":2000,"result":{"graphtype":"1","captchaurl":"data:image/jpeg;base64,ZmFrZV9pbWc="}}`))
		case "/login/dynamicpassword":
			if r.URL.Query().Get("sourceID") != DefaultSourceID {
				t.Fatalf("unexpected sourceID: %s", r.URL.Query().Get("sourceID"))
			}
			phone := decryptHex(r.URL.Query().Get("msisdn"))
			if phone != "13900139000" {
				t.Fatalf("unexpected decrypted phone: %q", phone)
			}
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("captcha") == "" {
				_, _ = w.Write([]byte(`{"status":4045,"message":"需要验证码","result":{}}`))
				return
			}
			if r.URL.Query().Get("captcha") != "8899" {
				_, _ = w.Write([]byte(`{"status":4002,"message":"图形验证码错误","result":{}}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":2000,"message":"发送成功","result":{"captchaId":"cid_1"}}`))
		case "/authn/dynamicpassword":
			_ = r.ParseForm()
			if r.Form.Get("sourceID") != DefaultSourceID {
				t.Fatalf("unexpected sourceID: %s", r.Form.Get("sourceID"))
			}
			if decryptHex(r.Form.Get("msisdn")) != "13900139000" || decryptHex(r.Form.Get("dynamicPassword")) != "654321" {
				t.Fatalf("rsa decrypt mismatch on sms login")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":2000,"message":"ok","result":{"token":"PASSPORT_TOK_SMS"}}`))
		case "/authn":
			_ = r.ParseForm()
			if decryptHex(r.Form.Get("loginID")) != "13900139000" || decryptHex(r.Form.Get("enpassword")) != "MySecret#1" {
				t.Fatalf("rsa decrypt mismatch on password login")
			}
			w.Header().Set("Content-Type", "application/json")
			if r.Form.Get("captcha") == "" {
				_, _ = w.Write([]byte(`{"status":4044,"message":"","result":{}}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":2000,"message":"ok","result":{"token":"PASSPORT_TOK_PWD"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer passportSrv.Close()

	cappSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user/h5/token-validate/v3.0":
			if r.URL.Query().Get("sourceId") != DefaultSourceID || r.URL.Query().Get("type") != "2" {
				t.Fatalf("unexpected token-validate query: %s", r.URL.RawQuery)
			}
			tok := r.URL.Query().Get("token")
			if tok != "PASSPORT_TOK_SMS" && tok != "PASSPORT_TOK_PWD" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"code":"199999","info":"invalid token"}`))
				return
			}
			w.Header().Set("pacmtoken", "REAL_PACM_TOKEN_V5")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":"000000","info":"ok","data":{"userId":88990011,"nickName":"小柒咪咕","smallIcon":"https://img.migu.cn/u.jpg"}}`))
		case "/user/h5/user-info/v1.0":
			w.Header().Set("Content-Type", "application/json")
			if r.Header.Get("pacmtoken") != "REAL_PACM_TOKEN_V5" {
				_, _ = w.Write([]byte(`{"code":"290001","info":"请先登录"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":"000000","info":"ok","data":{"userId":88990011,"nickName":"小柒咪咕","smallIcon":"https://img.migu.cn/u.jpg","memberTypeName":"白金会员"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cappSrv.Close()

	nfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pc/user/home-page/trust-uid/v1.0" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("pacmtoken") != "REAL_PACM_TOKEN_V5" {
			_, _ = w.Write([]byte(`{"code":"290001","info":"请先登录"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":"000000","info":"ok","data":{"myCreatedMusicLists":{"createdMusicLists":[{"musicListId":"111222","title":"我的自建歌单","imgItem":{"img":"https://img.migu.cn/1.jpg"},"musicNum":12}]},"myCollectedMusicLists":{"collectMusicLists":[{"musicListId":"333444","title":"我的收藏歌单","imgUrl":"https://img.migu.cn/2.jpg","songCount":"25"}]}}}`))
	}))
	defer nfSrv.Close()

	client := &Client{
		passportBaseURL: passportSrv.URL,
		cappBaseURL:     cappSrv.URL,
		nfBaseURL:       nfSrv.URL,
		testClient:      passportSrv.Client(),
		sessions:        map[string]*passportSession{},
	}

	// 1. SMS risk captcha trigger (4045) -> auto-returns official captcha image + sessionId
	_, err = client.SendSMS(context.Background(), "", "13900139000", "")
	var capErr *CaptchaRequiredError
	if !errors.As(err, &capErr) {
		t.Fatalf("expected CaptchaRequiredError on 4045, got %v", err)
	}
	if capErr.SessionID == "" || !strings.HasPrefix(capErr.CaptchaImageURL, "data:image/jpeg;base64,") {
		t.Fatalf("unexpected captcha error payload: %+v", capErr)
	}

	// 2. Retry SendSMS with user-typed captcha on same sessionId
	smsRes, err := client.SendSMS(context.Background(), capErr.SessionID, "13900139000", "8899")
	if err != nil || !smsRes.Sent || smsRes.CaptchaID != "cid_1" {
		t.Fatalf("expected SMS sent, got res=%+v err=%v", smsRes, err)
	}

	// 3. Submit SMS login -> token-validate/v3.0 -> pacmtoken + profile + VIP
	loginRes, err := client.LoginBySMS(context.Background(), capErr.SessionID, "13900139000", "654321", "8899")
	if err != nil {
		t.Fatalf("LoginBySMS error: %v", err)
	}
	if loginRes.UserID != "88990011" || loginRes.Token != "REAL_PACM_TOKEN_V5" || loginRes.Nickname != "小柒咪咕" || loginRes.VIPLevel != 1 || loginRes.VIPLabel != "白金会员" {
		t.Fatalf("unexpected SMS login result: %+v", loginRes)
	}
	if seenCookies == 0 {
		t.Fatal("expected mgnd_session_id cookie to persist across passport requests")
	}

	// 4. Password login triggers risk captcha (4044), then succeeds with captcha
	_, err = client.LoginByPassword(context.Background(), "", "13900139000", "MySecret#1", "")
	var pwdCapErr *CaptchaRequiredError
	if !errors.As(err, &pwdCapErr) || pwdCapErr.Status != 4044 {
		t.Fatalf("expected 4044 CaptchaRequiredError, got %v", err)
	}
	pwdRes, err := client.LoginByPassword(context.Background(), pwdCapErr.SessionID, "13900139000", "MySecret#1", "1234")
	if err != nil || pwdRes.Token != "REAL_PACM_TOKEN_V5" {
		t.Fatalf("LoginByPassword retry failed: res=%+v err=%v", pwdRes, err)
	}

	// 5. v5 VerifyAccount & GetUserPlaylists (created + collected)
	uid, nick, _, vl, vlab, valid, err := client.VerifyAccount(context.Background(), "88990011", loginRes.Cookie, loginRes.Token)
	if err != nil || !valid || uid != "88990011" || nick != "小柒咪咕" || vl != 1 || vlab != "白金会员" {
		t.Fatalf("VerifyAccount failed: uid=%q nick=%q vl=%d vlab=%q valid=%v err=%v", uid, nick, vl, vlab, valid, err)
	}
	if _, _, _, _, _, okInvalid, _ := client.VerifyAccount(context.Background(), "88990011", "", "BAD_TOKEN"); okInvalid {
		t.Fatal("expected invalid token to fail VerifyAccount")
	}

	pls, err := client.GetUserPlaylists(context.Background(), "88990011", loginRes.Cookie, loginRes.Token)
	if err != nil || len(pls) != 2 {
		t.Fatalf("expected 2 v5 personal playlists, got len=%d err=%v", len(pls), err)
	}
	if pls[0].ID != "111222" || pls[0].Name != "我的自建歌单" || pls[0].SongCount != 12 {
		t.Fatalf("unexpected created playlist: %+v", pls[0])
	}
	if pls[1].ID != "333444" || pls[1].Name != "我的收藏歌单" || pls[1].SongCount != 25 {
		t.Fatalf("unexpected collected playlist: %+v", pls[1])
	}
}

func TestMiguRenewSessionRotationAndUSessionFallback(t *testing.T) {
	cappSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mgateway/api/checkPacMtoken":
			if r.Header.Get("pacmtoken") == "old-pacm-ok" {
				w.Header().Set("pacmtoken", "rotated-pacm-999")
				_, _ = w.Write([]byte(`{"code":"000000","info":"ok"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":"290001","info":"请先登录"}`))
		case "/user/h5/user-info/v1.0":
			tok := r.Header.Get("pacmtoken")
			if tok == "rotated-pacm-999" || tok == "reissued-pacm-777" {
				_, _ = w.Write([]byte(`{"code":"000000","info":"ok","data":{"userInfo":{"userId":"912000456","nickName":"瑞成","vipType":"1"}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":"290001","info":"请先登录"}`))
		case "/user/h5/token/v1.0":
			if r.URL.Query().Get("uSessionId") == "usid-live-01" {
				_, _ = w.Write([]byte(`{"code":"000000","info":"ok","data":"fresh-utoken-xyz"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":"290001","info":"请先登录"}`))
		case "/user/h5/token-validate/v3.0":
			if r.URL.Query().Get("token") == "fresh-utoken-xyz" {
				w.Header().Set("pacmtoken", "reissued-pacm-777")
				_, _ = w.Write([]byte(`{"code":"000000","info":"ok","data":{"userId":"912000456","nickName":"瑞成","usessionId":"usid-live-02"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":"290001","info":"invalid"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer cappSrv.Close()

	cli := &Client{
		cappBaseURL: cappSrv.URL,
		testClient:  cappSrv.Client(),
		sessions:    map[string]*passportSession{},
	}

	res1, expired1, err := cli.RenewSession(context.Background(), "912000456", "pacmtoken=old-pacm-ok", "old-pacm-ok", "usid-live-01", "")
	if err != nil || expired1 {
		t.Fatalf("expected layer-1 rotation success, got expired=%v err=%v", expired1, err)
	}
	if res1.Token != "rotated-pacm-999" || res1.Nickname != "瑞成" {
		t.Fatalf("unexpected rotated result: %+v", res1)
	}

	res2, expired2, err := cli.RenewSession(context.Background(), "912000456", "pacmtoken=expired-tok", "expired-tok", "usid-live-01", "")
	if err != nil || expired2 {
		t.Fatalf("expected layer-2 recovery success, got expired=%v err=%v", expired2, err)
	}
	if res2.Token != "reissued-pacm-777" || res2.USessionID != "usid-live-02" {
		t.Fatalf("unexpected reissued result: %+v", res2)
	}
}

func TestMiguResolvePlaybackWithAccount(t *testing.T) {
	cappSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/MIGUM2.0/v1.0/content/resourceinfo.do" {
			_, _ = w.Write([]byte(`{"resource":[{"contentId":"cid_888"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer cappSrv.Close()

	nfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/MIGUM2.0/strategy/listen-url/v2.4" &&
			r.URL.Query().Get("contentId") == "cid_888" &&
			r.URL.Query().Get("toneFlag") == "SQ" &&
			r.Header.Get("token") == "pacm_vip" {
			_, _ = w.Write([]byte(`{"code":"000000","data":{"url":"https://cdn.migu.cn/sq.flac","audioFormatType":"SQ","freeListen":false}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":"000000","data":{"url":"https://cdn.migu.cn/trial.mp3","audioFormatType":"PQ","freeListen":true}}`))
	}))
	defer nfSrv.Close()

	cli := &Client{cappBaseURL: cappSrv.URL, nfBaseURL: nfSrv.URL, testClient: nfSrv.Client(), sessions: map[string]*passportSession{}}
	cand, isTrial, authExp, err := cli.ResolvePlaybackWithAccount(context.Background(), domain.Track{Source: "mg", ID: "60054701934"}, "flac", "uid1", "pacmtoken=pacm_vip", "pacm_vip")
	if err != nil || isTrial || authExp || cand == nil || cand.URL != "https://cdn.migu.cn/sq.flac" || cand.Quality != "flac" {
		t.Fatalf("expected Migu VIP flac, got cand=%+v trial=%v authExp=%v err=%v", cand, isTrial, authExp, err)
	}
	candTrial, isTrial2, _, err := cli.ResolvePlaybackWithAccount(context.Background(), domain.Track{Source: "mg", ID: "60054701934"}, "flac", "", "", "")
	if err != nil || !isTrial2 || candTrial == nil {
		t.Fatalf("expected Migu freeListen=true flagged as trial, got cand=%+v trial=%v err=%v", candTrial, isTrial2, err)
	}
}

func TestMiguGetLyrics_ResourceInfoDirectMetaAndHTMLGuard(t *testing.T) {
	var infoHits int
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/MIGUM2.0/v1.0/content/resourceinfo.do":
			infoHits++
			cid := r.URL.Query().Get("copyrightId")
			if cid == "6005661L8VU" {
				_, _ = w.Write([]byte(`{"code":"000000","resource":[{"songName":"孤雏","singer":"Aga","lrcUrl":"` + srv.URL + `/oss/ok.lrc","trcUrl":"` + srv.URL + `/oss/trans.lrc"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":"000000","resource":[{"lrcUrl":"` + srv.URL + `/oss/bad.html"}]}`))
		case "/oss/ok.lrc":
			_, _ = w.Write([]byte("[00:01.00]孤雏 - Aga\r\n[00:23.54]我的伤心\r\n"))
		case "/oss/trans.lrc":
			_, _ = w.Write([]byte("[00:23.54]My sadness\r\n"))
		case "/oss/bad.html":
			_, _ = w.Write([]byte("<!doctype html><html><body>error</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli := &Client{cappBaseURL: srv.URL, testClient: srv.Client(), sessions: map[string]*passportSession{}}

	// 1. CopyrightId-only lookup via resourceinfo.do (Flutter GET /api/lyrics pattern)
	lyr, err := cli.GetLyrics(context.Background(), domain.Track{Source: "mg", ID: "6005661L8VU"})
	if err != nil || !strings.Contains(lyr.Lyric, "我的伤心") || !strings.Contains(lyr.Translation, "My sadness") || len(lyr.Lines) < 2 {
		t.Fatalf("expected Migu resourceinfo lyrics + translation, got lyr=%+v err=%v", lyr, err)
	}
	if infoHits != 1 {
		t.Fatalf("expected 1 resourceinfo call, got %d", infoHits)
	}

	// 2. Direct Meta lyricUrl skips resourceinfo.do
	lyr2, err := cli.GetLyrics(context.Background(), domain.Track{
		Source: "mg", ID: "6005661L8VU", Meta: map[string]string{"lyricUrl": srv.URL + "/oss/ok.lrc"},
	})
	if err != nil || !strings.Contains(lyr2.Lyric, "我的伤心") || infoHits != 1 {
		t.Fatalf("expected direct Meta lyricUrl without extra resourceinfo call, got hits=%d lyr=%+v err=%v", infoHits, lyr2, err)
	}

	// 3. HTML error page rejected cleanly
	lyr3, err := cli.GetLyrics(context.Background(), domain.Track{Source: "mg", ID: "BADHTML"})
	if err != nil || lyr3.Lyric != "" {
		t.Fatalf("expected HTML response ignored cleanly, got lyr=%+v err=%v", lyr3, err)
	}
}
