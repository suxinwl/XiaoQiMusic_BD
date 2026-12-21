package runtime

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"
)

// LanShareStatus describes the optional desktop LAN sharing server (public /music/* only).
type LanShareStatus struct {
	Enabled     bool     `json:"enabled"`
	Port        int      `json:"port"`
	Addresses   []string `json:"addresses"`
	PlayerURLs  []string `json:"playerUrls"`
	SubsonicURLs []string `json:"subsonicUrls"`
}

func (e *Engine) getLanShareStatusLocked() LanShareStatus {
	st := LanShareStatus{
		Enabled:      e.lanSrv != nil,
		Port:         e.lanPort,
		Addresses:    []string{},
		PlayerURLs:   []string{},
		SubsonicURLs: []string{},
	}
	if st.Port <= 0 {
		st.Port = 5321
	}
	if !st.Enabled {
		return st
	}
	ips := localLANIPv4Addresses()
	for _, ip := range ips {
		st.Addresses = append(st.Addresses, fmt.Sprintf("http://%s:%d/music", ip, st.Port))
		st.PlayerURLs = append(st.PlayerURLs, fmt.Sprintf("http://%s:%d/music/", ip, st.Port))
		st.SubsonicURLs = append(st.SubsonicURLs, fmt.Sprintf("http://%s:%d/music/rest", ip, st.Port))
	}
	return st
}

// SetLanShare enables or disables the optional LAN server serving ONLY /music/* (never /admin/*).
func (e *Engine) SetLanShare(enabled bool, port int) (LanShareStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.running {
		return LanShareStatus{}, fmt.Errorf("本地核心引擎尚未启动")
	}

	if !enabled {
		e.stopLanServerLocked()
		return e.getLanShareStatusLocked(), nil
	}

	if port < 1024 || port > 65535 {
		port = 5321
	}
	if e.lanSrv != nil && e.lanPort == port {
		return e.getLanShareStatusLocked(), nil
	}
	e.stopLanServerLocked()

	ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		return LanShareStatus{}, fmt.Errorf("监听局域网端口 %d 失败: %w", port, err)
	}

	lanRouter := gin.New()
	lanRouter.Use(gin.Recovery())
	// Strictly mount ONLY public /music/* endpoints. Never bind /admin/xiaoqimusic/*.
	e.api.BindPublicOnly(lanRouter)

	srv := &http.Server{
		Handler:           lanRouter,
		ReadHeaderTimeout: 15 * time.Second,
	}
	e.lanLn = ln
	e.lanSrv = srv
	e.lanPort = port

	go func(s *http.Server, l net.Listener) {
		_ = s.Serve(l)
	}(srv, ln)

	return e.getLanShareStatusLocked(), nil
}

func (e *Engine) stopLanServerLocked() {
	if e.lanSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = e.lanSrv.Shutdown(ctx)
		cancel()
		e.lanSrv = nil
	}
	if e.lanLn != nil {
		_ = e.lanLn.Close()
		e.lanLn = nil
	}
}

func localLANIPv4Addresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			v4 := ip.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() {
				continue
			}
			s := v4.String()
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}
