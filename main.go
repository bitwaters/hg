package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed web/*
var assets embed.FS

func main() {
	port := flag.Int("port", 17890, "本机服务端口")
	listenDefault := os.Getenv("HONGGUO_LISTEN_ADDR")
	if listenDefault == "" {
		listenDefault = "127.0.0.1"
	}
	listen := flag.String("listen", listenDefault, "监听 IP，默认仅本机")
	check := flag.Bool("healthcheck", false, "检查已运行服务并退出，不创建设备档案")
	inspect := flag.String("inspect", "", "检查官方链接或 ID，输出 JSON 后退出")
	mode := flag.String("mode", "guest", "验证通道：guest 或 web")
	episodeNumber := flag.Int("episode", 6, "游客通道检查的分集序号")
	flag.Parse()
	if *port < 1 || *port > 65535 {
		log.Fatal("端口必须为1–65535")
	}
	deployment, err := deploymentConfig(*port)
	if err != nil {
		log.Fatal(err)
	}
	if *check {
		if err := healthCheck(*port, deployment); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
	if net.ParseIP(*listen) == nil {
		log.Fatal("监听地址必须是有效 IP")
	}
	a := newAdapter()
	if *inspect == "" || *mode == "guest" {
		lock, err := lockMediaCache()
		if err != nil {
			log.Fatal(err)
		}
		defer lock.Close()
	}

	if *inspect != "" {
		var result *inspection
		var err error
		if *mode == "guest" {
			result, err = a.inspectGuest(*inspect, *episodeNumber)
		} else {
			result, err = a.inspect(*inspect)
		}
		if err != nil {
			log.Print(err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			log.Fatal(err)
		}
		return
	}
	a.cleanOrphanMedia()
	runContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a.startCacheMaintenance(runContext)
	addr := net.JoinHostPort(*listen, strconv.Itoa(*port))
	server := &http.Server{Addr: addr, Handler: newHandlerWithDeployment(a, *port, deployment, nil), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 180 * time.Second, IdleTimeout: 60 * time.Second}
	fmt.Printf("红果 · 私人放映室\n打开 %s\n视频源诊断：%s/verify/\n按 Ctrl+C 停止服务\n", deployment.primary, deployment.primary)
	server.BaseContext = func(net.Listener) context.Context { return runContext }
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Print(err)
		}
	case <-runContext.Done():
		a.stopMediaWork()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}
}

func newHandler(a *adapter, port int) http.Handler {
	deployment, configErr := deploymentConfig(port)
	return newHandlerWithDeployment(a, port, deployment, configErr)
}

func newHandlerWithDeployment(a *adapter, port int, deployment deployment, configErr error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/media/", a.serveMedia)
	mux.HandleFunc("/api/catalog", a.serveCatalog)
	mux.HandleFunc("/api/catalog-metadata", a.serveCatalogMetadata)
	mux.HandleFunc("/api/series", a.serveSeries)
	mux.HandleFunc("/api/related", a.serveRelated)
	mux.HandleFunc("/api/official-home", a.serveOfficialHome)
	mux.HandleFunc("/api/media-lease", a.serveLease)
	mux.HandleFunc("/api/cache-status", a.serveCacheStatus)
	mux.HandleFunc("/api/prewarm", a.servePrewarm)
	mux.HandleFunc("/api/watch-session", a.serveWatchSession)
	mux.HandleFunc("/api/playback/session", a.servePlaybackSession)
	mux.HandleFunc("/api/playback-metrics", a.servePlaybackMetrics)
	mux.HandleFunc("/api/playback-events", a.servePlaybackEvents)
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("/api/inspect", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]string{"error": "只支持 GET"})
			return
		}
		input := r.URL.Query().Get("input")
		if _, err := canonicalPage(input); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		var result *inspection
		var err error
		if r.URL.Query().Get("mode") == "web" {
			result, err = a.inspect(input)
		} else {
			n := 6
			if raw := r.URL.Query().Get("episode"); raw != "" {
				n, err = strconv.Atoi(raw)
				if err != nil || n < 1 || n > 5000 {
					writeJSON(w, 400, map[string]string{"error": "分集序号必须为 1–5000"})
					return
				}
			}
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(390 * time.Second))
			if strings.Contains(r.Header.Get("Accept"), "application/x-ndjson") {
				a.streamInspection(w, r, input, n)
				return
			}
			result, err = a.inspectGuestContext(playbackRequestContext(r), input, n)
		}
		if err != nil {
			if capacityFailure(err) {
				code, msg := guestError(err)
				writeJSON(w, 429, map[string]string{"error": msg, "code": code})
				return
			}
			writeJSON(w, 502, map[string]string{"error": err.Error(), "code": "upstream_error"})
			return
		}
		writeJSON(w, 200, result)
	})
	web, _ := fs.Sub(assets, "web")
	app, appErr := fs.Sub(web, "app")
	if appErr == nil {
		mux.Handle("/assets/", http.FileServer(http.FS(app)))
	}
	verifyFiles := http.StripPrefix("/verify/", http.FileServer(http.FS(web)))
	mux.HandleFunc("/verify/", func(w http.ResponseWriter, r *http.Request) {
		if (r.URL.Path == "/verify/" || r.URL.Path == "/verify/index.html") && appErr == nil {
			if b, err := fs.ReadFile(app, "verify.html"); err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(b)
				return
			}
		}
		verifyFiles.ServeHTTP(w, r)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && appErr == nil {
			if b, err := fs.ReadFile(app, "index.html"); err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(b)
				return
			}
		}
		http.FileServer(http.FS(web)).ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if configErr != nil {
			http.Error(w, "部署来源配置无效", http.StatusServiceUnavailable)
			return
		}
		if !deployment.allows(r) {
			http.Error(w, "不允许的 Host 或跨站来源", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-store")
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' https: data:; media-src 'self' blob: https://hongguoduanju.com; connect-src 'self'; worker-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		if a.profileID == "" && strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/health" {
			a.profileRequestWithConfig(w, r, port, deployment)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
