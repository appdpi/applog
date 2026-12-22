package api

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/suling/applog/internal/store"
)

func TestNormalizeReportMetrics(t *testing.T) {
	if got := func() []string { v, _ := normalizeReportMetrics(nil); return v }(); !reflect.DeepEqual(got, allReportMetrics()) {
		t.Fatalf("空指标应回退全部: %v", got)
	}
	got, err := normalizeReportMetrics([]string{"policy,traffic", "traffic", " experience "})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{reportMetricTraffic, reportMetricExperience, reportMetricPolicy}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("指标=%v 期望=%v", got, want)
	}
	if _, err := normalizeReportMetrics([]string{"unknown"}); err == nil {
		t.Fatal("未知指标应报错")
	}
}

func TestParseReportMetricsParams(t *testing.T) {
	for _, raw := range []string{"", "{}", `{"metrics":[]}`} {
		got, err := parseReportMetricsParams(raw)
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if !reflect.DeepEqual(got, allReportMetrics()) {
			t.Fatalf("%q 应使用全部指标，得到 %v", raw, got)
		}
	}
	got, err := parseReportMetricsParams(`{"metrics":["policy","traffic"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{reportMetricTraffic, reportMetricPolicy}) {
		t.Fatalf("旧/新参数解析结果错误: %v", got)
	}
	if _, err := parseReportMetricsParams(`{"metrics":`); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
}

func TestFormatReportMarkdownTablesAndSelection(t *testing.T) {
	from := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	generated := to.Add(time.Minute)
	data := reportData{
		TopApps: store.TopResult{Total: 1, Rows: []store.TopRow{
			{Label: "A|B", BytesTotal: 123, Flows: 4},
		}},
		Experience: store.Experience{RTTP95: 47000, RetransRate: 0.02, Rows: []store.ExperienceRow{
			{Label: "C", RTTP95: 12000, RetransRate: 0.01, Flows: 2},
		}},
		Policy: store.TrafficIntel{Total: 5, Devices: 2, Policies: 3, DryRun: 1, PoliciesRows: []store.TrafficPolicyRow{
			{PolicyID: 12, Kind: "deny", Mode: "enforce", RuleDesc: "禁止访问", Hits: 5, Devices: 2},
		}},
	}
	text := formatReportMarkdown("日报", from, to, generated, []string{reportMetricTraffic, reportMetricPolicy}, data)
	for _, want := range []string{
		"# applog 报表",
		"- 任务：日报",
		"- 指标：应用流量、策略命中",
		"## 应用流量",
		"| 排名 | 应用 | 流量（bytes） | 流数 |",
		"| 1 | A\\|B | 123 | 4 |",
		"## 策略命中",
		"| 排名 | 策略 | 类型 | 模式 | 命中 | 设备 |",
		"| 1 | 禁止访问 | deny | enforce | 5 | 2 |",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("报表缺少 %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "## 网络体验") {
		t.Fatalf("未选择的指标不应输出:\n%s", text)
	}
}

func TestFormatReportMarkdownEmptySections(t *testing.T) {
	from := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	text := formatReportMarkdown("", from, from.Add(time.Hour), from.Add(time.Hour), allReportMetrics(), reportData{})
	for _, want := range []string{
		"| 排名 | 应用 | 流量（bytes） | 流数 |",
		"| 排名 | 应用 | RTT p95（ms） | 重传率 | 流数 |",
		"| 排名 | 策略 | 类型 | 模式 | 命中 | 设备 |",
		"当前窗口无应用流量记录。",
		"当前窗口无应用体验记录。",
		"当前窗口无策略命中记录。",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("空报表缺少 %q:\n%s", want, text)
		}
	}
}

func TestReportPreviewValidation(t *testing.T) {
	s := &Server{}
	cases := []struct {
		name   string
		target string
	}{
		{"非法指标", "/?from=2026-12-16T00:00:00Z&to=2026-12-17T00:00:00Z&metrics=bogus"},
		{"非法时间", "/?from=bad&to=2026-12-17T00:00:00Z"},
		{"反向时间", "/?from=2026-12-17T00:00:00Z&to=2026-12-16T00:00:00Z"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			s.handlePreviewReport(rec, httptest.NewRequest("GET", tc.target, nil))
			if rec.Code != 400 {
				t.Fatalf("状态码=%d 期望=400 body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}
