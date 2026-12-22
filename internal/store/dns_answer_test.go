package store

import (
	"testing"

	"github.com/suling/applog/internal/model"
)

func TestDNSAnswerIPsJSON(t *testing.T) {
	answers := []model.DNSAnswerIP{
		{IP: "2001:0db8:0000:0000:0000:0000:0000:0010", Country: "中国"},
		{IP: "2001:db8::10", Country: "美国"},
		{IP: " 203.0.113.2 "},
		{IP: ""},
		{IP: "not-an-ip"},
	}
	got, err := dnsAnswerIPsJSON(answers)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"ip":"2001:db8::10","country":"中国"},{"ip":"203.0.113.2"}]`
	if string(got) != want {
		t.Fatalf("answer_ips 规范化结果=%s，期望 %s", got, want)
	}
	if got, err := dnsAnswerIPsJSON(nil); err != nil || got != nil {
		t.Fatalf("空 answer_ips 应写 NULL: %s %v", got, err)
	}
}

func TestLegacyDNSAnswerIPs(t *testing.T) {
	got := legacyDNSAnswerIPs(DNSRow{
		A: "203.0.113.10", ACountry: "中国", AProvince: "广东",
		AAAA: "2001:db8::10",
	})
	if len(got) != 2 || got[0].Country != "中国" || got[0].Province != "广东" {
		t.Fatalf("旧记录应答列表异常: %+v", got)
	}
	if got[1].IP != "2001:db8::10" || got[1].Country != "" {
		t.Fatalf("旧记录 AAAA 不应带 A 的地理: %+v", got)
	}
	if got := legacyDNSAnswerIPs(DNSRow{A: "203.0.113.10", AAAA: "203.0.113.10"}); len(got) != 1 {
		t.Fatalf("A/AAAA 相同应去重: %+v", got)
	}
}
