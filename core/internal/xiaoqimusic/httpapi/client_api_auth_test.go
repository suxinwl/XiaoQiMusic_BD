package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func TestClientAPIAuthAcceptsMemberAndCrossPlatformAccessKey(t *testing.T) {
	srv, st := setupTestAPI(t)
	ctx := context.Background()

	// Enable both member wall and public API strict auth (matches live production config).
	cfg, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PublicAPIRequireAuth = true
	cfg.PlayerAuthMode = "member"
	if err := st.SaveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	// Register and authenticate a GoSuxin member.
	if _, err := st.RegisterMember(ctx, "listener1", "pass123456", "听众一号", ""); err != nil {
		t.Fatalf("register member: %v", err)
	}
	_, memberToken, err := st.AuthenticateMember(ctx, "listener1", "pass123456", "127.0.0.1")
	if err != nil || memberToken == "" {
		t.Fatalf("authenticate member: %v", err)
	}

	// Bind a Qishui platform account (NOT NetEase) in pool.
	_, qsAccessKey, err := st.UpsertPoolAccount(ctx, store.PoolAccount{
		Source:     domain.SourceQS,
		AccountID:  "qs-user-1001",
		Nickname:   "汽水账号",
		LoginValid: true,
		Credential: store.PlatformCredential{Cookie: "sessionid=dummy"},
	}, true)
	if err != nil || qsAccessKey == "" {
		t.Fatalf("upsert qishui account: %v", err)
	}

	doReq := func(method, target string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// 1. Anonymous caller MUST still be rejected with 401.
	if rec := doReq(http.MethodGet, "/music/api/playback?source=netease&song_id=", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous /api/playback, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Invalid X-Music-Token MUST be rejected with 401.
	if rec := doReq(http.MethodGet, "/music/api/playback?source=netease&song_id=", map[string]string{
		"X-Music-Token": "forged-token",
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid member token, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Valid X-Music-Token passes auth on /api/playback (reaches song_id validation -> 400, NOT 401!).
	if rec := doReq(http.MethodGet, "/music/api/playback?source=netease&song_id=", map[string]string{
		"X-Music-Token": memberToken,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected valid member token to pass auth (400 missing song_id), got %d (%s)", rec.Code, rec.Body.String())
	}

	// 4. Valid X-Music-Token passes auth on /api/search?source=all (reaches empty query validation -> 400, NOT 401!).
	if rec := doReq(http.MethodGet, "/music/api/search?source=all&q=", map[string]string{
		"X-Music-Token": memberToken,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected valid member token to pass /api/search auth (400 empty q), got %d (%s)", rec.Code, rec.Body.String())
	}

	// 5. Qishui AccessKey passes auth when querying NetEase playback (with X-XiaoQi-Music-Auth-Source: qs).
	if rec := doReq(http.MethodGet, "/music/api/playback?source=netease&song_id=", map[string]string{
		"X-XiaoQi-Music-Source":      "netease",
		"X-XiaoQi-Music-Auth-Source": "qs",
		"X-XiaoQi-Music-Account-ID":  "qs-user-1001",
		"X-XiaoQi-Music-Access-Key":  qsAccessKey,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected cross-platform qs access key to pass auth (400 missing song_id), got %d (%s)", rec.Code, rec.Body.String())
	}

	// 5b. Fallback X-XiaoQi-Music-Auth-* headers pass auth without spoofing target-platform headers.
	if rec := doReq(http.MethodGet, "/music/api/playback?source=netease&song_id=", map[string]string{
		"X-XiaoQi-Music-Source":          "netease",
		"X-XiaoQi-Music-Auth-Source":     "qs",
		"X-XiaoQi-Music-Auth-Account-ID": "qs-user-1001",
		"X-XiaoQi-Music-Auth-Access-Key": qsAccessKey,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected fallback X-XiaoQi-Music-Auth-* headers to pass auth (400 missing song_id), got %d (%s)", rec.Code, rec.Body.String())
	}

	// 6. Legacy client sending X-XiaoQi-Music-Source: qs with ?source=all also passes auth!
	if rec := doReq(http.MethodGet, "/music/api/search?source=all&q=", map[string]string{
		"X-XiaoQi-Music-Source":     "qs",
		"X-XiaoQi-Music-Account-ID": "qs-user-1001",
		"X-XiaoQi-Music-Access-Key": qsAccessKey,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected legacy qs header with ?source=all to pass auth (400 empty q), got %d (%s)", rec.Code, rec.Body.String())
	}

	// 7. Account-specific endpoint (/api/client/account, required=true) MUST NOT accept X-Music-Token alone.
	if rec := doReq(http.MethodGet, "/music/api/client/account?source=netease", map[string]string{
		"X-Music-Token": memberToken,
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for /api/client/account with member token only, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 8. Account-specific endpoint (/api/client/account?source=netease) MUST NOT accept Qishui AccessKey.
	if rec := doReq(http.MethodGet, "/music/api/client/account?source=netease", map[string]string{
		"X-XiaoQi-Music-Source":      "netease",
		"X-XiaoQi-Music-Auth-Source": "qs",
		"X-XiaoQi-Music-Account-ID":  "qs-user-1001",
		"X-XiaoQi-Music-Access-Key":  qsAccessKey,
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for mismatched platform on required /api/client/account, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 9. Primary X-XiaoQi-Music-* headers pass auth identically for both primary & cross-platform fallback gates.
	if rec := doReq(http.MethodGet, "/music/api/playback?source=netease&song_id=", map[string]string{
		"X-XiaoQi-Music-Source":          "netease",
		"X-XiaoQi-Music-Auth-Source":     "qs",
		"X-XiaoQi-Music-Auth-Account-ID": "qs-user-1001",
		"X-XiaoQi-Music-Auth-Access-Key": qsAccessKey,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected X-XiaoQi-Music-Auth-* headers to pass auth (400 missing song_id), got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodGet, "/music/api/client/account?source=qs", map[string]string{
		"X-XiaoQi-Music-Source":     "qs",
		"X-XiaoQi-Music-Account-ID": "qs-user-1001",
		"X-XiaoQi-Music-Access-Key": qsAccessKey,
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected X-XiaoQi-Music-* primary headers to authenticate /api/client/account (200), got %d (%s)", rec.Code, rec.Body.String())
	}
}
