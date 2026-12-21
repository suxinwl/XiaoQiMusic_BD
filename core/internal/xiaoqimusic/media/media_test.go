package media

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

func TestSSRFIPBlockingAndAllowlist(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "10.0.0.1", "172.16.5.1", "192.168.1.10",
		"169.254.169.254", "100.64.0.1", "198.18.0.1", "::1", "fc00::1", "fe80::1",
	}
	for _, ip := range blocked {
		if !IsBlockedIP(net.ParseIP(ip)) {
			t.Fatalf("expected IP %s to be blocked", ip)
		}
	}
	if IsBlockedIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("public IP 8.8.8.8 must not be blocked")
	}
	if !IsFakeIP(net.ParseIP("198.18.1.23")) {
		t.Fatal("expected 198.18.1.23 to be detected as Fake-IP")
	}
	if !MatchAllowedDomain("api.music.example.com", []string{"*.example.com"}) {
		t.Fatal("expected wildcard domain match")
	}
	if MatchAllowedDomain("evil-example.com", []string{"*.example.com"}) {
		t.Fatal("suffix spoofing must not match wildcard")
	}
	if _, err := ValidateOutboundURL("http://169.254.169.254/latest/meta-data", nil, false); err == nil {
		t.Fatal("metadata IP must be rejected")
	}
	if _, err := ValidateOutboundURL("http://localhost:8603/admin", nil, false); err == nil {
		t.Fatal("localhost must be rejected")
	}
}

func TestCapabilityTokenAndStreamRangeProxy(t *testing.T) {
	signer := NewTokenSigner("unit-test-secret")
	payload := bytes.Repeat([]byte("ABCDEF0123456789"), 64) // 1024 bytes

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream") // Broken CDN MIME
		http.ServeContent(w, r, "song.flac", time.Unix(1700000000, 0), bytes.NewReader(payload))
	}))
	defer upstream.Close()

	pool := NewTransportPool(store.ProxyConfig{})
	pool.SetAllowLoopbackForTest(true)
	cm := NewCacheManager(pool, t.TempDir(), 64)
	sp := NewStreamProxy(pool, signer, cm)

	tk, err := signer.Sign(CapabilityClaims{
		Kind:     "stream",
		URL:      upstream.URL + "/track.flac",
		Source:   "tx",
		TrackID:  "123",
		Quality:  "flac",
		Filename: "晴天.flac",
	}, time.Minute)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/media/stream?tk="+tk, nil)
	req.Header.Set("Range", "bytes=0-15")
	rec := httptest.NewRecorder()
	sp.ServeStream(rec, req, "stream", false)

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "ABCDEF0123456789" {
		t.Fatalf("unexpected range body: %q", rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "audio/flac" {
		t.Fatalf("expected Safari MIME repair to audio/flac, got %q", rec.Header().Get("Content-Type"))
	}

	// Tampered token must fail with 401.
	reqBad := httptest.NewRequest(http.MethodGet, "/media/stream?tk="+tk+"x", nil)
	recBad := httptest.NewRecorder()
	sp.ServeStream(recBad, reqBad, "stream", false)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for tampered token, got %d", recBad.Code)
	}

	// Cover size rewrite check.
	rewritten := RewriteCoverSize("https://y.gtimg.cn/music/photo_new/T002R300x300M000abc.jpg", 800)
	if !strings.Contains(rewritten, "T002R800x800M000") {
		t.Fatalf("unexpected qq cover rewrite: %s", rewritten)
	}

	// Clean MIME stripping charset parameters & explicit extension inference for iOS AVPlayer.
	if got := repairAudioMIME("audio/mpeg; charset=UTF-8", "/song.mp3", ""); got != "audio/mpeg" {
		t.Fatalf("expected clean audio/mpeg without charset, got %q", got)
	}
	if got := repairAudioMIME("audio/x-flac; charset=binary", "/song.flac", ""); got != "audio/flac" {
		t.Fatalf("expected audio/flac, got %q", got)
	}
	if got := InferAudioExtension("http://m801.music.126.net/abc/test.mp3", "320k"); got != ".mp3" {
		t.Fatalf("expected .mp3, got %q", got)
	}
	if got := InferAudioExtension("https://cache.local/audio", "flac"); got != ".flac" {
		t.Fatalf("expected .flac, got %q", got)
	}
}
