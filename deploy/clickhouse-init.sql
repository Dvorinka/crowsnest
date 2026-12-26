-- Least-privilege read-only ClickHouse user for crowsnest queries and the SQL console.
-- Set CROWSNEST_CLICKHOUSE_READ_URL=clickhouse://crowsnest_ro:<password>@clickhouse:9000/crowsnest
CREATE USER IF NOT EXISTS crowsnest_ro IDENTIFIED BY 'crowsnest_ro'
SETTINGS
  readonly = 1,
  max_execution_time = 10,
  max_result_rows = 1000,
  result_overflow_mode = 'break';

GRANT SELECT ON crowsnest.* TO crowsnest_ro;
