-- +goose Up
-- 12 号 M1：设备能力矩阵增补「通道数」，用于将来分屏与多路切换（本期界面单画面，字段先落）。
SET @col_exists := (
  SELECT COUNT(*) FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'devices' AND COLUMN_NAME = 'channel_count'
);
SET @ddl := IF(@col_exists = 0,
  'ALTER TABLE devices ADD COLUMN channel_count TINYINT UNSIGNED NOT NULL DEFAULT 1 COMMENT ''通道数（NVR 多路）''',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- +goose Down
-- 回滚：本列无业务数据（默认值 1，仅用于多路设备分屏展示），可直接 DROP；
-- 若将来把 NVR 通道数写入业务逻辑，回滚前须先备份 devices 表。
SET @col_exists := (
  SELECT COUNT(*) FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'devices' AND COLUMN_NAME = 'channel_count'
);
SET @ddl := IF(@col_exists > 0, 'ALTER TABLE devices DROP COLUMN channel_count', 'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
