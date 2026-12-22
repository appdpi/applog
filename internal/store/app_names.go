package store

import (
	"context"
	"sync"
	"time"
)

// dns_events / 部分旧数据没有 app_name_zh 列，读取时用 flow_events 里的
// app_id → 中文名映射补齐。映射变化很慢，缓存 10 分钟。
var appZhCache struct {
	mu    sync.Mutex
	at    time.Time
	zh    map[int64]string
	title map[int64]string
}

const appZhTTL = 10 * time.Minute

// appNameZhMap 返回 app_id → 中文应用名（仅含有中文名的应用）。
func (s *Store) appNameZhMap(ctx context.Context) map[int64]string {
	zh, _ := s.loadAppNames(ctx)
	return zh
}

// appTitleMap 返回 app_id → 展示名：优先中文名，缺失时用英文名。
func (s *Store) appTitleMap(ctx context.Context) map[int64]string {
	_, title := s.loadAppNames(ctx)
	return title
}

func (s *Store) loadAppNames(ctx context.Context) (map[int64]string, map[int64]string) {
	appZhCache.mu.Lock()
	defer appZhCache.mu.Unlock()
	if appZhCache.zh != nil && time.Since(appZhCache.at) < appZhTTL {
		return appZhCache.zh, appZhCache.title
	}
	zh := map[int64]string{}
	title := map[int64]string{}
	rows, err := s.pool.Query(ctx, `SELECT app_id,
			COALESCE(max(CASE WHEN COALESCE(app_name_zh,'') <> '' THEN app_name_zh END),''),
			COALESCE(max(NULLIF(app_name_zh,'')), max(app_name), '')
		FROM flow_events WHERE app_id > 0 GROUP BY app_id`)
	if err != nil {
		// 查不到就退回缓存/空表，不阻塞主查询
		if appZhCache.zh != nil {
			return appZhCache.zh, appZhCache.title
		}
		return zh, title
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var nameZh, name string
		if rows.Scan(&id, &nameZh, &name) != nil {
			continue
		}
		if nameZh != "" {
			zh[id] = nameZh
		}
		if name != "" {
			title[id] = name
		}
	}
	appZhCache.zh, appZhCache.title, appZhCache.at = zh, title, time.Now()
	return zh, title
}

type devAsset struct {
	Hostname string
	Mac      string
}

// dev_assets 是每设备最新资产快照：主机名/MAC 由 ip 快照上报，
// flow/traffic 日志自身大多不带，读取时按 IP 补全。
var devAssetCache struct {
	mu sync.Mutex
	at time.Time
	m  map[string]devAsset
}

const devAssetTTL = 5 * time.Minute

func (s *Store) devAssetMap(ctx context.Context) map[string]devAsset {
	devAssetCache.mu.Lock()
	defer devAssetCache.mu.Unlock()
	if devAssetCache.m != nil && time.Since(devAssetCache.at) < devAssetTTL {
		return devAssetCache.m
	}
	m := map[string]devAsset{}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (dev) dev,
			COALESCE(hostname,''), COALESCE(mac,'')
		FROM device_assets ORDER BY dev, last_ts DESC`)
	if err != nil {
		if devAssetCache.m != nil {
			return devAssetCache.m
		}
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var dev string
		var a devAsset
		if rows.Scan(&dev, &a.Hostname, &a.Mac) == nil {
			m[dev] = a
		}
	}
	devAssetCache.m, devAssetCache.at = m, time.Now()
	return m
}
