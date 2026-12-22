// Package model 定义 appdpi 日志契约的 Go 表示。
//
// 所有可选数值字段都用指针：契约里“没有这个字段”和“字段值为 0”是两件事。
// capabilities 里未声明的字段在库里存 NULL，统计时不能当 0。
package model

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
)

// 记录类型。
const (
	TypeMeta    = "meta"
	TypeIP      = "ip"
	TypeApp     = "app"
	TypeDomain  = "domain"
	TypePeer    = "peer"
	TypeFlow    = "flow"
	TypeDNS     = "dns"
	TypeTraffic = "traffic"
)

// Envelope 是所有记录共有的信封字段。
type Envelope struct {
	V      int    `json:"v"`
	T      string `json:"t"`
	Seq    int64  `json:"seq"`
	TS     int64  `json:"ts"` // epoch 秒
	Sender string `json:"sender"`
	Boot   int64  `json:"boot"` // epoch 毫秒
}

// Sampling 来自 meta.sampling：1/N 采样率与 flow 最小字节过滤。
type Sampling struct {
	Flow         *int   `json:"flow,omitempty"`
	DNS          *int   `json:"dns,omitempty"`
	FlowMinBytes *int64 `json:"flow_min_bytes,omitempty"`
}

// Meta 是启动时/能力变化时发送的元信息。
type Meta struct {
	Envelope
	Schema             int                 `json:"schema"`
	Engine             string              `json:"engine"`
	Rulepack           string              `json:"rulepack"`
	AppsLoaded         *int64              `json:"apps_loaded,omitempty"`
	RulesLoaded        *int64              `json:"rules_loaded,omitempty"`
	AppTopN            *int                `json:"app_top_n,omitempty"`
	Types              map[string]string   `json:"types,omitempty"`
	Capabilities       []string            `json:"capabilities,omitempty"`
	CapabilitiesByType map[string][]string `json:"capabilities_by_type,omitempty"`
	Intervals          map[string]int      `json:"intervals,omitempty"`
	GeoIP              string              `json:"geoip,omitempty"`
	Sampling           *Sampling           `json:"sampling,omitempty"`
}

// IP 是 IP 流量快照（状态，累计计数器）。
type IP struct {
	Envelope
	Dev       string `json:"dev"`
	IPVer     *int   `json:"ipver,omitempty"`
	Conns     *int64 `json:"conns,omitempty"`
	InBytes   *int64 `json:"in_bytes,omitempty"`
	OutBytes  *int64 `json:"out_bytes,omitempty"`
	InPkts    *int64 `json:"in_pkts,omitempty"`
	OutPkts   *int64 `json:"out_pkts,omitempty"`
	InBps     *int64 `json:"in_bps,omitempty"`
	OutBps    *int64 `json:"out_bps,omitempty"`
	InBps1s   *int64 `json:"in_bps_1s,omitempty"`
	OutBps1s  *int64 `json:"out_bps_1s,omitempty"`
	InBps60s  *int64 `json:"in_bps_60s,omitempty"`
	OutBps60s *int64 `json:"out_bps_60s,omitempty"`
	// 采集端自上次外发以来的 1 秒窗口峰值；未上报时省略
	InBpsMax     *int64 `json:"in_bps_max,omitempty"`
	OutBpsMax    *int64 `json:"out_bps_max,omitempty"`
	Rate1sValid  *int   `json:"rate_1s_valid,omitempty"`
	Rate60sValid *int   `json:"rate_60s_valid,omitempty"`
	OnlineMs     *int64 `json:"online_ms,omitempty"`
	Live         *int   `json:"live,omitempty"`
	Hostname     string `json:"hostname,omitempty"`
	TopApp       *int64 `json:"top_app,omitempty"`
	TopAppName   string `json:"top_app_name,omitempty"`
	TopAppBytes  *int64 `json:"top_app_bytes,omitempty"`
	AppBytes     *int64 `json:"app_bytes,omitempty"`
	Vlan         *int   `json:"vlan,omitempty"`
	Bridge       string `json:"bridge,omitempty"`
	Mac          string `json:"mac,omitempty"`
	Vendor       string `json:"vendor,omitempty"`
	InBlacklist  *int   `json:"inblacklist,omitempty"`
	Trunc        *int   `json:"trunc,omitempty"`
}

// App 是设备×应用快照（状态，累计计数器）。
type App struct {
	Envelope
	Dev         string `json:"dev"`
	IPVer       *int   `json:"ipver,omitempty"`
	AppID       int64  `json:"app_id"`
	AppName     string `json:"app_name"`
	AppNameZh   string `json:"app_name_zh,omitempty"`
	AppCategory string `json:"app_category,omitempty"`
	AppCatID    *int   `json:"app_cat_id,omitempty"`
	AppFlags    *int   `json:"app_flags,omitempty"`
	Flows       *int64 `json:"flows,omitempty"`
	Conns       *int64 `json:"conns,omitempty"`
	Bytes       *int64 `json:"bytes,omitempty"`
	Pkts        *int64 `json:"pkts,omitempty"`
}

// Domain 是全局域名快照（状态）。
type Domain struct {
	Envelope
	Domain      string `json:"domain"`
	AppID       *int64 `json:"app_id,omitempty"`
	AppName     string `json:"app_name,omitempty"`
	AppCategory string `json:"app_category,omitempty"`
	AppCatID    *int   `json:"app_cat_id,omitempty"`
	Hits        *int64 `json:"hits,omitempty"`
	Conns       *int64 `json:"conns,omitempty"`
	URLLive     *int   `json:"url_live,omitempty"`
	Bytes       *int64 `json:"bytes,omitempty"`
	Trunc       *int   `json:"trunc,omitempty"`
}

// Peer 是 (dev, peer, app) 快照（状态）。
type Peer struct {
	Envelope
	Dev         string `json:"dev"`
	Peer        string `json:"peer"`
	IPVer       *int   `json:"ipver,omitempty"`
	AppID       *int64 `json:"app_id,omitempty"`
	AppName     string `json:"app_name,omitempty"`
	AppCategory string `json:"app_category,omitempty"`
	AppCatID    *int   `json:"app_cat_id,omitempty"`
	Flows       *int64 `json:"flows,omitempty"`
	Conns       *int64 `json:"conns,omitempty"`
	InBytes     *int64 `json:"in_bytes,omitempty"`
	OutBytes    *int64 `json:"out_bytes,omitempty"`
	LastSeen    *int64 `json:"last_seen,omitempty"`
	Country     string `json:"country,omitempty"`
	Province    string `json:"province,omitempty"`
	City        string `json:"city,omitempty"`
	District    string `json:"district,omitempty"`
	ISP         string `json:"isp,omitempty"`
	GeoISO      string `json:"geo_iso,omitempty"`
	GeoSource   string `json:"geo_source,omitempty"`
}

// Flow 是会话事件（v2 字段）。
type Flow struct {
	Envelope
	Dev          string `json:"dev"`
	Peer         string `json:"peer"`
	IPVer        *int   `json:"ipver,omitempty"`
	Proto        *int   `json:"proto,omitempty"`
	Sport        *int   `json:"sport,omitempty"`
	Dport        *int   `json:"dport,omitempty"`
	AppID        *int64 `json:"app_id,omitempty"`
	AppName      string `json:"app_name,omitempty"`
	AppNameZh    string `json:"app_name_zh,omitempty"`
	AppCategory  string `json:"app_category,omitempty"`
	AppCatID     *int   `json:"app_cat_id,omitempty"`
	Domain       string `json:"domain,omitempty"`
	FlowID       string `json:"flow_id,omitempty"`
	AppSource    string `json:"app_source,omitempty"`
	DomainSource string `json:"domain_source,omitempty"`
	SNI          string `json:"sni,omitempty"`
	Host         string `json:"host,omitempty"`
	TLSVersion   *int   `json:"tls_version,omitempty"`
	VLAN         *int   `json:"vlan,omitempty"`
	CloseReason  string `json:"close_reason,omitempty"`
	PktsC2S      *int64 `json:"pkts_c2s,omitempty"`
	PktsS2C      *int64 `json:"pkts_s2c,omitempty"`
	BytesC2S     *int64 `json:"bytes_c2s,omitempty"`
	BytesS2C     *int64 `json:"bytes_s2c,omitempty"`
	BytesTotal   *int64 `json:"bytes_total,omitempty"`
	DurMs        *int64 `json:"dur_ms,omitempty"`
	FirstSeenMs  *int64 `json:"first_seen_ms,omitempty"`
	LastSeenMs   *int64 `json:"last_seen_ms,omitempty"`
	EndTS        *int64 `json:"end_ts,omitempty"`
	TCPState     *int   `json:"tcp_state,omitempty"`
	RTTUs        *int   `json:"rtt_us,omitempty"`
	ClntUs       *int   `json:"clnt_us,omitempty"`
	MSS          *int   `json:"mss,omitempty"`
	RetransC2S   *int   `json:"retrans_c2s,omitempty"`
	RetransS2C   *int   `json:"retrans_s2c,omitempty"`
	IfName       string `json:"ifname,omitempty"`
	Mac          string `json:"mac,omitempty"`
	Country      string `json:"country,omitempty"`
	Province     string `json:"province,omitempty"`
	City         string `json:"city,omitempty"`
	District     string `json:"district,omitempty"`
	ISP          string `json:"isp,omitempty"`
	ASN          *int64 `json:"asn,omitempty"`
	Trunc        *int   `json:"trunc,omitempty"`
}

// DNSAnswerIP 是 DNS response 的一条 A/AAAA 应答；地理字段只属于该 IP，
// 与 DNS 记录顶层的 resolver 地理无关。缺字段时省略，不能补成空串或 0。
type DNSAnswerIP struct {
	IP        string `json:"ip"`
	Country   string `json:"country,omitempty"`
	Province  string `json:"province,omitempty"`
	City      string `json:"city,omitempty"`
	District  string `json:"district,omitempty"`
	ISP       string `json:"isp,omitempty"`
	ASN       *int64 `json:"asn,omitempty"`
	GeoISO    string `json:"geo_iso,omitempty"`
	GeoSource string `json:"geo_source,omitempty"`
}

// DNS 是 DNS 查询事件。
type DNS struct {
	Envelope
	Dev          string        `json:"dev"`
	Peer         string        `json:"peer,omitempty"`
	QName        string        `json:"qname"`
	QType        *int          `json:"qtype,omitempty"`
	A            string        `json:"a,omitempty"`
	AppID        *int64        `json:"app_id,omitempty"`
	AppName      string        `json:"app_name,omitempty"`
	AppNameZh    string        `json:"app_name_zh,omitempty"`
	AppCategory  string        `json:"app_category,omitempty"`
	AppCatID     *int          `json:"app_cat_id,omitempty"`
	RCode        *int          `json:"rcode,omitempty"`
	Direction    string        `json:"direction,omitempty"`
	DNSID        *int          `json:"dns_id,omitempty"`
	QueryTS      *int64        `json:"query_ts,omitempty"`
	ElapsedMS    *int          `json:"elapsed_ms,omitempty"`
	Status       string        `json:"status,omitempty"`
	AnswersCount *int          `json:"answers_count,omitempty"`
	MinTTL       *int          `json:"min_ttl,omitempty"`
	AAAA         string        `json:"aaaa,omitempty"`
	AnswerIPs    []DNSAnswerIP `json:"answer_ips,omitempty"`
	CNAME        string        `json:"cname,omitempty"`
	QuerySize    *int          `json:"query_size,omitempty"`
	ResponseSize *int          `json:"response_size,omitempty"`
	TC           *int          `json:"tc,omitempty"`
	Mac          string        `json:"mac,omitempty"`
	Country      string        `json:"country,omitempty"`
	Province     string        `json:"province,omitempty"`
	City         string        `json:"city,omitempty"`
	District     string        `json:"district,omitempty"`
	ISP          string        `json:"isp,omitempty"`
	ASN          *int64        `json:"asn,omitempty"`
	Trunc        *int          `json:"trunc,omitempty"`
}

// Traffic 是策略命中事件（appdpi traffic schema=2，hit/end 成对）。
type Traffic struct {
	Envelope
	Schema       *int   `json:"schema,omitempty"`
	WallTime     string `json:"time,omitempty"`
	Phase        string `json:"phase,omitempty"`
	HitTS        *int64 `json:"hit_ts,omitempty"`
	FlowID       string `json:"flow_id,omitempty"`
	Kind         string `json:"type,omitempty"`
	Action       string `json:"action,omitempty"`
	Mode         string `json:"mode,omitempty"`
	PolicyID     *int   `json:"policy_id,omitempty"`
	RuleDesc     string `json:"rule_desc,omitempty"`
	Sched        string `json:"sched,omitempty"`
	Description  string `json:"desc,omitempty"`
	Dev          string `json:"dev"`
	Dst          string `json:"dst,omitempty"`
	Sport        *int   `json:"sport,omitempty"`
	Dport        *int   `json:"dport,omitempty"`
	Proto        *int   `json:"proto,omitempty"`
	IPVer        *int   `json:"ipver,omitempty"`
	IfName       string `json:"ifname,omitempty"`
	AppID        *int64 `json:"app_id,omitempty"`
	AppName      string `json:"app_name,omitempty"`
	AppCName     string `json:"app_name_zh,omitempty"`
	AppCategory  string `json:"app_category,omitempty"`
	AppCatID     *int   `json:"app_cat_id,omitempty"`
	AppFlags     *int   `json:"app_flags,omitempty"`
	AppSource    string `json:"app_source,omitempty"`
	Domain       string `json:"domain,omitempty"`
	DomainSource string `json:"domain_source,omitempty"`
	SrcMac       string `json:"src_mac,omitempty"`
	SrcHost      string `json:"src_host,omitempty"`
	Country      string `json:"country,omitempty"`
	Province     string `json:"province,omitempty"`
	City         string `json:"city,omitempty"`
	District     string `json:"district,omitempty"`
	ISP          string `json:"isp,omitempty"`
	ASN          *int64 `json:"asn,omitempty"`
	GeoISO       string `json:"geo_iso,omitempty"`
	GeoSource    string `json:"geo_source,omitempty"`
	Pipe         *int   `json:"pipe,omitempty"`
	PipeName     string `json:"pipe_name,omitempty"`
	TTLS         *int   `json:"ttl_s,omitempty"`
	Pri          *int   `json:"pri,omitempty"`
	TOS          *int   `json:"tos,omitempty"`
	DurationMS   *int64 `json:"duration_ms,omitempty"`
	FirstSeenMS  *int64 `json:"first_seen_ms,omitempty"`
	LastSeenMS   *int64 `json:"last_seen_ms,omitempty"`
	BytesC2S     *int64 `json:"bytes_c2s,omitempty"`
	BytesS2C     *int64 `json:"bytes_s2c,omitempty"`
	PktsC2S      *int64 `json:"pkts_c2s,omitempty"`
	PktsS2C      *int64 `json:"pkts_s2c,omitempty"`
	RTTUS        *int   `json:"rtt_us,omitempty"`
	ClntUS       *int   `json:"clnt_us,omitempty"`
	MSS          *int   `json:"mss,omitempty"`
	RetransC2S   *int   `json:"retrans_c2s,omitempty"`
	RetransS2C   *int   `json:"retrans_s2c,omitempty"`
	JA3Known     *int   `json:"ja3_known,omitempty"`
	TCPState     *int   `json:"tcp_state,omitempty"`
	Rulepack     string `json:"rulepack,omitempty"`
	// 兼容旧 appdpi traffic body 的字段名。
	LegacyAppName  string `json:"appname,omitempty"`
	LegacyAppCName string `json:"appcname,omitempty"`
}

// Record 是解析后的一条记录，按 Type 只会有一个具体指针非空。
type Record struct {
	Envelope
	Kind    string
	Meta    *Meta
	IP      *IP
	App     *App
	Domain  *Domain
	Peer    *Peer
	Flow    *Flow
	DNS     *DNS
	Traffic *Traffic
}

// Reject 是一条无法入库的记录（死信）。
type Reject struct {
	Line   string
	Reason string
	Sender string
	Boot   int64
	Type   string
	Seq    int64
}

// ParseLine 解析一行 NDJSON。只做语法与信封校验，时间范围由入库层判断。
func ParseLine(line []byte) (*Record, error) {
	line = []byte(strings.TrimSpace(string(line)))
	if len(line) == 0 {
		return nil, fmt.Errorf("空行")
	}
	var env Envelope
	if err := json.Unmarshal(line, &env); err != nil {
		return nil, fmt.Errorf("JSON 解析失败: %w", err)
	}
	if err := env.validate(); err != nil {
		return nil, err
	}
	rec := &Record{Envelope: env, Kind: env.T}
	switch env.T {
	case TypeMeta:
		var v Meta
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("meta 字段解析失败: %w", err)
		}
		rec.Meta = &v
	case TypeIP:
		var v IP
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("ip 字段解析失败: %w", err)
		}
		if v.Dev == "" {
			return nil, fmt.Errorf("ip 记录缺少 dev")
		}
		rec.IP = &v
	case TypeApp:
		var v App
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("app 字段解析失败: %w", err)
		}
		if v.Dev == "" {
			return nil, fmt.Errorf("app 记录缺少 dev")
		}
		if v.AppID == 0 {
			return nil, fmt.Errorf("app 记录缺少 app_id")
		}
		rec.App = &v
	case TypeDomain:
		var v Domain
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("domain 字段解析失败: %w", err)
		}
		if v.Domain == "" {
			return nil, fmt.Errorf("domain 记录缺少 domain")
		}
		rec.Domain = &v
	case TypePeer:
		var v Peer
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("peer 字段解析失败: %w", err)
		}
		if v.Dev == "" || v.Peer == "" {
			return nil, fmt.Errorf("peer 记录缺少 dev/peer")
		}
		rec.Peer = &v
	case TypeFlow:
		var v Flow
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("flow 字段解析失败: %w", err)
		}
		if v.Dev == "" {
			return nil, fmt.Errorf("flow 记录缺少 dev")
		}
		rec.Flow = &v
	case TypeDNS:
		var v DNS
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("dns 字段解析失败: %w", err)
		}
		if v.QName == "" {
			return nil, fmt.Errorf("dns 记录缺少 qname")
		}
		rec.DNS = &v
	case TypeTraffic:
		var v Traffic
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("traffic 字段解析失败: %w", err)
		}
		if v.Dev == "" {
			return nil, fmt.Errorf("traffic 记录缺少 dev")
		}
		if v.AppName == "" {
			v.AppName = v.LegacyAppName
		}
		if v.AppCName == "" {
			v.AppCName = v.LegacyAppCName
		}
		if v.Description == "" {
			v.Description = v.RuleDesc
		}
		rec.Traffic = &v
	default:
		return nil, fmt.Errorf("未知记录类型 %q", env.T)
	}
	return rec, nil
}

func (e Envelope) validate() error {
	if e.V != 1 {
		return fmt.Errorf("不支持的 schema 版本 v=%d", e.V)
	}
	if e.T == "" {
		return fmt.Errorf("缺少记录类型 t")
	}
	if e.Sender == "" {
		return fmt.Errorf("缺少 sender")
	}
	if e.Boot <= 0 {
		return fmt.Errorf("缺少 boot")
	}
	if e.Seq < 0 {
		return fmt.Errorf("seq 非法: %d", e.Seq)
	}
	if e.TS <= 0 {
		return fmt.Errorf("缺少 ts")
	}
	return nil
}

// TSOf 返回记录时间的 time.Time（UTC）。
func (r *Record) TSOf() time.Time { return time.Unix(r.TS, 0).UTC() }

// EnvelopeOf 返回具体记录的信封。
func (r *Record) EnvelopeOf() Envelope { return r.Envelope }

// SamplingOf 返回 meta 的采样声明；非 meta 记录返回 nil。
func (r *Record) SamplingOf() *Sampling {
	if r.Meta == nil {
		return nil
	}
	return r.Meta.Sampling
}

func Int64Ptr(v int64) *int64 { return &v }
func IntPtr(v int) *int       { return &v }

// Deref 是查询/展示用的空安全取值。
func Deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// SanitizeRecord 在入库前统一清理字符串字段：
// PostgreSQL 的 text 不接受 0x00（NUL），部分采集端会混入或在 JSON 里用 \u0000 转义，
// 一旦有脏字节会让整批（含死信）写入失败并返回 503。
func SanitizeRecord(rec *Record) {
	if rec == nil {
		return
	}
	sanitizeValue(reflect.ValueOf(rec))
}

func sanitizeString(value string) string {
	clean := strings.ReplaceAll(value, "\x00", "")
	if !utf8.ValidString(clean) {
		clean = strings.ToValidUTF8(clean, "")
	}
	return clean
}

func sanitizeValue(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			sanitizeValue(v.Elem())
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !v.Field(i).CanSet() {
				continue
			}
			sanitizeValue(v.Field(i))
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			sanitizeValue(v.Index(i))
		}
	case reflect.String:
		if v.CanSet() {
			v.SetString(sanitizeString(v.String()))
		}
	}
}
