package mcpserver

// 工具输入类型集中声明，JSON Schema 由 MCP SDK 从结构体标签自动生成。

type searchInput struct {
	Q     string `json:"q" jsonschema:"搜索词：应用 ID/名称、设备 IP/主机名、域名、对端 IP"`
	Kind  string `json:"kind,omitempty" jsonschema:"限定对象类别：app、device、domain、peer；省略表示全部"`
	Limit int    `json:"limit,omitempty" jsonschema:"每个类别最多返回条数，默认 8，最大 20"`
}

type sourcesInput struct {
	Sender string `json:"sender,omitempty" jsonschema:"仅返回指定 sender 数据源"`
}

type overviewInput struct {
	From         string `json:"from,omitempty" jsonschema:"开始时间，RFC3339（如 2026-12-16T08:00:00Z）；缺省为 to-24h"`
	To           string `json:"to,omitempty" jsonschema:"结束时间，RFC3339；缺省为当前 UTC 时间"`
	Sender       string `json:"sender,omitempty" jsonschema:"数据源 sender 过滤"`
	Dev          string `json:"dev,omitempty" jsonschema:"内网设备 IP 过滤"`
	IncludeTrend bool   `json:"include_trend,omitempty" jsonschema:"是否返回流量趋势，默认 false"`
	MaxPoints    int    `json:"max_points,omitempty" jsonschema:"趋势最多点数，默认 48，最大 144"`
}

type topInput struct {
	From   string `json:"from,omitempty" jsonschema:"开始时间，RFC3339；缺省为 to-24h"`
	To     string `json:"to,omitempty" jsonschema:"结束时间，RFC3339；缺省为当前 UTC 时间"`
	Dim    string `json:"dim,omitempty" jsonschema:"排名维度：app、domain、peer、dev；默认 app"`
	Metric string `json:"metric,omitempty" jsonschema:"排序指标：bytes、bytes_total、bytes_in、bytes_out、pkts、flows、conns、rate；默认 bytes"`
	Sort   string `json:"sort,omitempty" jsonschema:"自定义排序指标（可选，覆盖 metric）"`
	Order  string `json:"order,omitempty" jsonschema:"排序方向：desc 或 asc；默认 desc"`
	Sender string `json:"sender,omitempty" jsonschema:"数据源 sender 过滤"`
	Dev    string `json:"dev,omitempty" jsonschema:"内网设备 IP 过滤"`
	Search string `json:"search,omitempty" jsonschema:"按名称/键模糊过滤"`
	Page   int    `json:"page,omitempty" jsonschema:"页码，从 1 开始，默认 1，最大 10"`
	Limit  int    `json:"limit,omitempty" jsonschema:"每页条数，默认 10，最大 50"`
}

type sessionsInput struct {
	From         string `json:"from,omitempty" jsonschema:"开始时间，RFC3339；缺省为 to-24h"`
	To           string `json:"to,omitempty" jsonschema:"结束时间，RFC3339；缺省为当前 UTC 时间"`
	Sender       string `json:"sender,omitempty" jsonschema:"数据源 sender 过滤"`
	Dev          string `json:"dev,omitempty" jsonschema:"内网设备 IP 过滤"`
	Peer         string `json:"peer,omitempty" jsonschema:"对端 IP 过滤"`
	Domain       string `json:"domain,omitempty" jsonschema:"域名过滤"`
	AppID        int64  `json:"app_id,omitempty" jsonschema:"应用 ID 过滤（仅数字 ID，可先用 search 解析）"`
	Proto        int    `json:"proto,omitempty" jsonschema:"协议号过滤"`
	Sport        int    `json:"sport,omitempty" jsonschema:"源端口过滤"`
	Dport        int    `json:"dport,omitempty" jsonschema:"目的端口过滤"`
	IfName       string `json:"ifname,omitempty" jsonschema:"接口名过滤"`
	FlowID       string `json:"flow_id,omitempty" jsonschema:"流 ID 过滤"`
	CloseReason  string `json:"close_reason,omitempty" jsonschema:"关闭原因过滤"`
	AppSource    string `json:"app_source,omitempty" jsonschema:"应用识别来源过滤"`
	DomainSource string `json:"domain_source,omitempty" jsonschema:"域名识别来源过滤"`
	VLAN         int    `json:"vlan,omitempty" jsonschema:"VLAN 过滤"`
	MinBytes     int64  `json:"min_bytes,omitempty" jsonschema:"最小总字节数过滤"`
	Cursor       string `json:"cursor,omitempty" jsonschema:"分页游标，取自上一次响应的 meta.next_cursor"`
	Limit        int    `json:"limit,omitempty" jsonschema:"每页条数，默认 20，最大 50"`
}

type dnsInput struct {
	From       string `json:"from,omitempty" jsonschema:"开始时间，RFC3339；缺省为 to-24h"`
	To         string `json:"to,omitempty" jsonschema:"结束时间，RFC3339；缺省为当前 UTC 时间"`
	Sender     string `json:"sender,omitempty" jsonschema:"数据源 sender 过滤"`
	Dev        string `json:"dev,omitempty" jsonschema:"内网设备 IP 过滤"`
	QName      string `json:"qname,omitempty" jsonschema:"查询域名（默认模糊匹配）"`
	QNameExact bool   `json:"qname_exact,omitempty" jsonschema:"是否精确匹配 qname，默认 false"`
	AppID      int64  `json:"app_id,omitempty" jsonschema:"应用 ID 过滤（数字 ID）"`
	QType      int    `json:"qtype,omitempty" jsonschema:"DNS 查询类型过滤"`
	RCode      *int   `json:"rcode,omitempty" jsonschema:"DNS 响应码过滤，0-15；省略表示不过滤"`
	Direction  string `json:"direction,omitempty" jsonschema:"方向过滤：request/response"`
	Status     string `json:"status,omitempty" jsonschema:"状态过滤"`
	Cursor     string `json:"cursor,omitempty" jsonschema:"分页游标，取自上一次响应的 meta.next_cursor"`
	Limit      int    `json:"limit,omitempty" jsonschema:"每页条数，默认 20，最大 50"`
}

type trafficInput struct {
	From     string `json:"from,omitempty" jsonschema:"开始时间，RFC3339；缺省为 to-24h"`
	To       string `json:"to,omitempty" jsonschema:"结束时间，RFC3339；缺省为当前 UTC 时间"`
	Sender   string `json:"sender,omitempty" jsonschema:"数据源 sender 过滤"`
	Dev      string `json:"dev,omitempty" jsonschema:"内网设备 IP 过滤"`
	Dst      string `json:"dst,omitempty" jsonschema:"目的地址过滤"`
	FlowID   string `json:"flow_id,omitempty" jsonschema:"流 ID 过滤"`
	Kind     string `json:"kind,omitempty" jsonschema:"流量类型过滤（对应原 type）"`
	Action   string `json:"action,omitempty" jsonschema:"动作过滤"`
	Phase    string `json:"phase,omitempty" jsonschema:"阶段过滤"`
	Mode     string `json:"mode,omitempty" jsonschema:"模式过滤"`
	PolicyID int    `json:"policy_id,omitempty" jsonschema:"策略 ID 过滤"`
	Cursor   string `json:"cursor,omitempty" jsonschema:"分页游标，取自上一次响应的 meta.next_cursor"`
	Limit    int    `json:"limit,omitempty" jsonschema:"每页条数，默认 20，最大 50"`
}

type profileInput struct {
	Kind       string   `json:"kind" jsonschema:"画像类型：device、app、domain、peer"`
	Key        string   `json:"key" jsonschema:"画像键：device 为内网 IP，app 为应用 ID，domain 为域名，peer 为对端 IP"`
	From       string   `json:"from,omitempty" jsonschema:"开始时间，RFC3339；缺省为 to-24h"`
	To         string   `json:"to,omitempty" jsonschema:"结束时间，RFC3339；缺省为当前 UTC 时间"`
	Sender     string   `json:"sender,omitempty" jsonschema:"数据源 sender 过滤"`
	Sections   []string `json:"sections,omitempty" jsonschema:"只返回指定 section key，最多 6 个；省略时默认前 3 个非 geo 区块"`
	MaxPoints  int      `json:"max_points,omitempty" jsonschema:"每条序列最多点数，默认 48，范围 2-144"`
	IncludeGeo bool     `json:"include_geo,omitempty" jsonschema:"是否额外包含 geo 区块；默认 false"`
}

type assetsInput struct {
	Sender string `json:"sender,omitempty" jsonschema:"数据源 sender 过滤"`
	Search string `json:"search,omitempty" jsonschema:"匹配 IP、主机名、MAC"`
	Limit  int    `json:"limit,omitempty" jsonschema:"返回条数，默认 50，最大 200"`
}
