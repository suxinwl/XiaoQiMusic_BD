package runtime

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/httpapi"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/lxsandbox"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/provider/accountpool"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/registry"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/resolver"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/subsonic"
)

const (
	musicBasePath    = "/music"
	adminBasePath    = "/admin/xiaoqimusic"
	adminTokenHeader = "X-Local-Admin-Token"
)

// StartConfig specifies startup parameters passed from the Flutter client.
type StartConfig struct {
	DataDir          string `json:"dataDir"`
	PublicDir        string `json:"publicDir,omitempty"`
	PreferredPort    int    `json:"preferredPort,omitempty"`
	EnableBackground bool   `json:"enableBackground,omitempty"`
}

// EngineStatus is returned to Flutter on Start / Status / EnsureListener.
type EngineStatus struct {
	OK           bool           `json:"ok"`
	Running      bool           `json:"running"`
	Port         int            `json:"port"`
	BaseURL      string         `json:"baseUrl"`
	AdminBaseURL string         `json:"adminBaseUrl"`
	AdminToken   string         `json:"adminToken,omitempty"`
	DataDir      string         `json:"dataDir"`
	DBPath       string         `json:"dbPath"`
	Platform     string         `json:"platform"`
	StartedAt    int64          `json:"startedAt"`
	LanShare     LanShareStatus `json:"lanShare"`
	Error        string         `json:"error,omitempty"`
}

// Engine owns the in-process Go music backend, local SQLite DB, loopback HTTP server,
// and optional desktop LAN server.
type Engine struct {
	mu sync.Mutex

	running    bool
	dataDir    string
	dbPath     string
	publicDir  string
	adminToken string
	startedAt  time.Time

	ctx    context.Context
	cancel context.CancelFunc

	sqlDB       *sql.DB
	st          *store.Store
	netPool     *media.TransportPool
	cacheMgr    *media.CacheManager
	streamProxy *media.StreamProxy
	coverProxy  *media.CoverProxy
	accountPool      *accountpool.Pool
	lxMgr       *lxsandbox.Manager
	reg         *registry.Registry
	res         *resolver.Resolver
	sub         *subsonic.Handler
	api         *httpapi.API
	router      *gin.Engine

	loopLn   net.Listener
	loopSrv  *http.Server
	loopPort int

	lanLn   net.Listener
	lanSrv  *http.Server
	lanPort int
}

var (
	globalMu     sync.Mutex
	globalEngine *Engine
)

// Global returns the process-wide Engine singleton.
func Global() *Engine {
	globalMu.Lock()
	defer globalMu.Unlock()
	if globalEngine == nil {
		globalEngine = &Engine{}
	}
	return globalEngine
}

func deriveMasterSecret(dataDir string) string {
	keyFile := filepath.Join(dataDir, ".secret.key")
	if b, err := os.ReadFile(keyFile); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b))
	}
	sec, err := store.RandomHex(32)
	if err != nil || sec == "" {
		sec = "xiaoqi-local-core-fallback-secret-0123456789abcdef0123456789"
	}
	_ = os.WriteFile(keyFile, []byte(sec), 0600)
	return sec
}

// Start initializes the local SQLite database, music providers, and loopback HTTP server.
// Calling Start when already running is idempotent and returns the live EngineStatus.
func (e *Engine) Start(cfg StartConfig) (EngineStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.running && e.loopSrv != nil && e.loopPort > 0 {
		return e.statusLocked(true), nil
	}

	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		tmp, _ := os.UserConfigDir()
		if tmp == "" {
			tmp = os.TempDir()
		}
		dataDir = filepath.Join(tmp, "xiaoqi_music_local", "core")
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return EngineStatus{OK: false, Error: err.Error()}, fmt.Errorf("create dataDir: %w", err)
	}

	dbPath := filepath.Join(dataDir, "xiaoqi_core.sqlite3")
	sqlDB, err := openSQLiteDB(dbPath)
	if err != nil {
		return EngineStatus{OK: false, Error: err.Error()}, fmt.Errorf("open sqlite: %w", err)
	}

	masterSecret := deriveMasterSecret(dataDir)
	adminToken, err := store.RandomHex(32)
	if err != nil {
		_ = sqlDB.Close()
		return EngineStatus{OK: false, Error: err.Error()}, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	logger := log.New(os.Stdout, "[xiaoqi-local-core] ", log.LstdFlags)

	st := store.New(sqlDB, store.DialectSQLite, "suxin_", masterSecret)
	if err := st.Migrate(ctx); err != nil {
		cancel()
		_ = sqlDB.Close()
		return EngineStatus{OK: false, Error: err.Error()}, fmt.Errorf("migrate sqlite schema: %w", err)
	}

	settings, err := st.GetSettings(ctx)
	if err != nil {
		settings = store.DefaultSettings()
	}

	// Seed the 12 built-in 6-platform Zero-JS declarative sources once on fresh installs.
	if seeded, sErr := httpapi.SeedBuiltinZeroJSSourcesIfEmpty(ctx, st); sErr == nil && seeded > 0 {
		logger.Printf("seeded %d built-in 6-platform Zero-JS sources on fresh install", seeded)
	}

	netPool := media.NewTransportPool(settings.Proxies)
	if cfg.EnableBackground && settings.ZeroJSSyncAutoOnStart && strings.TrimSpace(settings.ZeroJSSyncURL) != "" {
		go func(syncURL string) {
			syncCtx, syncCancel := context.WithTimeout(ctx, 12*time.Second)
			defer syncCancel()
			if res, sErr := httpapi.SyncZeroJSSources(syncCtx, st, netPool, httpapi.ZeroJSSyncOptions{
				URL:  syncURL,
				Mode: "merge",
			}); sErr == nil {
				logger.Printf("auto-synced Zero-JS sources from %s: %s", res.ResolvedURL, res.StatusText)
			} else {
				logger.Printf("auto-sync Zero-JS sources skipped/failed: %v", sErr)
			}
		}(settings.ZeroJSSyncURL)
	}
	signer := media.NewTokenSigner(masterSecret)
	cacheMgr := media.NewCacheManager(netPool, dataDir, settings.CacheMaxSizeMB)
	streamProxy := media.NewStreamProxy(netPool, signer, cacheMgr)
	coverProxy := media.NewCoverProxy(netPool, signer, dataDir, settings.CoverConcurrencyLimit)

	accountPool, err := accountpool.NewPool(st, netPool, logger)
	if err != nil {
		cancel()
		_ = sqlDB.Close()
		return EngineStatus{OK: false, Error: err.Error()}, fmt.Errorf("init music pool: %w", err)
	}
	if cfg.EnableBackground {
		accountPool.StartBackgroundLoops(ctx)
	}

	lxMgr := lxsandbox.NewManager(st, netPool, dataDir)
	_ = lxMgr.Reload(ctx)

	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = st.PruneOldResolveLogs(ctx)
				cacheMgr.EnforceBudget()
			}
		}
	}()

	reg := registry.NewRegistry(st, netPool, accountPool, lxMgr)
	res := resolver.New(st, netPool, signer, cacheMgr, reg, musicBasePath)
	sub := subsonic.NewHandler(st, reg, res, streamProxy, coverProxy)
	api := httpapi.New(st, netPool, cacheMgr, streamProxy, coverProxy, reg, res, sub, cfg.PublicDir, musicBasePath)

	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())

	adminMW := e.localAdminMiddleware(adminToken)
	api.BindWithAdminPrefix(router, adminBasePath, adminMW)
	e.bindLocalExtraAdminRoutes(router, adminMW)

	e.dataDir = dataDir
	e.dbPath = dbPath
	e.publicDir = cfg.PublicDir
	e.adminToken = adminToken
	e.startedAt = time.Now()
	e.ctx = ctx
	e.cancel = cancel
	e.sqlDB = sqlDB
	e.st = st
	e.netPool = netPool
	e.cacheMgr = cacheMgr
	e.streamProxy = streamProxy
	e.coverProxy = coverProxy
	e.accountPool = accountPool
	e.lxMgr = lxMgr
	e.reg = reg
	e.res = res
	e.sub = sub
	e.api = api
	e.router = router
	e.lanPort = 5321

	if err := e.startLoopbackLocked(cfg.PreferredPort); err != nil {
		e.cleanupLocked()
		return EngineStatus{OK: false, Error: err.Error()}, err
	}
	e.running = true
	logger.Printf("started local engine on 127.0.0.1:%d (data=%s)", e.loopPort, dataDir)
	return e.statusLocked(true), nil
}

func (e *Engine) localAdminMiddleware(expectedToken string) gin.HandlerFunc {
	expectedBytes := []byte(expectedToken)
	return func(c *gin.Context) {
		got := strings.TrimSpace(c.GetHeader(adminTokenHeader))
		if got == "" {
			got = strings.TrimSpace(c.Query("_lt"))
		}
		if len(got) == 0 || subtle.ConstantTimeCompare([]byte(got), expectedBytes) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"code":    401,
				"message": "本地引擎管理令牌无效，请重试",
			})
			return
		}
		c.Set("uid", int64(1))
		c.Set("is_super_admin", true)
		c.Next()
	}
}

func (e *Engine) bindLocalExtraAdminRoutes(router *gin.Engine, adminMW gin.HandlerFunc) {
	grp := router.Group(adminBasePath, adminMW)

	grp.GET("/local/status", func(c *gin.Context) {
		e.mu.Lock()
		st := e.statusLocked(false)
		e.mu.Unlock()
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok", "data": st})
	})

	grp.GET("/local/lan-share", func(c *gin.Context) {
		e.mu.Lock()
		st := e.getLanShareStatusLocked()
		e.mu.Unlock()
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok", "data": st})
	})

	grp.POST("/local/lan-share", func(c *gin.Context) {
		var req struct {
			Enabled bool `json:"enabled"`
			Port    int  `json:"port"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数格式无效"})
			return
		}
		st, err := e.SetLanShare(req.Enabled, req.Port)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok", "data": st})
	})

	grp.POST("/backup/export", func(c *gin.Context) {
		var req struct {
			Passphrase string `json:"passphrase"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数格式无效"})
			return
		}
		data, err := e.ExportEncryptedBackup(c.Request.Context(), req.Passphrase)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"code":    0,
			"message": "ok",
			"data": gin.H{
				"filename": fmt.Sprintf("xiaoqi-local-backup-%s.xqbackup", time.Now().Format("20060102-150405")),
				"content":  string(data),
				"size":     len(data),
			},
		})
	})

	grp.POST("/backup/import", func(c *gin.Context) {
		var req struct {
			Content    string `json:"content"`
			Passphrase string `json:"passphrase"`
			Mode       string `json:"mode"` // merge | overwrite
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数格式无效"})
			return
		}
		summary, err := e.ImportEncryptedBackup(c.Request.Context(), []byte(req.Content), req.Passphrase, req.Mode)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok", "data": summary})
	})
}

func (e *Engine) startLoopbackLocked(preferredPort int) error {
	addr := "127.0.0.1:0"
	if preferredPort >= 1024 && preferredPort <= 65535 {
		addr = fmt.Sprintf("127.0.0.1:%d", preferredPort)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil && preferredPort > 0 {
		// Fall back to any ephemeral loopback port if preferred port is taken.
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return fmt.Errorf("listen loopback: %w", err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || tcpAddr.Port <= 0 {
		_ = ln.Close()
		return fmt.Errorf("resolve loopback port failed")
	}
	srv := &http.Server{
		Handler:           e.router,
		ReadHeaderTimeout: 15 * time.Second,
	}
	e.loopLn = ln
	e.loopSrv = srv
	e.loopPort = tcpAddr.Port

	go func(s *http.Server, l net.Listener) {
		_ = s.Serve(l)
	}(srv, ln)
	return nil
}

// EnsureListener verifies the loopback TCP socket is still reachable (critical on iOS after suspend).
// If the OS reclaimed the socket, it transparently re-binds without restarting SQLite or provider pools.
func (e *Engine) EnsureListener() (EngineStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.running {
		return EngineStatus{OK: false, Error: "engine not started"}, fmt.Errorf("engine not started")
	}

	if e.loopPort > 0 {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", e.loopPort), 400*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return e.statusLocked(true), nil
		}
	}

	// Re-bind loopback listener while keeping all in-memory stores & pools intact.
	if e.loopSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = e.loopSrv.Shutdown(ctx)
		cancel()
		e.loopSrv = nil
	}
	if e.loopLn != nil {
		_ = e.loopLn.Close()
		e.loopLn = nil
	}
	prevPort := e.loopPort
	if err := e.startLoopbackLocked(prevPort); err != nil {
		return EngineStatus{OK: false, Error: err.Error()}, err
	}
	return e.statusLocked(true), nil
}

// Status returns the current engine runtime state.
func (e *Engine) Status() EngineStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.statusLocked(true)
}

func (e *Engine) statusLocked(includeToken bool) EngineStatus {
	if !e.running {
		return EngineStatus{
			OK:       true,
			Running:  false,
			Platform: runtime.GOOS + "/" + runtime.GOARCH,
		}
	}
	base := fmt.Sprintf("http://127.0.0.1:%d%s", e.loopPort, musicBasePath)
	admin := fmt.Sprintf("http://127.0.0.1:%d%s", e.loopPort, adminBasePath)
	st := EngineStatus{
		OK:           true,
		Running:      true,
		Port:         e.loopPort,
		BaseURL:      base,
		AdminBaseURL: admin,
		DataDir:      e.dataDir,
		DBPath:       e.dbPath,
		Platform:     runtime.GOOS + "/" + runtime.GOARCH,
		StartedAt:    e.startedAt.Unix(),
		LanShare:     e.getLanShareStatusLocked(),
	}
	if includeToken {
		st.AdminToken = e.adminToken
	}
	return st
}

// Stop gracefully shuts down HTTP listeners, background loops, LX sandbox VMs, and SQLite.
func (e *Engine) Stop() EngineStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cleanupLocked()
	return EngineStatus{
		OK:       true,
		Running:  false,
		Platform: runtime.GOOS + "/" + runtime.GOARCH,
	}
}

func (e *Engine) cleanupLocked() {
	e.running = false
	e.stopLanServerLocked()
	if e.loopSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = e.loopSrv.Shutdown(ctx)
		cancel()
		e.loopSrv = nil
	}
	if e.loopLn != nil {
		_ = e.loopLn.Close()
		e.loopLn = nil
	}
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	if e.lxMgr != nil {
		e.lxMgr.Close()
		e.lxMgr = nil
	}
	if e.reg != nil && e.reg.Qishui() != nil {
		e.reg.Qishui().Close()
	}
	if e.sqlDB != nil {
		_ = e.sqlDB.Close()
		e.sqlDB = nil
	}
	e.loopPort = 0
}

// MarshalJSONResponse encodes any payload safely to a JSON string for the C ABI bridge.
func MarshalJSONResponse(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return `{"ok":false,"error":"marshal response failed"}`
	}
	return string(b)
}
