package store

import (
	"context"
	"testing"
)

func TestIntegrationSearchObjects(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	ts := fixtureReceived
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := st.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("准备搜索数据失败: %v", err)
		}
	}
	exec(`INSERT INTO apps (app_id, name, name_zh, category, last_seen) VALUES (987654321, 'SearchProbe', '检索探针', '测试分类', $1)`, ts)
	exec(`INSERT INTO device_assets (sender, dev, hostname, mac, last_ts) VALUES ('itest-search', '10.9.8.7', 'search-host', 'aa:bb:cc:dd:ee:ff', $1)`, ts)
	exec(`INSERT INTO domains (domain, app_id, app_name, last_seen) VALUES ('search-probe.example.com', 987654321, 'SearchProbe', $1)`, ts)
	exec(`INSERT INTO peer_geo (sender, peer, country, province, city, isp, last_ts) VALUES ('itest-search', '203.0.113.9', '中国', '测试省', '测试市', '测试运营商', $1)`, ts)

	cases := []struct {
		q, kind, key string
	}{
		{"检索探针", "app", "987654321"},
		{"search-host", "device", "10.9.8.7"},
		{"search-probe", "domain", "search-probe.example.com"},
		{"203.0.113", "peer", "203.0.113.9"},
	}
	for _, tc := range cases {
		items, err := st.SearchObjects(ctx, tc.q, 10)
		if err != nil {
			t.Fatalf("搜索 %q: %v", tc.q, err)
		}
		found := false
		for _, item := range items {
			if item.Kind == tc.kind && item.Key == tc.key {
				found = true
				if item.Title == "" || item.Subtitle == "" {
					t.Fatalf("搜索结果缺少标题/副标题: %+v", item)
				}
			}
		}
		if !found {
			t.Fatalf("搜索 %q 未找到 %s/%s: %+v", tc.q, tc.kind, tc.key, items)
		}
	}
	if items, err := st.SearchObjects(ctx, "   ", 10); err != nil || len(items) != 0 {
		t.Fatalf("空关键词应返回空结果: %+v %v", items, err)
	}
	domainOnly, err := st.SearchObjects(ctx, "search", 10, "domain")
	if err != nil || len(domainOnly) == 0 {
		t.Fatalf("限定 domain 搜索失败: %+v %v", domainOnly, err)
	}
	for _, item := range domainOnly {
		if item.Kind != "domain" {
			t.Fatalf("限定 domain 却返回了 %s: %+v", item.Kind, item)
		}
	}
	for _, name := range []string{"检索探针", "searchprobe", "SearchProbe"} {
		id, ok, err := st.ResolveAppByName(ctx, name)
		if err != nil || !ok || id != 987654321 {
			t.Fatalf("应用名解析 %q 应按精确名称命中: id=%d ok=%v err=%v", name, id, ok, err)
		}
	}
	if _, ok, err := st.ResolveAppByName(ctx, "检索"); err != nil || ok {
		t.Fatalf("应用名解析不应命中部分名称: ok=%v err=%v", ok, err)
	}
}
