package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/suling/applog/internal/config"
	"github.com/suling/applog/internal/store"
)

const (
	maxToolPage           = 10
	maxProfileRows        = 20
	maxProfileScatterRows = 30
	maxProfileGeoRows     = 30
	maxProfileGeoTop      = 3
	maxDefaultProfileSecs = 3
	maxExplicitSections   = 6
)

func boolPtr(v bool) *bool { return &v }

func readOnlyAnnotations(title string) *sdk.ToolAnnotations {
	return &sdk.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  true,
		OpenWorldHint:   boolPtr(false),
	}
}

func (s *Server) registerTools(srv *sdk.Server, enabled map[string]bool) {
	if enabled[config.MCPToolSearchObjects] {
		sdk.AddTool(srv, &sdk.Tool{
			Name:        config.MCPToolSearchObjects,
			Description: "搜索 applog 中已有画像的对象（应用、设备、域名、对端），用于把用户输入解析为画像 key。只读。",
			Annotations: readOnlyAnnotations("搜索 applog 对象"),
		}, s.handleSearch)
	}
	if enabled[config.MCPToolGetSources] {
		sdk.AddTool(srv, &sdk.Tool{
			Name:        config.MCPToolGetSources,
			Description: "列出已上报的 applog 数据源（sender）、引擎和最近入库时间，用于确认可用数据源与采集新鲜度。只读。",
			Annotations: readOnlyAnnotations("查看 applog 数据源"),
		}, s.handleSources)
	}
	if enabled[config.MCPToolGetOverview] {
		sdk.AddTool(srv, &sdk.Tool{
			Name:        config.MCPToolGetOverview,
			Description: "返回指定时间范围内总览 KPI、Top 5 应用/域名/对端/设备与协议分类；可选返回降采样趋势。时间缺省最近 24h。只读。",
			Annotations: readOnlyAnnotations("查看 applog 总览"),
		}, s.handleOverview)
	}
	if enabled[config.MCPToolTop] {
		sdk.AddTool(srv, &sdk.Tool{
			Name:        config.MCPToolTop,
			Description: "按 app/domain/peer/dev 对 flow 事件排名，指标支持 bytes/bytes_in/bytes_out/pkts/flows/conns/rate。只读；分页最大 10 页。",
			Annotations: readOnlyAnnotations("查看 applog Top 排名"),
		}, s.handleTop)
	}
	if enabled[config.MCPToolListSessions] {
		sdk.AddTool(srv, &sdk.Tool{
			Name:        config.MCPToolListSessions,
			Description: "列出 flow 会话（session）明细，支持过滤与 keyset 游标分页，默认最近 24h、20 条，最大 50 条。只读。",
			Annotations: readOnlyAnnotations("查询 applog 会话"),
		}, s.handleSessions)
	}
	if enabled[config.MCPToolListDNS] {
		sdk.AddTool(srv, &sdk.Tool{
			Name:        config.MCPToolListDNS,
			Description: "列出 DNS 日志明细，支持域名、类型、响应码等过滤与 keyset 游标分页，默认最近 24h、20 条，最大 50 条。只读。",
			Annotations: readOnlyAnnotations("查询 applog DNS"),
		}, s.handleDNS)
	}
	if enabled[config.MCPToolListTraffic] {
		sdk.AddTool(srv, &sdk.Tool{
			Name:        config.MCPToolListTraffic,
			Description: "列出 traffic 日志明细（策略命中/拒绝等），支持过滤与 keyset 游标分页，默认最近 24h、20 条，最大 50 条。只读。",
			Annotations: readOnlyAnnotations("查询 applog traffic"),
		}, s.handleTraffic)
	}
	if enabled[config.MCPToolGetProfile] {
		sdk.AddTool(srv, &sdk.Tool{
			Name:        config.MCPToolGetProfile,
			Description: "返回单个 device/app/domain/peer 的画像（身份、KPI、区块、趋势/构成），默认最近 24h、前 3 个非 geo 区块、每序列最多 48 点。只读。",
			Annotations: readOnlyAnnotations("查看 applog 画像"),
		}, s.handleProfile)
	}
	if enabled[config.MCPToolListAssets] {
		sdk.AddTool(srv, &sdk.Tool{
			Name:        config.MCPToolListAssets,
			Description: "列出设备资产（IP/主机名/MAC/在线与流量快照），默认 50 条、最大 200；无分页游标，达上限时以 meta.truncated 提示。只读。",
			Annotations: readOnlyAnnotations("查询 applog 设备资产"),
		}, s.handleAssets)
	}
}

func (s *Server) emit(ctx context.Context, out ToolOutput, start time.Time) ToolOutput {
	settings := s.runtimeSettings(ctx)
	out.Meta.QueryMS = time.Since(start).Milliseconds()
	return fitToolOutput(out, settings.MaxResponseBytes)
}

func setRangeMeta(meta *ResponseMeta, from, to time.Time) {
	meta.From = formatTime(from)
	meta.To = formatTime(to)
}

func (s *Server) aggregateMaxDays(settings config.MCPRuntimeSettings) int {
	d := settings.MaxSpanDays * 4
	if d > 30 {
		d = 30
	}
	if d < 1 {
		d = 1
	}
	return d
}

func (s *Server) handleSearch(ctx context.Context, _ *sdk.CallToolRequest, in searchInput) (*sdk.CallToolResult, ToolOutput, error) {
	start := time.Now()
	q := strings.TrimSpace(in.Q)
	if q == "" {
		return nil, ToolOutput{}, errors.New("q 不能为空")
	}
	if utf8.RuneCountInString(q) > 128 {
		return nil, ToolOutput{}, errors.New("q 不能超过 128 个字符")
	}
	limit, err := normalizeLimit(in.Limit, 8, 20)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind != "" {
		switch kind {
		case "app", "device", "domain", "peer":
		default:
			return nil, ToolOutput{}, errors.New("kind 只支持 app、device、domain、peer")
		}
	}
	var items []store.SearchItem
	err = s.runQuery(ctx, "applog_search_objects", func(qctx context.Context) error {
		var qerr error
		if kind == "" {
			items, qerr = s.st.SearchObjects(qctx, q, limit)
		} else {
			items, qerr = s.st.SearchObjects(qctx, q, limit, kind)
		}
		return qerr
	})
	if err != nil {
		return nil, ToolOutput{}, err
	}
	if items == nil {
		items = []store.SearchItem{}
	}
	out := ToolOutput{
		Data: map[string]any{"items": items},
		Meta: ResponseMeta{RowCount: len(items), Limit: limit},
	}
	return nil, s.emit(ctx, out, start), nil
}

func (s *Server) handleSources(ctx context.Context, _ *sdk.CallToolRequest, in sourcesInput) (*sdk.CallToolResult, ToolOutput, error) {
	start := time.Now()
	sender := strings.TrimSpace(in.Sender)
	var devices []store.DeviceRow
	var last time.Time
	var tsVersion string
	var warnings []string
	err := s.runQuery(ctx, "applog_get_sources", func(qctx context.Context) error {
		rows, qerr := s.st.Devices(qctx)
		if qerr != nil {
			return qerr
		}
		devices = make([]store.DeviceRow, 0, len(rows))
		for _, row := range rows {
			if sender != "" && row.Sender != sender {
				continue
			}
			devices = append(devices, row)
		}
		last, qerr = s.st.LastIngestAt(qctx)
		if qerr != nil {
			return qerr
		}
		if s.st.Engine() == store.StorageEngineTimescale {
			tsVersion, qerr = s.st.TimescaleVersion(qctx)
			if qerr != nil {
				warnings = append(warnings, "无法读取 TimescaleDB 版本")
				tsVersion = ""
			}
		}
		return nil
	})
	if err != nil {
		return nil, ToolOutput{}, err
	}
	if sender != "" && len(devices) == 0 {
		warnings = append(warnings, fmt.Sprintf("未找到 sender=%q 的数据源", sender))
	}
	data := map[string]any{
		"sources": devices,
		"engine":  string(s.st.Engine()),
	}
	if tsVersion != "" {
		data["timescale_version"] = tsVersion
	}
	meta := ResponseMeta{Sender: sender, RowCount: len(devices)}
	if !last.IsZero() {
		meta.LastIngest = formatTime(last)
		lag := time.Since(last).Milliseconds()
		if lag < 0 {
			lag = 0
		}
		meta.IngestLagMS = &lag
	}
	for _, w := range warnings {
		addWarning(&meta, w)
	}
	return nil, s.emit(ctx, ToolOutput{Data: data, Meta: meta}, start), nil
}

func (s *Server) handleOverview(ctx context.Context, _ *sdk.CallToolRequest, in overviewInput) (*sdk.CallToolResult, ToolOutput, error) {
	start := time.Now()
	settings := s.runtimeSettings(ctx)
	from, to, err := parseRange(time.Now().UTC(), in.From, in.To, s.aggregateMaxDays(settings))
	if err != nil {
		return nil, ToolOutput{}, err
	}
	maxPoints := in.MaxPoints
	if maxPoints == 0 {
		maxPoints = 48
	}
	if maxPoints < 2 || maxPoints > 144 {
		return nil, ToolOutput{}, errors.New("max_points 需在 2..144")
	}
	sender := strings.TrimSpace(in.Sender)
	dev := strings.TrimSpace(in.Dev)
	var ov store.Overview
	err = s.runQuery(ctx, "applog_get_overview", func(qctx context.Context) error {
		var qerr error
		ov, qerr = s.st.Overview(qctx, from, to, sender, dev)
		return qerr
	})
	if err != nil {
		return nil, ToolOutput{}, err
	}
	meta := ResponseMeta{
		Interval: ov.Interval,
		Sender:   sender,
		Sampled:  ov.Sampled,
		Sampling: decodeJSONValue(ov.Sampling),
	}
	setRangeMeta(&meta, ov.From, ov.To)
	if meta.From == "" {
		setRangeMeta(&meta, from, to)
	}
	topApps, droppedApps := capListWithDrop(ov.TopApps, 5)
	topDomains, droppedDomains := capListWithDrop(ov.TopDomains, 5)
	topPeers, droppedPeers := capListWithDrop(ov.TopPeers, 5)
	topDevs, droppedDevs := capListWithDrop(ov.TopDevs, 5)
	protocols, droppedProtocols := capListWithDrop(ov.Protocols, 5)
	categories, droppedCategories := capListWithDrop(ov.Categories, 5)
	data := map[string]any{
		"interval":    ov.Interval,
		"kpi":         ov.KPI,
		"top_apps":    topApps,
		"top_domains": topDomains,
		"top_peers":   topPeers,
		"top_devs":    topDevs,
		"protocols":   protocols,
		"categories":  categories,
	}
	if droppedApps+droppedDomains+droppedPeers+droppedDevs+droppedProtocols+droppedCategories > 0 {
		addWarning(&meta, "总览 Top 列表已截断为每类最多 5 条")
	}
	if in.IncludeTrend {
		trend := downsample(ov.Trend, maxPoints)
		data["trend"] = trend
		if len(ov.Trend) > maxPoints {
			addWarning(&meta, fmt.Sprintf("trend 已从 %d 点降采样到 %d 点", len(ov.Trend), len(trend)))
		}
	}
	if ov.Sampled {
		addWarning(&meta, "结果按设备上报的采样率声明，绝对量可能为估算值")
	}
	return nil, s.emit(ctx, ToolOutput{Data: data, Meta: meta}, start), nil
}

func (s *Server) handleTop(ctx context.Context, _ *sdk.CallToolRequest, in topInput) (*sdk.CallToolResult, ToolOutput, error) {
	start := time.Now()
	settings := s.runtimeSettings(ctx)
	from, to, err := parseRange(time.Now().UTC(), in.From, in.To, s.aggregateMaxDays(settings))
	if err != nil {
		return nil, ToolOutput{}, err
	}
	dim := strings.ToLower(strings.TrimSpace(in.Dim))
	if dim == "" {
		dim = "app"
	}
	switch dim {
	case "app", "domain", "peer", "dev":
	default:
		return nil, ToolOutput{}, errors.New("dim 只支持 app、domain、peer、dev")
	}
	metric := strings.ToLower(strings.TrimSpace(in.Metric))
	if metric == "" {
		metric = "bytes"
	}
	switch metric {
	case "bytes", "bytes_total", "bytes_in", "bytes_out", "pkts", "flows", "conns", "rate":
	default:
		return nil, ToolOutput{}, errors.New("metric 只支持 bytes、bytes_total、bytes_in、bytes_out、pkts、flows、conns、rate")
	}
	sortField := strings.ToLower(strings.TrimSpace(in.Sort))
	if sortField != "" {
		switch sortField {
		case "bytes", "bytes_total", "bytes_in", "bytes_out", "pkts", "flows", "conns", "conns_max", "rate_in_max", "rate_out_max", "samples":
		default:
			return nil, ToolOutput{}, errors.New("sort 不受支持")
		}
	}
	order := strings.ToLower(strings.TrimSpace(in.Order))
	if order == "" {
		order = "desc"
	}
	if order != "asc" && order != "desc" {
		return nil, ToolOutput{}, errors.New("order 只支持 asc 或 desc")
	}
	page := in.Page
	if page == 0 {
		page = 1
	}
	if page < 1 || page > maxToolPage {
		return nil, ToolOutput{}, fmt.Errorf("page 需在 1..%d", maxToolPage)
	}
	limit, err := normalizeLimit(in.Limit, 10, 50)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	sender := strings.TrimSpace(in.Sender)
	dev := strings.TrimSpace(in.Dev)
	search := strings.TrimSpace(in.Search)
	var res store.TopResult
	err = s.runQuery(ctx, "applog_top", func(qctx context.Context) error {
		var qerr error
		res, qerr = s.st.Top(qctx, store.TopQuery{
			Dim: dim, Metric: metric, From: from, To: to,
			Sender: sender, Dev: dev, Search: search,
			Sort: sortField, Order: order, Page: page, Limit: limit,
		})
		return qerr
	})
	if err != nil {
		return nil, ToolOutput{}, err
	}
	rows := res.Rows
	if rows == nil {
		rows = []store.TopRow{}
	}
	total := res.Total
	meta := ResponseMeta{
		Sender:   sender,
		RowCount: len(rows),
		Total:    &total,
		Page:     page,
		Limit:    limit,
	}
	setRangeMeta(&meta, from, to)
	if total > int64(page*limit) {
		if page >= maxToolPage {
			addWarning(&meta, fmt.Sprintf("还有更多结果，但已达到最大页码 %d；请缩小时间范围或增加过滤条件", maxToolPage))
		} else {
			addWarning(&meta, "还有更多结果，可通过 page 翻页")
		}
	}
	return nil, s.emit(ctx, ToolOutput{Data: map[string]any{"rows": rows}, Meta: meta}, start), nil
}

func (s *Server) handleSessions(ctx context.Context, _ *sdk.CallToolRequest, in sessionsInput) (*sdk.CallToolResult, ToolOutput, error) {
	start := time.Now()
	settings := s.runtimeSettings(ctx)
	from, to, err := parseRange(time.Now().UTC(), in.From, in.To, settings.MaxSpanDays)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	curTS, curID, err := decodeCursor(in.Cursor)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	limit, err := normalizeLimit(in.Limit, 20, 50)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	if in.AppID < 0 {
		return nil, ToolOutput{}, errors.New("app_id 不能为负数")
	}
	if in.Proto < 0 || in.Proto > 255 {
		return nil, ToolOutput{}, errors.New("proto 需在 0..255")
	}
	if in.Sport < 0 || in.Sport > 65535 {
		return nil, ToolOutput{}, errors.New("sport 需在 0..65535")
	}
	if in.Dport < 0 || in.Dport > 65535 {
		return nil, ToolOutput{}, errors.New("dport 需在 0..65535")
	}
	if in.VLAN < 0 || in.VLAN > 4095 {
		return nil, ToolOutput{}, errors.New("vlan 需在 0..4095")
	}
	if in.MinBytes < 0 {
		return nil, ToolOutput{}, errors.New("min_bytes 不能为负数")
	}
	sender := strings.TrimSpace(in.Sender)
	var res store.SessionResult
	err = s.runQuery(ctx, "applog_list_sessions", func(qctx context.Context) error {
		var qerr error
		res, qerr = s.st.Sessions(qctx, store.SessionFilter{
			From: from, To: to, Sender: sender,
			Dev: strings.TrimSpace(in.Dev), Peer: strings.TrimSpace(in.Peer),
			Domain: strings.TrimSpace(in.Domain), AppID: in.AppID,
			Proto: in.Proto, Sport: in.Sport, Dport: in.Dport,
			IfName: strings.TrimSpace(in.IfName), FlowID: strings.TrimSpace(in.FlowID),
			CloseReason: strings.TrimSpace(in.CloseReason), AppSource: strings.TrimSpace(in.AppSource),
			DomainSource: strings.TrimSpace(in.DomainSource), VLAN: in.VLAN, MinBytes: in.MinBytes,
			CursorTS: curTS, CursorID: curID, Limit: limit,
		})
		return qerr
	})
	if err != nil {
		return nil, ToolOutput{}, err
	}
	rows := res.Rows
	if rows == nil {
		rows = []store.SessionRow{}
	}
	nextCursor := ""
	if res.HasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = encodeCursor(last.TS, last.ID)
	}
	meta := ResponseMeta{
		Sender: sender, RowCount: len(rows), Limit: limit,
		HasMore: res.HasMore, NextCursor: nextCursor,
	}
	setRangeMeta(&meta, from, to)
	return nil, s.emit(ctx, ToolOutput{Data: map[string]any{"rows": rows}, Meta: meta}, start), nil
}

func (s *Server) handleDNS(ctx context.Context, _ *sdk.CallToolRequest, in dnsInput) (*sdk.CallToolResult, ToolOutput, error) {
	start := time.Now()
	settings := s.runtimeSettings(ctx)
	from, to, err := parseRange(time.Now().UTC(), in.From, in.To, settings.MaxSpanDays)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	curTS, curID, err := decodeCursor(in.Cursor)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	limit, err := normalizeLimit(in.Limit, 20, 50)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	if in.AppID < 0 {
		return nil, ToolOutput{}, errors.New("app_id 不能为负数")
	}
	if in.QType < 0 || in.QType > 65535 {
		return nil, ToolOutput{}, errors.New("qtype 需在 0..65535")
	}
	if in.RCode != nil && (*in.RCode < 0 || *in.RCode > 15) {
		return nil, ToolOutput{}, errors.New("rcode 需在 0..15")
	}
	sender := strings.TrimSpace(in.Sender)
	var res store.DNSResult
	err = s.runQuery(ctx, "applog_list_dns", func(qctx context.Context) error {
		var qerr error
		res, qerr = s.st.DNS(qctx, store.DNSFilter{
			From: from, To: to, Sender: sender, Dev: strings.TrimSpace(in.Dev),
			QName: strings.TrimSpace(in.QName), QNameExact: in.QNameExact,
			AppID: in.AppID, QType: in.QType, RCode: in.RCode,
			Direction: strings.TrimSpace(in.Direction), Status: strings.TrimSpace(in.Status),
			CursorTS: curTS, CursorID: curID, Limit: limit,
		})
		return qerr
	})
	if err != nil {
		return nil, ToolOutput{}, err
	}
	rows := res.Rows
	if rows == nil {
		rows = []store.DNSRow{}
	}
	nextCursor := ""
	if res.HasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = encodeCursor(last.TS, last.ID)
	}
	meta := ResponseMeta{
		Sender: sender, RowCount: len(rows), Limit: limit,
		HasMore: res.HasMore, NextCursor: nextCursor,
	}
	setRangeMeta(&meta, from, to)
	return nil, s.emit(ctx, ToolOutput{Data: map[string]any{"rows": rows}, Meta: meta}, start), nil
}

func (s *Server) handleTraffic(ctx context.Context, _ *sdk.CallToolRequest, in trafficInput) (*sdk.CallToolResult, ToolOutput, error) {
	start := time.Now()
	settings := s.runtimeSettings(ctx)
	from, to, err := parseRange(time.Now().UTC(), in.From, in.To, settings.MaxSpanDays)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	curTS, curID, err := decodeCursor(in.Cursor)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	limit, err := normalizeLimit(in.Limit, 20, 50)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	if in.PolicyID < 0 {
		return nil, ToolOutput{}, errors.New("policy_id 不能为负数")
	}
	sender := strings.TrimSpace(in.Sender)
	var res store.TrafficResult
	err = s.runQuery(ctx, "applog_list_traffic", func(qctx context.Context) error {
		var qerr error
		res, qerr = s.st.Traffic(qctx, store.TrafficFilter{
			From: from, To: to, Sender: sender, Dev: strings.TrimSpace(in.Dev),
			Dst: strings.TrimSpace(in.Dst), FlowID: strings.TrimSpace(in.FlowID),
			Kind: strings.TrimSpace(in.Kind), Action: strings.TrimSpace(in.Action),
			Phase: strings.TrimSpace(in.Phase), Mode: strings.TrimSpace(in.Mode),
			PolicyID: in.PolicyID, CursorTS: curTS, CursorID: curID, Limit: limit,
		})
		return qerr
	})
	if err != nil {
		return nil, ToolOutput{}, err
	}
	rows := res.Rows
	if rows == nil {
		rows = []store.TrafficRow{}
	}
	nextCursor := ""
	if res.HasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = encodeCursor(last.TS, last.ID)
	}
	meta := ResponseMeta{
		Sender: sender, RowCount: len(rows), Limit: limit,
		HasMore: res.HasMore, NextCursor: nextCursor,
	}
	setRangeMeta(&meta, from, to)
	return nil, s.emit(ctx, ToolOutput{Data: map[string]any{"rows": rows}, Meta: meta}, start), nil
}

func (s *Server) handleProfile(ctx context.Context, _ *sdk.CallToolRequest, in profileInput) (*sdk.CallToolResult, ToolOutput, error) {
	start := time.Now()
	settings := s.runtimeSettings(ctx)
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	switch kind {
	case "device", "app", "domain", "peer":
	default:
		return nil, ToolOutput{}, errors.New("kind 只支持 device、app、domain、peer")
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		return nil, ToolOutput{}, errors.New("key 不能为空")
	}
	from, to, err := parseRange(time.Now().UTC(), in.From, in.To, settings.MaxSpanDays)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	maxPoints := in.MaxPoints
	if maxPoints == 0 {
		maxPoints = 48
	}
	if maxPoints < 2 || maxPoints > 144 {
		return nil, ToolOutput{}, errors.New("max_points 需在 2..144")
	}
	sections := make([]string, 0, len(in.Sections))
	seenSections := map[string]bool{}
	for _, sec := range in.Sections {
		sec = strings.TrimSpace(sec)
		if sec == "" || seenSections[sec] {
			continue
		}
		seenSections[sec] = true
		sections = append(sections, sec)
	}
	if len(sections) > maxExplicitSections {
		return nil, ToolOutput{}, fmt.Errorf("sections 最多 %d 个", maxExplicitSections)
	}
	sender := strings.TrimSpace(in.Sender)
	var prof store.ProfileResponse
	err = s.runQuery(ctx, "applog_get_profile", func(qctx context.Context) error {
		var qerr error
		prof, qerr = s.st.LoadProfile(qctx, kind, key, from, to, sender)
		return qerr
	})
	if err != nil {
		return nil, ToolOutput{}, err
	}

	meta := ResponseMeta{
		Interval: prof.Interval,
		Sender:   sender,
		Sampled:  prof.Sampled,
		Sampling: decodeJSONValue(prof.Sampling),
	}
	setRangeMeta(&meta, from, to)
	for _, w := range prof.Warnings {
		if w != "" {
			addWarning(&meta, w)
		}
	}

	selected, warnings := selectProfileSections(prof.Sections, sections, in.IncludeGeo)
	for _, w := range warnings {
		addWarning(&meta, w)
	}
	trimmed := make([]store.ProfileSection, 0, len(selected))
	trimWarnings := []string{}
	for _, sec := range selected {
		ts, tw := trimProfileSection(sec, maxPoints, in.IncludeGeo)
		trimmed = append(trimmed, ts)
		for _, w := range tw {
			if !containsString(trimWarnings, w) {
				trimWarnings = append(trimWarnings, w)
			}
		}
	}
	for _, w := range trimWarnings {
		addWarning(&meta, w)
	}
	resp := prof
	resp.Sections = trimmed
	resp.Warnings = nil
	meta.RowCount = len(trimmed)
	return nil, s.emit(ctx, ToolOutput{Data: resp, Meta: meta}, start), nil
}

func (s *Server) handleAssets(ctx context.Context, _ *sdk.CallToolRequest, in assetsInput) (*sdk.CallToolResult, ToolOutput, error) {
	start := time.Now()
	limit, err := normalizeLimit(in.Limit, 50, 200)
	if err != nil {
		return nil, ToolOutput{}, err
	}
	sender := strings.TrimSpace(in.Sender)
	search := strings.TrimSpace(in.Search)
	var rows []store.AssetRow
	err = s.runQuery(ctx, "applog_list_assets", func(qctx context.Context) error {
		var qerr error
		rows, qerr = s.st.Assets(qctx, sender, search, limit)
		return qerr
	})
	if err != nil {
		return nil, ToolOutput{}, err
	}
	if rows == nil {
		rows = []store.AssetRow{}
	}
	meta := ResponseMeta{
		Sender: sender, RowCount: len(rows), Limit: limit,
	}
	if len(rows) >= limit {
		meta.Truncated = true
		addWarning(&meta, fmt.Sprintf("已返回 limit=%d 条，可能被截断（资产列表无分页游标）；请用 sender/search 缩小范围", limit))
	}
	return nil, s.emit(ctx, ToolOutput{Data: map[string]any{"rows": rows}, Meta: meta}, start), nil
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func isGeoSection(sec store.ProfileSection) bool {
	return sec.Geo != nil || strings.Contains(sec.Key, "geo")
}

// selectProfileSections 选择请求的 profile 区块；未指定时默认前 3 个非 geo 区块。
func selectProfileSections(all []store.ProfileSection, requested []string, includeGeo bool) ([]store.ProfileSection, []string) {
	var warnings []string
	if len(requested) > 0 {
		want := map[string]bool{}
		for _, k := range requested {
			want[k] = true
		}
		found := map[string]bool{}
		out := make([]store.ProfileSection, 0, len(requested))
		for _, sec := range all {
			if !want[sec.Key] {
				continue
			}
			found[sec.Key] = true
			if isGeoSection(sec) && !includeGeo {
				warnings = append(warnings, "geo 区块需设置 include_geo=true 才会返回")
				continue
			}
			out = append(out, sec)
		}
		for _, k := range requested {
			if !found[k] {
				warnings = append(warnings, fmt.Sprintf("未找到 section %q", k))
			}
		}
		return out, warnings
	}
	out := make([]store.ProfileSection, 0, maxDefaultProfileSecs+1)
	geoAdded := false
	truncated := false
	for _, sec := range all {
		if isGeoSection(sec) {
			if includeGeo && !geoAdded {
				out = append(out, sec)
				geoAdded = true
			}
			continue
		}
		if len(out) >= maxDefaultProfileSecs {
			truncated = true
			continue
		}
		out = append(out, sec)
	}
	if truncated {
		warnings = append(warnings, fmt.Sprintf("默认仅返回前 %d 个非 geo 区块；可通过 sections 指定更多", maxDefaultProfileSecs))
	}
	return out, warnings
}

func trimProfileSection(sec store.ProfileSection, maxPoints int, includeGeo bool) (store.ProfileSection, []string) {
	out := sec
	var warnings []string
	if len(sec.Series) > 0 {
		out.Series = make([]store.ProfileSeries, 0, len(sec.Series))
		seriesTrimmed := false
		for _, ser := range sec.Series {
			ns := ser
			if len(ser.Points) > maxPoints {
				ns.Points = downsample(ser.Points, maxPoints)
				seriesTrimmed = true
			} else {
				ns.Points = ser.Points
			}
			out.Series = append(out.Series, ns)
		}
		if seriesTrimmed {
			warnings = append(warnings, fmt.Sprintf("序列点数已限制为最多 %d 点", maxPoints))
		}
	}
	if len(sec.Rows) > maxProfileRows {
		out.Rows = sec.Rows[:maxProfileRows]
		warnings = append(warnings, fmt.Sprintf("区块行数已限制为最多 %d 行", maxProfileRows))
	} else {
		out.Rows = sec.Rows
	}
	if sec.Scatter != nil {
		sc := *sec.Scatter
		if len(sc.Rows) > maxProfileScatterRows {
			sc.Rows = sc.Rows[:maxProfileScatterRows]
			warnings = append(warnings, fmt.Sprintf("散点行数已限制为最多 %d 行", maxProfileScatterRows))
		}
		out.Scatter = &sc
	}
	if sec.Geo != nil {
		if includeGeo {
			geo, truncated := trimProfileGeo(sec.Geo)
			out.Geo = geo
			if truncated {
				warnings = append(warnings, fmt.Sprintf("geo 行数已限制为最多 %d 行，每个 Geo 列表最多 %d 条", maxProfileGeoRows, maxProfileGeoTop))
			}
		} else {
			out.Geo = nil
		}
	}
	return out, warnings
}

func trimProfileGeo(g *store.ProfileGeo) (*store.ProfileGeo, bool) {
	if g == nil {
		return nil, false
	}
	out := &store.ProfileGeo{
		Metrics:       g.Metrics,
		DefaultMetric: g.DefaultMetric,
		DefaultScope:  g.DefaultScope,
		Scopes:        make(map[string]store.ProfileGeoView, len(g.Scopes)),
	}
	truncated := false
	for name, view := range g.Scopes {
		nv := view
		if len(view.Rows) > maxProfileGeoRows {
			nv.Rows = view.Rows[:maxProfileGeoRows]
			truncated = true
		}
		rows := make([]store.ProfileGeoRow, 0, len(nv.Rows))
		for _, row := range nv.Rows {
			nr := row
			if len(nr.Top) > maxProfileGeoTop {
				nr.Top = nr.Top[:maxProfileGeoTop]
				truncated = true
			}
			if len(nr.TopByMetric) > 0 {
				nm := make(map[string][]store.ProfileGeoTop, len(nr.TopByMetric))
				for k, list := range nr.TopByMetric {
					if len(list) > maxProfileGeoTop {
						list = list[:maxProfileGeoTop]
						truncated = true
					}
					nm[k] = list
				}
				nr.TopByMetric = nm
			}
			rows = append(rows, nr)
		}
		nv.Rows = rows
		out.Scopes[name] = nv
	}
	return out, truncated
}

func capListWithDrop[T any](rows []T, max int) ([]T, int) {
	if len(rows) > max {
		return rows[:max], len(rows) - max
	}
	if rows == nil {
		return []T{}, 0
	}
	return rows, 0
}

// downsample 均匀抽取最多 max 个点并保留最后一个点；用于趋势/序列压缩。
func downsample[T any](rows []T, max int) []T {
	if len(rows) <= max || max < 1 {
		return rows
	}
	if max == 1 {
		return []T{rows[len(rows)-1]}
	}
	out := make([]T, 0, max)
	lastIdx := -1
	for i := 0; i < max; i++ {
		idx := int(math.Round(float64(i) * float64(len(rows)-1) / float64(max-1)))
		if idx <= lastIdx {
			idx = lastIdx + 1
		}
		if idx >= len(rows) {
			break
		}
		out = append(out, rows[idx])
		lastIdx = idx
	}
	if lastIdx != len(rows)-1 {
		if len(out) < max {
			out = append(out, rows[len(rows)-1])
		} else {
			out[len(out)-1] = rows[len(rows)-1]
		}
	}
	return out
}
