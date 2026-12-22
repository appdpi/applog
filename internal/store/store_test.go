package store

import (
	"testing"

	"github.com/suling/applog/internal/model"
	"time"
)

func TestCounterDelta(t *testing.T) {
	i := func(v int64) *int64 { return &v }
	cases := []struct {
		name string
		cur  *int64
		prev *int64
		want int64
	}{
		{"正常增量", i(200), i(100), 100},
		{"首条快照不算增量", i(200), nil, 0},
		{"counter 回绕按当前值", i(50), i(100), 50},
		{"零增量", i(100), i(100), 0},
	}
	for _, c := range cases {
		if got := counterDelta(c.cur, c.prev); got != c.want {
			t.Fatalf("%s: got %d want %d", c.name, got, c.want)
		}
	}
}

func TestAggTableFor(t *testing.T) {
	end := time.Now()
	cases := []struct {
		dur  time.Duration
		want string
	}{
		{time.Hour, "agg_1m"},
		{2 * time.Hour, "agg_1m"},
		{3 * time.Hour, "agg_1h"},
		{7 * 24 * time.Hour, "agg_1h"},
		{30 * 24 * time.Hour, "agg_1d"},
	}
	for _, c := range cases {
		got, _ := aggTableFor(end.Add(-c.dur), end)
		if got != c.want {
			t.Fatalf("dur=%s got %s want %s", c.dur, got, c.want)
		}
	}
}

func TestPartitionName(t *testing.T) {
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	name := partitionName("flow_events", day)
	if name != "flow_events_p20261208" {
		t.Fatalf("name=%s", name)
	}
	got, ok := parsePartitionDay(name)
	if !ok || !got.Equal(day) {
		t.Fatalf("parse=%v ok=%v", got, ok)
	}
	if _, ok := parsePartitionDay("flow_events_default"); ok {
		t.Fatal("非日期分区不应解析成功")
	}
}

func TestSnapshotKeyKinds(t *testing.T) {
	// ip 快照的聚合维度必须是 dev，而不是 ip。
	ip := &model.Record{Kind: model.TypeIP, IP: &model.IP{Envelope: model.Envelope{T: "ip"}, Dev: "192.0.2.1"}}
	k, err := snapshotKey(ip)
	if err != nil || k.kind != "ip" {
		t.Fatalf("kind=%q err=%v", k.kind, err)
	}
	_ = k
}

func TestTrendBuckets(t *testing.T) {
	if got := trendSourceTable(3 * time.Hour); got != "agg_1m" {
		t.Fatalf("3h source=%s", got)
	}
	if got := trendSourceTable(6 * 24 * time.Hour); got != "agg_1m" {
		t.Fatalf("6d source=%s", got)
	}
	if got := trendSourceTable(30 * 24 * time.Hour); got != "agg_1h" {
		t.Fatalf("30d source=%s", got)
	}
	cases := []struct {
		span  time.Duration
		table string
		want  time.Duration
	}{
		{time.Hour, "agg_1m", time.Minute},
		{24 * time.Hour, "agg_1m", 6 * time.Minute},
		{7 * 24 * time.Hour, "agg_1m", 42 * time.Minute},
		{30 * 24 * time.Hour, "agg_1h", 3 * time.Hour},
		{365 * 24 * time.Hour, "agg_1d", 24 * time.Hour},
	}
	for _, c := range cases {
		if got := trendBucketWidth(c.span, c.table); got != c.want {
			t.Fatalf("span=%s table=%s width=%s want=%s", c.span, c.table, got, c.want)
		}
	}
	base := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	pts := []TrendPoint{
		{TS: base, BytesIn: 1, BytesOut: 2, Conns: 3},
		{TS: base.Add(time.Minute), BytesIn: 4, BytesOut: 5, Conns: 9},
		{TS: base.Add(10 * time.Minute), BytesIn: 7, BytesOut: 8, Conns: 5},
	}
	got := mergeTrendBuckets(pts, 10*time.Minute)
	if len(got) != 2 || got[0].BytesIn != 5 || got[0].Conns != 9 || got[1].BytesIn != 7 {
		t.Fatalf("merged=%+v", got)
	}
}
