-- 合成 30 天、约 100 万条 flow 事件，用于 S6 性能基线。
-- 仅用于独立压测库；会向 flow_events/agg_1d 追加数据。
\set ON_ERROR_STOP on

DO $$
DECLARE
  d date;
BEGIN
  FOR i IN 0..29 LOOP
    d := (now() AT TIME ZONE 'UTC')::date - i;
    EXECUTE format($f$
      CREATE TABLE IF NOT EXISTS %I PARTITION OF flow_events
      FOR VALUES FROM (%L) TO (%L)$f$,
      'flow_events_p' || to_char(d, 'YYYYMMDD'),
      d::timestamp AT TIME ZONE 'UTC',
      (d + 1)::timestamp AT TIME ZONE 'UTC');
  END LOOP;
END $$;

INSERT INTO agg_1d (bucket, kind, sender, dev, app_id, app_name, app_name_zh,
                   bytes_in, bytes_out, bytes_total, pkts, flows, hits, samples)
SELECT (((now() AT TIME ZONE 'UTC')::date - d)::timestamp AT TIME ZONE 'UTC'), 'app', 'loadgen', '', app_id,
       'app-' || app_id, '应用' || app_id,
       1024 * app_id, 512 * app_id, 1536 * app_id,
       10 * app_id, app_id, 0, 1
FROM generate_series(0, 29) AS days(d)
CROSS JOIN generate_series(1, 50) AS apps(app_id)
ON CONFLICT (bucket, kind, sender, dev, app_id, peer, domain, dport, proto)
DO UPDATE SET bytes_total = EXCLUDED.bytes_total, pkts = EXCLUDED.pkts;

INSERT INTO agg_1d (bucket, kind, sender, dev, app_id, app_name, app_name_zh,
                   bytes_in, bytes_out, bytes_total, pkts, flows, hits, samples)
SELECT (((now() AT TIME ZONE 'UTC')::date - d)::timestamp AT TIME ZONE 'UTC'), 'dev', 'loadgen', '10.0.' || (n / 250) || '.' || (n % 250), 0,
       '', '', n * 1024, n * 512, n * 1536, n * 10, n, 0, 1
FROM generate_series(0, 29) AS days(d)
CROSS JOIN generate_series(1, 100) AS devs(n)
ON CONFLICT (bucket, kind, sender, dev, app_id, peer, domain, dport, proto)
DO UPDATE SET bytes_total = EXCLUDED.bytes_total, pkts = EXCLUDED.pkts;

DO $$
DECLARE
  d date;
  day_idx int;
BEGIN
  FOR i IN 0..29 LOOP
    d := (now() AT TIME ZONE 'UTC')::date - i;
    day_idx := 29 - i;
    EXECUTE format($f$
      INSERT INTO flow_events
        (sender, boot, seq, ts, dev, peer, proto, sport, dport, app_id, app_name,
         app_name_zh, domain, bytes_c2s, bytes_s2c, bytes_total, pkts_c2s, pkts_s2c,
         dur_ms, tcp_state, ifname)
      SELECT 'loadgen', 1, %s + g, %L::timestamp AT TIME ZONE 'UTC' + (g %% 86400) * interval '1 second',
             '10.0.' || ((g %% 100) / 250) || '.' || ((g %% 100) %% 250),
             '203.0.113.' || (g %% 250),
             6, 40000 + (g %% 20000), 80 + (g %% 4000),
             1 + (g %% 50), 'app-' || (1 + (g %% 50)), '应用' || (1 + (g %% 50)),
             'domain-' || (g %% 50) || '.example',
             (g %% 4096), (g %% 8192), (g %% 12288), (g %% 20), (g %% 40),
             100 + (g %% 5000), 1, 'eth0'
      FROM generate_series(1, 34000) AS g$f$,
      day_idx * 1000000, d);
  END LOOP;
END $$;

ANALYZE flow_events;
ANALYZE agg_1d;
