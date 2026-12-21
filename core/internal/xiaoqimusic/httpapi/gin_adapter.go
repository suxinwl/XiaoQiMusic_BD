package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// ParamValue provides typed access to path, query, or form parameters.
type ParamValue struct {
	raw string
}

func (p ParamValue) String() string {
	return p.raw
}

func (p ParamValue) Int() int {
	v, _ := strconv.Atoi(strings.TrimSpace(p.raw))
	return v
}

func (p ParamValue) Int64() int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(p.raw), 10, 64)
	return v
}

func (p ParamValue) Bool() bool {
	switch strings.ToLower(strings.TrimSpace(p.raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// Response wraps gin.ResponseWriter while preserving direct http.ResponseWriter / http.Flusher support.
type Response struct {
	gin.ResponseWriter
}

func (resp *Response) WriteStatus(status int, content ...any) {
	if len(content) == 0 {
		resp.ResponseWriter.WriteHeader(status)
		return
	}
	resp.ResponseWriter.WriteHeader(status)
	for _, item := range content {
		switch v := item.(type) {
		case string:
			_, _ = resp.ResponseWriter.WriteString(v)
		case []byte:
			_, _ = resp.ResponseWriter.Write(v)
		default:
			_, _ = resp.ResponseWriter.WriteString(fmt.Sprint(v))
		}
	}
}

// Request is a lightweight Gin adapter exposing a focused handler API without GoFrame dependencies.
type Request struct {
	Gin      *gin.Context
	Request  *http.Request
	Response *Response
	Header   http.Header
	Method   string
	URL      *url.URL

	bodyCached bool
	bodyBytes  []byte
}

func wrapGin(c *gin.Context) *Request {
	return &Request{
		Gin:      c,
		Request:  c.Request,
		Response: &Response{ResponseWriter: c.Writer},
		Header:   c.Request.Header,
		Method:   c.Request.Method,
		URL:      c.Request.URL,
	}
}

func (r *Request) Context() context.Context {
	ctx := r.Request.Context()
	if ctx.Value("uid") == nil {
		if v, ok := r.Gin.Get("uid"); ok && v != nil {
			ctx = context.WithValue(ctx, "uid", v)
		}
	}
	return ctx
}

func (r *Request) Get(key string, def ...any) ParamValue {
	if val := r.Gin.Param(key); val != "" {
		return ParamValue{raw: val}
	}
	if vals, ok := r.Request.URL.Query()[key]; ok && len(vals) > 0 {
		return ParamValue{raw: vals[0]}
	}
	if val, ok := r.Gin.GetPostForm(key); ok {
		return ParamValue{raw: val}
	}
	if len(def) > 0 && def[0] != nil {
		return ParamValue{raw: fmt.Sprint(def[0])}
	}
	return ParamValue{}
}

func (r *Request) GetBody() []byte {
	if r.bodyCached {
		return r.bodyBytes
	}
	r.bodyCached = true
	if r.Request == nil || r.Request.Body == nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(r.Request.Body, 10<<20))
	if err == nil {
		r.bodyBytes = data
	}
	return r.bodyBytes
}

func (r *Request) GetClientIp() string {
	return r.Gin.ClientIP()
}

func (r *Request) ExitAll() {
	r.Gin.Abort()
}

// HandlerFunc handles an adapted Gin request.
type HandlerFunc func(*Request)

// RouterGroup wraps *gin.RouterGroup with concise registration helpers.
type RouterGroup struct {
	group *gin.RouterGroup
}

func newRouterGroup(g *gin.RouterGroup) *RouterGroup {
	return &RouterGroup{group: g}
}

func (rg *RouterGroup) Group(relativePath string) *RouterGroup {
	return &RouterGroup{group: rg.group.Group(relativePath)}
}

func (rg *RouterGroup) Use(handlers ...gin.HandlerFunc) {
	rg.group.Use(handlers...)
}

func (rg *RouterGroup) wrap(h HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		h(wrapGin(c))
	}
}

func (rg *RouterGroup) GET(path string, h HandlerFunc)    { rg.group.GET(path, rg.wrap(h)) }
func (rg *RouterGroup) POST(path string, h HandlerFunc)   { rg.group.POST(path, rg.wrap(h)) }
func (rg *RouterGroup) PUT(path string, h HandlerFunc)    { rg.group.PUT(path, rg.wrap(h)) }
func (rg *RouterGroup) PATCH(path string, h HandlerFunc)  { rg.group.PATCH(path, rg.wrap(h)) }
func (rg *RouterGroup) DELETE(path string, h HandlerFunc) { rg.group.DELETE(path, rg.wrap(h)) }
func (rg *RouterGroup) ALL(path string, h HandlerFunc)    { rg.group.Any(path, rg.wrap(h)) }
