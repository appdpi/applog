package store

import (
	"context"
	"strings"
	"time"
)

// AuditEntry 是一条管理操作审计。detail 只放结构化摘要，禁止写密码/token。
type AuditEntry struct {
	ID       int64     `json:"id"`
	TS       time.Time `json:"ts"`
	Username string    `json:"username"`
	Action   string    `json:"action"`
	Target   string    `json:"target,omitempty"`
	IP       string    `json:"ip,omitempty"`
	Result   string    `json:"result"`
	Detail   string    `json:"detail,omitempty"`
}

// AuditQuery 是审计列表的筛选与分页条件。
// Username 为大小写不敏感的子串匹配；From/To 为半开区间 [From, To)。
type AuditQuery struct {
	Action   string
	Username string
	From     *time.Time
	To       *time.Time
	Page     int
	PageSize int
}

// AuditPage 是审计列表的一页结果。
type AuditPage struct {
	Rows     []AuditEntry `json:"rows"`
	Total    int          `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
}

// AddAudit 尽力写入审计；调用方不应因为审计失败而回滚已完成的业务操作。
func (s *Store) AddAudit(ctx context.Context, e AuditEntry) error {
	if e.Result == "" {
		e.Result = "ok"
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO audit_log (username,action,target,ip,result,detail)
		VALUES ($1,$2,$3,$4,$5,$6)`, e.Username, e.Action, e.Target, e.IP, e.Result, e.Detail)
	return err
}

// ListAudit 按动作/用户/时间范围筛选审计，并按时间倒序分页。
func (s *Store) ListAudit(ctx context.Context, q AuditQuery) (AuditPage, error) {
	q.Page, q.PageSize = normalizePage(q.Page, q.PageSize, 50, 200)
	where, args := auditWhere(q)
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log`+where, args...).Scan(&total); err != nil {
		return AuditPage{}, err
	}
	out := AuditPage{Rows: []AuditEntry{}, Total: total, Page: q.Page, PageSize: q.PageSize}
	if total == 0 {
		return out, nil
	}
	args = append(args, q.PageSize, (q.Page-1)*q.PageSize)
	sql := `SELECT id, ts, username, action, target, ip, result, detail
		FROM audit_log` + where + ` ORDER BY ts DESC, id DESC LIMIT $` + itoa(len(args)-1) +
		` OFFSET $` + itoa(len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.TS, &e.Username, &e.Action, &e.Target, &e.IP, &e.Result, &e.Detail); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, e)
	}
	return out, rows.Err()
}

func auditWhere(q AuditQuery) (string, []any) {
	conds := []string{}
	args := []any{}
	if action := strings.TrimSpace(q.Action); action != "" {
		args = append(args, action)
		conds = append(conds, "action=$"+itoa(len(args)))
	}
	if user := strings.TrimSpace(q.Username); user != "" {
		args = append(args, user)
		conds = append(conds, "strpos(lower(username), lower($"+itoa(len(args))+")) > 0")
	}
	if q.From != nil {
		args = append(args, *q.From)
		conds = append(conds, "ts >= $"+itoa(len(args)))
	}
	if q.To != nil {
		args = append(args, *q.To)
		conds = append(conds, "ts < $"+itoa(len(args)))
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}
