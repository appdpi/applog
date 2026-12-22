package store

import (
	"context"
	"strings"
	"time"
)

// DeadLetterQuery 是死信历史的筛选与分页条件。
// Sender 精确匹配；From/To 为半开区间 [From, To)。
type DeadLetterQuery struct {
	Sender   string
	From     *time.Time
	To       *time.Time
	Page     int
	PageSize int
}

// DeadLetterPage 是死信历史的一页结果；行类型沿用质量接口的 QualityError。
type DeadLetterPage struct {
	Rows     []QualityError `json:"rows"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

// ListDeadLetters 返回完整死信历史；无时间条件时不自动截到最近时间窗。
func (s *Store) ListDeadLetters(ctx context.Context, q DeadLetterQuery) (DeadLetterPage, error) {
	q.Page, q.PageSize = normalizePage(q.Page, q.PageSize, 20, 100)
	where, args := deadLetterWhere(q)
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM ingest_errors`+where, args...).Scan(&total); err != nil {
		return DeadLetterPage{}, err
	}
	out := DeadLetterPage{Rows: []QualityError{}, Total: total, Page: q.Page, PageSize: q.PageSize}
	if total == 0 {
		return out, nil
	}
	args = append(args, q.PageSize, (q.Page-1)*q.PageSize)
	sql := `SELECT id, received_at, COALESCE(sender,''), COALESCE(type,''), seq, reason
		FROM ingest_errors` + where + ` ORDER BY received_at DESC, id DESC LIMIT $` + itoa(len(args)-1) +
		` OFFSET $` + itoa(len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var e QualityError
		if err := rows.Scan(&e.ID, &e.ReceivedAt, &e.Sender, &e.Type, &e.Seq, &e.Reason); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, e)
	}
	return out, rows.Err()
}

func deadLetterWhere(q DeadLetterQuery) (string, []any) {
	conds := []string{}
	args := []any{}
	if sender := strings.TrimSpace(q.Sender); sender != "" {
		args = append(args, sender)
		conds = append(conds, "sender=$"+itoa(len(args)))
	}
	if q.From != nil {
		args = append(args, *q.From)
		conds = append(conds, "received_at >= $"+itoa(len(args)))
	}
	if q.To != nil {
		args = append(args, *q.To)
		conds = append(conds, "received_at < $"+itoa(len(args)))
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}
