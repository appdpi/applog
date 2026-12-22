package store

import (
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ArchiveRange 把一张原始表的范围数据导出为 CSV.GZ（COPY TO STDOUT），并登记到 export_jobs。
// 仅用于删除前归档；表名限定在可删原始表内。
func (s *Store) ArchiveRange(ctx context.Context, table string, from, to *time.Time, sender string) (string, int64, error) {
	allowed := false
	for _, v := range rawModuleTable {
		if v == table {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", 0, fmt.Errorf("不支持归档表 %s", table)
	}
	if strings.TrimSpace(s.exportDir) == "" {
		return "", 0, fmt.Errorf("导出目录未配置")
	}
	conds := []string{"true"}
	if from != nil {
		conds = append(conds, "ts >= "+quoteLiteral(from.UTC().Format(time.RFC3339)))
	}
	if to != nil {
		conds = append(conds, "ts < "+quoteLiteral(to.UTC().Format(time.RFC3339)))
	}
	if sender != "" {
		conds = append(conds, "sender = "+quoteLiteral(sender))
	}
	sqlCopy := fmt.Sprintf(`COPY (SELECT * FROM %s WHERE %s) TO STDOUT WITH (FORMAT csv, HEADER true)`,
		pgIdent(table), strings.Join(conds, " AND "))
	job, err := s.CreateExportJob(ctx, "system", "archive",
		fmt.Sprintf(`{"table":%q,"from":%q,"to":%q,"sender":%q}`, table, fmtVal(from), fmtVal(to), sender))
	if err != nil {
		return "", 0, fmt.Errorf("创建归档任务: %w", err)
	}
	_ = s.StartExportJob(ctx, job.ID)
	path := filepath.Join(s.exportDir, fmt.Sprintf("job-%d.csv.gz", job.ID))
	if err := os.MkdirAll(s.exportDir, 0o755); err != nil {
		_ = s.FinishExportJob(ctx, job.ID, "", "", err.Error())
		return "", 0, err
	}
	f, err := os.Create(path)
	if err != nil {
		_ = s.FinishExportJob(ctx, job.ID, "", "", err.Error())
		return "", 0, err
	}
	gz := gzip.NewWriter(f)
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", 0, err
	}
	_, copyErr := conn.Conn().PgConn().CopyTo(ctx, gz, sqlCopy)
	conn.Release()
	if copyErr != nil {
		_ = gz.Close()
		_ = f.Close()
		_ = os.Remove(path)
		_ = s.FinishExportJob(ctx, job.ID, "", "", copyErr.Error())
		return "", 0, fmt.Errorf("归档 %s: %w", table, copyErr)
	}
	if err := gz.Close(); err != nil {
		_ = f.Close()
		_ = s.FinishExportJob(ctx, job.ID, "", "", err.Error())
		return "", 0, err
	}
	if err := f.Close(); err != nil {
		_ = s.FinishExportJob(ctx, job.ID, "", "", err.Error())
		return "", 0, err
	}
	var size int64
	if st, err := os.Stat(path); err == nil {
		size = st.Size()
	}
	name := fmt.Sprintf("%s-%s.csv.gz", table, time.Now().UTC().Format("20060102-150405"))
	_ = s.FinishExportJob(ctx, job.ID, name, path, "")
	return name, size, nil
}

func fmtVal(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func quoteLiteral(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}
