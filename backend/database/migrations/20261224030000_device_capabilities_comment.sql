-- +goose Up
-- 12 号 N1：能力位布局以 internal/domain/capability.go 为唯一权威
-- （1 回放 / 2 告警 / 4 云台 / 8 对讲 / 16 云存储 / 32 SD / 64 实时），
-- 13 号文档里的旧注释（1 实时 2 云台 4 云 8 SD 16 对讲）已作废，此处把列注释对齐，
-- 避免 13 号 R4 品牌适配层照着旧注释填位导致能力判定静默错位。
ALTER TABLE devices
  MODIFY COLUMN capabilities INT UNSIGNED NOT NULL DEFAULT 0
  COMMENT '能力位（权威定义见 domain/capability.go）：1 回放 2 告警 4 云台 8 对讲 16 云存储 32 SD 64 实时';

-- +goose Down
ALTER TABLE devices
  MODIFY COLUMN capabilities INT UNSIGNED NOT NULL DEFAULT 0
  COMMENT '位标记：1 实时 2 云台 4 云 8 SD 16 对讲';
