//go:build !android && !ios

package qishui

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/websocket"
)

//go:embed security_host.html
var embeddedSecurityHostHTML []byte

const (
	embeddedSignerSentinel = "embedded://cdp"

	signerDesktopUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) SodaMusic/3.5.2 Chrome/134.0.0.0 Electron/34.0.0 Safari/537.36"
	sdkGlueAssetURL = "https://lf-c-flwb.bytetos.com/obj/rc-client-security/web/glue/1.0.0.66/sdk-glue.js"
	bdmsAssetURL    = "https://lf-c-flwb.bytetos.com/obj/rc-client-security/web/stable/1.0.1.20/bdms.js"

	defaultSignerSessionIdle = 5 * time.Minute
	defaultSignerBrowserIdle = 6 * time.Minute
	defaultSignerMaxSessions = 12
	signerEvictMinIdle       = 20 * time.Second
)

var (
	devToolsListenRe = regexp.MustCompile(`DevTools listening on (ws://\S+)`)
	bdmsAssetPathRe  = regexp.MustCompile(`(?i)bdms\.js(\?|$)`)
)

var signerAllowedHosts = map[string]struct{}{
	"api.qishui.com":       {},
	"bff-pc.qishui.com":    {},
	"beta-luna.douyin.com": {},
	"music.douyin.com":     {},
	"sso.douyin.com":       {},
	"auth.zijieapi.com":    {},
}

func isAllowedSignerTargetURL(rawURL string, allowLoopback bool) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil {
		return false
	}
	if u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if allowLoopback && (u.Scheme == "http" || u.Scheme == "https") && (host == "127.0.0.1" || host == "localhost") {
		return true
	}
	if u.Scheme != "https" {
		return false
	}
	if _, ok := signerAllowedHosts[host]; ok {
		return true
	}
	return strings.HasSuffix(host, ".qishui.com") ||
		strings.HasSuffix(host, ".douyin.com") ||
		strings.HasSuffix(host, ".zijieapi.com") ||
		strings.HasSuffix(host, ".bytedance.com")
}

func parseEnvDurationMs(key string, fallback, minVal time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || ms <= 0 {
		return fallback
	}
	d := time.Duration(ms) * time.Millisecond
	if d < minVal {
		return minVal
	}
	return d
}

func parseEnvInt(key string, fallback, minVal int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	if v < minVal {
		return minVal
	}
	return v
}

func isExecutableFile(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return st.Mode()&0o111 != 0
}

// discoverChromiumBinary locates a local headless Chromium/Chrome/Edge executable.
// Priority: explicit env vars -> dedicated server headless-shell paths -> legacy Playwright dir -> system browser.
func discoverChromiumBinary() string {
	for _, envKey := range []string{"QISHUI_CHROMIUM_PATH", "CHROMIUM_PATH"} {
		if cand := strings.TrimSpace(os.Getenv(envKey)); isExecutableFile(cand) {
			return cand
		}
	}

	var fixed []string
	var globs []string
	switch runtime.GOOS {
	case "windows":
		pf := os.Getenv("ProgramFiles")
		pf86 := os.Getenv("ProgramFiles(x86)")
		localApp := os.Getenv("LocalAppData")
		for _, base := range []string{pf, pf86, localApp} {
			if base == "" {
				continue
			}
			fixed = append(fixed,
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(base, "Chromium", "Application", "chrome.exe"),
			)
		}
	case "darwin":
		fixed = append(fixed,
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		)
	default:
		fixed = append(fixed,
			"/opt/xiaoqi-chromium/chrome-headless-shell-linux64/chrome-headless-shell",
			"/opt/xiaoqi-chromium/chrome-headless-shell",
			"/opt/xiaoqi-chromium/chrome-linux64/chrome",
			"/opt/xiaoqi-chromium/chrome",
			"/www/wwwroot/qq.suxinwl.com/runtime/chromium/chrome-headless-shell-linux64/chrome-headless-shell",
			"/www/wwwroot/qq.suxinwl.com/runtime/chromium/chrome-headless-shell",
		)
		globs = append(globs,
			"/opt/xiaoqi-chromium/*/chrome-headless-shell",
			"/opt/xiaoqi-chromium/*/*/chrome-headless-shell",
			"/opt/qishui-signer/browsers/chromium_headless_shell-*/chrome-headless-shell-*/chrome-headless-shell",
			"/opt/qishui-signer/browsers/chromium-*/chrome-*/chrome",
		)
	}

	for _, cand := range fixed {
		if isExecutableFile(cand) {
			return cand
		}
	}
	for _, pattern := range globs {
		matches, err := filepath.Glob(pattern)
		if err != nil || len(matches) == 0 {
			continue
		}
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		for _, m := range matches {
			if isExecutableFile(m) {
				return m
			}
		}
	}

	pathNames := []string{"chrome-headless-shell", "chromium", "chromium-browser", "google-chrome", "google-chrome-stable"}
	if runtime.GOOS == "windows" {
		pathNames = []string{"chrome-headless-shell.exe", "chrome.exe", "msedge.exe", "chromium.exe"}
	}
	for _, name := range pathNames {
		if found, err := exec.LookPath(name); err == nil && isExecutableFile(found) {
			return found
		}
	}
	return ""
}

// =============================================================================
// Minimal CDP JSON-RPC client over golang.org/x/net/websocket (zero extra deps)
// =============================================================================

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *cdpError) Error() string {
	return fmt.Sprintf("cdp error %d: %s", e.Code, e.Message)
}

type cdpReply struct {
	Result json.RawMessage
	Err    error
}

type cdpEvent struct {
	SessionID string          `json:"sessionId,omitempty"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params,omitempty"`
}

type cdpConn struct {
	ws      *websocket.Conn
	nextID  atomic.Int64
	writeMu sync.Mutex

	mu           sync.Mutex
	pending      map[int64]chan cdpReply
	closed       bool
	closeErr     error
	onEvent      func(cdpEvent)
	onDisconnect func()
	doneCh       chan struct{}
}

func dialCDP(ctx context.Context, wsURL string, onEvent func(cdpEvent), onDisconnect func()) (*cdpConn, error) {
	cfg, err := websocket.NewConfig(wsURL, "http://127.0.0.1")
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", cfg.Location.Host)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	}
	ws, err := websocket.NewClient(cfg, rawConn)
	if err != nil {
		_ = rawConn.Close()
		return nil, err
	}
	_ = rawConn.SetDeadline(time.Time{})
	ws.MaxPayloadBytes = 16 << 20

	c := &cdpConn{
		ws:           ws,
		pending:      map[int64]chan cdpReply{},
		onEvent:      onEvent,
		onDisconnect: onDisconnect,
		doneCh:       make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *cdpConn) readLoop() {
	defer close(c.doneCh)
	var readErr error
	for {
		var raw string
		if err := websocket.Message.Receive(c.ws, &raw); err != nil {
			readErr = err
			break
		}
		var frame struct {
			ID        int64           `json:"id,omitempty"`
			SessionID string          `json:"sessionId,omitempty"`
			Method    string          `json:"method,omitempty"`
			Params    json.RawMessage `json:"params,omitempty"`
			Result    json.RawMessage `json:"result,omitempty"`
			Error     *cdpError       `json:"error,omitempty"`
		}
		if err := json.Unmarshal([]byte(raw), &frame); err != nil {
			continue
		}
		if frame.ID > 0 {
			c.mu.Lock()
			ch := c.pending[frame.ID]
			delete(c.pending, frame.ID)
			c.mu.Unlock()
			if ch != nil {
				var rep cdpReply
				if frame.Error != nil {
					rep.Err = frame.Error
				} else {
					rep.Result = frame.Result
				}
				ch <- rep
			}
			continue
		}
		if frame.Method != "" && c.onEvent != nil {
			c.onEvent(cdpEvent{
				SessionID: frame.SessionID,
				Method:    frame.Method,
				Params:    frame.Params,
			})
		}
	}

	if readErr == nil {
		readErr = io.EOF
	}
	c.mu.Lock()
	wasClosed := c.closed
	c.closed = true
	c.closeErr = readErr
	pending := c.pending
	c.pending = map[int64]chan cdpReply{}
	c.mu.Unlock()

	for _, ch := range pending {
		ch <- cdpReply{Err: readErr}
	}
	if !wasClosed && c.onDisconnect != nil {
		c.onDisconnect()
	}
}

func (c *cdpConn) Call(ctx context.Context, sessionID, method string, params any, out any) error {
	id := c.nextID.Add(1)
	ch := make(chan cdpReply, 1)

	c.mu.Lock()
	if c.closed {
		err := c.closeErr
		c.mu.Unlock()
		if err == nil {
			err = errors.New("cdp connection closed")
		}
		return err
	}
	c.pending[id] = ch
	c.mu.Unlock()

	reqObj := map[string]any{
		"id":     id,
		"method": method,
	}
	if sessionID != "" {
		reqObj["sessionId"] = sessionID
	}
	if params != nil {
		reqObj["params"] = params
	}
	encoded, err := json.Marshal(reqObj)
	if err != nil {
		c.removePending(id)
		return err
	}

	c.writeMu.Lock()
	sendErr := websocket.Message.Send(c.ws, string(encoded))
	c.writeMu.Unlock()
	if sendErr != nil {
		c.removePending(id)
		return sendErr
	}

	select {
	case rep := <-ch:
		if rep.Err != nil {
			return rep.Err
		}
		if out != nil && len(rep.Result) > 0 {
			if err := json.Unmarshal(rep.Result, out); err != nil {
				return fmt.Errorf("decode cdp %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.removePending(id)
		return ctx.Err()
	}
}

func (c *cdpConn) removePending(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *cdpConn) IsClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *cdpConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return c.ws.Close()
}

// =============================================================================
// Embedded on-demand Chromium CDP signer (replaces Node.js qishui-signer)
// =============================================================================

type embeddedSignerSession struct {
	key              string
	createdAt        time.Time
	lastUsed         time.Time
	ready            chan struct{}
	initErr          error
	browserContextID string
	targetID         string
	cdpSessionID     string
	reqMu            sync.Mutex
}

type embeddedBrowserInstance struct {
	cmd        *exec.Cmd
	conn       *cdpConn
	userData   string
	hostSrv    *http.Server
	hostBase   string
	waitDone   chan struct{}
	stopGC     chan struct{}
	stopGCOnce sync.Once
}

type embeddedSigner struct {
	httpClient *http.Client
	cacheDir   string

	sessionIdleTTL time.Duration
	browserIdleTTL time.Duration
	maxSessions    int

	// Test hooks (nil in production).
	findBinaryFn  func() string
	launchBrowser func(ctx context.Context, hostBase string, onEvent func(cdpEvent), onDisconnect func()) (*embeddedBrowserInstance, error)
	allowLoopback bool

	assetMu   sync.Mutex
	sdkGlueJS []byte
	bdmsJS    []byte

	mu            sync.Mutex
	browser       *embeddedBrowserInstance
	launching     chan struct{}
	launchErr     error
	sessions      map[string]*embeddedSignerSession
	lastActivity  time.Time
	closedForever bool
}

func newEmbeddedSigner() *embeddedSigner {
	cacheDir := strings.TrimSpace(os.Getenv("QISHUI_SIGNER_CACHE_DIR"))
	if cacheDir == "" {
		cacheDir = filepath.Join(os.TempDir(), "xiaoqi-qishui-signer-cache")
	}
	return &embeddedSigner{
		httpClient:     &http.Client{Timeout: 20 * time.Second},
		cacheDir:       cacheDir,
		sessionIdleTTL: parseEnvDurationMs("QISHUI_SIGNER_SESSION_IDLE_MS", defaultSignerSessionIdle, time.Minute),
		browserIdleTTL: parseEnvDurationMs("QISHUI_SIGNER_BROWSER_IDLE_MS", defaultSignerBrowserIdle, time.Minute),
		maxSessions:    parseEnvInt("QISHUI_SIGNER_MAX_SESSIONS", defaultSignerMaxSessions, 2),
		sessions:       map[string]*embeddedSignerSession{},
	}
}

func (s *embeddedSigner) binaryPath() string {
	if s.findBinaryFn != nil {
		return s.findBinaryFn()
	}
	return discoverChromiumBinary()
}

func (s *embeddedSigner) Available() bool {
	if s.launchBrowser != nil {
		return true
	}
	return s.binaryPath() != ""
}

func (s *embeddedSigner) ensureAsset(ctx context.Context, filename, upstreamURL string) ([]byte, error) {
	if s.cacheDir != "" {
		localPath := filepath.Join(s.cacheDir, filename)
		if data, err := os.ReadFile(localPath); err == nil && len(data) > 10000 {
			return data, nil
		}
	}
	// Reuse existing /opt/qishui-signer/.cache if present on upgrade.
	if legacy, err := os.ReadFile(filepath.Join("/opt/qishui-signer/.cache", filename)); err == nil && len(legacy) > 10000 {
		if s.cacheDir != "" && os.MkdirAll(s.cacheDir, 0o755) == nil {
			_ = os.WriteFile(filepath.Join(s.cacheDir, filename), legacy, 0o644)
		}
		return legacy, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", signerDesktopUA)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s failed: %w", filename, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s failed: HTTP %d", filename, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if len(data) < 1024 {
		return nil, fmt.Errorf("fetch %s returned unexpectedly small payload (%d bytes)", filename, len(data))
	}
	if s.cacheDir != "" && os.MkdirAll(s.cacheDir, 0o755) == nil {
		_ = os.WriteFile(filepath.Join(s.cacheDir, filename), data, 0o644)
	}
	return data, nil
}

func (s *embeddedSigner) getAssets(ctx context.Context) (sdkGlue, bdms []byte, err error) {
	s.assetMu.Lock()
	defer s.assetMu.Unlock()
	if len(s.sdkGlueJS) == 0 {
		s.sdkGlueJS, err = s.ensureAsset(ctx, "sdk-glue.js", sdkGlueAssetURL)
		if err != nil {
			return nil, nil, err
		}
	}
	if len(s.bdmsJS) == 0 {
		s.bdmsJS, err = s.ensureAsset(ctx, "bdms.js", bdmsAssetURL)
		if err != nil {
			return nil, nil, err
		}
	}
	return s.sdkGlueJS, s.bdmsJS, nil
}

func (s *embeddedSigner) startLoopbackHost() (*http.Server, string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", fmt.Errorf("start embedded signer host listener: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/security_host.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(embeddedSecurityHostHTML)
	})
	mux.HandleFunc("/assets/sdk-glue.js", func(w http.ResponseWriter, r *http.Request) {
		sdk, _, aErr := s.getAssets(r.Context())
		if aErr != nil {
			http.Error(w, aErr.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(sdk)
	})
	mux.HandleFunc("/assets/bdms.js", func(w http.ResponseWriter, r *http.Request) {
		_, bdms, aErr := s.getAssets(r.Context())
		if aErr != nil {
			http.Error(w, aErr.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(bdms)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()
	return srv, "http://" + ln.Addr().String(), nil
}

func (s *embeddedSigner) handleCDPEvent(ev cdpEvent) {
	if ev.Method != "Fetch.requestPaused" || ev.SessionID == "" {
		return
	}
	var params struct {
		RequestID string `json:"requestId"`
		Request   struct {
			URL string `json:"url"`
		} `json:"request"`
	}
	if err := json.Unmarshal(ev.Params, &params); err != nil || params.RequestID == "" {
		return
	}
	s.mu.Lock()
	b := s.browser
	s.mu.Unlock()
	if b == nil || b.conn == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if bdmsAssetPathRe.MatchString(params.Request.URL) {
			_, bdms, err := s.getAssets(ctx)
			if err == nil && len(bdms) > 0 {
				_ = b.conn.Call(ctx, ev.SessionID, "Fetch.fulfillRequest", map[string]any{
					"requestId":    params.RequestID,
					"responseCode": 200,
					"responseHeaders": []map[string]string{
						{"name": "Content-Type", "value": "text/javascript; charset=utf-8"},
						{"name": "Access-Control-Allow-Origin", "value": "*"},
					},
					"body": base64.StdEncoding.EncodeToString(bdms),
				}, nil)
				return
			}
		}
		_ = b.conn.Call(ctx, ev.SessionID, "Fetch.continueRequest", map[string]any{
			"requestId": params.RequestID,
		}, nil)
	}()
}

func (s *embeddedSigner) launchRealBrowser(ctx context.Context, hostBase string, onEvent func(cdpEvent), onDisconnect func()) (*embeddedBrowserInstance, error) {
	bin := s.binaryPath()
	if bin == "" {
		return nil, errors.New("未找到可用的无头 Chromium/Chrome 二进制")
	}
	userData, err := os.MkdirTemp("", "xiaoqi-qishui-cdp-*")
	if err != nil {
		return nil, err
	}

	baseName := strings.ToLower(filepath.Base(bin))
	headlessArg := "--headless=new"
	if strings.Contains(baseName, "headless-shell") || strings.Contains(baseName, "headless_shell") {
		headlessArg = "--headless"
	}

	args := []string{
		headlessArg,
		"--remote-debugging-port=0",
		"--remote-allow-origins=http://127.0.0.1",
		"--user-data-dir=" + userData,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-gpu",
		"--disable-extensions",
		"--disable-background-networking",
		"--disable-sync",
		"--disable-default-apps",
		"--renderer-process-limit=1",
		"--disable-web-security",
		"--disable-features=IsolateOrigins,site-per-process,BlockThirdPartyCookies,ThirdPartyStoragePartitioning",
		"--user-agent=" + signerDesktopUA,
	}
	if runtime.GOOS != "windows" {
		args = append(args, "--no-sandbox", "--disable-setuid-sandbox", "--disable-dev-shm-usage")
	}
	args = append(args, "about:blank")

	cmd := exec.Command(bin, args...)
	configureChromiumCmd(cmd)
	cmd.Stdout = io.Discard
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = os.RemoveAll(userData)
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(userData)
		return nil, fmt.Errorf("启动内置无头浏览器失败(%s): %w", bin, err)
	}

	waitDone := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(waitDone)
	}()

	wsCh := make(chan string, 1)
	var errLinesMu sync.Mutex
	var errTail []string
	go func() {
		scanner := bufio.NewScanner(stderrPipe)
		scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
		sent := false
		for scanner.Scan() {
			line := scanner.Text()
			if !sent {
				if m := devToolsListenRe.FindStringSubmatch(line); len(m) == 2 {
					sent = true
					wsCh <- m[1]
					continue
				}
				errLinesMu.Lock()
				if len(errTail) < 8 {
					errTail = append(errTail, line)
				}
				errLinesMu.Unlock()
			}
		}
		if !sent {
			close(wsCh)
		}
	}()

	startupTimeout := time.NewTimer(15 * time.Second)
	defer startupTimeout.Stop()

	var wsURL string
	select {
	case u, ok := <-wsCh:
		if !ok || u == "" {
			_ = cmd.Process.Kill()
			<-waitDone
			_ = os.RemoveAll(userData)
			errLinesMu.Lock()
			tail := strings.Join(errTail, " | ")
			errLinesMu.Unlock()
			return nil, fmt.Errorf("内置无头浏览器提前退出，未输出 CDP 地址: %s", tail)
		}
		wsURL = u
	case <-startupTimeout.C:
		_ = cmd.Process.Kill()
		<-waitDone
		_ = os.RemoveAll(userData)
		return nil, errors.New("等待内置无头浏览器 CDP 就绪超时")
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-waitDone
		_ = os.RemoveAll(userData)
		return nil, ctx.Err()
	}

	conn, err := dialCDP(ctx, wsURL, onEvent, onDisconnect)
	if err != nil {
		_ = cmd.Process.Kill()
		<-waitDone
		_ = os.RemoveAll(userData)
		return nil, fmt.Errorf("连接内置无头浏览器 CDP 失败: %w", err)
	}

	log.Printf("[qishui-signer] embedded CDP browser started (%s)", filepath.Base(bin))
	return &embeddedBrowserInstance{
		cmd:      cmd,
		conn:     conn,
		userData: userData,
		hostBase: hostBase,
		waitDone: waitDone,
		stopGC:   make(chan struct{}),
	}, nil
}

func (s *embeddedSigner) ensureBrowser(ctx context.Context) (*embeddedBrowserInstance, error) {
	for {
		s.mu.Lock()
		if s.closedForever {
			s.mu.Unlock()
			return nil, errors.New("embedded signer closed")
		}
		s.lastActivity = time.Now()
		if s.browser != nil && s.browser.conn != nil && !s.browser.conn.IsClosed() {
			b := s.browser
			s.mu.Unlock()
			return b, nil
		}
		if s.launching != nil {
			waitCh := s.launching
			s.mu.Unlock()
			select {
			case <-waitCh:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		launchCh := make(chan struct{})
		s.launching = launchCh
		s.launchErr = nil
		s.mu.Unlock()

		hostSrv, hostBase, hostErr := s.startLoopbackHost()
		var inst *embeddedBrowserInstance
		var err error
		if hostErr != nil {
			err = hostErr
		} else {
			var onDisconnect func()
			onDisconnect = func() {
				s.onBrowserDisconnected(inst)
			}
			if s.launchBrowser != nil {
				inst, err = s.launchBrowser(ctx, hostBase, s.handleCDPEvent, onDisconnect)
			} else {
				inst, err = s.launchRealBrowser(ctx, hostBase, s.handleCDPEvent, onDisconnect)
			}
			if err != nil {
				_ = hostSrv.Close()
			} else {
				inst.hostSrv = hostSrv
				if inst.hostBase == "" {
					inst.hostBase = hostBase
				}
				if inst.stopGC == nil {
					inst.stopGC = make(chan struct{})
				}
			}
		}

		s.mu.Lock()
		if err == nil && !s.closedForever && inst != nil && inst.conn != nil && !inst.conn.IsClosed() {
			s.browser = inst
			s.lastActivity = time.Now()
			go s.gcLoop(inst)
		} else {
			if err == nil && inst != nil && (inst.conn == nil || inst.conn.IsClosed()) {
				err = errors.New("embedded CDP browser disconnected immediately after launch")
			}
			s.launchErr = err
			if inst != nil {
				go s.shutdownBrowserInstance(inst)
			}
		}
		s.launching = nil
		close(launchCh)
		s.mu.Unlock()

		if err != nil {
			return nil, err
		}
		return inst, nil
	}
}

func (s *embeddedSigner) onBrowserDisconnected(inst *embeddedBrowserInstance) {
	s.mu.Lock()
	if s.browser != inst || inst == nil {
		s.mu.Unlock()
		return
	}
	s.browser = nil
	s.sessions = map[string]*embeddedSignerSession{}
	s.mu.Unlock()

	s.shutdownBrowserInstance(inst)
}

func (s *embeddedSigner) shutdownBrowserInstance(inst *embeddedBrowserInstance) {
	if inst == nil {
		return
	}
	inst.stopGCOnce.Do(func() {
		if inst.stopGC != nil {
			close(inst.stopGC)
		}
	})
	if inst.conn != nil {
		if !inst.conn.IsClosed() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = inst.conn.Call(ctx, "", "Browser.close", nil, nil)
			cancel()
		}
		_ = inst.conn.Close()
	}
	if inst.cmd != nil && inst.cmd.Process != nil {
		if inst.waitDone != nil {
			select {
			case <-inst.waitDone:
			case <-time.After(3 * time.Second):
				_ = inst.cmd.Process.Kill()
				<-inst.waitDone
			}
		} else {
			_ = inst.cmd.Process.Kill()
		}
	}
	if inst.hostSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = inst.hostSrv.Shutdown(ctx)
		cancel()
	}
	if inst.userData != "" {
		_ = os.RemoveAll(inst.userData)
	}
	log.Printf("[qishui-signer] embedded CDP browser stopped (idle/cleanup)")
}

func (s *embeddedSigner) gcLoop(inst *embeddedBrowserInstance) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-inst.stopGC:
			return
		case <-ticker.C:
			now := time.Now()
			var expiredKeys []string
			var closeBrowser *embeddedBrowserInstance

			s.mu.Lock()
			if s.browser != inst {
				s.mu.Unlock()
				return
			}
			for key, sess := range s.sessions {
				ref := sess.lastUsed
				if ref.IsZero() {
					ref = sess.createdAt
				}
				if now.Sub(ref) >= s.sessionIdleTTL {
					expiredKeys = append(expiredKeys, key)
				}
			}
			s.mu.Unlock()

			for _, key := range expiredKeys {
				s.CloseSession(key)
			}

			s.mu.Lock()
			if s.browser == inst && len(s.sessions) == 0 && now.Sub(s.lastActivity) >= s.browserIdleTTL {
				closeBrowser = inst
				s.browser = nil
			}
			s.mu.Unlock()

			if closeBrowser != nil {
				s.shutdownBrowserInstance(closeBrowser)
				return
			}
		}
	}
}

func (s *embeddedSigner) getSession(ctx context.Context, rawKey string) (*embeddedBrowserInstance, *embeddedSignerSession, error) {
	key := strings.TrimSpace(rawKey)
	if key == "" {
		key = "default"
	}
	if len(key) > 96 {
		key = key[:96]
	}

	if _, _, err := s.getAssets(ctx); err != nil {
		return nil, nil, err
	}
	browser, err := s.ensureBrowser(ctx)
	if err != nil {
		return nil, nil, err
	}

	now := time.Now()
	var evictKey string

	s.mu.Lock()
	s.lastActivity = now
	if existing, ok := s.sessions[key]; ok {
		existing.lastUsed = now
		s.mu.Unlock()
		select {
		case <-existing.ready:
			if existing.initErr != nil {
				return nil, nil, existing.initErr
			}
			return browser, existing, nil
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}

	if len(s.sessions) >= s.maxSessions {
		var oldestKey string
		var oldestTS time.Time
		for k, v := range s.sessions {
			if oldestKey == "" || v.lastUsed.Before(oldestTS) {
				oldestKey = k
				oldestTS = v.lastUsed
			}
		}
		if oldestKey != "" && now.Sub(oldestTS) >= signerEvictMinIdle {
			evictKey = oldestKey
		} else {
			s.mu.Unlock()
			return nil, nil, fmt.Errorf("too many concurrent qishui-signer sessions (limit=%d)", s.maxSessions)
		}
	}

	sess := &embeddedSignerSession{
		key:       key,
		createdAt: now,
		lastUsed:  now,
		ready:     make(chan struct{}),
	}
	s.sessions[key] = sess
	s.mu.Unlock()

	if evictKey != "" {
		s.CloseSession(evictKey)
	}

	initErr := s.initSession(ctx, browser, sess)
	sess.initErr = initErr
	close(sess.ready)
	if initErr != nil {
		s.mu.Lock()
		if s.sessions[key] == sess {
			delete(s.sessions, key)
		}
		s.mu.Unlock()
		if sess.browserContextID != "" && browser.conn != nil && !browser.conn.IsClosed() {
			dCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = browser.conn.Call(dCtx, "", "Target.disposeBrowserContext", map[string]any{
				"browserContextId": sess.browserContextID,
			}, nil)
			cancel()
		}
		return nil, nil, initErr
	}
	return browser, sess, nil
}

func (s *embeddedSigner) initSession(ctx context.Context, browser *embeddedBrowserInstance, sess *embeddedSignerSession) error {
	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var ctxRes struct {
		BrowserContextID string `json:"browserContextId"`
	}
	if err := browser.conn.Call(initCtx, "", "Target.createBrowserContext", map[string]any{
		"disposeOnDetach": false,
	}, &ctxRes); err != nil {
		return fmt.Errorf("cdp createBrowserContext: %w", err)
	}
	sess.browserContextID = ctxRes.BrowserContextID

	var targetRes struct {
		TargetID string `json:"targetId"`
	}
	if err := browser.conn.Call(initCtx, "", "Target.createTarget", map[string]any{
		"url":              "about:blank",
		"browserContextId": sess.browserContextID,
	}, &targetRes); err != nil {
		return fmt.Errorf("cdp createTarget: %w", err)
	}
	sess.targetID = targetRes.TargetID

	var attachRes struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.conn.Call(initCtx, "", "Target.attachToTarget", map[string]any{
		"targetId": sess.targetID,
		"flatten":  true,
	}, &attachRes); err != nil {
		return fmt.Errorf("cdp attachToTarget: %w", err)
	}
	sess.cdpSessionID = attachRes.SessionID

	_ = browser.conn.Call(initCtx, sess.cdpSessionID, "Network.enable", nil, nil)
	_ = browser.conn.Call(initCtx, sess.cdpSessionID, "Emulation.setUserAgentOverride", map[string]any{
		"userAgent": signerDesktopUA,
	}, nil)
	_ = browser.conn.Call(initCtx, sess.cdpSessionID, "Fetch.enable", map[string]any{
		"patterns": []map[string]any{
			{"urlPattern": "*bdms.js*"},
		},
	}, nil)

	if err := browser.conn.Call(initCtx, sess.cdpSessionID, "Page.navigate", map[string]any{
		"url": browser.hostBase + "/security_host.html",
	}, nil); err != nil {
		return fmt.Errorf("cdp navigate security_host: %w", err)
	}

	waitExpr := `(function(){
		return new Promise(function(resolve, reject){
			var deadline = Date.now() + 20000;
			function tick(){
				if (window.bdms && typeof window.suxinXHR === 'function') { resolve(true); return; }
				if (Date.now() > deadline) { reject(new Error('bdms init timeout')); return; }
				setTimeout(tick, 50);
			}
			tick();
		});
	})()`
	var waitOut cdpEvalResult
	if err := browser.conn.Call(initCtx, sess.cdpSessionID, "Runtime.evaluate", map[string]any{
		"expression":    waitExpr,
		"awaitPromise":  true,
		"returnByValue": true,
	}, &waitOut); err != nil {
		return fmt.Errorf("cdp wait bdms: %w", err)
	}
	if waitOut.ExceptionDetails != nil {
		return fmt.Errorf("bdms init exception: %s", waitOut.ExceptionDetails.describe())
	}

	// Disable Fetch interception once bdms.js has loaded so subsequent XHR traffic runs natively.
	_ = browser.conn.Call(initCtx, sess.cdpSessionID, "Fetch.disable", nil, nil)
	return nil
}

type cdpExceptionDetails struct {
	Text      string `json:"text"`
	Exception *struct {
		Description string `json:"description"`
		Value       any    `json:"value"`
	} `json:"exception"`
}

func (e *cdpExceptionDetails) describe() string {
	if e == nil {
		return ""
	}
	if e.Exception != nil && strings.TrimSpace(e.Exception.Description) != "" {
		return strings.TrimSpace(e.Exception.Description)
	}
	if e.Exception != nil && e.Exception.Value != nil {
		return fmt.Sprint(e.Exception.Value)
	}
	return strings.TrimSpace(e.Text)
}

type cdpEvalResult struct {
	Result struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	} `json:"result"`
	ExceptionDetails *cdpExceptionDetails `json:"exceptionDetails"`
}

func (s *embeddedSigner) DoRequest(
	ctx context.Context,
	sessionKey, method, targetURL string,
	headers map[string]string,
	cookies []signerCookieItem,
	body, msToken string,
	requireABogus bool,
) (signerResponse, error) {
	targetURL = strings.TrimSpace(targetURL)
	if !isAllowedSignerTargetURL(targetURL, s.allowLoopback) {
		return signerResponse{}, errors.New("disallowed target url")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()

	browser, sess, err := s.getSession(reqCtx, sessionKey)
	if err != nil {
		return signerResponse{}, err
	}

	sess.reqMu.Lock()
	defer sess.reqMu.Unlock()

	s.mu.Lock()
	now := time.Now()
	sess.lastUsed = now
	s.lastActivity = now
	s.mu.Unlock()

	if len(cookies) > 0 {
		cdpCookies := make([]map[string]any, 0, len(cookies))
		for _, ck := range cookies {
			name := strings.TrimSpace(ck.Name)
			val := strings.TrimSpace(ck.Value)
			if name == "" || val == "" {
				continue
			}
			dom := strings.TrimSpace(ck.Domain)
			if dom == "" {
				dom = ".qishui.com"
			}
			cdpCookies = append(cdpCookies, map[string]any{
				"name":   name,
				"value":  val,
				"domain": dom,
				"path":   "/",
				"secure": true,
			})
		}
		if len(cdpCookies) > 0 {
			if err := browser.conn.Call(reqCtx, "", "Storage.setCookies", map[string]any{
				"browserContextId": sess.browserContextID,
				"cookies":          cdpCookies,
			}, nil); err != nil {
				_ = browser.conn.Call(reqCtx, sess.cdpSessionID, "Network.setCookies", map[string]any{
					"cookies": cdpCookies,
				}, nil)
			}
		}
	}

	if strings.TrimSpace(msToken) != "" {
		tokJSON, _ := json.Marshal(msToken)
		expr := fmt.Sprintf(`(function(t){ try{ localStorage.setItem('xmst', t); localStorage.setItem('xmsty', t); }catch(e){} })(%s)`, string(tokJSON))
		_ = browser.conn.Call(reqCtx, sess.cdpSessionID, "Runtime.evaluate", map[string]any{
			"expression": expr,
		}, nil)
	}

	reqMethod := strings.ToUpper(strings.TrimSpace(method))
	if reqMethod == "" {
		reqMethod = http.MethodGet
	}
	spec := map[string]any{
		"method":  reqMethod,
		"url":     targetURL,
		"headers": headers,
		"timeout": 25000,
	}
	if body != "" {
		spec["body"] = body
	} else {
		spec["body"] = nil
	}
	specJSON, err := json.Marshal(spec)
	if err != nil {
		return signerResponse{}, err
	}

	var evalOut cdpEvalResult
	if err := browser.conn.Call(reqCtx, sess.cdpSessionID, "Runtime.evaluate", map[string]any{
		"expression":    fmt.Sprintf("window.suxinXHR(%s)", string(specJSON)),
		"awaitPromise":  true,
		"returnByValue": true,
	}, &evalOut); err != nil {
		return signerResponse{}, fmt.Errorf("cdp evaluate suxinXHR: %w", err)
	}
	if evalOut.ExceptionDetails != nil {
		return signerResponse{}, fmt.Errorf("suxinXHR failed: %s", evalOut.ExceptionDetails.describe())
	}

	var xhrRes struct {
		Status      int    `json:"status"`
		Body        string `json:"body"`
		ResponseURL string `json:"responseURL"`
		Headers     string `json:"headers"`
	}
	if err := json.Unmarshal(evalOut.Result.Value, &xhrRes); err != nil {
		return signerResponse{}, fmt.Errorf("decode suxinXHR result: %w", err)
	}

	signedURL := strings.TrimSpace(xhrRes.ResponseURL)
	if signedURL == "" {
		signedURL = targetURL
	}
	aBogusLen := 0
	if parsed, pErr := url.Parse(signedURL); pErr == nil {
		aBogusLen = len(parsed.Query().Get("a_bogus"))
	}
	if requireABogus && aBogusLen < 20 {
		return signerResponse{
			Status:    xhrRes.Status,
			ABogusLen: aBogusLen,
		}, fmt.Errorf("bdms a_bogus signature missing (len=%d)", aBogusLen)
	}

	ckMap := map[string]string{}
	var cookieOut struct {
		Cookies []struct {
			Name   string `json:"name"`
			Value  string `json:"value"`
			Domain string `json:"domain"`
		} `json:"cookies"`
	}
	if err := browser.conn.Call(reqCtx, "", "Storage.getCookies", map[string]any{
		"browserContextId": sess.browserContextID,
	}, &cookieOut); err != nil {
		_ = browser.conn.Call(reqCtx, sess.cdpSessionID, "Network.getAllCookies", nil, &cookieOut)
	}
	for _, item := range cookieOut.Cookies {
		k := strings.TrimSpace(item.Name)
		v := strings.TrimSpace(item.Value)
		if k != "" && v != "" {
			ckMap[k] = v
		}
	}

	return signerResponse{
		Status:      xhrRes.Status,
		Body:        []byte(xhrRes.Body),
		Headers:     xhrRes.Headers,
		ResponseURL: signedURL,
		ABogusLen:   aBogusLen,
		Cookies:     ckMap,
	}, nil
}

func (s *embeddedSigner) CloseSession(rawKey string) bool {
	key := strings.TrimSpace(rawKey)
	if key == "" {
		key = "default"
	}
	if len(key) > 96 {
		key = key[:96]
	}

	s.mu.Lock()
	sess, ok := s.sessions[key]
	if ok {
		delete(s.sessions, key)
	}
	browser := s.browser
	s.mu.Unlock()

	if !ok || sess == nil {
		return false
	}
	<-sess.ready
	if sess.browserContextID != "" && browser != nil && browser.conn != nil && !browser.conn.IsClosed() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = browser.conn.Call(ctx, "", "Target.disposeBrowserContext", map[string]any{
			"browserContextId": sess.browserContextID,
		}, nil)
		cancel()
	}
	return true
}

func (s *embeddedSigner) Close() {
	s.mu.Lock()
	s.closedForever = true
	b := s.browser
	s.browser = nil
	s.sessions = map[string]*embeddedSignerSession{}
	s.mu.Unlock()

	if b != nil {
		s.shutdownBrowserInstance(b)
	}
}
