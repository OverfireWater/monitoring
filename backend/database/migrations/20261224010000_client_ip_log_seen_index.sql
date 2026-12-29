-- +goose Up
-- 14 号：client_ip_log 按 seen_at 清理需要独立索引。
-- 20261223230000 已在环境应用后才补索引，按「已应用迁移不改」约定另起一个迁移（review-14b 新问题 1）。
-- MySQL 5.7 无 CREATE INDEX IF NOT EXISTS：先查 information_schema.STATISTICS 再动态执行。
SET @idx_exists := (
  SELECT COUNT(*) FROM information_schema.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'client_ip_log' AND INDEX_NAME = 'idx_client_ip_log_seen'
);
SET @ddl := IF(@idx_exists = 0,
  'ALTER TABLE client_ip_log ADD INDEX idx_client_ip_log_seen (seen_at)',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- +goose Down
SET @idx_exists := (
  SELECT COUNT(*) FROM information_schema.STATISTICS
  WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'client_ip_log' AND INDEX_NAME = 'idx_client_ip_log_seen'
);
SET @ddl := IF(@idx_exists > 0,
  'ALTER TABLE client_ip_log DROP INDEX idx_client_ip_log_seen',
  'DO 0');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
