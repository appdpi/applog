package store

import (
	"context"
	"fmt"
	"time"
)

type RateValidity struct {
	Total    int64 `json:"total"`
	Valid1s  int64 `json:"valid_1s"`
	Valid60s int64 `json:"valid_60s"`
}

func (s *Store) RateValidity(ctx context.Context, from, to time.Time, sender string) (RateValidity, error) {
	var out RateValidity
	args := []any{from, to}
	where := "kind='ip' AND ts>=$1 AND ts<$2"
	if sender != "" {
		args = append(args, sender)
		where += fmt.Sprintf(" AND sender=$%d", len(args))
	}
	err := s.pool.QueryRow(ctx, `SELECT count(*),
			count(*) FILTER (WHERE rate_1s_valid=1),
			count(*) FILTER (WHERE rate_60s_valid=1)
		FROM snapshots_1m WHERE `+where, args...).Scan(&out.Total, &out.Valid1s, &out.Valid60s)
	return out, err
}
