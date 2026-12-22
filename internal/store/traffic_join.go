package store

import (
	"context"
	"fmt"
	"time"
)

// TrafficJoinFilter 是策略事件与 flow 关联覆盖的查询条件。
type TrafficJoinFilter struct {
	From, To time.Time
	Sender   string
}

type TrafficJoinRow struct {
	PolicyID int    `json:"policy_id"`
	Action   string `json:"action"`
	Flows    int64  `json:"flows"`
	Matched  int64  `json:"matched"`
}

// TrafficJoin 统计 v2 traffic 的 flow_id 覆盖，不代表策略命中一定伴随一条 flow：
// flow 采样/最小字节过滤会天然造成缺口。
type TrafficJoin struct {
	From      time.Time        `json:"from"`
	To        time.Time        `json:"to"`
	Total     int64            `json:"total"`
	WithID    int64            `json:"with_flow_id"`
	Matched   int64            `json:"matched"`
	Unmatched int64            `json:"unmatched"`
	Coverage  float64          `json:"coverage"`
	Rows      []TrafficJoinRow `json:"rows"`
}

func (s *Store) TrafficJoin(ctx context.Context, f TrafficJoinFilter) (TrafficJoin, error) {
	out := TrafficJoin{From: f.From, To: f.To, Rows: []TrafficJoinRow{}}
	args := []any{f.From, f.To}
	where := "ts>=$1 AND ts<$2"
	flowWhere := "ts>=$1::timestamptz - interval '10 minutes' AND ts<$2::timestamptz + interval '10 minutes'"
	if f.Sender != "" {
		args = append(args, f.Sender)
		where += fmt.Sprintf(" AND sender=$%d", len(args))
		flowWhere += fmt.Sprintf(" AND sender=$%d", len(args))
	}

	// 先得到每个策略事件唯一一份 matched 标记，再同时汇总总量和按策略分组；
	// 这样 flow_events 只参与一次关联。关联条件带时间范围，参数化后默认计划会
	// 倾向嵌套循环或 merge join，需要对两侧反复探测/排序；仅在本次只读事务内
	// 关闭这两种连接方式，改用实测更快的 hash join。
	sql := fmt.Sprintf(`WITH t AS (
			SELECT id, sender, flow_id, ts,
				COALESCE(policy_id,0) AS policy_id,
				COALESCE(NULLIF(action,''), CASE kind WHEN 'permit' THEN 'allow' WHEN 'ratelimit' THEN 'shape' ELSE 'deny' END) AS action
			FROM traffic_events WHERE %s
		), f AS (
			SELECT sender, flow_id, ts
			FROM flow_events
			WHERE %s AND flow_id IS NOT NULL AND flow_id <> ''
		), m AS MATERIALIZED (
			SELECT t.id, t.flow_id, t.policy_id, t.action,
				bool_or(f.sender IS NOT NULL) AS matched
			FROM t
			LEFT JOIN f
				ON f.sender=t.sender AND f.flow_id=t.flow_id
				AND f.ts>=t.ts-interval '10 minutes' AND f.ts<t.ts+interval '10 minutes'
			GROUP BY t.id, t.flow_id, t.policy_id, t.action
		), totals AS (
			SELECT count(*) AS total,
				count(*) FILTER (WHERE flow_id IS NOT NULL AND flow_id <> '') AS with_id,
				count(*) FILTER (WHERE matched) AS matched
			FROM m
		), policies AS (
			SELECT policy_id, action, count(*) AS flows,
				count(*) FILTER (WHERE matched) AS matched
			FROM m
			WHERE flow_id IS NOT NULL AND flow_id <> ''
			GROUP BY policy_id, action
			ORDER BY flows DESC, policy_id
			LIMIT 50
		)
		SELECT 'total'::text, total, with_id, matched, 0::integer, ''::text, 0::bigint, 0::bigint
		FROM totals
		UNION ALL
		SELECT 'policy'::text, 0::bigint, 0::bigint, 0::bigint, policy_id, action, flows, matched
		FROM policies
		ORDER BY 1 DESC, 7 DESC, 5`, where, flowWhere)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return out, fmt.Errorf("策略/flow 覆盖事务: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL enable_mergejoin = off`); err != nil {
		return out, fmt.Errorf("设置策略/flow 覆盖查询计划: %w", err)
	}
	if _, err := tx.Exec(ctx, `SET LOCAL enable_nestloop = off`); err != nil {
		return out, fmt.Errorf("设置策略/flow 覆盖查询计划: %w", err)
	}
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return out, fmt.Errorf("策略/flow 覆盖: %w", err)
	}
	for rows.Next() {
		var rowType, action string
		var total, withID, totalMatched, policyID, flows, matched int64
		if err := rows.Scan(&rowType, &total, &withID, &totalMatched, &policyID, &action, &flows, &matched); err != nil {
			rows.Close()
			return out, err
		}
		switch rowType {
		case "total":
			out.Total, out.WithID, out.Matched = total, withID, totalMatched
		case "policy":
			out.Rows = append(out.Rows, TrafficJoinRow{
				PolicyID: int(policyID),
				Action:   action,
				Flows:    flows,
				Matched:  matched,
			})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, fmt.Errorf("策略/flow 覆盖: %w", err)
	}
	rows.Close()
	if err := tx.Commit(ctx); err != nil {
		return out, fmt.Errorf("策略/flow 覆盖提交: %w", err)
	}
	out.Unmatched = out.WithID - out.Matched
	if out.WithID > 0 {
		out.Coverage = float64(out.Matched) / float64(out.WithID)
	}
	return out, nil
}
