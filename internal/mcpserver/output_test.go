package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/suling/applog/internal/store"
)

func TestParseRange(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	from, to, err := parseRange(now, "", "", 7)
	if err != nil {
		t.Fatal(err)
	}
	if !to.Equal(now) || !from.Equal(now.Add(-24*time.Hour)) {
		t.Fatalf("defaults from=%v to=%v", from, to)
	}
	from, to, err = parseRange(now, "2026-12-14T08:00:00+08:00", "2026-12-14 12:00:00", 7)
	if err != nil {
		t.Fatal(err)
	}
	if from.Format(time.RFC3339) != "2026-12-14T00:00:00Z" || to.Format(time.RFC3339) != "2026-12-14T12:00:00Z" {
		t.Fatalf("from=%v to=%v", from, to)
	}
	if _, _, err := parseRange(now, "2026-12-16T00:00:00Z", "2026-12-16T00:00:00Z", 7); err == nil {
		t.Fatal("from == to 应报错")
	}
	if _, _, err := parseRange(now, "2026-12-01T00:00:00Z", "2026-12-16T00:00:00Z", 7); err == nil {
		t.Fatal("超过跨度应报错")
	}
	if _, _, err := parseRange(now, "bad", "", 7); err == nil {
		t.Fatal("非法时间应报错")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	ts := time.Date(2026, 12, 16, 8, 9, 10, 123456789, time.UTC)
	cur := encodeCursor(ts, 42)
	gotTS, gotID, err := decodeCursor(cur)
	if err != nil {
		t.Fatal(err)
	}
	if !gotTS.Equal(ts) || gotID != 42 {
		t.Fatalf("ts=%v id=%d", gotTS, gotID)
	}
	if got, id, err := decodeCursor(""); err != nil || !got.IsZero() || id != 0 {
		t.Fatalf("empty cursor: %v %v %v", got, id, err)
	}
	for _, bad := range []string{"not-base64", "MTIz", "MTow"} {
		if _, _, err := decodeCursor(bad); err == nil {
			t.Fatalf("cursor %q 应报错", bad)
		}
	}
}

func TestNormalizeLimit(t *testing.T) {
	if v, err := normalizeLimit(0, 20, 50); err != nil || v != 20 {
		t.Fatalf("v=%d err=%v", v, err)
	}
	if v, err := normalizeLimit(999, 20, 50); err != nil || v != 50 {
		t.Fatalf("v=%d err=%v", v, err)
	}
	if _, err := normalizeLimit(-1, 20, 50); err == nil {
		t.Fatal("负 limit 应报错")
	}
}

func TestFitToolOutputBudget(t *testing.T) {
	rows := make([]map[string]any, 100)
	for i := range rows {
		rows[i] = map[string]any{"key": i, "label": strings.Repeat("x", 200)}
	}
	out := ToolOutput{Data: map[string]any{"rows": rows}, Meta: ResponseMeta{RowCount: len(rows)}}
	fitted := fitToolOutput(out, 4096)
	buf, err := json.Marshal(fitted)
	if err != nil {
		t.Fatal(err)
	}
	if len(buf) > 4096 {
		t.Fatalf("响应 %d 字节超过预算", len(buf))
	}
	if !fitted.Meta.Truncated || len(fitted.Meta.Warnings) == 0 {
		t.Fatalf("应标记 truncated 并附 warning: %+v", fitted.Meta)
	}
	small := ToolOutput{Data: map[string]any{"items": []string{"a", "b"}}}
	if got := fitToolOutput(small, 4096); got.Meta.Truncated {
		t.Fatal("未超限不应裁剪")
	}
}

func TestDownsample(t *testing.T) {
	rows := make([]int, 100)
	for i := range rows {
		rows[i] = i
	}
	got := downsample(rows, 10)
	if len(got) != 10 || got[0] != 0 || got[len(got)-1] != 99 {
		t.Fatalf("len=%d first=%d last=%d", len(got), got[0], got[len(got)-1])
	}
	for i := 1; i < len(got); i++ {
		if got[i] <= got[i-1] {
			t.Fatalf("非递增: %v", got)
		}
	}
	if got := downsample(rows, 1); len(got) != 1 || got[0] != 99 {
		t.Fatalf("max=1: %v", got)
	}
	if got := downsample([]int{1, 2, 3}, 10); len(got) != 3 {
		t.Fatalf("原样返回失败: %v", got)
	}
}

func TestProfileSectionSelectionAndTrim(t *testing.T) {
	sections := []store.ProfileSection{
		{Key: "device-apps", Title: "应用构成", Type: "bar"},
		{Key: "device-trend", Title: "趋势", Type: "line", Series: []store.ProfileSeries{{
			Key: "bytes", Points: make([]store.ProfilePoint, 100),
		}}},
		{Key: "device-geo", Title: "地理", Type: "geo", Geo: &store.ProfileGeo{
			Scopes: map[string]store.ProfileGeoView{"world": {Rows: make([]store.ProfileGeoRow, 100)}},
		}},
		{Key: "device-ports", Title: "端口", Type: "bar", Rows: make([]store.ProfileRow, 100)},
		{Key: "device-extra", Title: "额外", Type: "bar"},
	}
	sel, warnings := selectProfileSections(sections, nil, false)
	if len(sel) != 3 {
		t.Fatalf("默认应选 3 个非 geo 区块，实际 %d: %v", len(sel), sel)
	}
	for _, sec := range sel {
		if sec.Key == "device-geo" {
			t.Fatal("默认不应包含 geo")
		}
	}
	if len(warnings) == 0 {
		t.Fatal("应提示有区块被省略")
	}
	sel, _ = selectProfileSections(sections, []string{"device-geo", "missing"}, false)
	if len(sel) != 0 {
		t.Fatalf("include_geo=false 时显式 geo 不应返回: %v", sel)
	}
	sel, _ = selectProfileSections(sections, []string{"device-geo"}, true)
	if len(sel) != 1 || sel[0].Key != "device-geo" {
		t.Fatalf("include_geo=true 应返回 geo: %v", sel)
	}

	trimmed, warnings := trimProfileSection(sections[1], 48, false)
	if len(trimmed.Series[0].Points) != 48 || len(warnings) == 0 {
		t.Fatalf("points=%d warnings=%v", len(trimmed.Series[0].Points), warnings)
	}
	trimmed, _ = trimProfileSection(sections[3], 48, false)
	if len(trimmed.Rows) != maxProfileRows {
		t.Fatalf("rows=%d", len(trimmed.Rows))
	}
	geo, truncated := trimProfileGeo(sections[2].Geo)
	if !truncated || len(geo.Scopes["world"].Rows) != maxProfileGeoRows {
		t.Fatalf("geo truncated=%v rows=%d", truncated, len(geo.Scopes["world"].Rows))
	}
	if trimmed, _ := trimProfileSection(sections[2], 48, false); trimmed.Geo != nil {
		t.Fatal("include_geo=false 应剔除 geo")
	}
}
