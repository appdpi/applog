package api

import (
	"fmt"
	"net/http"
	"sort"
)

// handleMetrics 输出 Prometheus 文本格式，便于 node_exporter/prometheus 抓取。
// 不鉴权：只暴露计数与分区数，不含业务明细。
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	m, err := s.st.Metrics(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询指标失败")
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintln(w, "# HELP applog_up 进程存活")
	fmt.Fprintln(w, "# TYPE applog_up gauge")
	fmt.Fprintln(w, "applog_up 1")
	fmt.Fprintln(w, "# TYPE applog_db_size_bytes gauge")
	fmt.Fprintf(w, "applog_db_size_bytes %d\n", m.DBSizeBytes)
	fmt.Fprintln(w, "# TYPE applog_ingest_batches_total gauge")
	fmt.Fprintf(w, "applog_ingest_batches_total %d\n", m.IngestBatches)
	fmt.Fprintln(w, "# TYPE applog_ingest_errors_total gauge")
	fmt.Fprintf(w, "applog_ingest_errors_total %d\n", m.IngestErrors)
	fmt.Fprintln(w, "# TYPE applog_ingest_last_received_timestamp_seconds gauge")
	if m.LastReceivedAt != nil {
		fmt.Fprintf(w, "applog_ingest_last_received_timestamp_seconds %d\n", m.LastReceivedAt.Unix())
	} else {
		fmt.Fprintln(w, "applog_ingest_last_received_timestamp_seconds 0")
	}
	fmt.Fprintln(w, "# TYPE applog_partitions gauge")
	names := make([]string, 0, len(m.Partitions))
	for name := range m.Partitions {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(w, "applog_partitions{table=%q} %d\n", name, m.Partitions[name])
	}
}
