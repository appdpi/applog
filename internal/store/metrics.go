package store

import (
	"context"
	"time"
)

// Metrics 是 /metrics 需要的少量运行态数据，直接查库，不引入额外依赖。
type Metrics struct {
	Partitions     map[string]int64
	IngestBatches  int64
	IngestErrors   int64
	LastReceivedAt *time.Time
	DBSizeBytes    int64
}

func (s *Store) Metrics(ctx context.Context) (Metrics, error) {
	m := Metrics{Partitions: map[string]int64{}}
	rows, err := s.metricPartitions(ctx)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var n int64
		if err := rows.Scan(&name, &n); err != nil {
			return m, err
		}
		m.Partitions[name] = n
	}
	if err := rows.Err(); err != nil {
		return m, err
	}
	var last *time.Time
	if err := s.pool.QueryRow(ctx, `SELECT count(*), max(received_at) FROM ingest_batches`).
		Scan(&m.IngestBatches, &last); err != nil {
		return m, err
	}
	m.LastReceivedAt = last
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM ingest_errors`).Scan(&m.IngestErrors); err != nil {
		return m, err
	}
	if err := s.pool.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&m.DBSizeBytes); err != nil {
		return m, err
	}
	return m, nil
}
