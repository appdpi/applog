// applog-mcp 是独立的只读 MCP 服务器进程。
// 不执行数据库迁移、管理员引导、维护任务或聚合重算；启动时只读取服务端点配置，
// 用于与 applog 主进程保持一致的查询排除口径。
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/suling/applog/internal/config"
	"github.com/suling/applog/internal/mcpserver"
	"github.com/suling/applog/internal/store"
)

func main() {
	cfg, err := config.LoadMCP()
	if err != nil {
		log.Fatalf("MCP 配置错误: %v", err)
	}
	logger := log.New(os.Stderr, "", log.LstdFlags|log.LUTC)

	openCtx, cancelOpen := context.WithTimeout(context.Background(), 15*time.Second)
	st, err := store.Open(openCtx, store.Options{
		DSN:      cfg.DSN,
		MaxConns: cfg.MaxConns,
	})
	cancelOpen()
	if err != nil {
		logger.Fatalf("MCP 连接数据库失败: %v", err)
	}
	defer st.Close()

	if len(cfg.ServiceEndpoints) > 0 {
		st.SetIngestSink(cfg.ServiceEndpoints)
		logger.Printf("服务端点流量过滤: %v", cfg.ServiceEndpoints)
	} else {
		logger.Printf("警告: 未配置 APPLOG_SERVICE_ENDPOINTS，applog-mcp 不应用服务端点流量过滤")
	}

	mcpSrv, err := mcpserver.New(cfg, st, logger)
	if err != nil {
		logger.Fatalf("MCP 初始化失败: %v", err)
	}

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           mcpSrv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      150 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		logger.Printf("applog-mcp listening on %s (read-only, engine=timescaledb, origins=%d, rate=%d/min, max_span_days=%d)",
			cfg.Listen, len(cfg.AllowedOrigins), cfg.RateLimitPerMin, cfg.MaxSpanDays)
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatalf("MCP HTTP 服务异常: %v", err)
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			logger.Printf("MCP 优雅退出失败: %v", err)
		}
		if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Printf("MCP HTTP 退出: %v", err)
		}
	}
}
