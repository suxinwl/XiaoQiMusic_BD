//go:build !android && !ios

package qishui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestIsAllowedSignerTargetURL(t *testing.T) {
	cases := []struct {
		url           string
		allowLoopback bool
		want          bool
	}{
		{"https://api.qishui.com/passport/web/get_qrcode/?aid=386088", false, true},
		{"https://bff-pc.qishui.com/ucenter_web/app/sdk-next", false, true},
		{"https://auth.zijieapi.com/verify", false, true},
		{"https://sub.douyin.com/passport", false, true},
		{"http://api.qishui.com/passport", false, false},
		{"https://user:pass@api.qishui.com/passport", false, false},
		{"https://evil.example.com/api.qishui.com", false, false},
		{"file:///etc/passwd", false, false},
		{"http://127.0.0.1:8080/test", false, false},
		{"http://127.0.0.1:8080/test", true, true},
	}
	for _, tc := range cases {
		if got := isAllowedSignerTargetURL(tc.url, tc.allowLoopback); got != tc.want {
			t.Errorf("isAllowedSignerTargetURL(%q, %v) = %v, want %v", tc.url, tc.allowLoopback, got, tc.want)
		}
	}
}

func TestEmbeddedSignerMockCDPFlow(t *testing.T) {
	var (
		mu              sync.Mutex
		sawFetchFulfill bool
		sawSetCookies   bool
		sawDisposedCtx  string
		returnShortSign bool
	)

	wsSrv := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		for {
			var raw string
			if err := websocket.Message.Receive(ws, &raw); err != nil {
				return
			}
			var req struct {
				ID        int64           `json:"id"`
				SessionID string          `json:"sessionId"`
				Method    string          `json:"method"`
				Params    json.RawMessage `json:"params"`
			}
			if err := json.Unmarshal([]byte(raw), &req); err != nil {
				return
			}
			reply := func(res any) {
				b, _ := json.Marshal(map[string]any{"id": req.ID, "result": res})
				_ = websocket.Message.Send(ws, string(b))
			}

			switch req.Method {
			case "Target.createBrowserContext":
				reply(map[string]any{"browserContextId": "ctx-1"})
			case "Target.createTarget":
				reply(map[string]any{"targetId": "tgt-1"})
			case "Target.attachToTarget":
				reply(map[string]any{"sessionId": "sess-1"})
			case "Page.navigate":
				// Simulate bdms.js network fetch pause event while page loads.
				ev, _ := json.Marshal(map[string]any{
					"sessionId": req.SessionID,
					"method":    "Fetch.requestPaused",
					"params": map[string]any{
						"requestId": "req-bdms-1",
						"request":   map[string]any{"url": "https://lf-c-flwb.bytetos.com/bdms.js?v=1"},
					},
				})
				_ = websocket.Message.Send(ws, string(ev))
				reply(map[string]any{"frameId": "frame-1"})
			case "Fetch.fulfillRequest":
				var p struct {
					RequestID string `json:"requestId"`
					Body      string `json:"body"`
				}
				_ = json.Unmarshal(req.Params, &p)
				decoded, _ := base64.StdEncoding.DecodeString(p.Body)
				if p.RequestID == "req-bdms-1" && strings.Contains(string(decoded), "mock_bdms") {
					mu.Lock()
					sawFetchFulfill = true
					mu.Unlock()
				}
				reply(map[string]any{})
			case "Storage.setCookies":
				mu.Lock()
				sawSetCookies = true
				mu.Unlock()
				reply(map[string]any{})
			case "Runtime.evaluate":
				var p struct {
					Expression string `json:"expression"`
				}
				_ = json.Unmarshal(req.Params, &p)
				if strings.Contains(p.Expression, "window.suxinXHR(") {
					mu.Lock()
					short := returnShortSign
					mu.Unlock()
					sig := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
					if short {
						sig = "short"
					}
					reply(map[string]any{
						"result": map[string]any{
							"type": "object",
							"value": map[string]any{
								"status":      200,
								"body":        `{"message":"success","data":{"token":"tok_cdp"}}`,
								"responseURL": "https://api.qishui.com/passport/web/get_qrcode/?a_bogus=" + sig,
								"headers":     "content-type: application/json\r\n",
							},
						},
					})
				} else {
					reply(map[string]any{"result": map[string]any{"type": "boolean", "value": true}})
				}
			case "Storage.getCookies":
				reply(map[string]any{
					"cookies": []map[string]any{
						{"name": "passport_csrf_token", "value": "csrf_cdp_123", "domain": ".qishui.com"},
					},
				})
			case "Target.disposeBrowserContext":
				var p struct {
					BrowserContextID string `json:"browserContextId"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				sawDisposedCtx = p.BrowserContextID
				mu.Unlock()
				reply(map[string]any{})
			default:
				reply(map[string]any{})
			}
		}
	}))
	defer wsSrv.Close()

	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http")
	signer := newEmbeddedSigner()
	signer.cacheDir = t.TempDir()
	signer.sdkGlueJS = []byte("window._SdkGlueInit = function(){};")
	signer.bdmsJS = []byte("/* mock_bdms */ window.bdms = true;")
	signer.launchBrowser = func(ctx context.Context, hostBase string, onEvent func(cdpEvent), onDisconnect func()) (*embeddedBrowserInstance, error) {
		conn, err := dialCDP(ctx, wsURL, onEvent, onDisconnect)
		if err != nil {
			return nil, err
		}
		return &embeddedBrowserInstance{
			conn:     conn,
			hostBase: hostBase,
			stopGC:   make(chan struct{}),
		}, nil
	}
	defer signer.Close()

	// Verify loopback security host actually serves embedded security_host.html and cached JS assets.
	res, err := signer.DoRequest(
		context.Background(),
		"qr-test-1",
		http.MethodGet,
		"https://api.qishui.com/passport/web/get_qrcode/?aid=386088",
		map[string]string{"Accept": "application/json"},
		[]signerCookieItem{{Name: "seed", Value: "1", Domain: ".qishui.com"}},
		"",
		"ms_tok_123",
		true,
	)
	if err != nil {
		t.Fatalf("DoRequest failed: %v", err)
	}
	if res.Status != 200 || res.ABogusLen < 20 {
		t.Fatalf("unexpected signer response: %+v", res)
	}
	if res.Cookies["passport_csrf_token"] != "csrf_cdp_123" {
		t.Fatalf("expected csrf cookie, got %+v", res.Cookies)
	}

	// Verify requireABogus rejects short/missing signature.
	mu.Lock()
	returnShortSign = true
	mu.Unlock()
	if _, err := signer.DoRequest(
		context.Background(),
		"qr-test-1",
		http.MethodGet,
		"https://api.qishui.com/passport/web/get_qrcode/?aid=386088",
		nil, nil, "", "", true,
	); err == nil || !strings.Contains(err.Error(), "a_bogus") {
		t.Fatalf("expected a_bogus error for short signature, got %v", err)
	}

	// Verify disallowed URL is blocked before CDP.
	if _, err := signer.DoRequest(
		context.Background(),
		"qr-test-1",
		http.MethodGet,
		"https://evil.example.com/steal",
		nil, nil, "", "", false,
	); err == nil {
		t.Fatal("expected disallowed target URL to fail")
	}

	// Give the async Fetch.fulfillRequest goroutine a moment if still finishing.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ok := sawFetchFulfill
		mu.Unlock()
		if ok {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if !signer.CloseSession("qr-test-1") {
		t.Fatal("expected CloseSession to return true")
	}

	mu.Lock()
	defer mu.Unlock()
	if !sawFetchFulfill {
		t.Error("expected Fetch.fulfillRequest to intercept and serve cached bdms.js")
	}
	if !sawSetCookies {
		t.Error("expected Storage.setCookies to be called")
	}
	if sawDisposedCtx != "ctx-1" {
		t.Errorf("expected disposed browserContextId=ctx-1, got %q", sawDisposedCtx)
	}
}

func TestClientPrefersEmbeddedSignerAndHonorsOff(t *testing.T) {
	c := New(nil)
	c.signerURL = ""
	c.embeddedSigner.findBinaryFn = func() string { return "/fake/chrome-headless-shell" }
	if got := c.activeSignerURL(context.Background()); got != embeddedSignerSentinel {
		t.Fatalf("expected %q, got %q", embeddedSignerSentinel, got)
	}

	c.signerURL = "off"
	if got := c.activeSignerURL(context.Background()); got != "" {
		t.Fatalf("expected empty signerURL when off, got %q", got)
	}

	// When no chromium binary is present and testClient is set, returns "".
	c2 := New(nil)
	c2.signerURL = ""
	c2.testClient = &http.Client{}
	c2.embeddedSigner.findBinaryFn = func() string { return "" }
	if got := c2.activeSignerURL(context.Background()); got != "" {
		t.Fatalf("expected empty signerURL when unavailable, got %q", got)
	}
}

// TestEmbeddedSignerLiveQRCode performs a real headless Chrome/Chromium CDP QR signing test
// against api.qishui.com when QISHUI_LIVE_CDP_TEST=1 is set.
func TestEmbeddedSignerLiveQRCode(t *testing.T) {
	if strings.TrimSpace(os.Getenv("QISHUI_LIVE_CDP_TEST")) != "1" {
		t.Skip("set QISHUI_LIVE_CDP_TEST=1 to run live headless Chromium bdms signing test")
	}
	c := New(nil)
	defer c.Close()
	c.signerURL = ""
	if got := c.activeSignerURL(context.Background()); got != embeddedSignerSentinel {
		t.Fatalf("embedded signer not available: activeSignerURL=%q (bin=%q)", got, c.embeddedSigner.binaryPath())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	sess, err := c.StartQRLogin(ctx)
	if err != nil {
		t.Fatalf("StartQRLogin live CDP failed: %v", err)
	}
	if !sess.ViaSigner {
		t.Fatalf("expected ViaSigner=true (fell back to direct HTTP!)")
	}
	if sess.Token == "" || sess.QRURL == "" || len(sess.PNG) < 200 {
		t.Fatalf("invalid QR session returned: token=%q qrURL=%q pngLen=%d", sess.Token, sess.QRURL, len(sess.PNG))
	}
	t.Logf("LIVE_CDP_QR_OK: via_signer=%v token_len=%d qr_url=%s png_bytes=%d cookies=%v",
		sess.ViaSigner, len(sess.Token), sess.QRURL, len(sess.PNG), cookieMapNames(sess.Cookies))

	// Also verify PollQRLogin works via the same embedded CDP session.
	pollSess, err := c.PollQRLogin(ctx, sess.ID)
	if err != nil {
		t.Fatalf("PollQRLogin live CDP failed: %v", err)
	}
	t.Logf("LIVE_CDP_POLL_OK: status=%q msg=%q", pollSess.Status, pollSess.Message)
}
