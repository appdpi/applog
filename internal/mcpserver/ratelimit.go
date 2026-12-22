package mcpserver

import (
	"sync"
	"time"
)

type rateWindow struct {
	start time.Time
	used  int
}

// tokenRateLimiter 是按 token 主体隔离的进程级固定窗口限流器；限额由每次请求的 MCP 设置提供。
type tokenRateLimiter struct {
	mu      sync.Mutex
	clients map[string]*rateWindow
}

func newTokenRateLimiter() *tokenRateLimiter {
	return &tokenRateLimiter{clients: map[string]*rateWindow{}}
}

// allow 返回是否放行及失败时建议的 Retry-After 秒数。
func (l *tokenRateLimiter) allow(key string, limit int, now time.Time) (bool, int) {
	if limit <= 0 {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.clients == nil {
		l.clients = map[string]*rateWindow{}
	}
	if len(l.clients) > 1024 {
		for k, w := range l.clients {
			if now.Sub(w.start) >= 2*time.Minute {
				delete(l.clients, k)
			}
		}
	}
	w := l.clients[key]
	if w == nil || w.start.IsZero() || now.Before(w.start) || now.Sub(w.start) >= time.Minute {
		w = &rateWindow{start: now}
		l.clients[key] = w
	}
	if w.used >= limit {
		remain := time.Minute - now.Sub(w.start)
		sec := int((remain + time.Second - 1) / time.Second)
		if sec < 1 {
			sec = 1
		}
		return false, sec
	}
	w.used++
	return true, 0
}
