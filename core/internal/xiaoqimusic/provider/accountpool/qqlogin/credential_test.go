package qqlogin

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseLoginCredentialPreservesRenewalFields(t *testing.T) {
	body := []byte(`{"code":0,"req":{"code":0,"data":{"musicid":209192670,"musickey":"Q_H_L_key","refresh_token":"refresh-token","access_token":"access-token","openid":"openid-value","unionid":"unionid-value","refresh_key":"refresh-key","loginType":2,"musickeyCreateTime":1795418447,"keyExpiresIn":259200,"expired_at":1800602447}}}`)
	credential, err := parseLoginCredential(body)
	if err != nil {
		t.Fatal(err)
	}
	if credential.UIN != "209192670" || credential.MusicKey != "Q_H_L_key" ||
		credential.RefreshToken != "refresh-token" || credential.AccessToken != "access-token" ||
		credential.OpenID != "openid-value" || credential.UnionID != "unionid-value" ||
		credential.RefreshKey != "refresh-key" || credential.LoginType != 2 ||
		credential.MusickeyCreateTime != 1795418447 || credential.KeyExpiresIn != 259200 ||
		credential.ExpiredAt != 1800602447 {
		t.Fatalf("unexpected credential: %+v", credential)
	}
}

func TestParseLoginCredentialClassifiesAuthorizationExpiry(t *testing.T) {
	_, err := parseLoginCredential([]byte(`{"req_0":{"code":1000}}`))
	if !errors.Is(err, ErrCredentialExpired) {
		t.Fatalf("expected expired credential, got %v", err)
	}
}

func TestRefreshQQCredentialWorksWithoutOldMusicKey(t *testing.T) {
	var received string
	var receivedCookie string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received = string(body)
		receivedCookie = r.Header.Get("Cookie")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"musicid":209192670,"musickey":"Q_H_L_new","refresh_token":"new-refresh","access_token":"new-access","openid":"openid-value","unionid":"unionid-value","refresh_key":"new-refresh-key","loginType":2,"musickeyCreateTime":1795418500,"keyExpiresIn":259200,"expired_at":1800602447}}`))
	}))
	defer server.Close()
	service, err := NewService(
		log.New(io.Discard, "", 0),
		WithEndpoints(server.URL, server.URL, server.URL, server.URL+"/musicu"),
	)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1795418500, 0).UTC()
	service.now = func() time.Time { return now }
	credential, err := service.RefreshQQCredential(context.Background(), SessionCredential{
		OpenID: "openid-value", RefreshToken: "refresh-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	if credential.UIN != "209192670" || credential.MusicKey != "Q_H_L_new" ||
		credential.RefreshToken != "new-refresh" || credential.OpenID != "openid-value" {
		t.Fatalf("unexpected refreshed credential: %+v", credential)
	}
	for _, required := range []string{`"ct":11`, `"cv":20090008`, `"openid":"openid-value"`, `"refresh_token":"refresh-token"`, `"loginMode":2`} {
		if !strings.Contains(received, required) {
			t.Fatalf("refresh request missing %s: %s", required, received)
		}
	}
	if strings.Contains(received, `"musickey"`) {
		t.Fatalf("refresh without an old key must not invent one: %s", received)
	}
	for _, required := range []string{"openid=openid-value", "refresh_token=refresh-token", "tmeLoginType=2"} {
		if !strings.Contains(receivedCookie, required) {
			t.Fatalf("refresh cookie missing %s: %s", required, receivedCookie)
		}
	}
}
