import { http } from "@/utils/http";
import type { ExportJob, QualityError, ReportSchedule } from "@/api/applog";

export interface AdminStatus {
  generated_at: string;
  version: string;
  uptime_seconds: number;
  db_size_bytes: number;
  ingest: {
    batches: number;
    errors: number;
    last_received_at?: string | null;
    lag_seconds: number;
    recent_errors: Array<{
      received_at: string;
      sender?: string;
      type?: string;
      reason: string;
    }>;
  };
  partitions: Record<string, number>;
  senders: { total: number; active: number };
  users: { total: number; admins: number; disabled: number };
  reports: { total: number; failed: number };
  export_jobs: { total: number; pending: number; failed: number };
  retention: { flow_days: number; snapshot_days: number };
}

export interface SenderConfig {
  sender: string;
  display_name: string;
  enabled: boolean;
  note?: string;
  token_prefix?: string;
  token_last_used_at?: string;
  token_last_ip?: string;
  prev_token_expires_at?: string;
  first_seen?: string;
  last_seen?: string;
  devices: number;
  /** 按可归属表行数占比估算的存储占用；缺省表示估算不可用。 */
  storage_bytes?: number;
}

export interface RetentionSettings {
  flow_days: number;
  dns_days: number;
  traffic_days: number;
  snapshot_days: number;
  agg_1m_days: number;
  agg_1h_days: number;
  agg_1d_days: number;
  qoe_days: number;
  sess_1m_days: number;
  sess_1h_days: number;
  sess_1d_days: number;
  batches_days: number;
  dead_letter_days: number;
  export_days: number;
  audit_days: number;
  max_query_span_days: number;
  max_managed_bytes: number;
  min_keep_days: number;
  storage_warn_pct: number;
  archive_before_delete: boolean;
}

export type ColumnstoreMode = "off" | "env" | "custom";

export interface ColumnstoreSettings {
  after_days: number;
  mode: ColumnstoreMode;
  env_after_days: number;
  configured?: boolean;
}

export interface ColumnstoreUpdate {
  mode: ColumnstoreMode;
  after_days?: number;
}

export interface ColumnstoreStatus {
  status: "idle" | "running" | "done" | "error";
  started_at?: string;
  finished_at?: string;
  after_days?: number;
  newly_compressed?: Record<string, number>;
  error?: string;
}

export interface IngestSettings {
  mode: "compat" | "strict";
  global_token_configured: boolean;
  global_token?: string;
}

export interface TableStat {
  table: string;
  description?: string;
  partitions: number;
  bytes: number;
  oldest?: string;
  newest?: string;
  daily_bytes: number;
  compressed_chunks?: number;
  columnstore_bytes?: number;
  before_compression_bytes?: number;
}

export interface MaintenanceRun {
  id: number;
  started_at: string;
  finished_at?: string;
  trigger: string;
  ok: boolean;
  dropped_partitions: string[];
  freed_bytes: number;
  batches_deleted: number;
  errors_deleted: number;
  audit_deleted: number;
  export_deleted: number;
  error?: string;
  managed_bytes_before: number;
  managed_bytes_after: number;
  evicted?: string[];
  capacity_unmet: boolean;
}

export interface NotifySettings {
  webhook_url: string;
  enabled: boolean;
  events: string[];
  secret?: string;
  secret_configured?: boolean;
}

export interface SystemEvent {
  id: number;
  ts: string;
  level: "info" | "warning" | "critical" | "error" | string;
  kind: string;
  key: string;
  title: string;
  detail?: Record<string, unknown>;
  notified_at?: string;
  acked_at?: string;
}

export interface NotifyDelivery {
  id: number;
  event_id: number;
  event_title?: string;
  url: string;
  status: string;
  http_status: number;
  attempts: number;
  error?: string;
  ts: string;
}

export interface SenderCoverage {
  sender: string;
  display_name: string;
  devices: number;
  hostname_pct: number;
  mac_pct: number;
  app_name_pct: number;
  peak_pct: number;
  app_samples: number;
  peak_samples: number;
}

export interface PurgeRequest {
  scope: "all" | "sender";
  sender?: string;
  from?: string;
  to?: string;
  modules: string[];
  archive?: boolean;
}

export interface PurgeModuleStat {
  module: string;
  rows: number;
  bytes: number;
  fast_path: boolean;
  note?: string;
}

export interface PurgePreview {
  request: PurgeRequest;
  modules: PurgeModuleStat[];
  total_rows: number;
  estimated_bytes: number;
  warnings?: string[];
}

export interface PurgeSenderOption {
  sender: string;
  display_name: string;
  enabled: boolean;
}

export interface PurgeJob {
  id: number;
  requester: string;
  scope: string;
  sender: string;
  from?: string;
  to?: string;
  modules: string[];
  status: "pending" | "running" | "done" | "failed" | "cancelled" | string;
  progress: string;
  rows_deleted: number;
  bytes_before: number;
  bytes_after: number;
  error?: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
}

export interface AdminUser {
  username: string;
  role: "admin" | "data_admin" | "viewer" | string;
  disabled: boolean;
  failed_attempts: number;
  locked_until?: string;
  created_at?: string;
  updated_at?: string;
}

export interface AuthSettings {
  max_failed: number;
  lock_minutes: number;
}

export const saveAuthSettings = (data: AuthSettings) =>
  http.request<{ auth: AuthSettings }>("put", "/api/v1/admin/settings", {
    data: { auth: data }
  });

export interface AdminJobs {
  reports: ReportSchedule[];
  exports: ExportJob[];
}

export const previewPurge = (data: PurgeRequest) =>
  http.request<PurgePreview>("post", "/api/v1/admin/purge/preview", { data });

export const createPurgeJob = (data: PurgeRequest) =>
  http.request<{ id: number }>("post", "/api/v1/admin/purge", { data });

export const getPurgeJobs = (limit = 20) =>
  http.request<{ rows: PurgeJob[] }>("get", "/api/v1/admin/purge/jobs", {
    params: { limit }
  });

export const getPurgeJob = (id: number) =>
  http.request<PurgeJob>("get", `/api/v1/admin/purge/jobs/${id}`);

export const cancelPurgeJob = (id: number) =>
  http.request<{ ok: boolean }>(
    "post",
    `/api/v1/admin/purge/jobs/${id}/cancel`
  );

export const getAdminSenders = () =>
  http.request<{ rows: SenderConfig[] }>("get", "/api/v1/admin/senders");

export const getSenderStorage = (sender: string) =>
  http.request<{ sender: string; storage_bytes: number }>(
    "get",
    `/api/v1/admin/senders/${encodeURIComponent(sender)}/storage`
  );

export const getPurgeSenders = () =>
  http.request<{ rows: PurgeSenderOption[] }>(
    "get",
    "/api/v1/admin/purge/senders"
  );

export const updateAdminSender = (
  sender: string,
  data: { display_name?: string; enabled?: boolean; note?: string }
) =>
  http.request<SenderConfig>(
    "patch",
    `/api/v1/admin/senders/${encodeURIComponent(sender)}`,
    { data }
  );

export const deleteAdminSender = (sender: string) =>
  http.request<{ ok: boolean }>(
    "delete",
    `/api/v1/admin/senders/${encodeURIComponent(sender)}`
  );

export const getAdminSettings = () =>
  http.request<{
    retention: RetentionSettings;
    columnstore?: ColumnstoreSettings;
    ingest: IngestSettings;
    notify: NotifySettings;
    auth: AuthSettings;
    auth_error?: string;
    notify_error?: string;
    columnstore_error?: string;
  }>("get", "/api/v1/admin/settings");

export const getColumnstoreStatus = () =>
  http.request<ColumnstoreStatus>("get", "/api/v1/admin/columnstore/status");

export const compressColumnstore = (after_days?: number) =>
  http.request<ColumnstoreStatus>("post", "/api/v1/admin/columnstore/compress", {
    ...(after_days !== undefined ? { data: { after_days } } : {})
  });

export const saveNotifySettings = (data: NotifySettings) =>
  http.request<{ notify: NotifySettings }>("put", "/api/v1/admin/settings", {
    data: { notify: data }
  });

export const testNotify = () =>
  http.request<{ ok: boolean; created: boolean }>(
    "post",
    "/api/v1/admin/notify/test"
  );

export const getNotifyDeliveries = (limit = 20) =>
  http.request<{ rows: NotifyDelivery[] }>(
    "get",
    "/api/v1/admin/notify/deliveries",
    { params: { limit } }
  );

export const getSystemEvents = (params: {
  limit?: number;
  kind?: string;
  level?: string;
  unacked?: boolean;
}) =>
  http.request<{ rows: SystemEvent[]; unacked: number }>(
    "get",
    "/api/v1/admin/events",
    { params: { ...params, unacked: params.unacked ? 1 : undefined } }
  );

export const ackSystemEvent = (id: number) =>
  http.request<{ ok: boolean; count: number }>(
    "post",
    `/api/v1/admin/events/${id}/ack`
  );

export const ackAllSystemEvents = () =>
  http.request<{ ok: boolean; count: number }>("post", "/api/v1/admin/events/ack");

export interface AppCoverageRow {
  app_id: number;
  name: string;
  name_zh: string;
  category: string;
  last_seen: string;
}

export interface AppCoverage {
  total: number;
  named: number;
  named_zh: number;
  both: number;
  neither: number;
  unresolved_ids: number;
  rows: AppCoverageRow[];
}

export interface AnomalyThresholds {
  retrans_pct: number;
  retrans_base_mult: number;
  rtt_missing_min_flows: number;
  rtt_missing_pct: number;
  rtt_min_us: number;
  rtt_base_mult: number;
  dns_min_queries: number;
  dns_timeout_pct: number;
  dns_p95_ms: number;
  upstream_min_responses: number;
  upstream_timeout_pct: number;
  nxdomain_min_hits: number;
  nxdomain_pct: number;
  dns_pairing_min: number;
  dns_noerror_min: number;
  rst_pct: number;
}

export const getAppCoverage = () =>
  http.request<AppCoverage>("get", "/api/v1/admin/coverage/apps");

export const getAnomalyThresholds = () =>
  http.request<AnomalyThresholds>("get", "/api/v1/admin/anomaly-thresholds");

export const saveAnomalyThresholds = (data: AnomalyThresholds) =>
  http.request<AnomalyThresholds>("put", "/api/v1/admin/anomaly-thresholds", {
    data
  });

export const getSenderCoverage = () =>
  http.request<{ rows: SenderCoverage[] }>(
    "get",
    "/api/v1/admin/senders/coverage"
  );

export const saveAdminSettings = (
  retention: Partial<RetentionSettings>,
  columnstore?: ColumnstoreUpdate
) =>
  http.request<{
    retention: RetentionSettings;
    columnstore?: ColumnstoreSettings;
  }>("put", "/api/v1/admin/settings", {
    data: { retention, ...(columnstore ? { columnstore } : {}) }
  });

export const saveIngestMode = (mode: "compat" | "strict") =>
  http.request<{ ingest: IngestSettings }>("put", "/api/v1/admin/settings", {
    data: { ingest: { mode } }
  });

export const issueSenderToken = (sender: string, graceDays = 7) =>
  http.request<{
    token: string;
    prefix: string;
    prev_token_expires_at?: string;
  }>("post", `/api/v1/admin/senders/${encodeURIComponent(sender)}/token`, {
    data: { grace_days: graceDays }
  });

export const revokeSenderToken = (sender: string) =>
  http.request<{ ok: boolean }>(
    "delete",
    `/api/v1/admin/senders/${encodeURIComponent(sender)}/token`
  );

export const getMaintenanceRuns = (limit = 10) =>
  http.request<{ rows: MaintenanceRun[] }>(
    "get",
    `/api/v1/admin/maintenance/runs?limit=${limit}`
  );

export const getAdminStatus = () =>
  http.request<AdminStatus>("get", "/api/v1/admin/status");

export const getAdminJobs = () =>
  http.request<AdminJobs>("get", "/api/v1/admin/jobs");

export const getUsers = () =>
  http.request<{ rows: AdminUser[] }>("get", "/api/v1/users");

export const createUser = (data: {
  username: string;
  password: string;
  role: "admin" | "data_admin" | "viewer";
}) => http.request<AdminUser>("post", "/api/v1/users", { data });

export const updateUser = (
  username: string,
  data: { role?: string; disabled?: boolean; password?: string }
) =>
  http.request<AdminUser>("patch", `/api/v1/users/${encodeURIComponent(username)}`, {
    data
  });

export const deleteUser = (username: string) =>
  http.request<{ ok: boolean }>("delete", `/api/v1/users/${encodeURIComponent(username)}`);


export interface AdminStorage {
  db_size_bytes: number;
  partitions: Record<string, number>;
  tables: Array<{
    table: string;
    partitions: number;
    oldest?: string;
    newest?: string;
  }>;
  ingest_errors: number;
  retention: { flow_days: number; snapshot_days: number };
  managed_bytes: number;
  daily_growth_bytes: number;
  projected_days_at_cap?: number | null;
  table_stats: TableStat[];
  storage_engine?: string;
  timescale_version?: string;
}

export interface AdminAudit {
  id: number;
  ts: string;
  username: string;
  action: string;
  target?: string;
  ip?: string;
  result: string;
  detail?: string;
}

export const getAdminStorage = () =>
  http.request<AdminStorage>("get", "/api/v1/admin/storage");

export const runMaintenance = () =>
  http.request<{ ok: boolean; ran_at: string }>("post", "/api/v1/admin/maintenance");

export const getAdminAudit = (
  params: {
    action?: string;
    user?: string;
    from?: string;
    to?: string;
    page?: number;
    page_size?: number;
    limit?: number;
  } = {}
) =>
  http.request<{ rows: AdminAudit[]; total: number; page?: number; page_size?: number }>(
    "get",
    "/api/v1/admin/audit",
    { params }
  );

export interface AdminDeadLetterPage {
  rows: QualityError[];
  total: number;
  page: number;
  page_size: number;
}

export const getAdminDeadLetters = (
  params: { sender?: string; from?: string; to?: string; page?: number; page_size?: number } = {}
) =>
  http.request<AdminDeadLetterPage>("get", "/api/v1/admin/dead-letters", { params });

export interface MCPRuntimeSettings {
  enabled: boolean;
  allowed_origins: string[];
  rate_limit_per_min: number;
  max_span_days: number;
  query_timeout_seconds: number;
  max_response_bytes: number;
  max_concurrent_queries: number;
  enabled_tools: string[];
  allow_env_token: boolean;
}

export interface MCPToken {
  id: number;
  name: string;
  prefix: string;
  enabled: boolean;
  status: "active" | "disabled" | "expired" | "revoked" | string;
  created_by: string;
  created_at: string;
  expires_at?: string | null;
  revoked_at?: string | null;
}

export interface MCPAdminResponse {
  settings: MCPRuntimeSettings;
  defaults: MCPRuntimeSettings;
  configured: boolean;
  source: "database" | "env" | string;
  env_token_configured: boolean;
  env_token: string;
  tokens: MCPToken[];
  available_tools: string[];
  endpoint: string;
  read_only: boolean;
}

export const getMCPAdmin = () =>
  http.request<MCPAdminResponse>("get", "/api/v1/admin/mcp");

export const saveMCPAdmin = (data: MCPRuntimeSettings) =>
  http.request<MCPAdminResponse>("put", "/api/v1/admin/mcp", { data });

export const resetMCPAdmin = () =>
  http.request<MCPAdminResponse>("delete", "/api/v1/admin/mcp");

export const createMCPToken = (data: {
  name: string;
  expires_in_days: number;
}) =>
  http.request<{ secret: string; token: MCPToken }>(
    "post",
    "/api/v1/admin/mcp/tokens",
    { data }
  );

export const updateMCPToken = (id: number, data: { enabled: boolean }) =>
  http.request<{ token: MCPToken }>(
    "patch",
    `/api/v1/admin/mcp/tokens/${id}`,
    { data }
  );

export const revokeMCPToken = (id: number) =>
  http.request<{ token: MCPToken }>(
    "delete",
    `/api/v1/admin/mcp/tokens/${id}`
  );
