package httpapi

import (
	"bytes"
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/gin-gonic/gin"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/lxsandbox"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/registry"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/resolver"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/subsonic"
)

func setupTestAPI(t *testing.T) (*gin.Engine, *store.Store) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	_, err = db.Exec(`CREATE TABLE suxin_member (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		tenant_id int NOT NULL DEFAULT 1,
		username varchar(32) DEFAULT '',
		name varchar(50) NOT NULL DEFAULT '',
		nickname varchar(50) DEFAULT '',
		remark varchar(255) NOT NULL DEFAULT '',
		password varchar(32) DEFAULT '',
		salt varchar(30) DEFAULT '',
		email varchar(100) DEFAULT '',
		mobile varchar(11) DEFAULT '',
		avatar varchar(255) DEFAULT '',
		level int NOT NULL DEFAULT 0,
		sex int NOT NULL DEFAULT 0,
		money decimal(10,2) NOT NULL DEFAULT 0,
		score int NOT NULL DEFAULT 0,
		successions int NOT NULL DEFAULT 1,
		maxsuccessions int NOT NULL DEFAULT 1,
		prevtime bigint DEFAULT NULL,
		logintime bigint DEFAULT NULL,
		loginip varchar(50) DEFAULT NULL,
		loginfailure int NOT NULL DEFAULT 0,
		status int NOT NULL DEFAULT 0,
		created_at datetime DEFAULT NULL,
		updated_at datetime DEFAULT NULL
	)`)
	if err != nil {
		t.Fatal(err)
	}

	st := store.New(db, store.DialectSQLite, "suxin_", "integration-test-secret-0123456789")
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	netPool := media.NewTransportPool(store.ProxyConfig{})
	netPool.SetAllowLoopbackForTest(true)
	signer := media.NewTokenSigner("integration-test-secret-0123456789")
	cacheMgr := media.NewCacheManager(netPool, dataDir, 64)
	sp := media.NewStreamProxy(netPool, signer, cacheMgr)
	cp := media.NewCoverProxy(netPool, signer, dataDir, 2)
	accountPool, err := accountpool.NewPool(st, netPool, nil)
	if err != nil {
		t.Fatal(err)
	}
	lxMgr := lxsandbox.NewManager(st, netPool, dataDir)
	t.Cleanup(lxMgr.Close)

	reg := registry.NewRegistry(st, netPool, accountPool, lxMgr)
	res := resolver.New(st, netPool, signer, cacheMgr, reg, "/music")
	sub := subsonic.NewHandler(st, reg, res, sp, cp)
	api := New(st, netPool, cacheMgr, sp, cp, reg, res, sub, "", "/music")

	engine := gin.New()
	api.Bind(engine, func(c *gin.Context) {
		if c.GetHeader("X-Test-Admin") == "1" {
			c.Set("uid", int64(1))
		}
		c.Next()
	})
	return engine, st
}

func TestClientAPISecurityAndAdminFlows(t *testing.T) {
	srv, st := setupTestAPI(t)

	// 1. /music/healthz returns 200 ok; /music/api/health and /music/api/account/status MUST remain 404.
	// Also verify /XiaoQiMusic redirects to /suxinadmin/#/XiaoQiMusic and /music/api/v1/client/routing returns /music prefix.
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/music/healthz", http.StatusOK},
		{"/music/api/health", http.StatusNotFound},
		{"/music/api/account/status", http.StatusNotFound},
		{"/XiaoQiMusic", http.StatusFound},
		{"/XiaoQiMusic/", http.StatusFound},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("GET %s: got %d want %d body=%s", tc.path, rec.Code, tc.want, rec.Body.String())
		}
		if tc.want == http.StatusFound && rec.Header().Get("Location") != "/suxinadmin/#/XiaoQiMusic" {
			t.Fatalf("GET %s: unexpected redirect %q", tc.path, rec.Header().Get("Location"))
		}
	}

	recRouting := httptest.NewRecorder()
	reqRouting := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:5320/music/api/v1/client/routing", nil)
	srv.ServeHTTP(recRouting, reqRouting)
	if recRouting.Code != http.StatusOK || !bytes.Contains(recRouting.Body.Bytes(), []byte(`"musicApiPrefix":"/music"`)) {
		t.Fatalf("GET /music/api/v1/client/routing failed: %d %s", recRouting.Code, recRouting.Body.String())
	}

	// 2. Enabling PublicAPIRequireAuth forces 401 client_unauthorized on /api/search.
	cfg, _ := st.GetSettings(context.Background())
	cfg.PublicAPIRequireAuth = true
	_ = st.SaveSettings(context.Background(), cfg)

	reqSearch := httptest.NewRequest(http.MethodGet, "/music/api/search?source=qq&q=test", nil)
	recSearch := httptest.NewRecorder()
	srv.ServeHTTP(recSearch, reqSearch)
	if recSearch.Code != http.StatusUnauthorized || !bytes.Contains(recSearch.Body.Bytes(), []byte("client_unauthorized")) {
		t.Fatalf("expected 401 client_unauthorized, got %d body=%s", recSearch.Code, recSearch.Body.String())
	}

	// 3. Admin API rejects unauthenticated requests, accepts host uid, and blocks malicious shutdown LX script.
	recNoAuth := httptest.NewRecorder()
	srv.ServeHTTP(recNoAuth, httptest.NewRequest(http.MethodGet, "/admin/xiaoqimusic/overview", nil))
	if recNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without admin uid, got %d", recNoAuth.Code)
	}

	reqOv := httptest.NewRequest(http.MethodGet, "/admin/xiaoqimusic/overview", nil)
	reqOv.Header.Set("X-Test-Admin", "1")
	recOv := httptest.NewRecorder()
	srv.ServeHTTP(recOv, reqOv)
	if recOv.Code != http.StatusOK {
		t.Fatalf("expected 200 overview, got %d body=%s", recOv.Code, recOv.Body.String())
	}

	malBody, _ := json.Marshal(map[string]any{
		"filename": "evil.js",
		"code":     "require('child_process').execSync('shutdown -h now')",
	})
	reqEvil := httptest.NewRequest(http.MethodPost, "/admin/xiaoqimusic/lx-scripts/import", bytes.NewReader(malBody))
	reqEvil.Header.Set("X-Test-Admin", "1")
	recEvil := httptest.NewRecorder()
	srv.ServeHTTP(recEvil, reqEvil)
	if recEvil.Code != http.StatusBadRequest {
		t.Fatalf("expected malicious LX script import to be rejected (400), got %d body=%s", recEvil.Code, recEvil.Body.String())
	}

	// 4. Member registration + X-Music-Token playlist flow + Subsonic ping with MD5(pass+salt).
	regBody, _ := json.Marshal(map[string]any{"username": "bob", "password": "password123", "nickname": "Bob"})
	recReg := httptest.NewRecorder()
	srv.ServeHTTP(recReg, httptest.NewRequest(http.MethodPost, "/music/api/v1/auth/register", bytes.NewReader(regBody)))
	if recReg.Code != http.StatusOK {
		t.Fatalf("member register failed: %d %s", recReg.Code, recReg.Body.String())
	}
	var regResp struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recReg.Body.Bytes(), &regResp)
	if regResp.Data.Token == "" {
		t.Fatalf("expected member token, got %s", recReg.Body.String())
	}

	reqPL := httptest.NewRequest(http.MethodGet, "/music/api/v1/library/playlists", nil)
	reqPL.Header.Set("X-Music-Token", regResp.Data.Token)
	recPL := httptest.NewRecorder()
	srv.ServeHTTP(recPL, reqPL)
	if recPL.Code != http.StatusOK || !bytes.Contains(recPL.Body.Bytes(), []byte("我喜欢的音乐")) {
		t.Fatalf("expected built-in playlists, got %d %s", recPL.Code, recPL.Body.String())
	}

	// Member profile update + change password + login with new password.
	profBody, _ := json.Marshal(map[string]any{"nickname": "BobUpdated", "email": "bob@suxin.test"})
	reqProf := httptest.NewRequest(http.MethodPatch, "/music/api/v1/auth/profile", bytes.NewReader(profBody))
	reqProf.Header.Set("X-Music-Token", regResp.Data.Token)
	recProf := httptest.NewRecorder()
	srv.ServeHTTP(recProf, reqProf)
	if recProf.Code != http.StatusOK || !bytes.Contains(recProf.Body.Bytes(), []byte("BobUpdated")) {
		t.Fatalf("member profile update failed: %d %s", recProf.Code, recProf.Body.String())
	}
	badPwdBody, _ := json.Marshal(map[string]any{"oldPassword": "wrong", "newPassword": "newpassword456"})
	reqBadPwd := httptest.NewRequest(http.MethodPost, "/music/api/v1/auth/password", bytes.NewReader(badPwdBody))
	reqBadPwd.Header.Set("X-Music-Token", regResp.Data.Token)
	recBadPwd := httptest.NewRecorder()
	srv.ServeHTTP(recBadPwd, reqBadPwd)
	if recBadPwd.Code != http.StatusBadRequest {
		t.Fatalf("expected wrong old password to fail with 400, got %d %s", recBadPwd.Code, recBadPwd.Body.String())
	}
	goodPwdBody, _ := json.Marshal(map[string]any{"oldPassword": "password123", "newPassword": "newpassword456"})
	reqGoodPwd := httptest.NewRequest(http.MethodPost, "/music/api/v1/auth/password", bytes.NewReader(goodPwdBody))
	reqGoodPwd.Header.Set("X-Music-Token", regResp.Data.Token)
	recGoodPwd := httptest.NewRecorder()
	srv.ServeHTTP(recGoodPwd, reqGoodPwd)
	if recGoodPwd.Code != http.StatusOK {
		t.Fatalf("member change password failed: %d %s", recGoodPwd.Code, recGoodPwd.Body.String())
	}
	reLoginBody, _ := json.Marshal(map[string]any{"username": "bob", "password": "newpassword456"})
	recReLogin := httptest.NewRecorder()
	srv.ServeHTTP(recReLogin, httptest.NewRequest(http.MethodPost, "/music/api/v1/auth/login", bytes.NewReader(reLoginBody)))
	if recReLogin.Code != http.StatusOK || !bytes.Contains(recReLogin.Body.Bytes(), []byte(`"token"`)) {
		t.Fatalf("re-login with new password failed: %d %s", recReLogin.Code, recReLogin.Body.String())
	}

	// Subsonic ping.view with MD5 token auth (using updated password).
	salt := "abc123"
	sum := md5.Sum([]byte("newpassword456" + salt))
	tok := hex.EncodeToString(sum[:])
	recSub := httptest.NewRecorder()
	srv.ServeHTTP(recSub, httptest.NewRequest(http.MethodGet, "/music/rest/ping.view?u=bob&s="+salt+"&t="+tok+"&v=1.16.1&c=test&f=json", nil))
	if recSub.Code != http.StatusOK || !bytes.Contains(recSub.Body.Bytes(), []byte(`"status":"ok"`)) {
		t.Fatalf("subsonic ping failed: %d %s", recSub.Code, recSub.Body.String())
	}

	// 5. Five-platform Kuwo Cookie login + Releases API + iOS/Android-custom app-update check.
	kwBody, _ := json.Marshal(map[string]any{
		"mode":   "cookie",
		"cookie": "userid=556677; websid=kw_sid_demo; uname=KuwoAdmin",
	})
	reqKW := httptest.NewRequest(http.MethodPost, "/admin/xiaoqimusic/login/kuwo/submit", bytes.NewReader(kwBody))
	reqKW.Header.Set("X-Test-Admin", "1")
	recKW := httptest.NewRecorder()
	srv.ServeHTTP(recKW, reqKW)
	if recKW.Code != http.StatusOK || !bytes.Contains(recKW.Body.Bytes(), []byte(`"source":"kw"`)) {
		t.Fatalf("admin kuwo cookie login failed: %d %s", recKW.Code, recKW.Body.String())
	}

	// Client cookie login for Kugou returns accessKey + masked persistence.
	kgBody, _ := json.Marshal(map[string]any{
		"source":    "kg",
		"accountId": "889900",
		"token":     "kg_tok_demo",
		"nickname":  "KugouTester",
	})
	recKG := httptest.NewRecorder()
	srv.ServeHTTP(recKG, httptest.NewRequest(http.MethodPost, "/music/api/client/login/cookie", bytes.NewReader(kgBody)))
	if recKG.Code != http.StatusOK || !bytes.Contains(recKG.Body.Bytes(), []byte(`"accessKey"`)) {
		t.Fatalf("client kugou cookie login failed: %d %s", recKG.Code, recKG.Body.String())
	}

	// Create older 1.0.0 and newer 1.2.2 releases and verify /api/v1/releases only exposes the single latest version per platform.
	for _, plat := range []string{"android", "android-custom", "ios", "ios-custom"} {
		_, err := st.CreateAppRelease(context.Background(), store.AppRelease{
			Platform:    plat,
			Version:     "1.0.0",
			BuildNumber: 1,
			Notes:       "Initial Suxin Music v1.0.0",
			URLs:        []string{"https://qq.suxinwl.com/downloads/files/" + plat + "-old"},
		})
		if err != nil {
			t.Fatalf("create old release %s failed: %v", plat, err)
		}
		_, err = st.CreateAppRelease(context.Background(), store.AppRelease{
			Platform:    plat,
			Version:     "1.2.2",
			BuildNumber: 4,
			Notes:       "Latest Suxin Music v1.2.2",
			URLs:        []string{"https://qq.suxinwl.com/downloads/files/" + plat + "-latest"},
		})
		if err != nil {
			t.Fatalf("create latest release %s failed: %v", plat, err)
		}
	}
	recRel := httptest.NewRecorder()
	srv.ServeHTTP(recRel, httptest.NewRequest(http.MethodGet, "/music/api/v1/releases", nil))
	if recRel.Code != http.StatusOK || !bytes.Contains(recRel.Body.Bytes(), []byte("ipa.suxinwl.com/Suxin5320/source.json")) {
		t.Fatalf("GET /api/v1/releases failed: %d %s", recRel.Code, recRel.Body.String())
	}
	if bytes.Contains(recRel.Body.Bytes(), []byte(`"1.0.0"`)) || !bytes.Contains(recRel.Body.Bytes(), []byte(`"1.2.2"`)) {
		t.Fatalf("GET /api/v1/releases must return only latest version per platform, got: %s", recRel.Body.String())
	}
	recUpd := httptest.NewRecorder()
	srv.ServeHTTP(recUpd, httptest.NewRequest(http.MethodGet, "/music/api/client/app-update?platform=ios-custom&build=0", nil))
	if recUpd.Code != http.StatusOK || !bytes.Contains(recUpd.Body.Bytes(), []byte(`"available":true`)) {
		t.Fatalf("GET /api/client/app-update ios-custom failed: %d %s", recUpd.Code, recUpd.Body.String())
	}

	// Verify /api/v1/sources/status exposes non-secret zero-JS status and aurora default theme.
	_, err := st.SaveSourceNode(context.Background(), store.SourceNode{
		Name:           "Public Zero-JS Node",
		Kind:           store.SourceKindHTTPTemplate,
		BaseURL:        "https://api.example.com",
		Secret:         "super-secret-api-key-never-leak",
		Platforms:      []string{"wy", "tx"},
		AllowedDomains: []string{"api.example.com"},
		Enabled:        true,
		HealthStatus:   "healthy",
		LastLatencyMs:  22,
	}, true)
	if err != nil {
		t.Fatalf("save source node failed: %v", err)
	}
	recSrc := httptest.NewRecorder()
	srv.ServeHTTP(recSrc, httptest.NewRequest(http.MethodGet, "/music/api/v1/sources/status", nil))
	body := recSrc.Body.String()
	if recSrc.Code != http.StatusOK || !bytes.Contains(recSrc.Body.Bytes(), []byte(`"zeroJsSafe":true`)) || !bytes.Contains(recSrc.Body.Bytes(), []byte("Public Zero-JS Node")) {
		t.Fatalf("GET /api/v1/sources/status failed: %d %s", recSrc.Code, body)
	}
	if bytes.Contains(recSrc.Body.Bytes(), []byte("super-secret-api-key")) {
		t.Fatalf("secret leaked in /api/v1/sources/status: %s", body)
	}
	recCfg := httptest.NewRecorder()
	srv.ServeHTTP(recCfg, httptest.NewRequest(http.MethodGet, "/music/api/v1/config", nil))
	if recCfg.Code != http.StatusOK || !bytes.Contains(recCfg.Body.Bytes(), []byte(`"defaultTheme":"gemini"`)) {
		t.Fatalf("GET /api/v1/config missing aurora default theme: %d %s", recCfg.Code, recCfg.Body.String())
	}

	// 6. QQ Experience Card admin CRUD + opt-in relay guard.
	addCardBody, _ := json.Marshal(map[string]any{
		"rawText":  "https://y.qq.com/m/basic/client/experience_card/index.html?ADTAG=yy_gnyy_hytyk&cardid=testcard999",
		"checkNow": false,
	})
	reqAddCard := httptest.NewRequest(http.MethodPost, "/admin/xiaoqimusic/qq-experience-cards", bytes.NewReader(addCardBody))
	reqAddCard.Header.Set("X-Test-Admin", "1")
	recAddCard := httptest.NewRecorder()
	srv.ServeHTTP(recAddCard, reqAddCard)
	if recAddCard.Code != http.StatusOK || !bytes.Contains(recAddCard.Body.Bytes(), []byte(`"cardId":"testcard999"`)) {
		t.Fatalf("POST /api/admin/qq-experience-cards failed: %d %s", recAddCard.Code, recAddCard.Body.String())
	}

	reqListCards := httptest.NewRequest(http.MethodGet, "/admin/xiaoqimusic/qq-experience-cards", nil)
	reqListCards.Header.Set("X-Test-Admin", "1")
	recListCards := httptest.NewRecorder()
	srv.ServeHTTP(recListCards, reqListCards)
	if recListCards.Code != http.StatusOK || !bytes.Contains(recListCards.Body.Bytes(), []byte(`"testcard999"`)) {
		t.Fatalf("GET /api/admin/qq-experience-cards failed: %d %s", recListCards.Code, recListCards.Body.String())
	}

	// Relay must be blocked when EnableExperienceCard is false (safe default).
	reqRelayDisabled := httptest.NewRequest(http.MethodPost, "/admin/xiaoqimusic/qq-experience-cards/relay", bytes.NewReader([]byte(`{}`)))
	reqRelayDisabled.Header.Set("X-Test-Admin", "1")
	recRelayDisabled := httptest.NewRecorder()
	srv.ServeHTTP(recRelayDisabled, reqRelayDisabled)
	if recRelayDisabled.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when experience card switch disabled, got %d %s", recRelayDisabled.Code, recRelayDisabled.Body.String())
	}

	// 7. Pool enable/disable toggle preserves credentials & updates poolEnabled flag.
	accSaved, _, err := st.UpsertPoolAccount(context.Background(), store.PoolAccount{
		Source: "tx", AccountID: "998877", Nickname: "ToggleTest",
		LoginValid: true, PoolEnabled: true,
		Credential: store.PlatformCredential{UIN: "998877", QMKeyst: "k-toggle"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	reqPoolOff := httptest.NewRequest(http.MethodPatch, "/admin/xiaoqimusic/accounts/"+strconv.FormatInt(accSaved.ID, 10)+"/pool", bytes.NewReader([]byte(`{"poolEnabled":false}`)))
	reqPoolOff.Header.Set("X-Test-Admin", "1")
	recPoolOff := httptest.NewRecorder()
	srv.ServeHTTP(recPoolOff, reqPoolOff)
	if recPoolOff.Code != http.StatusOK || !bytes.Contains(recPoolOff.Body.Bytes(), []byte(`"poolEnabled":false`)) {
		t.Fatalf("PATCH /api/admin/accounts/:id/pool off failed: %d %s", recPoolOff.Code, recPoolOff.Body.String())
	}
	reqPoolOn := httptest.NewRequest(http.MethodPatch, "/admin/xiaoqimusic/accounts/"+strconv.FormatInt(accSaved.ID, 10)+"/pool", bytes.NewReader([]byte(`{"poolEnabled":true}`)))
	reqPoolOn.Header.Set("X-Test-Admin", "1")
	recPoolOn := httptest.NewRecorder()
	srv.ServeHTTP(recPoolOn, reqPoolOn)
	if recPoolOn.Code != http.StatusOK || !bytes.Contains(recPoolOn.Body.Bytes(), []byte(`"poolEnabled":true`)) {
		t.Fatalf("PATCH /api/admin/accounts/:id/pool on failed: %d %s", recPoolOn.Code, recPoolOn.Body.String())
	}

	// 8. Auto-issue endpoint returns structured report even with 0 active VIPs.
	reqAutoIssue := httptest.NewRequest(http.MethodPost, "/admin/xiaoqimusic/qq-experience-cards/auto-issue", bytes.NewReader([]byte(`{}`)))
	reqAutoIssue.Header.Set("X-Test-Admin", "1")
	recAutoIssue := httptest.NewRecorder()
	srv.ServeHTTP(recAutoIssue, reqAutoIssue)
	if recAutoIssue.Code != http.StatusOK || !bytes.Contains(recAutoIssue.Body.Bytes(), []byte(`"scannedVips":0`)) {
		t.Fatalf("POST /api/admin/qq-experience-cards/auto-issue failed: %d %s", recAutoIssue.Code, recAutoIssue.Body.String())
	}

	// 9. Qishui 2046 verify static React 17 UMD assets must serve clean JS (never prefixed with GoFrame WriteStatus "OK").
	for _, asset := range []string{"react.min.js", "react-dom.min.js"} {
		recAsset := httptest.NewRecorder()
		srv.ServeHTTP(recAsset, httptest.NewRequest(http.MethodGet, "/music/api/client/login/qishui-verify-assets/"+asset, nil))
		if recAsset.Code != http.StatusOK {
			t.Fatalf("GET qishui-verify-assets/%s failed: %d", asset, recAsset.Code)
		}
		if bytes.HasPrefix(recAsset.Body.Bytes(), []byte("OK")) {
			t.Fatalf("GET qishui-verify-assets/%s was corrupted with WriteStatus 'OK' prefix", asset)
		}
		if !bytes.Contains(recAsset.Body.Bytes(), []byte("React v17")) {
			t.Fatalf("GET qishui-verify-assets/%s missing React v17 header", asset)
		}
	}
}
