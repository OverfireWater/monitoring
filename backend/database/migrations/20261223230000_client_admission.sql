-- +goose Up
-- 14 号：客户端准入细节（IP 变化记录 + 票据续期链起点）
CREATE TABLE IF NOT EXISTS client_ip_log (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  client_device_id BIGINT UNSIGNED NOT NULL,
  ip               VARBINARY(16)   NOT NULL,
  seen_at          DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_client_ip_log_client (client_device_id, seen_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='客户端出口 IP 变化记录（14 号 D14-3）';

-- MySQL 5.7 无 ADD COLUMN IF NOT EXISTS：用 information_schema 判断后动态执行，保证 Up 幂等（14 号 N-04）
SET @col_exists := (
  SELECT COUNT(*) FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'client_devices' AND COLUMN_NAME = 'ticket_chain_at'
);
SET @ddl := IF(@col_exists = 0,
  'ALTER TABLE client_devices ADD COLUMN ticket_chain_at DATETIME NULL COMMENT ''票据续期链起点（7 天绝对上限）''',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- +goose Down
ALTER TABLE client_devices DROP COLUMN ticket_chain_at;
DROP TABLE IF EXISTS client_ip_log;
