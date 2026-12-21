package netease

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	client, err := NewClient(WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	client.now = func() time.Time { return time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC) }
	return client
}

func TestClientCheckReturnsCanonicalCookieAndExpiry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/weapi/w/nuser/account/get" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("params") == "" || r.Form.Get("encSecKey") == "" {
			t.Error("missing encrypted payload")
		}
		http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "refreshed-cookie", Path: "/", MaxAge: 3600})
		http.SetCookie(w, &http.Cookie{Name: "__csrf", Value: "next-csrf", Path: "/"})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"account":{"id":12345},"profile":{"nickname":"网易云用户","avatarUrl":"https://example.com/a.png"}}`))
	}))
	defer server.Close()

	state, err := newTestClient(t, server).Check(context.Background(), "MUSIC_U=original", "12345")
	if err != nil {
		t.Fatal(err)
	}
	if state.UID != 12345 || state.Nickname != "网易云用户" || state.AvatarURL != "https://example.com/a.png" {
		t.Fatalf("unexpected account state: %+v", state)
	}
	if !strings.Contains(state.Cookie, "MUSIC_U=refreshed-cookie") || !strings.Contains(state.Cookie, "__csrf=next-csrf") {
		t.Fatalf("response cookies were not merged: %q", state.Cookie)
	}
	if state.ExpiresAt == nil || !state.ExpiresAt.Equal(time.Date(2026, 11, 9, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected cookie expiry: %v", state.ExpiresAt)
	}
}

func TestClientCheckRejectsUIDMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"account":{"id":12345},"profile":{"nickname":"user"}}`))
	}))
	defer server.Close()

	_, err := newTestClient(t, server).Check(context.Background(), "MUSIC_U=original", "99999")
	if !errors.Is(err, ErrUIDMismatch) {
		t.Fatalf("expected UID mismatch, got %v", err)
	}
}

func TestClientCheckMapsUnauthorizedBusinessCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":301,"message":"需要登录"}`))
	}))
	defer server.Close()

	_, err := newTestClient(t, server).Check(context.Background(), "MUSIC_U=expired", "")
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected unauthorized, got %v", err)
	}
}

func TestClientRefreshUsesRefreshedCookie(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/weapi/login/token/refresh":
			http.SetCookie(w, &http.Cookie{Name: "MUSIC_U", Value: "new-cookie", Path: "/", MaxAge: 7200})
			_, _ = w.Write([]byte(`{"code":200,"bizCode":"201"}`))
		case "/weapi/w/nuser/account/get":
			cookie, err := r.Cookie("MUSIC_U")
			if err != nil || cookie.Value != "new-cookie" {
				t.Errorf("refresh cookie was not used: cookie=%v err=%v", cookie, err)
			}
			_, _ = w.Write([]byte(`{"code":200,"account":{"id":12345},"profile":{"nickname":"refreshed"}}`))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	state, err := newTestClient(t, server).Refresh(context.Background(), "MUSIC_U=old-cookie", "12345")
	if err != nil {
		t.Fatal(err)
	}
	if state.Cookie == "" || !strings.Contains(state.Cookie, "MUSIC_U=new-cookie") || state.Nickname != "refreshed" {
		t.Fatalf("unexpected refreshed state: %+v", state)
	}
}

func TestClientGetVIPStatusParsesActiveMembership(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/weapi/music-vip-membership/front/vip/info" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"code":200,
			"data":{
				"associator":{"vipCode":100,"expireTime":1795363199000},
				"musicPackage":{"expireTime":1795363199000},
				"redVipLevel":1
			}
		}`))
	}))
	defer server.Close()

	status, err := newTestClient(t, server).GetVIPStatus(context.Background(), "MUSIC_U=original", "12345")
	if err != nil {
		t.Fatal(err)
	}
	if !status.Active || status.Level != 1 || status.VipCode != 100 || status.RedVipLevel != 1 {
		t.Fatalf("unexpected VIP status: %+v", status)
	}
	want := time.Date(2026, 11, 22, 15, 59, 59, 0, time.UTC)
	if status.ExpiresAt == nil || !status.ExpiresAt.Equal(want) {
		t.Fatalf("unexpected VIP expiry: %v", status.ExpiresAt)
	}
}

func TestClientInvitationDetailAndAcceptUseOfficialFormFormat(t *testing.T) {
	accepted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/vipactivity/app/vip/invitation/detail/info/get":
			if r.Method != http.MethodGet {
				t.Errorf("detail method = %s", r.Method)
			}
			if r.URL.Query().Get("token") != "invite-token" || r.URL.Query().Get("csrf_token") != "csrf-value" {
				t.Errorf("unexpected detail query: %s", r.URL.RawQuery)
			}
			futureExpMs := time.Now().Add(24 * time.Hour).UnixMilli()
			_, _ = fmt.Fprintf(w, `{"code":200,"data":{"recordId":0,"currentUserRecordId":0,"tokenExpireTime":%d,"duration":0}}`, futureExpMs)
		case "/api/vipactivity/app/vip/invitation/accept":
			if r.Method != http.MethodPost {
				t.Errorf("accept method = %s", r.Method)
			}
			if r.URL.Query().Get("csrf_token") != "csrf-value" {
				t.Errorf("accept query missing csrf: %s", r.URL.RawQuery)
			}
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("token") != "invite-token" || r.Form.Get("csrf_token") != "csrf-value" {
				t.Errorf("unexpected accept form: %v", r.Form)
			}
			accepted = true
			_, _ = w.Write([]byte(`{"code":200,"message":"","data":{"duration":7}}`))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client, err := NewClient(WithAppBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	cookie := "MUSIC_U=account-token; __csrf=csrf-value"
	detail, err := client.GetInvitationDetail(context.Background(), cookie, "invite-token", "invite-cashier", "https://y.music.163.com/g/vip-invite-cashier/test")
	if err != nil {
		t.Fatal(err)
	}
	if detail.TokenExpireTime == nil || detail.CurrentUserRecordID != 0 {
		t.Fatalf("unexpected invitation detail: %+v", detail)
	}
	if _, err := client.AcceptInvitation(context.Background(), cookie, "invite-token", "invite-cashier", "https://y.music.163.com/g/vip-invite-cashier/test"); err != nil {
		t.Fatal(err)
	}
	if !accepted {
		t.Fatal("accept endpoint was not called")
	}
}

func TestClientAcceptInvitationMapsRiskCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":12208,"message":"活动太火爆了"}`))
	}))
	defer server.Close()

	client, err := NewClient(WithAppBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.AcceptInvitation(context.Background(), "MUSIC_U=account-token; __csrf=csrf-value", "invite-token", "invite-cashier", "")
	if !errors.Is(err, ErrInvitationRisk) {
		t.Fatalf("expected risk error, got %v", err)
	}
}

func TestParseInvitationLinkAndVIPEnvelopeFlow(t *testing.T) {
	parsed, err := ParseInvitationLink(context.Background(), nil, "好友送你黑胶VIP体验卡：https://y.music.163.com/g/vip-invite-cashier/?token=tok_abc123&extChannel=share，复制打开App")
	if err != nil || parsed.Token != "tok_abc123" || parsed.Kind != LinkKindInvitation || parsed.Channel != "share" {
		t.Fatalf("unexpected parsed invitation link: %+v err=%v", parsed, err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/vipactivity/vipenvelope/token":
			_, _ = w.Write([]byte(`{"code":200,"data":{"token":"env_tok_99","total":5,"remain":5,"title":"黑胶分享红包","expireTime":1996054399000}}`))
		case "/api/vipactivity/vipenvelope/query":
			_, _ = w.Write([]byte(`{"code":200,"data":{"total":5,"remain":4,"title":"黑胶分享红包","expireTime":1996054399000}}`))
		case "/api/vipactivity/vipenvelope/receive":
			_, _ = w.Write([]byte(`{"code":200,"message":"ok","data":{"duration":7}}`))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client, err := NewClient(WithAppBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	cookie := "MUSIC_U=vip-cookie; __csrf=csrf-val"
	shared, err := client.CreateVIPEnvelope(context.Background(), cookie)
	if err != nil || shared.Token != "env_tok_99" || shared.Left != 5 || shared.Kind != LinkKindEnvelope {
		t.Fatalf("unexpected shared envelope: %+v err=%v", shared, err)
	}
	detail, err := client.QueryVIPEnvelope(context.Background(), cookie, "env_tok_99")
	if err != nil || detail.Left != 4 || detail.Expired {
		t.Fatalf("unexpected envelope detail: %+v err=%v", detail, err)
	}
	if _, err := client.ReceiveVIPEnvelope(context.Background(), cookie, "env_tok_99"); err != nil {
		t.Fatalf("receive envelope failed: %v", err)
	}
}
