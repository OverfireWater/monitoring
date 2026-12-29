-- +goose Up
-- 26 号 M3/M4：实时取流治理设置项（值已存在则不覆盖，遵循「迁移幂等」约定）
INSERT IGNORE INTO settings (skey, svalue) VALUES
  ('live.max_concurrent', '1'),
  ('live.default_profile', 'sub'),
  ('live.monthly_budget_gb', '500'),
  ('live.session_max_minutes', '30');

-- 26 号 M1：心跳回收需要记录最后一次心跳时刻（无心跳 90 s 回收）
SET @col_exists := (
  SELECT COUNT(*) FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'live_bridge_sessions' AND COLUMN_NAME = 'last_heartbeat_at'
);
SET @ddl := IF(@col_exists = 0,
  'ALTER TABLE live_bridge_sessions ADD COLUMN last_heartbeat_at DATETIME NULL COMMENT ''最后一次心跳（无心跳 90 秒回收）''',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- +goose Down
-- 回滚说明：这四个设置键按「本迁移插入的默认值」删除；若管理员已改过值，回滚会一并丢掉改动，
-- 需要保留的话请在 Down 前先导出 settings 表（26 号 review-26 N14）。
SET @col_exists := (
  SELECT COUNT(*) FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'live_bridge_sessions' AND COLUMN_NAME = 'last_heartbeat_at'
);
SET @ddl := IF(@col_exists > 0,
  'ALTER TABLE live_bridge_sessions DROP COLUMN last_heartbeat_at',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
DELETE FROM settings WHERE skey IN
  ('live.max_concurrent', 'live.default_profile', 'live.monthly_budget_gb', 'live.session_max_minutes');
