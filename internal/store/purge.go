package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PurgeRequest 描述一次范围删除。
type PurgeRequest struct {
	Scope   string     `json:"scope"` // all | sender
	Sender  string     `json:"sender,omitempty"`
	From    *time.Time `json:"from,omitempty"`
	To      *time.Time `json:"to,omitempty"`
	Modules []string   `json:"modules"`
	Archive bool       `json:"archive"`
}

// PurgeModuleStat 是预览里单个模块的删除量。
type PurgeModuleStat struct {
	Module   string `json:"module"`
	Rows     int64  `json:"rows"`
	Bytes    int64  `json:"bytes"`
	FastPath bool   `json:"fast_path"`
	Note     string `json:"note,omitempty"`
}

// PurgePreview 是删除前的预估。
type PurgePreview struct {
	Request        PurgeRequest      `json:"request"`
	Modules        []PurgeModuleStat `json:"modules"`
	TotalRows      int64             `json:"total_rows"`
	EstimatedBytes int64             `json:"estimated_bytes"`
	Warnings       []string          `json:"warnings,omitempty"`
}

// PurgeJob 是 purge_jobs 的一行。
type PurgeJob struct {
	ID          int64      `json:"id"`
	Requester   string     `json:"requester"`
	Scope       string     `json:"scope"`
	Sender      string     `json:"sender"`
	From        *time.Time `json:"from,omitempty"`
	To          *time.Time `json:"to,omitempty"`
	Modules     []string   `json:"modules"`
	Archive     bool       `json:"archive"`
	Status      string     `json:"status"`
	Progress    string     `json:"progress"`
	RowsDeleted int64      `json:"rows_deleted"`
	BytesBefore int64      `json:"bytes_before"`
	BytesAfter  int64      `json:"bytes_after"`
	Error       string     `json:"error,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

var PurgeModules = []string{"flow", "dns", "traffic", "snapshot", "qoe", "agg", "session", "meta"}

var rawModuleTable = map[string]string{
	"flow":     "flow_events",
	"dns":      "dns_events",
	"traffic":  "traffic_events",
	"snapshot": "snapshots_1m",
}

func (r PurgeRequest) validate() error {
	if r.Scope != "all" && r.Scope != "sender" {
		return errors.New("scope 只能是 all 或 sender")
	}
	if r.Scope == "sender" && strings.TrimSpace(r.Sender) == "" {
		return errors.New("按发送端删除需要 sender")
	}
	if len(r.Modules) == 0 {
		return errors.New("至少选择一个模块")
	}
	for _, m := range r.Modules {
		if _, ok := rawModuleTable[m]; ok {
			continue
		}
		switch m {
		case "qoe", "agg", "session", "meta":
		default:
			return fmt.Errorf("未知模块 %q", m)
		}
	}
	if r.Scope == "all" && (r.From == nil || r.To == nil) {
		return errors.New("按时间范围删除需要 from/to")
	}
	if r.From != nil && r.To != nil && !r.From.Before(*r.To) {
		return errors.New("from 必须早于 to")
	}
	if r.Scope == "sender" && containsModule(r.Modules, "session") && !containsModule(r.Modules, "flow") {
		return errors.New("按发送端清理会话聚合必须同时选择 flow（会话聚合无 sender 维度，需要按剩余原始流量重建）")
	}
	return nil
}

func (s *Store) PreviewPurge(ctx context.Context, req PurgeRequest) (PurgePreview, error) {
	out := PurgePreview{Request: req, Modules: []PurgeModuleStat{}}
	if err := req.validate(); err != nil {
		return out, err
	}
	for _, m := range req.Modules {
		stat, err := s.previewPurgeModule(ctx, req, m)
		if err != nil {
			return out, err
		}
		out.Modules = append(out.Modules, stat)
		out.TotalRows += stat.Rows
		out.EstimatedBytes += stat.Bytes
	}
	if req.Scope == "sender" && containsModule(req.Modules, "flow") {
		out.Warnings = append(out.Warnings, "包含 flow 会同时删除对应范围的体验聚合并重建会话聚合")
	}
	if req.Scope == "sender" && containsModule(req.Modules, "snapshot") {
		out.Warnings = append(out.Warnings, "包含 snapshot 会级联删除对应范围的趋势聚合")
	}
	if req.Scope == "sender" && containsModule(req.Modules, "meta") {
		out.Warnings = append(out.Warnings, "包含 meta 会删除该发送端在 devices/device_assets/snapshot_state/interfaces 的记录（保留名称与令牌配置）")
	}
	return out, nil
}

func containsModule(ms []string, m string) bool {
	for _, v := range ms {
		if v == m {
			return true
		}
	}
	return false
}

func (s *Store) previewPurgeModule(ctx context.Context, req PurgeRequest, module string) (PurgeModuleStat, error) {
	stat := PurgeModuleStat{Module: module}
	switch module {
	case "flow", "dns", "traffic", "snapshot":
		table := rawModuleTable[module]
		where, args := purgeWhere(req, "ts")
		var rows int64
		q := fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s`, pgIdent(table), where)
		if err := s.pool.QueryRow(ctx, q, args...).Scan(&rows); err != nil {
			return stat, fmt.Errorf("预览 %s: %w", table, err)
		}
		stat.Rows = rows
		stat.Bytes = estimateRowsBytes(ctx, s, table, rows)
		if s.engine == StorageEngineTimescale {
			stat.FastPath = false
			stat.Note = "TimescaleDB 模式按行删除，可能解压压缩 chunk"
		} else {
			stat.FastPath = req.Scope == "all" && req.From != nil && req.To != nil &&
				isWholeDays(req.From, req.To) && !dayUTC(time.Now()).Equal(dayUTC(*req.From))
			if stat.FastPath {
				stat.Note = "整日范围可直接 DROP 分区"
			} else if req.From != nil && dayUTC(time.Now()).Equal(dayUTC(*req.From)) {
				stat.Note = "当天分区不 DROP（采集仍在写入），按行删除"
			}
		}
	case "qoe":
		rows, err := s.countBucket(ctx, "agg_qoe_1m", req)
		if err != nil {
			return stat, err
		}
		stat.Rows = rows
		stat.Bytes = estimateRowsBytes(ctx, s, "agg_qoe_1m", rows)
	case "agg":
		var rows int64
		for _, t := range []string{"agg_1m", "agg_1h", "agg_1d"} {
			n, err := s.countBucket(ctx, t, req)
			if err != nil {
				return stat, err
			}
			rows += n
		}
		stat.Rows = rows
		stat.Bytes = estimateRowsBytes(ctx, s, "agg_1m", rows)
	case "session":
		stat.Note = "会话聚合无 sender 维度：按发送端删除时会在删除后重建受影响区间"
	case "meta":
		if req.Scope != "sender" {
			stat.Note = "meta 仅支持按发送端删除"
			break
		}
		counts := map[string]string{
			"device_assets":  `SELECT count(*) FROM device_assets WHERE sender=$1`,
			"snapshot_state": `SELECT count(*) FROM snapshot_state WHERE sender=$1`,
			"devices":        `SELECT count(*) FROM devices WHERE sender=$1`,
			"interfaces":     `SELECT count(*) FROM interfaces WHERE sender=$1`,
		}
		for _, q := range counts {
			var n int64
			if err := s.pool.QueryRow(ctx, q, req.Sender).Scan(&n); err == nil {
				stat.Rows += n
			}
		}
	}
	return stat, nil
}

func estimateRowsBytes(ctx context.Context, s *Store, table string, rows int64) int64 {
	if rows <= 0 {
		return 0
	}
	var total, count int64
	if s.engine == StorageEngineTimescale && isFactTable(table) {
		var err error
		total, err = s.hypertableSize(ctx, table)
		if err != nil {
			return 0
		}
		if err := s.pool.QueryRow(ctx, fmt.Sprintf("SELECT count(*) FROM %s", pgIdent(table))).Scan(&count); err != nil || count == 0 {
			return 0
		}
	} else {
		err := s.pool.QueryRow(ctx, fmt.Sprintf(
			`SELECT COALESCE((SELECT sum(pg_total_relation_size(i.inhrelid)) FROM pg_inherits i
				JOIN pg_class p ON p.oid = i.inhparent WHERE p.relname = $1),
				pg_total_relation_size($1::regclass)), count(*) FROM %s`, pgIdent(table)), table).
			Scan(&total, &count)
		if err != nil || count == 0 {
			return 0
		}
	}
	return int64(float64(rows) * (float64(total) / float64(count)))
}

func pgIdentParam(table string) string { return "'" + table + "'" }

func purgeWhere(req PurgeRequest, tsCol string) (string, []any) {
	conds := []string{}
	args := []any{}
	if req.From != nil {
		args = append(args, *req.From)
		conds = append(conds, fmt.Sprintf("%s >= $%d", tsCol, len(args)))
	}
	if req.To != nil {
		args = append(args, *req.To)
		conds = append(conds, fmt.Sprintf("%s < $%d", tsCol, len(args)))
	}
	if req.Scope == "sender" {
		args = append(args, req.Sender)
		conds = append(conds, fmt.Sprintf("sender = $%d", len(args)))
	}
	if len(conds) == 0 {
		return "true", args
	}
	return strings.Join(conds, " AND "), args
}

func (s *Store) countBucket(ctx context.Context, table string, req PurgeRequest) (int64, error) {
	where, args := purgeWhere(req, "bucket")
	var n int64
	if err := s.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s`, pgIdent(table), where), args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("预览 %s: %w", table, err)
	}
	return n, nil
}

func isWholeDays(from, to *time.Time) bool {
	if from == nil || to == nil {
		return false
	}
	return from.Equal(dayUTC(*from)) && to.Equal(dayUTC(*to))
}

// ---------------------------------------------------------------- 任务

// CreatePurgeJob 写入一个待执行任务并返回 ID。
func (s *Store) CreatePurgeJob(ctx context.Context, requester string, req PurgeRequest) (int64, error) {
	if err := req.validate(); err != nil {
		return 0, err
	}
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO purge_jobs
		(requester, scope, sender, from_ts, to_ts, modules, archive, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'pending') RETURNING id`,
		requester, req.Scope, req.Sender, req.From, req.To, req.Modules, req.Archive).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("创建删除任务: %w", err)
	}
	return id, nil
}

func (s *Store) GetPurgeJob(ctx context.Context, id int64) (PurgeJob, error) {
	var j PurgeJob
	err := s.pool.QueryRow(ctx, `SELECT id, requester, scope, sender, from_ts, to_ts, modules, archive,
		status, progress, rows_deleted, bytes_before, bytes_after, error,
		created_at, started_at, finished_at FROM purge_jobs WHERE id=$1`, id).Scan(
		&j.ID, &j.Requester, &j.Scope, &j.Sender, &j.From, &j.To, &j.Modules, &j.Archive,
		&j.Status, &j.Progress, &j.RowsDeleted, &j.BytesBefore, &j.BytesAfter, &j.Error,
		&j.CreatedAt, &j.StartedAt, &j.FinishedAt)
	if err != nil {
		return j, err
	}
	return j, nil
}

// ListPurgeJobs 返回最近的删除任务。
func (s *Store) ListPurgeJobs(ctx context.Context, limit int) ([]PurgeJob, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `SELECT id, requester, scope, sender, from_ts, to_ts, modules, archive,
		status, progress, rows_deleted, bytes_before, bytes_after, error,
		created_at, started_at, finished_at FROM purge_jobs ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PurgeJob{}
	for rows.Next() {
		var j PurgeJob
		if err := rows.Scan(&j.ID, &j.Requester, &j.Scope, &j.Sender, &j.From, &j.To, &j.Modules, &j.Archive,
			&j.Status, &j.Progress, &j.RowsDeleted, &j.BytesBefore, &j.BytesAfter, &j.Error,
			&j.CreatedAt, &j.StartedAt, &j.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) updatePurgeJob(ctx context.Context, id int64, sets string, args ...any) {
	q := fmt.Sprintf(`UPDATE purge_jobs SET %s WHERE id=$%d`, sets, len(args)+1)
	args = append(args, id)
	if _, err := s.pool.Exec(ctx, q, args...); err != nil {
		// 任务进度更新失败不应中断删除，但要能排查。
		fmt.Printf("更新删除任务 %d 失败: %v\n", id, err)
	}
}

// RunPurgeJob 执行删除任务；只允许 pending → running 一次。
func (s *Store) RunPurgeJob(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE purge_jobs SET status='running', started_at=now() WHERE id=$1 AND status='pending'`, id)
	if err != nil || tag.RowsAffected() == 0 {
		return fmt.Errorf("任务 %d 不是待执行状态", id)
	}
	job, err := s.GetPurgeJob(ctx, id)
	if err != nil {
		return err
	}
	req := PurgeRequest{Scope: job.Scope, Sender: job.Sender, From: job.From, To: job.To, Modules: job.Modules, Archive: job.Archive}
	before, _ := s.ManagedBytes(ctx)
	s.updatePurgeJob(ctx, id, "bytes_before=$1", before)

	var total int64
	var runErr error
	flowDeleted := false
	snapshotDeleted := false
	var affectedFrom, affectedTo time.Time
	for _, m := range req.Modules {
		var n int64
		switch m {
		case "flow", "dns", "traffic", "snapshot":
			if m == "flow" && req.Scope == "sender" {
				affectedFrom, affectedTo = s.senderFlowSpan(ctx, req.Sender)
			}
			table := rawModuleTable[m]
			if req.Archive {
				sender := ""
				if req.Scope == "sender" {
					sender = req.Sender
				}
				name, size, aerr := s.ArchiveRange(ctx, table, req.From, req.To, sender)
				if aerr != nil {
					s.finishPurgeJob(ctx, id, "failed", total, fmt.Errorf("归档 %s 失败，已中止删除: %w", table, aerr))
					return aerr
				}
				s.updatePurgeJob(ctx, id, "progress=$1", fmt.Sprintf("%s 已归档 %s（%d 字节）", m, name, size))
			}
			n, runErr = s.deleteRawRange(ctx, table, req)
			if m == "flow" {
				flowDeleted = true
			}
			if m == "snapshot" {
				snapshotDeleted = true
			}
		case "qoe":
			n, runErr = s.deleteBucketRange(ctx, []string{"agg_qoe_1m"}, req)
		case "agg":
			n, runErr = s.deleteBucketRange(ctx, []string{"agg_1m", "agg_1h", "agg_1d"}, req)
		case "session":
			// 实际处理放在级联阶段（需要 flow 删除结果）。
		case "meta":
			n, runErr = s.deleteSenderMeta(ctx, req)
		}
		if runErr != nil {
			s.finishPurgeJob(ctx, id, "failed", total, runErr)
			return runErr
		}
		total += n
		s.updatePurgeJob(ctx, id, "rows_deleted=$1, progress=$2", total, m+" 完成，累计 "+fmt.Sprint(total)+" 行")
	}

	// 级联：flow → QoE + 会话重建；snapshot → 趋势聚合。
	if flowDeleted {
		n, err := s.deleteBucketRange(ctx, []string{"agg_qoe_1m"}, req)
		if err != nil {
			s.finishPurgeJob(ctx, id, "failed", total, err)
			return err
		}
		total += n
		if err := s.rebuildSessionAfterPurge(ctx, req, true, affectedFrom, affectedTo); err != nil {
			s.finishPurgeJob(ctx, id, "failed", total, err)
			return err
		}
	} else if containsModule(req.Modules, "session") {
		if err := s.rebuildSessionAfterPurge(ctx, req, false, time.Time{}, time.Time{}); err != nil {
			s.finishPurgeJob(ctx, id, "failed", total, err)
			return err
		}
	}
	if snapshotDeleted {
		n, err := s.deleteBucketRange(ctx, []string{"agg_1m", "agg_1h", "agg_1d"}, req)
		if err != nil {
			s.finishPurgeJob(ctx, id, "failed", total, err)
			return err
		}
		total += n
	}

	s.finishPurgeJob(ctx, id, "done", total, nil)
	_, _ = s.EmitSystemEvent(ctx, "info", "purge", fmt.Sprintf("job-%d", id),
		"范围删除完成", map[string]any{"job_id": id, "rows": total, "scope": req.Scope, "sender": req.Sender,
			"modules": req.Modules, "bytes_before": job.BytesBefore})
	return nil
}

func (s *Store) finishPurgeJob(ctx context.Context, id int64, status string, rows int64, runErr error) {
	after, _ := s.ManagedBytes(ctx)
	msg := ""
	if runErr != nil {
		msg = runErr.Error()
	}
	s.updatePurgeJob(ctx, id, "status=$1, rows_deleted=$2, bytes_after=$3, error=$4, finished_at=now()",
		status, rows, after, msg)
}

// senderFlowSpan 返回该发送端 flow_events 的时间跨度，用于收窄重建范围。
func (s *Store) senderFlowSpan(ctx context.Context, sender string) (time.Time, time.Time) {
	var from, to *time.Time
	_ = s.pool.QueryRow(ctx,
		`SELECT min(ts), max(ts) FROM flow_events WHERE sender=$1`, sender).Scan(&from, &to)
	if from == nil || to == nil {
		return time.Time{}, time.Time{}
	}
	return *from, to.Add(time.Minute)
}

// deleteRawRange 删除原始表在范围内的数据；原生模式整日且全发送端时直接 DROP 分区，
// TimescaleDB 模式按行 DELETE（压缩 chunk 上的 DML 已在 2.29 实测可用）。
func (s *Store) deleteRawRange(ctx context.Context, table string, req PurgeRequest) (int64, error) {
	if s.engine == StorageEngineTimescale {
		return s.deleteRawRangeTimescale(ctx, table, req)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.relname FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_class p ON p.oid = i.inhparent
		JOIN pg_namespace n ON n.oid = p.relnamespace
		WHERE n.nspname = current_schema() AND p.relname = $1`, table)
	if err != nil {
		return 0, err
	}
	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return 0, err
		}
		names = append(names, name)
	}
	rows.Close()
	var total int64
	for _, name := range names {
		day, ok := parsePartitionDay(name)
		if !ok {
			continue
		}
		dayStart := dayUTC(day)
		dayEnd := dayStart.AddDate(0, 0, 1)
		lo, hi := dayStart, dayEnd
		if req.From != nil && req.From.After(lo) {
			lo = *req.From
		}
		if req.To != nil && req.To.Before(hi) {
			hi = *req.To
		}
		if !lo.Before(hi) {
			continue
		}
		// 当天分区不走 DROP：删除期间采集仍在写，等下一次维护重建前会入库失败。
		if req.Scope == "all" && req.From != nil && req.To != nil &&
			!req.From.After(dayStart) && !req.To.Before(dayEnd) &&
			!dayUTC(time.Now()).Equal(dayStart) {
			if _, err := s.pool.Exec(ctx, "DROP TABLE IF EXISTS "+pgIdent(name)); err != nil {
				return total, fmt.Errorf("删除分区 %s: %w", name, err)
			}
			// 分区已从库里消失；同步清掉缓存，后续 EnsurePartitions 才能按需重建。
			s.partMu.Lock()
			delete(s.known, name)
			s.partMu.Unlock()
			continue
		}
		where := "ts >= $1 AND ts < $2"
		args := []any{lo, hi}
		if req.Scope == "sender" {
			where += " AND sender = $3"
			args = append(args, req.Sender)
		}
		tag, err := s.pool.Exec(ctx,
			fmt.Sprintf(`DELETE FROM %s WHERE %s`, pgIdent(table), where), args...)
		if err != nil {
			return total, fmt.Errorf("删除 %s: %w", table, err)
		}
		total += tag.RowsAffected()
	}
	return total, nil
}

var bucketTrunc = map[string]string{
	"agg_1m":           "minute",
	"agg_1h":           "hour",
	"agg_1d":           "day",
	"agg_qoe_1m":       "minute",
	"agg_sess_1m":      "minute",
	"agg_sess_1h":      "hour",
	"agg_sess_1d":      "day",
	"agg_sess_port_1h": "hour",
	"agg_sess_port_1d": "day",
}

// deleteBucketRange 删除重叠的聚合桶（整桶删除，允许轻微多删）。
func (s *Store) deleteBucketRange(ctx context.Context, tables []string, req PurgeRequest) (int64, error) {
	var total int64
	for _, table := range tables {
		trunc, ok := bucketTrunc[table]
		if !ok {
			return total, fmt.Errorf("未知聚合表 %s", table)
		}
		where := "true"
		args := []any{}
		if req.From != nil {
			args = append(args, *req.From)
			where = fmt.Sprintf("bucket >= date_trunc('%s', $1::timestamptz)", trunc)
		}
		if req.To != nil {
			args = append(args, *req.To)
			if where == "true" {
				where = fmt.Sprintf("bucket < $%d", len(args))
			} else {
				where += fmt.Sprintf(" AND bucket < $%d", len(args))
			}
		}
		if req.Scope == "sender" {
			args = append(args, req.Sender)
			where += fmt.Sprintf(" AND sender = $%d", len(args))
		}
		tag, err := s.pool.Exec(ctx,
			fmt.Sprintf(`DELETE FROM %s WHERE %s`, pgIdent(table), where), args...)
		if err != nil {
			return total, fmt.Errorf("删除 %s: %w", table, err)
		}
		total += tag.RowsAffected()
	}
	return total, nil
}

func (s *Store) deleteSenderMeta(ctx context.Context, req PurgeRequest) (int64, error) {
	if req.Scope != "sender" {
		return 0, nil
	}
	var total int64
	for _, table := range []string{"device_assets", "snapshot_state", "interfaces", "devices"} {
		tag, err := s.pool.Exec(ctx,
			fmt.Sprintf(`DELETE FROM %s WHERE sender=$1`, table), req.Sender)
		if err != nil {
			return total, fmt.Errorf("删除 %s: %w", table, err)
		}
		total += tag.RowsAffected()
	}
	return total, nil
}

// rebuildSessionAfterPurge 重建会话聚合；bySender 时按剩余原始数据全量重算受影响区间。
func (s *Store) rebuildSessionAfterPurge(ctx context.Context, req PurgeRequest, flowDeleted bool, spanFrom, spanTo time.Time) error {
	from := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if !spanFrom.IsZero() {
		from = spanFrom
	} else if req.From != nil {
		from = dayUTC(*req.From)
	}
	to := time.Now().UTC().Add(time.Minute)
	if !spanTo.IsZero() {
		to = spanTo
	} else if req.To != nil {
		to = *req.To
	}
	if req.Scope == "sender" && from.IsZero() {
		return nil
	}
	// 全发送端删除 flow 后没有原始数据可重建，只删桶。
	if flowDeleted && req.Scope == "all" {
		_, err := s.deleteBucketRange(ctx,
			[]string{"agg_sess_1m", "agg_sess_1h", "agg_sess_1d", "agg_sess_port_1h", "agg_sess_port_1d"}, req)
		return err
	}
	return s.RebuildSessionAggRange(ctx, from, to)
}

// PreviewPurgeValidate 供测试直接校验请求。
func (s *Store) PreviewPurgeValidate(r PurgeRequest) error { return r.validate() }

// Validate 导出请求校验，供 API 层在创建前检查。
func (r PurgeRequest) Validate() error { return r.validate() }

// CancelPurgeJob 只在 pending 状态可取消。
func (s *Store) CancelPurgeJob(ctx context.Context, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE purge_jobs SET status='cancelled', finished_at=now() WHERE id=$1 AND status='pending'`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) deleteRawRangeTimescale(ctx context.Context, table string, req PurgeRequest) (int64, error) {
	where := "true"
	args := []any{}
	if req.From != nil {
		args = append(args, *req.From)
		where = fmt.Sprintf("ts >= $%d", len(args))
	}
	if req.To != nil {
		args = append(args, *req.To)
		if where == "true" {
			where = fmt.Sprintf("ts < $%d", len(args))
		} else {
			where += fmt.Sprintf(" AND ts < $%d", len(args))
		}
	}
	if req.Scope == "sender" {
		args = append(args, req.Sender)
		where += fmt.Sprintf(" AND sender = $%d", len(args))
	}
	tag, err := s.pool.Exec(ctx,
		fmt.Sprintf(`DELETE FROM %s WHERE %s`, pgIdent(table), where), args...)
	if err != nil {
		return 0, fmt.Errorf("删除 %s: %w", table, err)
	}
	return tag.RowsAffected(), nil
}
