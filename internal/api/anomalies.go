package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/suling/applog/internal/store"
)

type anomalyItem struct {
	Kind          string  `json:"kind"`
	Severity      string  `json:"severity"`
	Entity        string  `json:"entity"`
	EntityKind    string  `json:"entity_kind,omitempty"`
	EntityKey     string  `json:"entity_key,omitempty"`
	Metric        string  `json:"metric"`
	Value         float64 `json:"value"`
	Denominator   int64   `json:"denominator,omitempty"`
	WindowSeconds int     `json:"window_seconds,omitempty"`
	Detail        string  `json:"detail"`
}

// handleAnomalies 汇总体验/行为/域名/DNS/会话/策略关联的启发式异常；不做持久化告警状态。

// anomalyCache 缓存异常中心结果 30s：同窗口反复进入（含模式切换）不再重算 2.5s。
var anomalyCache = struct {
	sync.Mutex
	m map[string]anomalyCacheEntry
}{m: map[string]anomalyCacheEntry{}}

type anomalyCacheEntry struct {
	items []anomalyItem
	at    time.Time
}

const anomalyCacheTTL = 30 * time.Second

func anomalyCacheGet(key string) ([]anomalyItem, bool) {
	anomalyCache.Lock()
	defer anomalyCache.Unlock()
	e, ok := anomalyCache.m[key]
	if !ok || time.Since(e.at) > anomalyCacheTTL {
		return nil, false
	}
	return e.items, true
}

// clearAnomalyCache 在阈值变更后立即失效缓存。
func clearAnomalyCache() {
	anomalyCache.Lock()
	anomalyCache.m = map[string]anomalyCacheEntry{}
	anomalyCache.Unlock()
}

func anomalyCachePut(key string, items []anomalyItem) {
	anomalyCache.Lock()
	defer anomalyCache.Unlock()
	anomalyCache.m[key] = anomalyCacheEntry{items: items, at: time.Now()}
	// 超过 64 个窗口时清理过期项，避免无限增长。
	if len(anomalyCache.m) > 64 {
		for k, v := range anomalyCache.m {
			if time.Since(v.at) > anomalyCacheTTL {
				delete(anomalyCache.m, k)
			}
		}
	}
}

func (s *Server) handleAnomalies(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	sender := qstr(r, "sender")
	th := s.st.LoadAnomalyThresholds(r.Context())
	cacheKey := from.Format(time.RFC3339) + "|" + to.Format(time.RFC3339) + "|" + sender
	if cached, ok := anomalyCacheGet(cacheKey); ok {
		writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "items": cached, "cached": true})
		return
	}
	items := []anomalyItem{}

	// Experience / Behavior / DomainIntel 三组聚合互不依赖，并发执行；
	// 串行累加是异常中心首屏 6s 的主因（实测 6.22–6.84s）。
	var (
		exp    store.Experience
		beh    store.Behavior
		di     store.DomainIntel
		expErr error
		behErr error
		diErr  error

		dnsRes       store.DNSHealth
		clientsRes   []store.DNSClientRow
		rateRes      store.RateValidity
		idcRes       store.IdentificationCoverage
		structureRes store.SessionStructure
		tjRes        store.TrafficJoin
		dnsErr       error
		clientsErr   error
		rateErr      error
		idcErr       error
		structureErr error
		tjErr        error
		wg           sync.WaitGroup
	)
	wg.Add(9)
	go func() {
		defer wg.Done()
		exp, expErr = s.st.ExperienceFromQoE(r.Context(), store.ExperienceFilter{From: from, To: to, Sender: sender, Dim: "app", Limit: 100})
	}()
	go func() {
		defer wg.Done()
		beh, behErr = s.st.Behavior(r.Context(), store.BehaviorFilter{From: from, To: to, Sender: sender, Limit: 200})
	}()
	go func() {
		defer wg.Done()
		di, diErr = s.st.DomainIntel(r.Context(), store.DomainIntelFilter{From: from, To: to, Sender: sender, Limit: 100})
	}()
	go func() {
		defer wg.Done()
		dnsRes, dnsErr = s.st.DNSHealth(r.Context(), store.DNSAnalyticsFilter{From: from, To: to, Sender: sender, Limit: 20})
	}()
	go func() {
		defer wg.Done()
		clientsRes, clientsErr = s.st.DNSClientBehavior(r.Context(), from, to, sender, 20)
	}()
	go func() {
		defer wg.Done()
		rateRes, rateErr = s.st.RateValidity(r.Context(), from, to, sender)
	}()
	go func() {
		defer wg.Done()
		idcRes, idcErr = s.st.Identification(r.Context(), store.IdentificationFilter{From: from, To: to, Sender: sender, Limit: 1})
	}()
	go func() {
		defer wg.Done()
		structureRes, structureErr = s.st.SessionStructure(r.Context(), store.SessionStructureFilter{From: from, To: to, Sender: sender, Limit: 20})
	}()
	go func() {
		defer wg.Done()
		tjRes, tjErr = s.st.TrafficJoin(r.Context(), store.TrafficJoinFilter{From: from, To: to, Sender: sender})
	}()
	wg.Wait()

	if expErr != nil {
		writeErr(w, http.StatusInternalServerError, "体验异常查询失败")
		return
	}
	if behErr != nil {
		writeErr(w, http.StatusInternalServerError, "行为异常查询失败")
		return
	}
	if diErr != nil {
		writeErr(w, http.StatusInternalServerError, "域名异常查询失败")
		return
	}
	rates := make([]float64, 0, len(exp.Rows))
	rtts := make([]float64, 0, len(exp.Rows))
	for _, row := range exp.Rows {
		if row.Flows >= 10 {
			rates = append(rates, row.RetransRate)
			if row.RTTP95 > 0 {
				rtts = append(rtts, float64(row.RTTP95))
			}
		}
	}
	rateBase, rttBase := medianFloat(rates), medianFloat(rtts)
	for _, row := range exp.Rows {
		if row.Flows < 10 {
			continue
		}
		// 应用异常直接携带 qoe 行里的真实 key，不能按展示名反查：
		// 两个 app_id 可能显示同一个名称，按名称映射会把画像链接到另一个应用。
		appKey := strings.TrimPrefix(row.Key, "app:")
		if appKey == "0" {
			appKey = ""
		}
		appKind := ""
		if appKey != "" {
			appKind = "app"
		}
		if row.RetransRate > th.RetransPct/100 && row.RetransRate > rateBase*th.RetransBaseMult {
			items = append(items, anomalyItem{Kind: "retrans", Severity: "warn", Entity: row.Label,
				EntityKind: appKind, EntityKey: appKey,
				Metric: "retrans_rate", Value: row.RetransRate,
				Detail: fmt.Sprintf("重传率高于 %g%% 且超过应用中位数 %g 倍", th.RetransPct, th.RetransBaseMult)})
		}
		if row.Flows >= th.RTTMissingMinFlows && float64(row.RTTMissing)*100 >= float64(row.Flows)*th.RTTMissingPct {
			items = append(items, anomalyItem{Kind: "qoe_missing", Severity: "info", Entity: row.Label,
				EntityKind: appKind, EntityKey: appKey,
				Metric: "rtt_missing_rate", Value: float64(row.RTTMissing) / float64(row.Flows),
				Denominator: row.Flows, WindowSeconds: 3600,
				Detail: "超过一半的 TCP 流没有 RTT 样本，先检查采集覆盖率"})
		}
		if int64(row.RTTP95) > th.RTTMinUS && float64(row.RTTP95) > rttBase*th.RTTBaseMult {
			items = append(items, anomalyItem{Kind: "rtt", Severity: "warn", Entity: row.Label,
				EntityKind: appKind, EntityKey: appKey,
				Metric: "rtt_p95_us", Value: float64(row.RTTP95),
				Detail: fmt.Sprintf("RTT p95 > %dms 且超过应用中位数 %g 倍", th.RTTMinUS/1000, th.RTTBaseMult)})
		}
	}

	for _, row := range beh.Rows {
		if row.FanoutAlert {
			items = append(items, anomalyItem{Kind: "fanout", Severity: "warn", Entity: row.Dev,
				Metric: "peers", Value: float64(row.Peers), Detail: "独立对端数异常高于设备中位数"})
		}
	}
	for _, c := range beh.ConflictIPs {
		items = append(items, anomalyItem{Kind: "mac_conflict", Severity: "info", Entity: c.Dev,
			Metric: "macs", Value: float64(c.MACs), Detail: "同一 IP 在窗口内出现多个 MAC"})
	}
	for _, c := range beh.ConflictMACs {
		items = append(items, anomalyItem{Kind: "ip_conflict", Severity: "info", Entity: c.Mac,
			Metric: "devs", Value: float64(c.Devs), Detail: "同一 MAC 在窗口内出现多个 IP"})
	}

	for _, row := range di.Rows {
		if row.Hits >= th.NXDomainMinHits && float64(row.NXDomain)*100 >= float64(row.Hits)*th.NXDomainPct {
			items = append(items, anomalyItem{Kind: "nxdomain", Severity: "info", Entity: row.QName,
				Metric: "nxdomain_rate", Value: float64(row.NXDomain) / float64(row.Hits),
				Detail: fmt.Sprintf("NXDOMAIN 比例超过 %g%%", th.NXDomainPct)})
		}
	}
	// DNS：超时/慢解析/NXDOMAIN 集中；timeout 的 3000ms 不进入延迟分位。
	dns, err := dnsRes, dnsErr
	if err == nil {
		if dns.Queries >= th.DNSMinQueries && float64(dns.Timeouts)*100 >= float64(dns.Queries)*th.DNSTimeoutPct {
			items = append(items, anomalyItem{Kind: "dns_timeout", Severity: "warn", Entity: "DNS",
				Metric: "timeout_rate", Value: float64(dns.Timeouts) / float64(dns.Queries),
				Denominator: dns.Queries, WindowSeconds: 3600,
				Detail: "DNS 超时率超过 5%，按查询数计算"})
		}
		if dns.P95MS >= th.DNSP95MS && dns.SlowCount > 0 {
			items = append(items, anomalyItem{Kind: "dns_slow", Severity: "warn", Entity: "DNS",
				Metric: "p95_ms", Value: dns.P95MS, Denominator: dns.Responses, WindowSeconds: 3600,
				Detail: fmt.Sprintf("DNS p95 延迟超过 %gms（已排除 timeout 合成值）", th.DNSP95MS)})
		}
		for _, row := range dns.UpstreamRows {
			if row.Responses >= th.UpstreamMinResponses && float64(row.Timeouts)*100 >= float64(row.Responses)*th.UpstreamTimeoutPct {
				items = append(items, anomalyItem{Kind: "dns_upstream_timeout", Severity: "warn", Entity: row.Peer,
					Metric: "timeout_rate", Value: float64(row.Timeouts) / float64(row.Responses),
					Denominator: row.Responses, WindowSeconds: 3600,
					Detail: fmt.Sprintf("该 DNS 服务器超时率超过 %g%%", th.UpstreamTimeoutPct)})
			}
			if row.Responses >= 100 && float64(row.NXDomain)*100 >= float64(row.Responses)*th.NXDomainPct {
				items = append(items, anomalyItem{Kind: "dns_upstream_nx", Severity: "info", Entity: row.Peer,
					Metric: "nxdomain_rate", Value: float64(row.NXDomain) / float64(row.Responses),
					Denominator: row.Responses, WindowSeconds: 3600,
					Detail: "该 DNS 服务器 NXDOMAIN 比例超过 30%"})
			}
		}
	}

	if dns.Queries > 0 && dns.LegacyRows > 0 {
		items = append(items, anomalyItem{Kind: "dns_legacy_mixed", Severity: "info", Entity: "DNS",
			Metric: "legacy_rows", Value: float64(dns.LegacyRows), Denominator: dns.Queries, WindowSeconds: 3600,
			Detail: "窗口内混有旧 direction=NULL 行，新 query/response 比率已排除旧行"})
	}
	if dns.Queries >= th.DNSMinQueries && dns.PairingRate < th.DNSPairingMin {
		items = append(items, anomalyItem{Kind: "dns_pairing", Severity: "info", Entity: "DNS",
			Metric: "pairing_rate", Value: dns.PairingRate, Denominator: dns.Queries, WindowSeconds: 3600,
			Detail: fmt.Sprintf("DNS query/response 配对率低于 %g%%，需排查 pending 容量或窗口边界", th.DNSPairingMin*100)})
	}
	if dns.Responses >= th.DNSMinQueries && dns.NoErrorRate < th.DNSNoErrorMin {
		items = append(items, anomalyItem{Kind: "dns_failure", Severity: "warn", Entity: "DNS",
			Metric: "noerror_rate", Value: dns.NoErrorRate, Denominator: dns.Responses, WindowSeconds: 3600,
			Detail: fmt.Sprintf("DNS NOERROR 率低于 %g%%（不包含 timeout）", th.DNSNoErrorMin*100)})
	}
	clients, err := clientsRes, clientsErr
	if err == nil {
		for _, c := range clients {
			if c.Queries >= 100 && c.UniqueNames >= 200 {
				items = append(items, anomalyItem{Kind: "dns_client_fanout", Severity: "info", Entity: c.Dev,
					Metric: "unique_qnames", Value: float64(c.UniqueNames), Denominator: c.Queries, WindowSeconds: 3600,
					Detail: "该设备 DNS 唯一域名数较高，仅作扇出候选，不定性恶意"})
			}
		}
	}
	rate, err := rateRes, rateErr
	if err == nil && rate.Total >= 100 && float64(rate.Valid1s)/float64(rate.Total) < 0.05 {
		items = append(items, anomalyItem{Kind: "rate_validity", Severity: "info", Entity: "ip",
			Metric: "rate_1s_valid_rate", Value: float64(rate.Valid1s) / float64(rate.Total),
			Denominator: rate.Total, WindowSeconds: 3600,
			Detail: "1s 速率有效样本不足 5%，不能据此做微突发结论"})
	}

	idc, err := idcRes, idcErr
	if err == nil && idc.ModernFlows >= 1000 && idc.AppRate < 0.5 {
		items = append(items, anomalyItem{Kind: "identification_coverage", Severity: "info", Entity: "flow",
			Metric: "app_rate", Value: idc.AppRate, Denominator: idc.ModernFlows, WindowSeconds: 3600,
			Detail: "有 source 字段的 flow 中应用识别率低于 50%，先检查识别通道/未知流量去向"})
	}

	structure, err := structureRes, structureErr
	if err == nil && structure.CloseKnown >= 50 {
		rstRate := float64(structure.RSTFlows) / float64(structure.CloseKnown)
		if rstRate > th.RSTPct/100 {
			items = append(items, anomalyItem{Kind: "tcp_rst", Severity: "warn", Entity: "TCP",
				Metric: "rst_rate", Value: rstRate, Denominator: structure.CloseKnown, WindowSeconds: 3600,
				Detail: fmt.Sprintf("RST 占已观测 close_reason 的 TCP 流超过 %g%%；RST 不等于策略阻断", th.RSTPct)})
		}
	}

	// 策略 ↔ flow：只有存在 v2 flow_id 时才判断；覆盖率天然受 flow 采样/过滤影响。
	if tj, err := tjRes, tjErr; err == nil && tj.WithID >= 100 {
		if tj.Coverage < 0.8 {
			items = append(items, anomalyItem{Kind: "traffic_flow_join", Severity: "info", Entity: "策略",
				Metric: "join_coverage", Value: tj.Coverage, Denominator: tj.WithID, WindowSeconds: 3600,
				Detail: "策略 flow_id 与 flow 的匹配覆盖率低于 80%，需排除采样/最小字节过滤"})
		}
	}

	for i := range items {
		switch items[i].Kind {
		case "fanout", "mac_conflict", "dns_client_fanout":
			items[i].EntityKind, items[i].EntityKey = "device", items[i].Entity
		case "nxdomain":
			items[i].EntityKind, items[i].EntityKey = "domain", items[i].Entity
		case "dns_upstream_timeout", "dns_upstream_nx":
			items[i].EntityKind, items[i].EntityKey = "peer", items[i].Entity
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		order := map[string]int{"critical": 0, "warn": 1, "info": 2}
		if order[items[i].Severity] != order[items[j].Severity] {
			return order[items[i].Severity] < order[items[j].Severity]
		}
		return items[i].Kind < items[j].Kind
	})
	anomalyCachePut(cacheKey, items)
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "items": items})
}

func medianFloat(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	cp := append([]float64{}, v...)
	sort.Float64s(cp)
	return cp[len(cp)/2]
}
