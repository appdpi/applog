package config

import "testing"

func TestParseServiceEndpoints(t *testing.T) {
	endpoints, err := parseServiceEndpoints(" 192.168.1.10:8080, [fd00::10]:8081,192.168.1.10:8080 ")
	if err != nil {
		t.Fatalf("parseServiceEndpoints: %v", err)
	}
	if len(endpoints) != 2 {
		t.Fatalf("得到 %d 个端点，期望 2 个：%v", len(endpoints), endpoints)
	}
	if endpoints[0].IP != "192.168.1.10" || endpoints[0].Port != 8080 {
		t.Fatalf("第一个端点错误：%+v", endpoints[0])
	}
	if endpoints[1].IP != "fd00::10" || endpoints[1].Port != 8081 {
		t.Fatalf("第二个端点错误：%+v", endpoints[1])
	}
}

func TestParseServiceEndpointsRejectsInvalid(t *testing.T) {
	cases := []string{
		"applog.example.com:8080",
		"192.168.1.10",
		"192.168.1.10:0",
		"192.168.1.10:70000",
		"192.168.1.10:notaport",
	}
	for _, raw := range cases {
		if _, err := parseServiceEndpoints(raw); err == nil {
			t.Errorf("parseServiceEndpoints(%q) 应返回错误", raw)
		}
	}
}
