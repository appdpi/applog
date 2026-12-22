package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// DomainApp 是域名的候选应用。Hits 来自 DNS 记录的域名匹配，Flows 来自
// flow 记录的特征库匹配；同一 app_id 可能在两个来源中都出现。
type DomainApp struct {
	AppID       int64    `json:"app_id"`
	AppName     string   `json:"app_name"`
	AppCategory string   `json:"app_category,omitempty"`
	Sources     []string `json:"sources"`
	Hits        int64    `json:"hits"`
	Flows       int64    `json:"flows"`
}

// DomainDNSServer 是域名查询使用过的 DNS 服务器及其查询次数。
type DomainDNSServer struct {
	Peer string `json:"peer"`
	Hits int64  `json:"hits"`
}

// DomainIntelRow 是域名在当前窗口与上一等长窗口的对比；Linked/Answers 是
// DNS 应答后 5 分钟内、同一设备出现对应 peer 连接的比例（粗略关联）。
type DomainIntelRow struct {
	QName       string            `json:"qname"`
	Hits        int64             `json:"hits"`
	PrevHits    int64             `json:"prev_hits"`
	Delta       int64             `json:"delta"`
	Change      float64           `json:"change"`
	Devices     int64             `json:"devices"`
	PrevDevices int64             `json:"prev_devices"`
	NXDomain    int64             `json:"nxdomain"`
	OK          int64             `json:"ok"`
	Answers     int64             `json:"answers"`
	Linked      int64             `json:"linked"`
	Apps        []DomainApp       `json:"apps,omitempty"`
	DNSServers  []DomainDNSServer `json:"dns_servers,omitempty"`
	QTypes      []int             `json:"qtypes,omitempty"`
}

// DomainIntelSummary 是当前窗口全量域名的新增/上升/下降统计，用于 KPI 与趋势。
type DomainIntelSummary struct {
	Total   int64 `json:"total"`
	Created int64 `json:"created"`
	Up      int64 `json:"up"`
	Down    int64 `json:"down"`
	Flat    int64 `json:"flat"`
}

type DomainIntel struct {
	From     time.Time          `json:"from"`
	To       time.Time          `json:"to"`
	PrevFrom time.Time          `json:"prev_from"`
	Total    int64              `json:"total"`
	Summary  DomainIntelSummary `json:"summary"`
	Rows     []DomainIntelRow   `json:"rows"`
	// Top 是当前窗口查询量最高的域名，供可视化/排行使用；表格分页只用 Rows。
	Top []DomainIntelRow `json:"top,omitempty"`
	// Movers 是按当前窗口相对上一窗口查询量绝对变化取出的 Top 10。
	Movers []DomainIntelRow `json:"movers,omitempty"`
}

type DomainIntelFilter struct {
	From, To time.Time
	Sender   string
	Page     int
	Limit    int
}

func (s *Store) DomainIntel(ctx context.Context, f DomainIntelFilter) (DomainIntel, error) {
	out := DomainIntel{From: f.From, To: f.To, PrevFrom: f.From.Add(-f.To.Sub(f.From)), Rows: []DomainIntelRow{}}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 200 {
		f.Limit = 200
	}
	// 旧数据没有 direction：只在当前窗口完全没有任何 query 时按旧 response 兼容。
	checkArgs := []any{f.From, f.To}
	checkSender := ""
	if f.Sender != "" {
		checkArgs = append(checkArgs, f.Sender)
		checkSender = fmt.Sprintf(" AND sender=$%d", len(checkArgs))
	}
	var newQueries int64
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM dns_events
		WHERE ts>=$1 AND ts<$2 AND direction='query'`+checkSender, checkArgs...).Scan(&newQueries)

	hitCond := "direction='query'"
	responseCond := "direction='response'"
	if newQueries == 0 {
		hitCond = "direction IS NULL"
		responseCond = "direction IS NULL"
	}

	args := []any{out.PrevFrom, f.From, f.To}
	senderCond := ""
	if f.Sender != "" {
		args = append(args, f.Sender)
		senderCond = " AND sender=$4"
	}
	// 当前窗口有查询的域名才进入 merged；prev 只用于算对比值，不把上一窗口
	// 独有的“消失域名”混进表格/总数（分页要求只含所选范围有查询的域名）。
	cte := fmt.Sprintf(`WITH cur AS (
			SELECT qname,
				count(*) FILTER (WHERE %s) hits,
				count(DISTINCT dev) FILTER (WHERE %s) devs,
				count(*) FILTER (WHERE %s
					AND (status='nxdomain' OR (status IS NULL AND rcode=3))) nx,
				count(*) FILTER (WHERE %s
					AND (status='ok' OR (status IS NULL AND rcode=0))) ok
			FROM dns_events WHERE ts>=$2 AND ts<$3%s GROUP BY qname
		), prev AS (
			SELECT qname, count(*) FILTER (WHERE %s) hits
			FROM dns_events WHERE ts>=$1 AND ts<$2%s GROUP BY qname
		), merged AS (
			SELECT c.qname, c.hits, COALESCE(p.hits,0) prev_hits,
				c.devs, c.nx, c.ok
			FROM cur c LEFT JOIN prev p USING (qname)
		)`, hitCond, hitCond, responseCond, responseCond, senderCond, hitCond, senderCond)

	var summary DomainIntelSummary
	if err := s.pool.QueryRow(ctx, cte+`
		SELECT count(*),
			count(*) FILTER (WHERE prev_hits = 0),
			count(*) FILTER (WHERE prev_hits > 0 AND (hits - prev_hits)::float8 / prev_hits > 0.2),
			count(*) FILTER (WHERE prev_hits > 0 AND (hits - prev_hits)::float8 / prev_hits < -0.2)
		FROM merged`, args...).Scan(
		&summary.Total, &summary.Created, &summary.Up, &summary.Down); err != nil {
		return out, fmt.Errorf("域名情报汇总: %w", err)
	}
	summary.Flat = summary.Total - summary.Created - summary.Up - summary.Down
	out.Total = summary.Total
	out.Summary = summary

	pageArgs := append(append([]any{}, args...), f.Limit, (f.Page-1)*f.Limit)
	pageSQL := cte + fmt.Sprintf(`
		SELECT qname, hits, prev_hits, devs, nx, ok
		FROM merged
		ORDER BY GREATEST(hits, prev_hits) DESC, qname
		LIMIT $%d OFFSET $%d`, len(pageArgs)-1, len(pageArgs))
	rows, err := s.pool.Query(ctx, pageSQL, pageArgs...)
	if err != nil {
		return out, fmt.Errorf("域名情报: %w", err)
	}
	defer rows.Close()
	names := []string{}
	byName := map[string]int{}
	for rows.Next() {
		var r DomainIntelRow
		if err := rows.Scan(&r.QName, &r.Hits, &r.PrevHits, &r.Devices, &r.NXDomain, &r.OK); err != nil {
			return out, err
		}
		r.Delta = r.Hits - r.PrevHits
		if r.PrevHits > 0 {
			r.Change = float64(r.Delta) / float64(r.PrevHits)
		}
		byName[r.QName] = len(out.Rows)
		out.Rows = append(out.Rows, r)
		names = append(names, r.QName)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	// 视觉化的 Top 域名独立于分页取当前窗口查询量最高的 40 个，避免翻页后
	// 趋势/排行/散点随当前页变化。
	topSQL := cte + `
		SELECT qname, hits, prev_hits, devs, nx, ok
		FROM merged
		ORDER BY hits DESC, qname
		LIMIT 40`
	trows, err := s.pool.Query(ctx, topSQL, args...)
	if err != nil {
		return out, fmt.Errorf("域名情报 Top: %w", err)
	}
	defer trows.Close()
	for trows.Next() {
		var r DomainIntelRow
		if err := trows.Scan(&r.QName, &r.Hits, &r.PrevHits, &r.Devices, &r.NXDomain, &r.OK); err != nil {
			return out, err
		}
		r.Delta = r.Hits - r.PrevHits
		if r.PrevHits > 0 {
			r.Change = float64(r.Delta) / float64(r.PrevHits)
		}
		out.Top = append(out.Top, r)
	}
	if err := trows.Err(); err != nil {
		return out, err
	}

	moversSQL := cte + `
		SELECT qname, hits, prev_hits, devs, nx, ok
		FROM merged
		ORDER BY abs(hits - prev_hits) DESC, hits DESC, qname
		LIMIT 10`
	mrows, err := s.pool.Query(ctx, moversSQL, args...)
	if err != nil {
		return out, fmt.Errorf("域名查询变化: %w", err)
	}
	defer mrows.Close()
	for mrows.Next() {
		var r DomainIntelRow
		if err := mrows.Scan(&r.QName, &r.Hits, &r.PrevHits, &r.Devices, &r.NXDomain, &r.OK); err != nil {
			return out, err
		}
		r.Delta = r.Hits - r.PrevHits
		if r.PrevHits > 0 {
			r.Change = float64(r.Delta) / float64(r.PrevHits)
		}
		out.Movers = append(out.Movers, r)
	}
	if err := mrows.Err(); err != nil {
		return out, err
	}
	if len(names) == 0 {
		return out, nil
	}

	if err := s.enrichDomainIntel(ctx, f.From, f.To, f.Sender, names, hitCond, responseCond, &out); err != nil {
		return out, err
	}
	return out, nil
}

// enrichDomainIntel 为当前页域名补应用候选、DNS 服务器、查询类型与 DNS→flow 关联。
func (s *Store) enrichDomainIntel(ctx context.Context, from, to time.Time, sender string, names []string, hitCond, responseCond string, out *DomainIntel) error {
	args := []any{from, to, names}
	senderCond := ""
	if sender != "" {
		args = append(args, sender)
		senderCond = " AND sender=$4"
	}
	byName := map[string]int{}
	for i, r := range out.Rows {
		byName[r.QName] = i
	}

	// 域名库：DNS 记录的 app_id（appdpi 的域名规则匹配，按查询次数计数）。
	appRows, err := s.pool.Query(ctx, `SELECT qname, app_id,
			COALESCE(max(app_name_zh),''), COALESCE(max(app_name),''), COALESCE(max(app_category),''),
			count(*)
		FROM dns_events WHERE ts>=$1 AND ts<$2 AND qname=ANY($3) AND app_id>0 AND `+hitCond+senderCond+`
		GROUP BY qname, app_id`, args...)
	if err != nil {
		return fmt.Errorf("域名应用（DNS）: %w", err)
	}
	defer appRows.Close()
	apps := map[string]map[int64]*DomainApp{}
	addApp := func(qname string, app *DomainApp) {
		if apps[qname] == nil {
			apps[qname] = map[int64]*DomainApp{}
		}
		if cur, ok := apps[qname][app.AppID]; ok {
			if app.AppName != "" {
				cur.AppName = app.AppName
			}
			if app.AppCategory != "" {
				cur.AppCategory = app.AppCategory
			}
			cur.Hits += app.Hits
			cur.Flows += app.Flows
			cur.Sources = mergeSources(cur.Sources, app.Sources...)
			return
		}
		apps[qname][app.AppID] = app
	}
	for appRows.Next() {
		var qname, nameZh, name, category string
		var appID, hits int64
		if err := appRows.Scan(&qname, &appID, &nameZh, &name, &category, &hits); err != nil {
			return err
		}
		if nameZh == "" {
			nameZh = name
		}
		addApp(qname, &DomainApp{AppID: appID, AppName: nameZh, AppCategory: category,
			Sources: []string{"domain"}, Hits: hits})
	}
	if err := appRows.Err(); err != nil {
		return err
	}

	// 特征库：flow 记录按 domain 对应的 app_id；app_source='dns' 的域名匹配
	// 归入域名库，其余（sni/host/ipmap/url）归入特征库。
	flowRows, err := s.pool.Query(ctx, `SELECT domain, app_id,
			COALESCE(max(app_name_zh),''), COALESCE(max(app_name),''), COALESCE(max(app_category),''),
			count(*) FILTER (WHERE COALESCE(app_source,'') = 'dns'),
			count(*) FILTER (WHERE COALESCE(app_source,'') <> 'dns'),
			count(*)
		FROM flow_events WHERE ts>=$1 AND ts<$2 AND domain=ANY($3) AND app_id>0`+senderCond+`
		GROUP BY domain, app_id`, args...)
	if err != nil {
		return fmt.Errorf("域名应用（特征）: %w", err)
	}
	defer flowRows.Close()
	for flowRows.Next() {
		var qname, nameZh, name, category string
		var appID, dnsFlows, featureFlows, flows int64
		if err := flowRows.Scan(&qname, &appID, &nameZh, &name, &category, &dnsFlows, &featureFlows, &flows); err != nil {
			return err
		}
		if nameZh == "" {
			nameZh = name
		}
		var sources []string
		if dnsFlows > 0 {
			sources = append(sources, "domain")
		}
		if featureFlows > 0 {
			sources = append(sources, "feature")
		}
		if len(sources) == 0 {
			sources = []string{"feature"}
		}
		addApp(qname, &DomainApp{AppID: appID, AppName: nameZh, AppCategory: category,
			Sources: sources, Flows: flows})
	}
	if err := flowRows.Err(); err != nil {
		return err
	}

	// 域名库映射（domains 表的最新 app）：作为候选补充；DNS/flow 在本窗口
	// 没有命中时也能显示“可能属于”的应用。
	domRows, err := s.pool.Query(ctx, `SELECT d.domain, d.app_id,
			COALESCE(NULLIF(a.name_zh,''), d.app_name, ''),
			COALESCE(a.category, '')
		FROM domains d LEFT JOIN apps a ON a.app_id=d.app_id
		WHERE d.domain=ANY($1) AND d.app_id>0`, names)
	if err == nil {
		for domRows.Next() {
			var qname, name, category string
			var appID int64
			if domRows.Scan(&qname, &appID, &name, &category) == nil {
				addApp(qname, &DomainApp{AppID: appID, AppName: name, AppCategory: category,
					Sources: []string{"domain"}})
			}
		}
		domRows.Close()
	}

	// 用 apps 表补全缺失的应用名/分类。
	ids := []int64{}
	for _, m := range apps {
		for id, a := range m {
			if a.AppName == "" || a.AppCategory == "" {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) > 0 {
		metaRows, err := s.pool.Query(ctx, `SELECT app_id,
				COALESCE(max(name_zh),''), COALESCE(max(name),''), COALESCE(max(category),'')
			FROM apps WHERE app_id=ANY($1) GROUP BY app_id`, ids)
		if err == nil {
			for metaRows.Next() {
				var id int64
				var nameZh, name, category string
				if metaRows.Scan(&id, &nameZh, &name, &category) == nil {
					if nameZh == "" {
						nameZh = name
					}
					for qname := range byName {
						if a, ok := apps[qname][id]; ok {
							if a.AppName == "" {
								a.AppName = nameZh
							}
							if a.AppCategory == "" {
								a.AppCategory = category
							}
						}
					}
				}
			}
			metaRows.Close()
		}
	}

	for qname, i := range byName {
		list := make([]DomainApp, 0, len(apps[qname]))
		for _, a := range apps[qname] {
			sort.Strings(a.Sources)
			list = append(list, *a)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Hits != list[j].Hits {
				return list[i].Hits > list[j].Hits
			}
			if list[i].Flows != list[j].Flows {
				return list[i].Flows > list[j].Flows
			}
			return list[i].AppID < list[j].AppID
		})
		out.Rows[i].Apps = list
	}

	// DNS 服务器：按查询次数降序；前端展示前两个 + “等 n 个”。
	srvRows, err := s.pool.Query(ctx, `SELECT qname, peer, count(*)
		FROM dns_events WHERE ts>=$1 AND ts<$2 AND qname=ANY($3) AND peer<>'' AND `+hitCond+senderCond+`
		GROUP BY qname, peer ORDER BY qname, count(*) DESC, peer`, args...)
	if err != nil {
		return fmt.Errorf("域名 DNS 服务器: %w", err)
	}
	defer srvRows.Close()
	for srvRows.Next() {
		var qname, peer string
		var hits int64
		if err := srvRows.Scan(&qname, &peer, &hits); err != nil {
			return err
		}
		if i, ok := byName[qname]; ok {
			out.Rows[i].DNSServers = append(out.Rows[i].DNSServers, DomainDNSServer{Peer: peer, Hits: hits})
		}
	}
	if err := srvRows.Err(); err != nil {
		return err
	}

	// 查询类型：去重后按类型排序，前端显示 A / AAAA / HTTPS。
	qtRows, err := s.pool.Query(ctx, `SELECT DISTINCT qname, qtype
		FROM dns_events WHERE ts>=$1 AND ts<$2 AND qname=ANY($3) AND qtype IS NOT NULL AND `+hitCond+senderCond+`
		ORDER BY qname, qtype`, args...)
	if err != nil {
		return fmt.Errorf("域名查询类型: %w", err)
	}
	defer qtRows.Close()
	for qtRows.Next() {
		var qname string
		var qtype int
		if err := qtRows.Scan(&qname, &qtype); err != nil {
			return err
		}
		if i, ok := byName[qname]; ok {
			out.Rows[i].QTypes = append(out.Rows[i].QTypes, qtype)
		}
	}
	if err := qtRows.Err(); err != nil {
		return err
	}

	// DNS→flow 关联：只对当前页的域名算。
	linkArgs := []any{from, to, names}
	if sender != "" {
		linkArgs = append(linkArgs, sender)
	}
	linkSQL := `SELECT d.qname, count(*) answers,
			count(*) FILTER (WHERE EXISTS (
				SELECT 1 FROM flow_events f
				WHERE f.dev=d.dev AND f.peer=d.a AND d.a<>''
				  AND f.ts>=d.ts AND f.ts<d.ts+interval '5 minutes'
			)) linked
		FROM dns_events d
		WHERE d.ts>=$1 AND d.ts<$2 AND d.qname=ANY($3)
		  AND ` + strings.ReplaceAll(responseCond, "direction", "d.direction") + `
		  AND (d.status IS NULL OR d.status<>'timeout')` +
		func() string {
			if sender != "" {
				return " AND d.sender=$4"
			}
			return ""
		}() + ` GROUP BY d.qname`
	lrows, err := s.pool.Query(ctx, linkSQL, linkArgs...)
	if err != nil {
		return fmt.Errorf("域名关联: %w", err)
	}
	defer lrows.Close()
	for lrows.Next() {
		var name string
		var answers, linked int64
		if err := lrows.Scan(&name, &answers, &linked); err != nil {
			return err
		}
		if i, ok := byName[name]; ok {
			out.Rows[i].Answers = answers
			out.Rows[i].Linked = linked
		}
	}
	return lrows.Err()
}

func mergeSources(a []string, b ...string) []string {
	seen := map[string]struct{}{}
	for _, s := range a {
		seen[s] = struct{}{}
	}
	for _, s := range b {
		seen[s] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// DomainIntelExport 按当前筛选返回域名情报表行（不分页），供后台导出使用。
// 最多 max 行；复用与页面相同的 merged 统计和补充字段逻辑。
func (s *Store) DomainIntelExport(ctx context.Context, f DomainIntelFilter, limit int) ([]DomainIntelRow, error) {
	out := DomainIntel{From: f.From, To: f.To, PrevFrom: f.From.Add(-f.To.Sub(f.From)), Rows: []DomainIntelRow{}}
	if limit <= 0 {
		limit = 10000
	}
	if limit > 100000 {
		limit = 100000
	}
	checkArgs := []any{f.From, f.To}
	checkSender := ""
	if f.Sender != "" {
		checkArgs = append(checkArgs, f.Sender)
		checkSender = fmt.Sprintf(" AND sender=$%d", len(checkArgs))
	}
	var newQueries int64
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM dns_events
		WHERE ts>=$1 AND ts<$2 AND direction='query'`+checkSender, checkArgs...).Scan(&newQueries)
	hitCond := "direction='query'"
	responseCond := "direction='response'"
	if newQueries == 0 {
		hitCond = "direction IS NULL"
		responseCond = "direction IS NULL"
	}
	args := []any{out.PrevFrom, f.From, f.To}
	senderCond := ""
	if f.Sender != "" {
		args = append(args, f.Sender)
		senderCond = " AND sender=$4"
	}
	cte := fmt.Sprintf(`WITH cur AS (
			SELECT qname,
				count(*) FILTER (WHERE %s) hits,
				count(DISTINCT dev) FILTER (WHERE %s) devs,
				count(*) FILTER (WHERE %s
					AND (status='nxdomain' OR (status IS NULL AND rcode=3))) nx,
				count(*) FILTER (WHERE %s
					AND (status='ok' OR (status IS NULL AND rcode=0))) ok
			FROM dns_events WHERE ts>=$2 AND ts<$3%s GROUP BY qname
		), prev AS (
			SELECT qname, count(*) FILTER (WHERE %s) hits
			FROM dns_events WHERE ts>=$1 AND ts<$2%s GROUP BY qname
		), merged AS (
			SELECT c.qname, c.hits, COALESCE(p.hits,0) prev_hits,
				c.devs, c.nx, c.ok
			FROM cur c LEFT JOIN prev p USING (qname)
		)`, hitCond, hitCond, responseCond, responseCond, senderCond, hitCond, senderCond)
	queryArgs := append(append([]any{}, args...), limit)
	rows, err := s.pool.Query(ctx, cte+fmt.Sprintf(`
		SELECT qname, hits, prev_hits, devs, nx, ok
		FROM merged
		ORDER BY GREATEST(hits, prev_hits) DESC, qname
		LIMIT $%d`, len(queryArgs)), queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("域名情报导出: %w", err)
	}
	defer rows.Close()
	names := make([]string, 0, limit)
	for rows.Next() {
		var r DomainIntelRow
		if err := rows.Scan(&r.QName, &r.Hits, &r.PrevHits, &r.Devices, &r.NXDomain, &r.OK); err != nil {
			return nil, err
		}
		r.Delta = r.Hits - r.PrevHits
		if r.PrevHits > 0 {
			r.Change = float64(r.Delta) / float64(r.PrevHits)
		}
		out.Rows = append(out.Rows, r)
		names = append(names, r.QName)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return []DomainIntelRow{}, nil
	}
	if err := s.enrichDomainIntel(ctx, f.From, f.To, f.Sender, names, hitCond, responseCond, &out); err != nil {
		return nil, err
	}
	return out.Rows, nil
}
