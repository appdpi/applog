-- TimescaleDB 独立 schema 基线（本项目仅支持 TimescaleDB，不再维护原生 PostgreSQL 分区迁移）。
-- 后续 timescale 迁移使用 1002+；修改 schema 时请新增 timescale 迁移。

-- ===== 0001_init.sql =====
-- applog 初始 schema
-- 事实表按 UTC 天 RANGE 分区，分区由程序启动时/入库前创建，保留期由后台任务删除。
-- 字段缺失用 NULL（不是 0）：capabilities 里没有的字段一律不参与统计。

CREATE TABLE IF NOT EXISTS schema_migrations (
    version    integer PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------- 维度

CREATE TABLE IF NOT EXISTS devices (
    sender              text PRIMARY KEY,
    first_seen          timestamptz NOT NULL DEFAULT now(),
    last_seen           timestamptz NOT NULL DEFAULT now(),
    schema_version      integer,
    engine              text,
    rulepack            text,
    apps_loaded         integer,
    rules_loaded        integer,
    app_top_n           integer,
    geoip               text,
    sampling            jsonb,
    capabilities        jsonb,
    capabilities_by_type jsonb,
    types               jsonb,
    intervals           jsonb,
    updated_at          timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS apps (
    app_id     bigint PRIMARY KEY,
    name       text NOT NULL DEFAULT '',
    name_zh    text NOT NULL DEFAULT '',
    category   text NOT NULL DEFAULT '',
    cat_id     integer,
    flags      integer,
    first_seen timestamptz NOT NULL DEFAULT now(),
    last_seen  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS apps_name_idx ON apps (name);
CREATE INDEX IF NOT EXISTS apps_name_zh_idx ON apps (name_zh);

CREATE TABLE IF NOT EXISTS domains (
    domain     text PRIMARY KEY,
    app_id     bigint,
    app_name   text,
    first_seen timestamptz NOT NULL DEFAULT now(),
    last_seen  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS interfaces (
    sender     text NOT NULL,
    ifname     text NOT NULL,
    first_seen timestamptz NOT NULL DEFAULT now(),
    last_seen  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (sender, ifname)
);

-- 每次 ingest 请求一行；失败请求也会尽力记录（status='failed'）。
CREATE TABLE IF NOT EXISTS ingest_batches (
    id               bigserial PRIMARY KEY,
    received_at      timestamptz NOT NULL DEFAULT now(),
    remote_addr      text,
    content_encoding text,
    bytes_received   bigint NOT NULL DEFAULT 0,
    records_total    integer NOT NULL DEFAULT 0,
    accepted         integer NOT NULL DEFAULT 0,
    duplicates       integer NOT NULL DEFAULT 0,
    rejected         integer NOT NULL DEFAULT 0,
    expired          integer NOT NULL DEFAULT 0,
    senders          text[],
    types            text[],
    status           text NOT NULL,
    error            text,
    duration_ms      integer NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS ingest_batches_received_idx ON ingest_batches (received_at DESC);

-- 解析失败/不合法记录进死信，避免一条坏记录堵死 appdpi spool。
CREATE TABLE IF NOT EXISTS ingest_errors (
    id          bigserial PRIMARY KEY,
    batch_id    bigint,
    received_at timestamptz NOT NULL DEFAULT now(),
    sender      text,
    boot        bigint,
    type        text,
    seq         bigint,
    reason      text NOT NULL,
    line        text
);
CREATE INDEX IF NOT EXISTS ingest_errors_received_idx ON ingest_errors (received_at DESC);

-- ---------------------------------------------------------------- 事件

CREATE TABLE IF NOT EXISTS flow_events (
    id            bigserial,
    sender        text NOT NULL,
    boot          bigint NOT NULL,
    seq           bigint NOT NULL,
    ts            timestamptz NOT NULL,
    dev           text NOT NULL DEFAULT '',
    peer          text NOT NULL DEFAULT '',
    ipver         smallint,
    proto         smallint,
    sport         integer,
    dport         integer,
    app_id        bigint,
    app_name      text,
    app_name_zh   text,
    app_category  text,
    app_cat_id    integer,
    domain        text,
    pkts_c2s      bigint,
    pkts_s2c      bigint,
    bytes_c2s     bigint,
    bytes_s2c     bigint,
    bytes_total   bigint,
    dur_ms        bigint,
    first_seen_ms bigint,
    last_seen_ms  bigint,
    end_ts        bigint,
    tcp_state     smallint,
    rtt_us        integer,
    clnt_us       integer,
    mss           integer,
    retrans_c2s   integer,
    retrans_s2c   integer,
    ifname        text,
    mac           text,
    trunc         smallint,
    received_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ts, id)
);

CREATE UNIQUE INDEX IF NOT EXISTS flow_events_idem_idx
    ON flow_events (sender, boot, seq, ts);
CREATE INDEX IF NOT EXISTS flow_events_dev_ts_idx ON flow_events (dev, ts DESC);
CREATE INDEX IF NOT EXISTS flow_events_peer_ts_idx ON flow_events (peer, ts DESC);
CREATE INDEX IF NOT EXISTS flow_events_app_ts_idx ON flow_events (app_id, ts DESC);
CREATE INDEX IF NOT EXISTS flow_events_dport_ts_idx ON flow_events (dport, ts DESC);

CREATE TABLE IF NOT EXISTS dns_events (
    id           bigserial,
    sender       text NOT NULL,
    boot         bigint NOT NULL,
    seq          bigint NOT NULL,
    ts           timestamptz NOT NULL,
    dev          text NOT NULL DEFAULT '',
    peer         text NOT NULL DEFAULT '',
    qname        text NOT NULL DEFAULT '',
    qtype        smallint,
    a            text,
    app_id       bigint,
    app_name     text,
    app_category text,
    app_cat_id   integer,
    rcode        smallint,
    mac          text,
    trunc        smallint,
    received_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ts, id)
);

CREATE UNIQUE INDEX IF NOT EXISTS dns_events_idem_idx
    ON dns_events (sender, boot, seq, ts);
CREATE INDEX IF NOT EXISTS dns_events_ts_idx ON dns_events (ts DESC);
CREATE INDEX IF NOT EXISTS dns_events_dev_ts_idx ON dns_events (dev, ts DESC);
CREATE INDEX IF NOT EXISTS dns_events_qname_ts_idx ON dns_events (qname, ts DESC);

CREATE TABLE IF NOT EXISTS traffic_events (
    id          bigserial,
    sender      text NOT NULL,
    boot        bigint NOT NULL,
    seq         bigint NOT NULL,
    ts          timestamptz NOT NULL,
    wall_time   text,
    kind        text,
    dev         text NOT NULL DEFAULT '',
    dst         text NOT NULL DEFAULT '',
    sport       integer,
    dport       integer,
    proto       smallint,
    appname     text,
    appcname    text,
    policy_id   integer,
    description text,
    mode        text,
    received_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ts, id)
);

CREATE UNIQUE INDEX IF NOT EXISTS traffic_events_idem_idx
    ON traffic_events (sender, boot, seq, ts);
CREATE INDEX IF NOT EXISTS traffic_events_ts_idx ON traffic_events (ts DESC);

-- 状态快照：ip / app / domain / peer 各类一条记录一行。
-- *_bytes 等原始列是累计值；d_* 是相邻两条快照算出的增量；rate_* 是 bps。
CREATE TABLE IF NOT EXISTS snapshots_1m (
    id            bigserial,
    sender        text NOT NULL,
    boot          bigint NOT NULL,
    seq           bigint NOT NULL,
    ts            timestamptz NOT NULL,
    kind          text NOT NULL,
    dev           text NOT NULL DEFAULT '',
    peer          text NOT NULL DEFAULT '',
    domain        text NOT NULL DEFAULT '',
    app_id        bigint NOT NULL DEFAULT 0,
    app_name      text,
    app_name_zh   text,
    app_category  text,
    app_cat_id    integer,
    ipver         smallint,
    conns         bigint,
    in_bytes      bigint,
    out_bytes     bigint,
    in_pkts       bigint,
    out_pkts      bigint,
    flows         bigint,
    bytes         bigint,
    pkts          bigint,
    hits          bigint,
    in_bps        bigint,
    out_bps       bigint,
    in_bps_1s     bigint,
    out_bps_1s    bigint,
    in_bps_60s    bigint,
    out_bps_60s   bigint,
    online_ms     bigint,
    live          smallint,
    top_app       bigint,
    top_app_name  text,
    top_app_bytes bigint,
    app_bytes     bigint,
    url_live      smallint,
    last_seen     bigint,
    trunc         smallint,
    d_in_bytes    bigint,
    d_out_bytes   bigint,
    d_bytes       bigint,
    d_pkts        bigint,
    d_flows       bigint,
    d_hits        bigint,
    d_dur_ms      bigint,
    rate_in_bps   bigint,
    rate_out_bps  bigint,
    rate_bps      bigint,
    prev_ts       timestamptz,
    received_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (ts, id)
);

CREATE UNIQUE INDEX IF NOT EXISTS snapshots_1m_idem_idx
    ON snapshots_1m (sender, boot, kind, seq, ts);
CREATE INDEX IF NOT EXISTS snapshots_1m_entity_idx
    ON snapshots_1m (sender, kind, dev, app_id, peer, domain, ts DESC);

-- 每个快照实体的最新状态：用于算相邻快照增量、识别乱序/重复快照。
-- 这张表不按时间分区，只在入库时 upsert，规模 = 实体数。
CREATE TABLE IF NOT EXISTS snapshot_state (
    sender     text NOT NULL,
    kind       text NOT NULL,
    dev        text NOT NULL DEFAULT '',
    app_id     bigint NOT NULL DEFAULT 0,
    peer       text NOT NULL DEFAULT '',
    domain     text NOT NULL DEFAULT '',
    last_ts    timestamptz NOT NULL,
    last_boot  bigint NOT NULL,
    last_seq   bigint NOT NULL,
    in_bytes   bigint,
    out_bytes  bigint,
    in_pkts    bigint,
    out_pkts   bigint,
    flows      bigint,
    bytes      bigint,
    pkts       bigint,
    hits       bigint,
    conns      bigint,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (sender, kind, dev, app_id, peer, domain)
);

-- ---------------------------------------------------------------- 预聚合
-- kind: dev / app / domain / peer（来自状态快照） / port（来自 flow 事件）
-- 同一份增量同时写 1m / 1h / 1d，查询按时间范围选择粒度。

CREATE TABLE IF NOT EXISTS agg_1m (
    bucket       timestamptz NOT NULL,
    kind         text NOT NULL,
    sender       text NOT NULL DEFAULT '',
    dev          text NOT NULL DEFAULT '',
    app_id       bigint NOT NULL DEFAULT 0,
    peer         text NOT NULL DEFAULT '',
    domain       text NOT NULL DEFAULT '',
    dport        integer NOT NULL DEFAULT 0,
    proto        integer NOT NULL DEFAULT 0,
    app_name     text NOT NULL DEFAULT '',
    app_name_zh  text NOT NULL DEFAULT '',
    app_category text NOT NULL DEFAULT '',
    bytes_in     bigint NOT NULL DEFAULT 0,
    bytes_out    bigint NOT NULL DEFAULT 0,
    bytes_total  bigint NOT NULL DEFAULT 0,
    pkts         bigint NOT NULL DEFAULT 0,
    flows        bigint NOT NULL DEFAULT 0,
    hits         bigint NOT NULL DEFAULT 0,
    conns_max    bigint NOT NULL DEFAULT 0,
    conns_last   bigint NOT NULL DEFAULT 0,
    rate_in_max  bigint NOT NULL DEFAULT 0,
    rate_out_max bigint NOT NULL DEFAULT 0,
    samples      integer NOT NULL DEFAULT 0,
    PRIMARY KEY (bucket, kind, sender, dev, app_id, peer, domain, dport, proto)
);
CREATE INDEX IF NOT EXISTS agg_1m_kind_bucket_idx ON agg_1m (kind, bucket);

CREATE TABLE IF NOT EXISTS agg_1h (LIKE agg_1m INCLUDING ALL);
CREATE TABLE IF NOT EXISTS agg_1d (LIKE agg_1m INCLUDING ALL);

-- ===== 0002_users.sql =====
-- 基础 RBAC：admin 可管理用户，viewer 只读。密码只存 bcrypt hash。
CREATE TABLE IF NOT EXISTS users (
    username      text PRIMARY KEY,
    password_hash text NOT NULL,
    role          text NOT NULL CHECK (role IN ('admin', 'viewer')),
    disabled      boolean NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- ===== 0003_assets.sql =====
-- 消费 appdpi ip 快照里的资产字段（此前只用了流量/连接数，主机名/MAC/网桥等被丢弃）。
ALTER TABLE snapshots_1m
    ADD COLUMN IF NOT EXISTS app_flags integer,
    ADD COLUMN IF NOT EXISTS bridge text,
    ADD COLUMN IF NOT EXISTS mac text,
    ADD COLUMN IF NOT EXISTS hostname text,
    ADD COLUMN IF NOT EXISTS vlan integer,
    ADD COLUMN IF NOT EXISTS vendor text,
    ADD COLUMN IF NOT EXISTS inblacklist integer;

-- 每 (sender, dev) 的最新资产状态；由 ip 快照驱动，供设备资产页/下钻使用。
CREATE TABLE IF NOT EXISTS device_assets (
    sender      text NOT NULL,
    dev         text NOT NULL,
    hostname    text,
    mac         text,
    bridge      text,
    vendor      text,
    vlan        integer,
    ipver       integer,
    inblacklist integer,
    online_ms   bigint,
    live        integer,
    conns       bigint,
    in_bytes    bigint,
    out_bytes   bigint,
    in_bps      bigint,
    out_bps     bigint,
    last_ts     timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (sender, dev)
);
CREATE INDEX IF NOT EXISTS device_assets_last_idx ON device_assets (last_ts DESC);
CREATE INDEX IF NOT EXISTS device_assets_hostname_idx ON device_assets (hostname);

-- ===== 0004_asset_backfill.sql =====
-- 0003 上线前已存在的 ip 快照，回填一次设备资产最新态。
INSERT INTO device_assets
    (sender, dev, hostname, mac, bridge, vendor, vlan, ipver, inblacklist,
     online_ms, live, conns, in_bytes, out_bytes, in_bps, out_bps, last_ts)
SELECT DISTINCT ON (sender, dev)
       sender, dev, hostname, mac, bridge, vendor, vlan, ipver, inblacklist,
       online_ms, live, conns, in_bytes, out_bytes, in_bps, out_bps, ts
FROM snapshots_1m
WHERE kind = 'ip'
ORDER BY sender, dev, ts DESC
ON CONFLICT (sender, dev) DO NOTHING;

-- ===== 0005_export_jobs.sql =====
-- 后台导出任务：文件落在本地目录，元数据可查询；不把大结果塞进同步请求。
CREATE TABLE IF NOT EXISTS export_jobs (
    id          bigserial PRIMARY KEY,
    created_at  timestamptz NOT NULL DEFAULT now(),
    created_by  text NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('top','sessions','dns')),
    params      text NOT NULL DEFAULT '',
    status      text NOT NULL DEFAULT 'pending',
    filename    text,
    file_path   text,
    error       text,
    started_at  timestamptz,
    finished_at timestamptz
);
CREATE INDEX IF NOT EXISTS export_jobs_created_idx ON export_jobs (created_at DESC);

-- ===== 0006_asset_first_seen.sql =====
-- 资产首次出现时间，用于“新设备”判断；老数据用最早 ip 快照回填。
ALTER TABLE device_assets ADD COLUMN IF NOT EXISTS first_seen timestamptz;
UPDATE device_assets a SET first_seen = COALESCE(
    (SELECT min(s.ts) FROM snapshots_1m s
      WHERE s.sender=a.sender AND s.dev=a.dev AND s.kind='ip'), a.last_ts)
WHERE a.first_seen IS NULL;

-- ===== 0007_geo_isp.sql =====
-- 可选地理/运营商字段：appdpi 未提供时保持 NULL，展示为“未知”，不补零/不推断。
ALTER TABLE flow_events
    ADD COLUMN IF NOT EXISTS country text,
    ADD COLUMN IF NOT EXISTS province text,
    ADD COLUMN IF NOT EXISTS city text,
    ADD COLUMN IF NOT EXISTS isp text,
    ADD COLUMN IF NOT EXISTS asn bigint;
ALTER TABLE dns_events
    ADD COLUMN IF NOT EXISTS country text,
    ADD COLUMN IF NOT EXISTS province text,
    ADD COLUMN IF NOT EXISTS city text,
    ADD COLUMN IF NOT EXISTS isp text,
    ADD COLUMN IF NOT EXISTS asn bigint;
ALTER TABLE traffic_events
    ADD COLUMN IF NOT EXISTS country text,
    ADD COLUMN IF NOT EXISTS province text,
    ADD COLUMN IF NOT EXISTS city text,
    ADD COLUMN IF NOT EXISTS isp text,
    ADD COLUMN IF NOT EXISTS asn bigint;

-- ===== 0008_saved_views.sql =====
CREATE TABLE IF NOT EXISTS saved_views (
    id         bigserial PRIMARY KEY,
    username   text NOT NULL,
    name       text NOT NULL,
    path       text NOT NULL,
    params     text NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS saved_views_user_idx ON saved_views (username, created_at DESC);

-- ===== 0009_reports.sql =====
CREATE TABLE IF NOT EXISTS report_schedules (
    id           bigserial PRIMARY KEY,
    name         text NOT NULL,
    kind         text NOT NULL DEFAULT 'summary',
    params       text NOT NULL DEFAULT '{}',
    interval_hours integer NOT NULL DEFAULT 24,
    webhook      text NOT NULL DEFAULT '',
    enabled      boolean NOT NULL DEFAULT true,
    last_run_at  timestamptz,
    last_status  text,
    last_report  text,
    created_by   text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS report_schedules_due_idx ON report_schedules (enabled, last_run_at);

-- ===== 0010_audit_log.sql =====
CREATE TABLE IF NOT EXISTS audit_log (
    id         bigserial PRIMARY KEY,
    ts         timestamptz NOT NULL DEFAULT now(),
    username   text NOT NULL DEFAULT '',
    action     text NOT NULL,
    target     text NOT NULL DEFAULT '',
    ip         text NOT NULL DEFAULT '',
    result     text NOT NULL DEFAULT 'ok',
    detail     text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS audit_log_ts_idx ON audit_log (ts DESC);
CREATE INDEX IF NOT EXISTS audit_log_action_idx ON audit_log (action, ts DESC);

-- ===== 0011_traffic_v2_geo_district.sql =====
-- appdpi 日志契约 v2：flow/dns 补齐区县；traffic 收敛 canonical body 全字段。
ALTER TABLE flow_events
    ADD COLUMN IF NOT EXISTS district text;
ALTER TABLE dns_events
    ADD COLUMN IF NOT EXISTS district text;

ALTER TABLE traffic_events
    ADD COLUMN IF NOT EXISTS schema smallint,
    ADD COLUMN IF NOT EXISTS phase text,
    ADD COLUMN IF NOT EXISTS hit_ts bigint,
    ADD COLUMN IF NOT EXISTS flow_id text,
    ADD COLUMN IF NOT EXISTS action text,
    ADD COLUMN IF NOT EXISTS rule_desc text,
    ADD COLUMN IF NOT EXISTS sched text,
    ADD COLUMN IF NOT EXISTS ipver smallint,
    ADD COLUMN IF NOT EXISTS ifname text,
    ADD COLUMN IF NOT EXISTS app_id bigint,
    ADD COLUMN IF NOT EXISTS app_category text,
    ADD COLUMN IF NOT EXISTS app_cat_id integer,
    ADD COLUMN IF NOT EXISTS app_flags integer,
    ADD COLUMN IF NOT EXISTS app_source text,
    ADD COLUMN IF NOT EXISTS domain text,
    ADD COLUMN IF NOT EXISTS domain_source text,
    ADD COLUMN IF NOT EXISTS src_mac text,
    ADD COLUMN IF NOT EXISTS src_host text,
    ADD COLUMN IF NOT EXISTS district text,
    ADD COLUMN IF NOT EXISTS geo_iso text,
    ADD COLUMN IF NOT EXISTS geo_source text,
    ADD COLUMN IF NOT EXISTS pipe integer,
    ADD COLUMN IF NOT EXISTS pipe_name text,
    ADD COLUMN IF NOT EXISTS ttl_s integer,
    ADD COLUMN IF NOT EXISTS pri integer,
    ADD COLUMN IF NOT EXISTS tos integer,
    ADD COLUMN IF NOT EXISTS duration_ms bigint,
    ADD COLUMN IF NOT EXISTS first_seen_ms bigint,
    ADD COLUMN IF NOT EXISTS last_seen_ms bigint,
    ADD COLUMN IF NOT EXISTS bytes_c2s bigint,
    ADD COLUMN IF NOT EXISTS bytes_s2c bigint,
    ADD COLUMN IF NOT EXISTS pkts_c2s bigint,
    ADD COLUMN IF NOT EXISTS pkts_s2c bigint,
    ADD COLUMN IF NOT EXISTS rtt_us integer,
    ADD COLUMN IF NOT EXISTS clnt_us integer,
    ADD COLUMN IF NOT EXISTS mss integer,
    ADD COLUMN IF NOT EXISTS retrans_c2s integer,
    ADD COLUMN IF NOT EXISTS retrans_s2c integer,
    ADD COLUMN IF NOT EXISTS ja3_known integer,
    ADD COLUMN IF NOT EXISTS tcp_state integer,
    ADD COLUMN IF NOT EXISTS rulepack text;

CREATE INDEX IF NOT EXISTS traffic_events_phase_idx ON traffic_events (phase, ts DESC);
CREATE INDEX IF NOT EXISTS traffic_events_action_idx ON traffic_events (action, ts DESC);
CREATE INDEX IF NOT EXISTS traffic_events_policy_idx ON traffic_events (policy_id, ts DESC);
CREATE INDEX IF NOT EXISTS traffic_events_flow_idx ON traffic_events (flow_id) WHERE flow_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS traffic_events_country_idx ON traffic_events (country, ts DESC);

-- ===== 0012_traffic_app_name.sql =====
-- 兼容 0001 历史列名 appname/appcname：新契约统一写 app_name/app_name_zh。
ALTER TABLE traffic_events
    ADD COLUMN IF NOT EXISTS app_name text,
    ADD COLUMN IF NOT EXISTS app_name_zh text;

UPDATE traffic_events
   SET app_name = COALESCE(NULLIF(app_name,''), appname),
       app_name_zh = COALESCE(NULLIF(app_name_zh,''), appcname)
 WHERE (app_name IS NULL AND appname IS NOT NULL)
    OR (app_name_zh IS NULL AND appcname IS NOT NULL);

-- ===== 0013_v2_fields.sql =====
-- appdpi v2：DNS 查询/应答配对、flow 生命周期与识别来源、ip 速率有效性、peer 地理。
-- 全部为 additive；历史行为 NULL，不能补 0，也不能据此推断 direction。

ALTER TABLE dns_events
    ADD COLUMN IF NOT EXISTS direction text,
    ADD COLUMN IF NOT EXISTS dns_id integer,
    ADD COLUMN IF NOT EXISTS query_ts bigint,
    ADD COLUMN IF NOT EXISTS elapsed_ms integer,
    ADD COLUMN IF NOT EXISTS status text,
    ADD COLUMN IF NOT EXISTS answers_count integer,
    ADD COLUMN IF NOT EXISTS min_ttl integer,
    ADD COLUMN IF NOT EXISTS aaaa text,
    ADD COLUMN IF NOT EXISTS cname text,
    ADD COLUMN IF NOT EXISTS query_size integer,
    ADD COLUMN IF NOT EXISTS response_size integer,
    ADD COLUMN IF NOT EXISTS tc smallint;

CREATE INDEX IF NOT EXISTS dns_events_direction_ts_idx ON dns_events (direction, ts DESC);
CREATE INDEX IF NOT EXISTS dns_events_peer_ts_idx ON dns_events (peer, ts DESC);
CREATE INDEX IF NOT EXISTS dns_events_pair_idx ON dns_events (dns_id, dev, peer, qname, qtype, query_ts);

ALTER TABLE flow_events
    ADD COLUMN IF NOT EXISTS flow_id text,
    ADD COLUMN IF NOT EXISTS app_source text,
    ADD COLUMN IF NOT EXISTS domain_source text,
    ADD COLUMN IF NOT EXISTS sni text,
    ADD COLUMN IF NOT EXISTS host text,
    ADD COLUMN IF NOT EXISTS tls_version integer,
    ADD COLUMN IF NOT EXISTS vlan integer,
    ADD COLUMN IF NOT EXISTS close_reason text;

CREATE INDEX IF NOT EXISTS flow_events_flow_idx ON flow_events (sender, boot, flow_id) WHERE flow_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS flow_events_close_idx ON flow_events (close_reason, ts DESC);
CREATE INDEX IF NOT EXISTS flow_events_source_idx ON flow_events (app_source, domain_source, ts DESC);
CREATE INDEX IF NOT EXISTS flow_events_vlan_idx ON flow_events (vlan, ts DESC) WHERE vlan IS NOT NULL;

ALTER TABLE snapshots_1m
    ADD COLUMN IF NOT EXISTS rate_1s_valid smallint,
    ADD COLUMN IF NOT EXISTS rate_60s_valid smallint;

ALTER TABLE device_assets
    ADD COLUMN IF NOT EXISTS in_bps_1s bigint,
    ADD COLUMN IF NOT EXISTS out_bps_1s bigint,
    ADD COLUMN IF NOT EXISTS in_bps_60s bigint,
    ADD COLUMN IF NOT EXISTS out_bps_60s bigint,
    ADD COLUMN IF NOT EXISTS rate_1s_valid smallint,
    ADD COLUMN IF NOT EXISTS rate_60s_valid smallint;

-- peer 快照是 Top N 的最新态；单独维度表避免给 agg 主键加高基数地理字段。
CREATE TABLE IF NOT EXISTS peer_geo (
    sender     text NOT NULL,
    peer       text NOT NULL,
    country    text,
    province   text,
    city       text,
    district   text,
    isp        text,
    geo_iso    text,
    geo_source text,
    last_ts    timestamptz NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (sender, peer)
);
CREATE INDEX IF NOT EXISTS peer_geo_iso_idx ON peer_geo (geo_iso);
CREATE INDEX IF NOT EXISTS peer_geo_last_idx ON peer_geo (last_ts DESC);

-- ===== 0014_agg_qoe_1m.sql =====
-- 体验类（QoE）分钟级预聚合：异常中心与网络体验读它，避免对原始
-- flow_events 做 percentile_cont 全量排序（60 万行约 2.5s）。
-- 由后台任务按分钟窗口从 flow_events 聚合刷新，颗粒度 (sender, app_id)。
CREATE TABLE IF NOT EXISTS agg_qoe_1m (
    bucket         timestamptz NOT NULL,
    sender         text   NOT NULL DEFAULT '',
    app_id         bigint NOT NULL DEFAULT 0,
    flows          bigint NOT NULL DEFAULT 0,
    bytes_total    bigint NOT NULL DEFAULT 0,
    rtt_p50        bigint NOT NULL DEFAULT 0,
    rtt_p95        bigint NOT NULL DEFAULT 0,
    retrans_c2s    bigint NOT NULL DEFAULT 0,
    retrans_s2c    bigint NOT NULL DEFAULT 0,
    retrans_flows  bigint NOT NULL DEFAULT 0,
    rtt_missing    bigint NOT NULL DEFAULT 0,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (bucket, sender, app_id)
);

CREATE INDEX IF NOT EXISTS agg_qoe_1m_bucket_idx ON agg_qoe_1m (bucket DESC);

-- ===== 0015_agg_session.sql =====
-- 会话页图表预聚合：分钟/小时/天三种粒度，按应用×协议×时长档×流量档汇总。
-- 图表按所选时间范围自动选最粗粒度（点数与窗口解耦），自定义区间也适用。
CREATE TABLE IF NOT EXISTS agg_sess_1m (
	bucket       timestamptz NOT NULL,
	app_id       bigint      NOT NULL,
	app_name     text        NOT NULL DEFAULT '',
	proto        int         NOT NULL,
	dur_bucket   smallint    NOT NULL,
	size_bucket  smallint    NOT NULL,
	flows        bigint      NOT NULL,
	bytes        bigint      NOT NULL,
	updated_at   timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (bucket, app_id, proto, dur_bucket, size_bucket)
);
CREATE INDEX IF NOT EXISTS agg_sess_1m_bucket_idx ON agg_sess_1m (bucket DESC);

CREATE TABLE IF NOT EXISTS agg_sess_1h (LIKE agg_sess_1m INCLUDING ALL);
CREATE TABLE IF NOT EXISTS agg_sess_1d (LIKE agg_sess_1m INCLUDING ALL);

-- 端口排行单独存（端口维度会让主表行数爆炸）
CREATE TABLE IF NOT EXISTS agg_sess_port_1h (
	bucket     timestamptz NOT NULL,
	dport      int         NOT NULL,
	flows      bigint      NOT NULL,
	updated_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (bucket, dport)
);
CREATE INDEX IF NOT EXISTS agg_sess_port_1h_bucket_idx ON agg_sess_port_1h (bucket DESC);

CREATE TABLE IF NOT EXISTS agg_sess_port_1d (LIKE agg_sess_port_1h INCLUDING ALL);

-- ===== 0016_query_settings.sql =====
-- 查询界面配置：快捷时间维度 + 采集链路会话排除开关（全局策略）
CREATE TABLE IF NOT EXISTS app_settings (
	key        text PRIMARY KEY,
	value      jsonb NOT NULL,
	updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO app_settings (key, value)
VALUES ('query', '{"presets":[{"n":1,"u":"hour"},{"n":12,"u":"hour"},{"n":24,"u":"hour"},{"n":7,"u":"day"}],"exclude_ingest":false}'::jsonb)
ON CONFLICT (key) DO NOTHING;

-- ===== 0017_sess_excluded.sql =====
-- 预聚合加入"采集链路"标记：同一维度可能同时存在排除/非排除两类行，
-- 因此键里带上 excluded，开关切换时无需重算。
ALTER TABLE agg_sess_1m ADD COLUMN IF NOT EXISTS excluded boolean NOT NULL DEFAULT false;
ALTER TABLE agg_sess_1h ADD COLUMN IF NOT EXISTS excluded boolean NOT NULL DEFAULT false;
ALTER TABLE agg_sess_1d ADD COLUMN IF NOT EXISTS excluded boolean NOT NULL DEFAULT false;
ALTER TABLE agg_sess_port_1h ADD COLUMN IF NOT EXISTS excluded boolean NOT NULL DEFAULT false;
ALTER TABLE agg_sess_port_1d ADD COLUMN IF NOT EXISTS excluded boolean NOT NULL DEFAULT false;

ALTER TABLE agg_sess_1m DROP CONSTRAINT IF EXISTS agg_sess_1m_pkey;
ALTER TABLE agg_sess_1m ADD PRIMARY KEY (bucket, app_id, proto, dur_bucket, size_bucket, excluded);
ALTER TABLE agg_sess_1h DROP CONSTRAINT IF EXISTS agg_sess_1h_pkey;
ALTER TABLE agg_sess_1h ADD PRIMARY KEY (bucket, app_id, proto, dur_bucket, size_bucket, excluded);
ALTER TABLE agg_sess_1d DROP CONSTRAINT IF EXISTS agg_sess_1d_pkey;
ALTER TABLE agg_sess_1d ADD PRIMARY KEY (bucket, app_id, proto, dur_bucket, size_bucket, excluded);
ALTER TABLE agg_sess_port_1h DROP CONSTRAINT IF EXISTS agg_sess_port_1h_pkey;
ALTER TABLE agg_sess_port_1h ADD PRIMARY KEY (bucket, dport, excluded);
ALTER TABLE agg_sess_port_1d DROP CONSTRAINT IF EXISTS agg_sess_port_1d_pkey;
ALTER TABLE agg_sess_port_1d ADD PRIMARY KEY (bucket, dport, excluded);

-- ===== 0018_qoe_excluded.sql =====
-- QoE 预聚合同样保留「采集链路/普通」两类行，开关切换无需重算
ALTER TABLE agg_qoe_1m ADD COLUMN IF NOT EXISTS excluded boolean NOT NULL DEFAULT false;
ALTER TABLE agg_qoe_1m DROP CONSTRAINT IF EXISTS agg_qoe_1m_pkey;
ALTER TABLE agg_qoe_1m ADD PRIMARY KEY (bucket, sender, app_id, excluded);

-- ===== 0019_agg_sess_port_bytes.sql =====
-- 端口维度补字节数：会话页「端口流量 Top10」在长窗口下走这条预聚合，
-- 避免每次从 flow_events 现扫。历史行 bytes=0，由下一次刷新窗口覆盖。
ALTER TABLE agg_sess_port_1h ADD COLUMN IF NOT EXISTS bytes bigint NOT NULL DEFAULT 0;
ALTER TABLE agg_sess_port_1d ADD COLUMN IF NOT EXISTS bytes bigint NOT NULL DEFAULT 0;

-- ===== 0020_dns_app_name_zh.sql =====
-- dns_events 补中文应用名：采集端已按契约上报 app_name_zh，落库后读取优先用它，
-- 缺失时仍回落到 flow_events 的 app_id→中文名映射。
ALTER TABLE dns_events ADD COLUMN IF NOT EXISTS app_name_zh text;

-- ===== 0021_snapshot_peak_bps.sql =====
-- 采集端新增的 1 秒窗口峰值（自上次 ip 外发以来的最大值）。
-- 缺失时保持 NULL：读取方用 GREATEST(计数器差均值, 峰值) 得到更真实的峰值。
ALTER TABLE snapshots_1m ADD COLUMN IF NOT EXISTS in_bps_max bigint;
ALTER TABLE snapshots_1m ADD COLUMN IF NOT EXISTS out_bps_max bigint;

-- ===== 0022_sender_configs.sql =====
-- 发送端配置：后台可改的名称/停用/备注，以及后续令牌阶段用的令牌字段。
-- 独立于 devices：devices 只在收到 meta 时创建，而新采集端需要在首次上报前预注册。
CREATE TABLE IF NOT EXISTS sender_configs (
    sender                text PRIMARY KEY,
    display_name          text NOT NULL DEFAULT '',
    enabled               boolean NOT NULL DEFAULT true,
    note                  text NOT NULL DEFAULT '',
    token_hash            text,
    token_prefix          text,
    token_created_at      timestamptz,
    token_last_used_at    timestamptz,
    token_last_ip         text,
    prev_token_hash       text,
    prev_token_expires_at timestamptz,
    updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS sender_configs_token_hash_idx
    ON sender_configs (token_hash) WHERE token_hash IS NOT NULL;

-- ===== 0023_maintenance_runs.sql =====
-- 维护任务运行记录：定时与手动维护都要留痕，后台可见上次结果与删除量。
CREATE TABLE IF NOT EXISTS maintenance_runs (
    id                bigserial PRIMARY KEY,
    started_at        timestamptz NOT NULL,
    finished_at       timestamptz,
    trigger           text NOT NULL DEFAULT 'schedule',
    ok                boolean NOT NULL DEFAULT false,
    dropped_partitions text[] NOT NULL DEFAULT '{}',
    freed_bytes       bigint NOT NULL DEFAULT 0,
    batches_deleted   bigint NOT NULL DEFAULT 0,
    errors_deleted    bigint NOT NULL DEFAULT 0,
    audit_deleted     bigint NOT NULL DEFAULT 0,
    export_deleted    bigint NOT NULL DEFAULT 0,
    error             text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS maintenance_runs_started_idx ON maintenance_runs (started_at DESC);

-- ===== 0024_maintenance_capacity.sql =====
-- 容量淘汰的执行结果：托管字节前后、被淘汰的分区/聚合、是否仍未达标。
ALTER TABLE maintenance_runs
    ADD COLUMN IF NOT EXISTS managed_before bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS managed_after  bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS evicted        text[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS capacity_unmet boolean NOT NULL DEFAULT false;

-- ===== 0025_purge_jobs.sql =====
-- 范围删除任务：预览后执行，后台串行；记录参数、进度、删除行数与容量变化。
CREATE TABLE IF NOT EXISTS purge_jobs (
    id            bigserial PRIMARY KEY,
    requester     text NOT NULL DEFAULT '',
    scope         text NOT NULL DEFAULT 'all',
    sender        text NOT NULL DEFAULT '',
    from_ts       timestamptz,
    to_ts         timestamptz,
    modules       text[] NOT NULL DEFAULT '{}',
    status        text NOT NULL DEFAULT 'pending',
    progress      text NOT NULL DEFAULT '',
    rows_deleted  bigint NOT NULL DEFAULT 0,
    bytes_before  bigint NOT NULL DEFAULT 0,
    bytes_after   bigint NOT NULL DEFAULT 0,
    error         text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    started_at    timestamptz,
    finished_at   timestamptz
);
CREATE INDEX IF NOT EXISTS purge_jobs_created_idx ON purge_jobs (created_at DESC);

-- ===== 0026_system_events.sql =====
-- 系统事件：去重键 (kind, key) + 6h 冷却；webhook 投递成功后写 notified_at。
CREATE TABLE IF NOT EXISTS system_events (
    id          bigserial PRIMARY KEY,
    ts          timestamptz NOT NULL DEFAULT now(),
    level       text NOT NULL DEFAULT 'info',
    kind        text NOT NULL DEFAULT '',
    key         text NOT NULL DEFAULT '',
    title       text NOT NULL DEFAULT '',
    detail      jsonb NOT NULL DEFAULT '{}'::jsonb,
    notified_at timestamptz,
    acked_at    timestamptz
);
CREATE INDEX IF NOT EXISTS system_events_ts_idx ON system_events (ts DESC);
CREATE INDEX IF NOT EXISTS system_events_kind_idx ON system_events (kind, ts DESC);
CREATE INDEX IF NOT EXISTS system_events_unacked_idx ON system_events (ts DESC) WHERE acked_at IS NULL;

-- ===== 0027_notify_deliveries.sql =====
-- webhook 投递记录：保留最近 200 条由维护清理。
CREATE TABLE IF NOT EXISTS notify_deliveries (
    id          bigserial PRIMARY KEY,
    event_id    bigint NOT NULL DEFAULT 0,
    url         text NOT NULL DEFAULT '',
    status      text NOT NULL DEFAULT '',
    http_status int NOT NULL DEFAULT 0,
    attempts    int NOT NULL DEFAULT 0,
    error       text NOT NULL DEFAULT '',
    ts          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS notify_deliveries_ts_idx ON notify_deliveries (ts DESC);

-- ===== 0028_auth_lockout.sql =====
-- 登录失败锁定：连续失败 N 次后锁定一段时间；成功后清零。
ALTER TABLE users ADD COLUMN IF NOT EXISTS failed_attempts integer NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS locked_until timestamptz;

-- ===== 0029_user_roles.sql =====
-- data_admin：可执行数据删除与保留策略，不可管理用户/令牌。
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('admin', 'data_admin', 'viewer'));

-- ===== 0030_purge_archive.sql =====
-- 删除前归档开关随任务持久化，重启/异步执行不丢参数。
ALTER TABLE purge_jobs ADD COLUMN IF NOT EXISTS archive boolean NOT NULL DEFAULT false;

-- ===== 0031_export_archive_kind.sql =====
-- 删除前归档复用 export_jobs，kind 增加 archive。
ALTER TABLE export_jobs DROP CONSTRAINT IF EXISTS export_jobs_kind_check;
ALTER TABLE export_jobs ADD CONSTRAINT export_jobs_kind_check CHECK (kind IN ('top','sessions','dns','archive'));

-- ===== 0032_export_kinds.sql =====
-- 后台导出新增域名情报、策略事件、内网设备；保留归档类型。
ALTER TABLE export_jobs DROP CONSTRAINT IF EXISTS export_jobs_kind_check;
ALTER TABLE export_jobs ADD CONSTRAINT export_jobs_kind_check
    CHECK (kind IN ('top','sessions','dns','archive','domain-intel','traffic','devices'));

-- ===== 0033_mcp_tokens.sql =====
-- 后台管理的只读 MCP token：仅存 SHA-256 哈希与前缀，明文只在创建时返回一次。
CREATE TABLE IF NOT EXISTS mcp_tokens (
    id          bigserial PRIMARY KEY,
    name        text NOT NULL,
    prefix      text NOT NULL,
    token_hash  text NOT NULL UNIQUE,
    enabled     boolean NOT NULL DEFAULT true,
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz,
    revoked_at  timestamptz
);

-- ===== 0034_dns_answer_ips.sql =====
-- appdpi DNS response 的全量 A/AAAA 应答与逐 IP 地理；没有该字段的历史行保持 NULL。
ALTER TABLE dns_events ADD COLUMN IF NOT EXISTS answer_ips jsonb;

-- 四个事实表在空表阶段重建为 hypertable；不能先建原生日分区再转换。
-- 唯一约束已包含 ts，关闭 Timescale 默认索引避免重复。
SELECT create_hypertable('flow_events', by_range('ts', INTERVAL '1 day'), create_default_indexes => false, if_not_exists => true);
SELECT create_hypertable('dns_events', by_range('ts', INTERVAL '1 day'), create_default_indexes => false, if_not_exists => true);
SELECT create_hypertable('traffic_events', by_range('ts', INTERVAL '1 day'), create_default_indexes => false, if_not_exists => true);
SELECT create_hypertable('snapshots_1m', by_range('ts', INTERVAL '1 day'), create_default_indexes => false, if_not_exists => true);
