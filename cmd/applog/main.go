// applog 是 appdpi 日志的接收、存储与查询服务。
//
// 一个二进制同时承担 ingest、管理 API 与 /mcp 反向代理；自身只监听 HTTP，
// 如需 HTTPS 由部署环境按需提供反向代理。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/suling/applog/internal/api"
	"github.com/suling/applog/internal/config"
	"github.com/suling/applog/internal/ingest"
	"github.com/suling/applog/internal/mcpproxy"
	"github.com/suling/applog/internal/store"
)

func main() {
	time.Local = time.UTC // 服务端统一 UTC，API/日志不受宿主机时区影响
	var (
		listen  = flag.String("listen", "", "监听地址，默认 $APPLOG_LISTEN 或 :8080")
		dsn     = flag.String("dsn", "", "PostgreSQL DSN，默认 $APPLOG_DSN")
		webDir  = flag.String("web-dir", "", "前端 dist 目录，默认 $APPLOG_WEB_DIR 或 web/dist")
		noServe = flag.Bool("migrate-only", false, "只执行迁移和分区维护，然后退出")
	)
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("配置错误: %v", err)
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	if *dsn != "" {
		cfg.DSN = *dsn
	}
	if *webDir != "" {
		cfg.WebDir = *webDir
	}
	log.Printf("applog 启动: listen=%s dsn=%s web=%s storage=timescaledb snapshot_kinds=%s",
		cfg.Listen, redactDSN(cfg.DSN), cfg.WebDir, cfg.SnapshotKinds)
	if cfg.IngestToken == "" {
		log.Printf("警告: APPLOG_INGEST_TOKEN 为空，/v1/ingest 不校验 Bearer token（仅建议开发环境）")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st, err := store.Open(ctx, store.Options{
		DSN:                   cfg.DSN,
		RetentionFlowDays:     cfg.RetentionFlowDays,
		RetentionSnapshotDays: cfg.RetentionSnapshotDays,
		SnapshotKinds:         cfg.SnapshotKinds,
	})
	if err != nil {
		log.Fatalf("连接数据库失败: %v", err)
	}
	defer st.Close()
	// 端点必须在维护任务与 HTTP 服务启动前就绪，避免增量刷新用空端点写聚合。
	setServiceEndpoints(cfg, st)
	if err := st.Migrate(ctx); err != nil {
		log.Fatalf("迁移失败: %v", err)
	}
	columnstoreDays := cfg.ColumnstoreAfterDays
	if stored, ok, err := st.StoredColumnstoreSettings(ctx); err != nil {
		log.Fatalf("读取 TimescaleDB 列存设置失败: %v", err)
	} else if ok {
		columnstoreDays = stored.AfterDays
	}
	if err := st.EnsureTimescaleColumnstore(ctx, columnstoreDays); err != nil {
		log.Fatalf("配置 TimescaleDB 列存失败: %v", err)
	}
	if err := st.EnsureBootstrapAdmin(ctx, cfg.AdminUser, cfg.AdminPass); err != nil {
		log.Fatalf("初始化管理员失败: %v", err)
	}
	if err := st.Maintain(ctx, time.Now().UTC()); err != nil {
		log.Fatalf("初始化分区失败: %v", err)
	}
	if *noServe {
		log.Printf("迁移完成")
		return
	}
	go st.RunMaintenance(ctx, cfg.MaintenanceEvery)

	mcpProxy, err := mcpproxy.New(cfg.MCPBackend)
	if err != nil {
		log.Fatalf("MCP 后端配置错误: %v", err)
	}
	mux := http.NewServeMux()
	go func() {
		bg, cancelSync := context.WithTimeout(ctx, 3*time.Minute)
		defer cancelSync()
		changed, rebuilt, err := st.EnsureServiceEndpointExclusion(bg)
		if err != nil {
			log.Printf("同步服务端点排除配置失败: %v", err)
			return
		}
		if !changed {
			return
		}
		if rebuilt {
			log.Printf("服务端点配置已变化，已重算近 7 天聚合")
		} else {
			log.Printf("服务端点配置已记录；当前排除开关未开启，未重算聚合")
		}
	}()
	ingest.New(st, cfg.IngestToken, cfg.MaxBodyBytes).Register(mux)
	apiSrv := api.New(cfg, st)
	apiSrv.Register(mux)
	go apiSrv.StartReportScheduler(ctx)
	mux.Handle("/mcp", mcpProxy.Handler())

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		code := http.StatusOK
		now := time.Now().UTC()
		body := map[string]any{"ok": true, "time": now, "storage_engine": string(st.Engine())}
		if ver, err := st.TimescaleVersion(r.Context()); err == nil && ver != "" {
			body["timescale_version"] = ver
		}
		if err := st.Ping(r.Context()); err != nil {
			code = http.StatusServiceUnavailable
			body = map[string]any{"ok": false, "error": err.Error()}
		} else if last, err := st.LastIngestAt(r.Context()); err == nil && !last.IsZero() {
			lag := int64(now.Sub(last).Seconds())
			body["last_ingest_at"] = last.UTC()
			body["ingest_lag_seconds"] = lag
			// 超过 10 分钟没有新数据视为采集断流
			body["ingest_stalled"] = lag > 600
		}
		mcpStatus := map[string]any{"ok": false}
		if status, _, err := mcpProxy.Health(r.Context()); err == nil && status == http.StatusOK {
			mcpStatus["ok"] = true
		}
		body["mcp"] = mcpStatus
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
	})
	mux.HandleFunc("GET /healthz/mcp", func(w http.ResponseWriter, r *http.Request) {
		status, body, err := mcpProxy.Health(r.Context())
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "service": "applog-mcp", "error": "MCP 后端不可用"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	})
	mux.Handle("/", api.SPAHandler(cfg.WebDir))

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           logRequests(mux),
		ReadHeaderTimeout: 10 * time.Second,
		// ingest 可能传较大的 gzip 批量，读超时放宽。
		ReadTimeout: 120 * time.Second,
		// /mcp 代理的后端查询超时最高 120s，写超时留出余量。
		WriteTimeout: 150 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		log.Printf("HTTP 监听 %s", cfg.Listen)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务失败: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Printf("收到退出信号，正在关闭")
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
	log.Printf("已退出")
}

// setServiceEndpoints 优先使用采集端视角的显式配置；未配置时仅在开发环境
// 回退到本机监听端口与本机 IP，容器部署应显式设置 APPLOG_SERVICE_ENDPOINTS。
func setServiceEndpoints(cfg config.Config, st *store.Store) {
	if len(cfg.ServiceEndpoints) > 0 {
		st.SetIngestSink(cfg.ServiceEndpoints)
		log.Printf("服务端点流量过滤: %v", cfg.ServiceEndpoints)
		return
	}
	_, portText, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		log.Printf("警告: 无法从监听地址 %q 解析回退端口，服务端点流量过滤未启用", cfg.Listen)
		return
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		log.Printf("警告: 监听端口 %q 非法，服务端点流量过滤未启用", portText)
		return
	}
	ips := store.DetectLocalIPs()
	endpoints := make([]config.ServiceEndpoint, 0, len(ips))
	for _, ip := range ips {
		endpoints = append(endpoints, config.ServiceEndpoint{IP: ip, Port: port})
	}
	st.SetIngestSink(endpoints)
	log.Printf("警告: 未配置 APPLOG_SERVICE_ENDPOINTS，回退为本机端口 %d 和 IP %v；容器部署请显式配置", port, ips)
}

func redactDSN(dsn string) string {
	// 只隐藏 password 段，便于日志里定位库。
	if i := len(dsn); i > 0 {
		if j := indexByte(dsn, '@'); j > 0 {
			if k := lastIndexByte(dsn[:j], ':'); k > 0 {
				return dsn[:k+1] + "***" + dsn[j:]
			}
		}
	}
	return dsn
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func lastIndexByte(s string, c byte) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		if r.URL.Path != "/healthz" && r.URL.Path != "/healthz/mcp" {
			log.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap 允许 httputil.ReverseProxy 通过 http.ResponseController 访问底层连接能力。
func (s *statusWriter) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}
