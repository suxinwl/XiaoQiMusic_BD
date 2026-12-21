package lxsandbox

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/domain"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
)

const (
	maxInitDuration       = 3 * time.Second
	maxResolveDuration    = 5 * time.Second
	maxCPUDuration        = 3 * time.Second
	maxOutboundPerResolve = 4
	maxResponseBytes      = 2 << 20
)

// ScriptInstance hosts one audited LX Music v2.0.0 JS script inside a pure-Go goja VM
// with ZERO Node.js/OS/filesystem primitives, single-threaded event loop, CPU interrupt timeout,
// and mandatory SSRF + per-script AllowedDomains enforcement on lx.request.
type ScriptInstance struct {
	meta           store.LXScript
	code           string
	pool           *media.TransportPool
	allowedDomains []string

	mu               sync.Mutex // Serializes calls per VM instance
	vm               *goja.Runtime
	requestHandler   goja.Callable
	supportedSources map[string][]string // normalized source -> qualities
	activeReqBudget  atomic.Int32        // reset to maxOutboundPerResolve on every ResolveURL
	tasks            chan func()
	closed           chan struct{}
	closeOnce        sync.Once
}

// CompileAndLoad validates the script via static AuditScript, boots a fresh zero-Node goja VM,
// runs initialization up to 3s until lx.send("inited", ...), and returns a ready ScriptInstance.
func CompileAndLoad(sc store.LXScript, code string, pool *media.TransportPool) (*ScriptInstance, error) {
	audit := AuditScript(code)
	if !audit.Passed {
		return nil, fmt.Errorf("script blocked by security audit (%d violations)", audit.BlockedReasonCount)
	}

	inst := &ScriptInstance{
		meta:             sc,
		code:             code,
		pool:             pool,
		allowedDomains:   append([]string(nil), sc.AllowedDomains...),
		supportedSources: map[string][]string{},
		tasks:            make(chan func(), 128),
		closed:           make(chan struct{}),
	}

	if err := inst.initVM(); err != nil {
		inst.Close()
		return nil, err
	}
	return inst, nil
}

// Close shuts down the script's event-loop goroutine.
func (s *ScriptInstance) Close() {
	s.closeOnce.Do(func() {
		close(s.closed)
	})
}

func (s *ScriptInstance) Name() string { return "lxscript:" + s.meta.Name }
func (s *ScriptInstance) Tier() string { return "lx_sandbox" }

func (s *ScriptInstance) SupportedSources() []string {
	out := make([]string, 0, len(s.supportedSources))
	for k := range s.supportedSources {
		out = append(out, k)
	}
	return out
}

func (s *ScriptInstance) SupportsSource(source string) bool {
	norm := domain.NormalizeSource(source)
	for _, dis := range s.meta.DisabledPlatforms {
		if domain.NormalizeSource(dis) == norm {
			return false
		}
	}
	_, ok := s.supportedSources[norm]
	return ok
}

func (s *ScriptInstance) initVM() error {
	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	s.vm = vm

	// Start single-threaded event loop goroutine owning all VM calls.
	initedCh := make(chan error, 1)
	var initedOnce sync.Once
	finishInit := func(err error) {
		initedOnce.Do(func() { initedCh <- err })
	}

	s.activeReqBudget.Store(maxOutboundPerResolve)

	go s.eventLoop()

	setupErrCh := make(chan error, 1)
	s.post(func() {
		defer func() {
			if r := recover(); r != nil {
				setupErrCh <- fmt.Errorf("sandbox panic during init: %v", r)
			}
		}()

		// Bind minimal safe globals (NO require, NO process.binding, NO fs, NO child_process).
		_ = vm.Set("console", map[string]any{
			"log":   func(...any) {},
			"info":  func(...any) {},
			"warn":  func(...any) {},
			"debug": func(...any) {},
			"error": func(...any) {},
		})
		_ = vm.Set("atob", func(in string) string {
			b, err := base64.StdEncoding.DecodeString(in)
			if err != nil {
				return ""
			}
			return string(b)
		})
		_ = vm.Set("btoa", func(in string) string {
			return base64.StdEncoding.EncodeToString([]byte(in))
		})
		_ = vm.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
			fn, ok := goja.AssertFunction(call.Argument(0))
			if !ok {
				return goja.Undefined()
			}
			delayMs := call.Argument(1).ToInteger()
			if delayMs < 0 {
				delayMs = 0
			}
			if delayMs > 5000 {
				delayMs = 5000
			}
			go func() {
				timer := time.NewTimer(time.Duration(delayMs) * time.Millisecond)
				defer timer.Stop()
				select {
				case <-timer.C:
					s.post(func() { _, _ = fn(goja.Undefined()) })
				case <-s.closed:
				}
			}()
			return vm.ToValue(1)
		})
		_ = vm.Set("clearTimeout", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
		_ = vm.Set("Buffer", map[string]any{
			"from": func(data any, enc ...string) []byte {
				encoding := "utf8"
				if len(enc) > 0 && enc[0] != "" {
					encoding = strings.ToLower(enc[0])
				}
				return decodeBufferBytes(data, encoding)
			},
			"isBuffer": func(v any) bool {
				_, ok := v.([]byte)
				return ok
			},
		})

		lxUtils := map[string]any{
			"buffer": map[string]any{
				"from": func(data any, enc ...string) []byte {
					encoding := "utf8"
					if len(enc) > 0 && enc[0] != "" {
						encoding = strings.ToLower(enc[0])
					}
					return decodeBufferBytes(data, encoding)
				},
				"bufToString": func(data any, enc ...string) string {
					encoding := "utf8"
					if len(enc) > 0 && enc[0] != "" {
						encoding = strings.ToLower(enc[0])
					}
					raw := decodeBufferBytes(data, "binary")
					return encodeBufferString(raw, encoding)
				},
			},
			"crypto": map[string]any{
				"md5": func(str string) string {
					sum := md5.Sum([]byte(str))
					return hex.EncodeToString(sum[:])
				},
				"randomBytes": func(n int) []byte {
					if n < 0 {
						n = 0
					}
					if n > 4096 {
						n = 4096
					}
					b := make([]byte, n)
					_, _ = io.ReadFull(rand.Reader, b)
					return b
				},
				"aesEncrypt": func(data any, mode string, key, iv any) []byte {
					return jsAESEncrypt(decodeBufferBytes(data, "utf8"), mode, decodeBufferBytes(key, "utf8"), decodeBufferBytes(iv, "utf8"))
				},
				"rsaEncrypt": func(data, pubKey any) []byte {
					return jsRSAEncrypt(decodeBufferBytes(data, "utf8"), decodeBufferBytes(pubKey, "utf8"))
				},
			},
			"zlib": map[string]any{
				"inflate": func(data any) *goja.Promise {
					p, resolve, reject := vm.NewPromise()
					raw := decodeBufferBytes(data, "binary")
					r, err := zlib.NewReader(bytes.NewReader(raw))
					if err != nil {
						_ = reject(vm.NewGoError(err))
						return p
					}
					out, err := io.ReadAll(io.LimitReader(r, maxResponseBytes))
					_ = r.Close()
					if err != nil {
						_ = reject(vm.NewGoError(err))
						return p
					}
					_ = resolve(out)
					return p
				},
				"deflate": func(data any) *goja.Promise {
					p, resolve, reject := vm.NewPromise()
					raw := decodeBufferBytes(data, "utf8")
					var buf bytes.Buffer
					w := zlib.NewWriter(&buf)
					_, err := w.Write(raw)
					_ = w.Close()
					if err != nil {
						_ = reject(vm.NewGoError(err))
						return p
					}
					_ = resolve(buf.Bytes())
					return p
				},
			},
		}

		lxObj := map[string]any{
			"version":  "2.0.0",
			"env":      "desktop",
			"platform": "web",
			"currentScriptInfo": map[string]any{
				"name":        s.meta.Name,
				"description": s.meta.Description,
				"version":     s.meta.Version,
				"author":      s.meta.Author,
				"homepage":    s.meta.Homepage,
				"rawScript":   s.code,
			},
			"EVENT_NAMES": map[string]any{
				"request":     "request",
				"inited":      "inited",
				"updateAlert": "updateAlert",
			},
			"utils": lxUtils,
			"on": func(call goja.FunctionCall) goja.Value {
				ev := call.Argument(0).String()
				if ev == "request" {
					if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
						s.requestHandler = fn
					}
				}
				return goja.Undefined()
			},
			"send": func(call goja.FunctionCall) goja.Value {
				ev := call.Argument(0).String()
				if ev == "inited" {
					if exported := call.Argument(1).Export(); exported != nil {
						if m, ok := exported.(map[string]any); ok {
							if srcs, ok := m["sources"].(map[string]any); ok {
								for k, v := range srcs {
									norm := domain.NormalizeSource(k)
									if !domain.IsValidSource(norm) {
										continue
									}
									var qs []string
									if sm, ok := v.(map[string]any); ok {
										if qlist, ok := sm["qualitys"].([]any); ok {
											for _, qi := range qlist {
												qs = append(qs, fmt.Sprint(qi))
											}
										}
									}
									s.supportedSources[norm] = qs
								}
							}
						}
					}
					finishInit(nil)
				} else if ev == "updateAlert" {
					// We intentionally DO NOT auto-download or execute remote updates; record notice only.
				}
				return goja.Undefined()
			},
			"request": func(call goja.FunctionCall) goja.Value {
				targetURL := strings.TrimSpace(call.Argument(0).String())
				var opts map[string]any
				if !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
					if m, ok := call.Argument(1).Export().(map[string]any); ok {
						opts = m
					}
				}
				cb, hasCB := goja.AssertFunction(call.Argument(2))
				if !hasCB {
					cb, hasCB = goja.AssertFunction(call.Argument(1))
					opts = nil
				}

				reqCtx, cancel := context.WithTimeout(context.Background(), maxResolveDuration)
				go func() {
					defer cancel()
					if !hasCB {
						return
					}
					if s.activeReqBudget.Add(-1) < 0 {
						s.post(func() {
							_, _ = cb(goja.Undefined(), vm.NewGoError(errors.New("lx.request call budget exceeded")), goja.Null(), goja.Null())
						})
						return
					}
					respObj, bodyVal, reqErr := s.doGuardedHTTP(reqCtx, targetURL, opts)
					s.post(func() {
						if reqErr != nil {
							_, _ = cb(goja.Undefined(), vm.NewGoError(reqErr), goja.Null(), goja.Null())
							return
						}
						_, _ = cb(goja.Undefined(), goja.Null(), vm.ToValue(respObj), vm.ToValue(bodyVal))
					})
				}()

				return vm.ToValue(func() { cancel() })
			},
		}

		_ = vm.Set("lx", lxObj)
		_ = vm.Set("globalThis", vm.GlobalObject())
		_ = vm.Set("window", vm.GlobalObject())
		_ = vm.Set("global", vm.GlobalObject())

		// Execute script with strict CPU watchdog interrupt.
		timer := time.AfterFunc(maxCPUDuration, func() { vm.Interrupt("script init CPU timeout") })
		_, runErr := vm.RunString(s.code)
		timer.Stop()
		vm.ClearInterrupt()
		setupErrCh <- runErr
	})

	if err := <-setupErrCh; err != nil {
		return fmt.Errorf("execute lx script: %w", err)
	}

	select {
	case err := <-initedCh:
		if err != nil {
			return err
		}
	case <-time.After(maxInitDuration):
		return errors.New("lx script init timeout: lx.send('inited', ...) was not called")
	}

	if s.requestHandler == nil {
		return errors.New("lx script did not register lx.on('request', ...)")
	}
	return nil
}

// ResolveURL invokes the loaded script's `request` handler under strict timeout, SSRF, and allowlist enforcement.
func (s *ScriptInstance) ResolveURL(ctx context.Context, track domain.Track, quality string) (*provider.PlaybackCandidate, error) {
	if len(s.allowedDomains) == 0 {
		return nil, errors.New("lx script has empty allowedDomains whitelist; refusing execution")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activeReqBudget.Store(maxOutboundPerResolve)

	normSource := domain.NormalizeSource(track.Source)
	normQuality := domain.NormalizeQuality(quality)
	if !s.SupportsSource(normSource) {
		return nil, fmt.Errorf("script %s does not support source %s", s.meta.Name, normSource)
	}

	rCtx, cancel := context.WithTimeout(ctx, maxResolveDuration)
	defer cancel()

	resultCh := make(chan struct {
		url string
		err error
	}, 1)

	musicInfo := map[string]any{
		"id":          track.ID,
		"songmid":     firstNonEmpty(track.Mid, track.ID),
		"name":        track.Name,
		"singer":      track.EffectiveArtist(),
		"albumName":   track.Album,
		"albumId":     firstNonEmpty(track.AlbumID, track.Meta["albumId"]),
		"albumMid":    firstNonEmpty(track.AlbumMid, track.Meta["albumMid"]),
		"hash":        track.Meta["hash"],
		"strMediaMid": firstNonEmpty(track.Meta["strMediaMid"], track.Mid),
		"copyrightId": track.Meta["copyrightId"],
		"interval":    domain.FormatDuration(track.DurationSeconds),
		"source":      normSource,
		"meta": map[string]any{
			"songId":      track.ID,
			"albumId":     firstNonEmpty(track.AlbumID, track.Meta["albumId"]),
			"albumName":   track.Album,
			"hash":        track.Meta["hash"],
			"strMediaMid": firstNonEmpty(track.Meta["strMediaMid"], track.Mid),
			"albumMid":    firstNonEmpty(track.AlbumMid, track.Meta["albumMid"]),
			"copyrightId": track.Meta["copyrightId"],
		},
	}

	s.post(func() {
		timer := time.AfterFunc(maxCPUDuration, func() { s.vm.Interrupt("script request CPU timeout") })
		defer func() {
			timer.Stop()
			s.vm.ClearInterrupt()
			if r := recover(); r != nil {
				resultCh <- struct {
					url string
					err error
				}{err: fmt.Errorf("lx script panic: %v", r)}
			}
		}()

		arg := s.vm.ToValue(map[string]any{
			"source": normSource,
			"action": "musicUrl",
			"info": map[string]any{
				"type":      normQuality,
				"quality":   normQuality,
				"musicInfo": musicInfo,
			},
		})
		val, err := s.requestHandler(goja.Undefined(), arg)
		if err != nil {
			resultCh <- struct {
				url string
				err error
			}{err: err}
			return
		}
		if p, ok := val.Export().(*goja.Promise); ok {
			// Poll promise completion via tiny chained handlers on the same event loop.
			obj := val.ToObject(s.vm)
			if thenFn, ok := goja.AssertFunction(obj.Get("then")); ok {
				_, _ = thenFn(obj,
					s.vm.ToValue(func(c goja.FunctionCall) goja.Value {
						resultCh <- struct {
							url string
							err error
						}{url: strings.TrimSpace(c.Argument(0).String())}
						return goja.Undefined()
					}),
					s.vm.ToValue(func(c goja.FunctionCall) goja.Value {
						resultCh <- struct {
							url string
							err error
						}{err: errors.New(strings.TrimSpace(c.Argument(0).String()))}
						return goja.Undefined()
					}),
				)
				return
			}
			if p.State() == goja.PromiseStateFulfilled {
				resultCh <- struct {
					url string
					err error
				}{url: strings.TrimSpace(p.Result().String())}
				return
			}
			if p.State() == goja.PromiseStateRejected {
				resultCh <- struct {
					url string
					err error
				}{err: errors.New(p.Result().String())}
				return
			}
			return
		}
		resultCh <- struct {
			url string
			err error
		}{url: strings.TrimSpace(val.String())}
	})

	select {
	case res := <-resultCh:
		if res.err != nil {
			return nil, res.err
		}
		if !strings.HasPrefix(res.url, "http://") && !strings.HasPrefix(res.url, "https://") {
			return nil, fmt.Errorf("lx script returned invalid url: %s", res.url)
		}
		return &provider.PlaybackCandidate{
			ProviderName: s.Name(),
			Source:       normSource,
			Quality:      normQuality,
			URL:          res.url,
		}, nil
	case <-rCtx.Done():
		return nil, rCtx.Err()
	}
}

func (s *ScriptInstance) doGuardedHTTP(ctx context.Context, rawURL string, opts map[string]any) (map[string]any, any, error) {
	if len(s.allowedDomains) == 0 {
		return nil, nil, errors.New("lx.request blocked: script has no allowedDomains configured")
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, nil, media.ErrUnsupportedURL
	}
	if !media.MatchAllowedDomain(parsed.Hostname(), s.allowedDomains) {
		return nil, nil, fmt.Errorf("%w: %s", media.ErrDomainNotAllow, parsed.Hostname())
	}

	method := http.MethodGet
	if opts != nil {
		if m, ok := opts["method"].(string); ok && strings.TrimSpace(m) != "" {
			method = strings.ToUpper(strings.TrimSpace(m))
		}
	}
	var body io.Reader
	if opts != nil {
		if b, ok := opts["body"]; ok && b != nil {
			switch bv := b.(type) {
			case string:
				body = strings.NewReader(bv)
			default:
				jb, _ := json.Marshal(bv)
				body = bytes.NewReader(jb)
			}
		} else if f, ok := opts["form"].(map[string]any); ok {
			vals := url.Values{}
			for k, v := range f {
				vals.Set(k, fmt.Sprint(v))
			}
			body = strings.NewReader(vals.Encode())
		}
	}

	client := s.pool.NewClient("source", maxResolveDuration, maxResolveDuration, s.allowedDomains)
	req, err := http.NewRequestWithContext(ctx, method, parsed.String(), body)
	if err != nil {
		return nil, nil, err
	}
	if opts != nil {
		if hdrs, ok := opts["headers"].(map[string]any); ok {
			for k, v := range hdrs {
				req.Header.Set(k, fmt.Sprint(v))
			}
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, nil, err
	}
	var parsedBody any = string(rawBody)
	var jdoc any
	if json.Unmarshal(rawBody, &jdoc) == nil {
		parsedBody = jdoc
	}
	headersMap := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			headersMap[strings.ToLower(k)] = vals[0]
		}
	}
	respObj := map[string]any{
		"statusCode":    resp.StatusCode,
		"statusMessage": resp.Status,
		"headers":       headersMap,
		"body":          parsedBody,
	}
	return respObj, parsedBody, nil
}

func (s *ScriptInstance) post(fn func()) {
	select {
	case s.tasks <- fn:
	case <-s.closed:
	}
}

func (s *ScriptInstance) eventLoop() {
	for {
		select {
		case fn := <-s.tasks:
			fn()
		case <-s.closed:
			return
		}
	}
}

func decodeBufferBytes(data any, enc string) []byte {
	switch v := data.(type) {
	case []byte:
		return append([]byte(nil), v...)
	case string:
		switch strings.ToLower(enc) {
		case "hex":
			b, _ := hex.DecodeString(v)
			return b
		case "base64":
			b, _ := base64.StdEncoding.DecodeString(v)
			return b
		default:
			return []byte(v)
		}
	default:
		return []byte(fmt.Sprint(v))
	}
}

func encodeBufferString(raw []byte, enc string) string {
	switch strings.ToLower(enc) {
	case "hex":
		return hex.EncodeToString(raw)
	case "base64":
		return base64.StdEncoding.EncodeToString(raw)
	default:
		return string(raw)
	}
}

func jsAESEncrypt(plain []byte, mode string, key, iv []byte) []byte {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	bs := block.BlockSize()
	pad := bs - (len(plain) % bs)
	padded := append(append([]byte(nil), plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(padded))
	if strings.Contains(strings.ToLower(mode), "ecb") {
		for i := 0; i < len(padded); i += bs {
			block.Encrypt(out[i:i+bs], padded[i:i+bs])
		}
		return out
	}
	if len(iv) < bs {
		iv = append(iv, make([]byte, bs-len(iv))...)
	}
	cipher.NewCBCEncrypter(block, iv[:bs]).CryptBlocks(out, padded)
	return out
}

func jsRSAEncrypt(plain, pubPEM []byte) []byte {
	blk, _ := pem.Decode(pubPEM)
	if blk == nil {
		return nil
	}
	pubAny, err := x509.ParsePKIXPublicKey(blk.Bytes)
	if err != nil {
		return nil
	}
	pub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return nil
	}
	out, err := rsa.EncryptPKCS1v15(rand.Reader, pub, plain)
	if err != nil {
		return nil
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
