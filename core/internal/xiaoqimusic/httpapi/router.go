package httpapi

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/media"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/registry"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/resolver"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/store"
	"github.com/xiaoqi-music/local-core/internal/xiaoqimusic/subsonic"
)

// API wires all HTTP faces of xiaoqi-music on GoSuxin Gin:
// 1. /XiaoQiMusic        -> Redirects to GoSuxin standalone full-screen console (/suxinadmin/#/XiaoQiMusic)
// 2. /admin/xiaoqimusic/* -> GoSuxin host-authenticated admin management API
// 3. /music/api/* + /music/healthz -> Flutter client compatible API
// 4. /music/api/v1/*     -> Web Player PWA, member library & dynamic client routing API
// 5. /music/media/* + /music/rest/* -> SSRF-hardened streaming/cover proxy & OpenSubsonic API
// 6. /music/             -> Built-in Web Player PWA static frontend
type API struct {
	st           *store.Store
	netPool      *media.TransportPool
	cache        *media.CacheManager
	streamProxy  *media.StreamProxy
	coverProxy   *media.CoverProxy
	registry     *registry.Registry
	res          *resolver.Resolver
	subHandler   *subsonic.Handler
	publicDir    string
	pluginBase   string
	startedAt    time.Time
	loginLimiter *ipRateLimiter
}

func New(
	st *store.Store,
	netPool *media.TransportPool,
	cache *media.CacheManager,
	streamProxy *media.StreamProxy,
	coverProxy *media.CoverProxy,
	reg *registry.Registry,
	res *resolver.Resolver,
	sub *subsonic.Handler,
	publicDir, pluginBase string,
) *API {
	if strings.TrimSpace(pluginBase) == "" {
		pluginBase = "/music"
	}
	return &API{
		st:           st,
		netPool:      netPool,
		cache:        cache,
		streamProxy:  streamProxy,
		coverProxy:   coverProxy,
		registry:     reg,
		res:          res,
		subHandler:   sub,
		publicDir:    publicDir,
		pluginBase:   strings.TrimRight(pluginBase, "/"),
		startedAt:    time.Now(),
		loginLimiter: newIPRateLimiter(),
	}
}

// Bind mounts all xiaoqi-music routes directly onto the GoSuxin Gin engine.
func (a *API) Bind(engine *gin.Engine, adminAuth gin.HandlerFunc) {
	a.BindWithAdminPrefix(engine, "/admin/xiaoqimusic", adminAuth)
}

func (a *API) BindWithAdminPrefix(engine *gin.Engine, adminPrefix string, adminAuth gin.HandlerFunc) {
	if strings.TrimSpace(adminPrefix) == "" {
		adminPrefix = "/admin/xiaoqimusic"
	}
	// Standalone management console redirect entry (/XiaoQiMusic -> GoSuxin onlypage full-screen view).
	redirectAdmin := func(c *gin.Context) {
		c.Redirect(http.StatusFound, "/suxinadmin/#/XiaoQiMusic")
	}
	engine.GET("/XiaoQiMusic", redirectAdmin)
	engine.GET("/XiaoQiMusic/", redirectAdmin)

	// Host-authenticated management API under native /admin/xiaoqimusic/* or runtime-v1 /api/admin/* namespace.
	adminGroup := newRouterGroup(engine.Group(adminPrefix))
	if adminAuth != nil {
		adminGroup.Use(adminAuth)
	}
	a.registerAdmin(adminGroup)

	// Unified public music entry (/music/*): Web Player, Flutter API, Media Proxy, Subsonic.
	base := a.pluginBase
	if base == "" {
		base = "/music"
	}
	engine.GET(base, func(c *gin.Context) {
		c.Redirect(http.StatusFound, base+"/")
	})
	musicGroup := newRouterGroup(engine.Group(base))
	a.bindPublicGroup(musicGroup)
}

// BindPublicOnly mounts ONLY the public /music/* endpoints (Web Player, client API,
// media proxy, Subsonic) without any /admin/* routes. Used by the optional desktop LAN server.
func (a *API) BindPublicOnly(engine *gin.Engine) {
	base := a.pluginBase
	if base == "" {
		base = "/music"
	}
	engine.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusFound, base+"/")
	})
	engine.GET(base, func(c *gin.Context) {
		c.Redirect(http.StatusFound, base+"/")
	})
	musicGroup := newRouterGroup(engine.Group(base))
	a.bindPublicGroup(musicGroup)
}

func (a *API) bindPublicGroup(group *RouterGroup) {
	group.Use(func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS, HEAD")
		c.Header("Access-Control-Allow-Headers", "Content-Type, X-Music-Token, X-Music-Passcode, X-Music-Guest-ID, X-Client-Platform, X-XiaoQi-Music-Source, X-XiaoQi-Music-Auth-Source, X-XiaoQi-Music-Account-ID, X-XiaoQi-Music-Access-Key, X-XiaoQi-Music-Auth-Account-ID, X-XiaoQi-Music-Auth-Access-Key, X-OO-Music-Source, X-OO-Music-Auth-Source, X-OO-Music-Account-ID, X-OO-Music-Access-Key, X-OO-Music-Auth-Account-ID, X-OO-Music-Auth-Access-Key, Range")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	a.registerOOMusicCompat(group)
	a.registerPlayerV1(group)
	a.registerMediaAndSubsonic(group)
	a.registerWebPlayerSPA(group)
}

func (a *API) registerMediaAndSubsonic(group *RouterGroup) {
	mediaGroup := group.Group("/media")
	serveStream := func(r *Request) {
		cfg, _ := a.st.GetSettings(r.Context())
		a.streamProxy.ServeStream(r.Gin.Writer, r.Request, "stream", cfg.EnableCacheOnPlay)
	}
	mediaGroup.ALL("/stream", serveStream)
	mediaGroup.ALL("/stream/*file", serveStream)
	mediaGroup.ALL("/download", func(r *Request) {
		a.streamProxy.ServeStream(r.Gin.Writer, r.Request, "download", false)
	})
	mediaGroup.GET("/cover", func(r *Request) {
		a.coverProxy.ServeCover(r.Gin.Writer, r.Request)
	})

	if a.subHandler != nil {
		group.ALL("/rest/*path", func(r *Request) {
			a.subHandler.ServeHTTP(r.Gin.Writer, r.Request)
		})
	}
}

func (a *API) registerWebPlayerSPA(group *RouterGroup) {
	if strings.TrimSpace(a.publicDir) == "" {
		return
	}
	fileServer := http.FileServer(http.Dir(a.publicDir))
	basePrefix := strings.TrimRight(a.pluginBase, "/")
	servePlayer := func(r *Request) {
		cfg, _ := a.st.GetSettings(r.Context())
		if !cfg.EnableWebPlayer {
			r.Response.WriteStatus(http.StatusNotFound, "Web 播放器未启用")
			return
		}
		relReqPath := r.URL.Path
		if basePrefix != "" && strings.HasPrefix(relReqPath, basePrefix) {
			relReqPath = strings.TrimPrefix(relReqPath, basePrefix)
			if relReqPath == "" {
				relReqPath = "/"
			}
		}
		if strings.HasPrefix(relReqPath, "/api/") || strings.HasPrefix(relReqPath, "/media/") || strings.HasPrefix(relReqPath, "/rest/") {
			r.Response.WriteStatus(http.StatusNotFound)
			return
		}
		clean := path.Clean("/" + relReqPath)
		target := filepath.Join(a.publicDir, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			if strings.HasSuffix(clean, "index.html") || strings.HasSuffix(clean, "sw.js") || strings.HasSuffix(clean, "manifest.json") || strings.HasSuffix(clean, "theme-init.js") {
				r.Response.Header().Set("Cache-Control", "no-cache")
			}
			reqClone := r.Request.Clone(r.Context())
			reqClone.URL.Path = clean
			fileServer.ServeHTTP(r.Gin.Writer, reqClone)
			return
		}
		if path.Ext(clean) != "" {
			r.Response.WriteStatus(http.StatusNotFound)
			return
		}
		indexFile := filepath.Join(a.publicDir, "index.html")
		data, err := os.ReadFile(indexFile)
		if err != nil {
			r.Response.WriteStatus(http.StatusNotFound)
			return
		}
		r.Response.Header().Set("Content-Type", "text/html; charset=utf-8")
		r.Response.Header().Set("Cache-Control", "no-cache")
		_, _ = r.Response.Write(data)
	}
	group.GET("/", servePlayer)
	group.GET("/assets/*path", servePlayer)
	group.GET("/theme-init.js", servePlayer)
	group.GET("/manifest.json", servePlayer)
	group.GET("/icon.svg", servePlayer)
	group.GET("/icon.png", servePlayer)
	group.GET("/icon-192.png", servePlayer)
	group.GET("/apple-touch-icon.png", servePlayer)
	group.GET("/favicon.ico", servePlayer)
	group.GET("/sw.js", servePlayer)
	group.GET("/player/*path", servePlayer)
	group.GET("/discover", servePlayer)
	group.GET("/library", servePlayer)
	group.GET("/search", servePlayer)
}
