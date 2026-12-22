package model

import (
	"os"
	"path/filepath"
	"testing"
)

// 用 appdpi 的真实 NDJSON 样例验证解析：契约字段不能漂。
func TestParseRealFixture(t *testing.T) {
	dir := filepath.Join("..", "..", "tests", "fixtures", "real")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取 fixture: %v", err)
	}
	total := 0
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".jsonl" {
			continue
		}
		lines := readLines(t, filepath.Join(dir, e.Name()))
		for _, line := range lines {
			rec, err := ParseLine([]byte(line))
			if err != nil {
				t.Fatalf("%s 解析失败: %v\n%s", e.Name(), err, line)
			}
			if rec.Sender != "a1d23ca8e06b" {
				t.Fatalf("sender 解析错误: %q", rec.Sender)
			}
			if rec.Boot != 1796682553000 {
				t.Fatalf("boot 解析错误: %d", rec.Boot)
			}
			switch rec.Kind {
			case TypeMeta:
				if rec.Meta.Schema != 2 {
					t.Fatalf("meta.schema=%d", rec.Meta.Schema)
				}
				if rec.Meta.Sampling == nil || Deref(rec.Meta.Sampling.Flow) != 1 {
					t.Fatalf("meta.sampling 解析错误")
				}
				if len(rec.Meta.CapabilitiesByType["flow"]) == 0 {
					t.Fatalf("capabilities_by_type.flow 为空")
				}
			case TypeFlow:
				f := rec.Flow
				if f.BytesTotal == nil {
					t.Fatalf("flow bytes_total 缺失")
				}
				if got := Deref(f.BytesC2S) + Deref(f.BytesS2C); got != *f.BytesTotal {
					t.Fatalf("flow bytes_total=%d 与 c2s+s2c=%d 不一致", *f.BytesTotal, got)
				}
				if f.EndTS == nil || f.TCPState == nil {
					t.Fatalf("flow v2 字段缺失")
				}
			case TypeIP:
				if rec.IP.InBytes == nil {
					t.Fatalf("ip in_bytes 缺失")
				}
				// 契约里没有的字段不能凭空出现。
				if rec.IP.Mac != "" {
					t.Fatalf("mac 应为空，实际 %q", rec.IP.Mac)
				}
			}
			total++
		}
	}
	if total < 15 {
		t.Fatalf("fixture 记录太少: %d", total)
	}
}

func TestParseRejects(t *testing.T) {
	cases := []string{
		``,
		`{`,
		`{"v":1,"t":"nope","seq":1,"ts":1730000000,"sender":"x","boot":1}`,
		`{"v":2,"t":"ip","seq":1,"ts":1730000000,"sender":"x","boot":1}`,
		`{"v":1,"t":"ip","seq":1,"ts":1730000000,"boot":1}`,
		`{"v":1,"t":"ip","seq":1,"ts":1730000000,"sender":"x"}`,
		`{"v":1,"t":"flow","seq":1,"ts":1730000000,"sender":"x","boot":1}`,
	}
	for _, c := range cases {
		if _, err := ParseLine([]byte(c)); err == nil {
			t.Fatalf("应拒绝: %s", c)
		}
	}
}

// 缺失字段与 0 必须能区分：JSON 里没有 in_bytes 时指针为 nil。
func TestMissingIsNotZero(t *testing.T) {
	line := `{"v":1,"t":"ip","seq":2,"ts":1730000000,"sender":"x","boot":1,"dev":"192.0.2.1","in_bytes":0}`
	rec, err := ParseLine([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	if rec.IP.InBytes == nil || *rec.IP.InBytes != 0 {
		t.Fatalf("in_bytes=0 应保留为指针 0")
	}
	if rec.IP.OutBytes != nil {
		t.Fatalf("缺失的 out_bytes 应为 nil")
	}
}

func readLines(t *testing.T, path string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			if i > start {
				out = append(out, b[start:i])
			}
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, b[start:])
	}
	return out
}

func TestParseTrafficCanonicalV2(t *testing.T) {
	line := `{"v":1,"t":"traffic","seq":7,"ts":1796762336,"sender":"probe","boot":1,` +
		`"schema":2,"time":"2026.12.09/05:00:00","phase":"hit","hit_ts":1796762336,` +
		`"flow_id":"0123456789abcdef","type":"ratelimit","action":"shape","mode":"enforce",` +
		`"policy_id":7,"rule_desc":"限速测试","sched":"全天","desc":"7/全天:限速测试",` +
		`"dev":"192.168.123.201","dst":"142.251.41.3","sport":40000,"dport":443,"proto":6,` +
		`"ipver":4,"ifname":"eth0","app_id":342,"app_name":"telegram","app_name_zh":"电报",` +
		`"app_category":"IM","app_cat_id":11,"app_flags":1,"app_source":"sni",` +
		`"domain":"web.telegram.org","domain_source":"sni","src_mac":"aa:bb:cc:dd:ee:ff",` +
		`"src_host":"test-host","country":"美国","province":"加利福尼亚州","city":"圣克拉拉",` +
		`"district":"圣克拉拉县","isp":"谷歌公司","asn":15169,"geo_iso":"US",` +
		`"geo_source":"geoip2","pipe":2,"pipe_name":"default","ttl_s":60,"pri":1,"tos":0,` +
		`"duration_ms":12345,"first_seen_ms":1000,"last_seen_ms":13345,` +
		`"bytes_c2s":123456,"bytes_s2c":654321,"pkts_c2s":100,"pkts_s2c":200,` +
		`"rtt_us":15000,"clnt_us":20000,"mss":1460,"retrans_c2s":1,"retrans_s2c":2,` +
		`"ja3_known":1,"tcp_state":1,"rulepack":"2026.12"}`
	rec, err := ParseLine([]byte(line))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	tr := rec.Traffic
	if tr == nil {
		t.Fatal("traffic 为空")
	}
	if tr.Phase != "hit" || tr.Action != "shape" || tr.District != "圣克拉拉县" {
		t.Fatalf("关键字段未解析: %+v", tr)
	}
	if tr.AppName != "telegram" || tr.AppCName != "电报" || tr.Domain != "web.telegram.org" {
		t.Fatalf("应用/域名字段未解析: %+v", tr)
	}
	if Deref(tr.BytesC2S)+Deref(tr.BytesS2C) != 777777 {
		t.Fatalf("双向字节解析错误: %+v", tr)
	}
}

func TestParseTrafficLegacyAppFallback(t *testing.T) {
	line := `{"v":1,"t":"traffic","seq":8,"ts":1796762336,"sender":"probe","boot":1,` +
		`"dev":"192.168.1.2","appname":"legacy","appcname":"旧名","desc":"old"}`
	rec, err := ParseLine([]byte(line))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if rec.Traffic.AppName != "legacy" || rec.Traffic.AppCName != "旧名" {
		t.Fatalf("旧字段兼容失败: %+v", rec.Traffic)
	}
}
