package mcpserver

import "sync"

// concurrencyGate 是动态限额的全局查询并发门控；每次 acquire 使用当次请求的限额。
type concurrencyGate struct {
	mu    sync.Mutex
	inUse int
}

func (g *concurrencyGate) tryAcquire(limit int) bool {
	if limit < 1 {
		limit = 1
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.inUse >= limit {
		return false
	}
	g.inUse++
	return true
}

func (g *concurrencyGate) release() {
	g.mu.Lock()
	if g.inUse > 0 {
		g.inUse--
	}
	g.mu.Unlock()
}
