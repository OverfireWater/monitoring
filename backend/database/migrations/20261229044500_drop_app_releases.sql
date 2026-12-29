-- +goose Up
-- 下线管理端发布页与客户端 /updates：删除 app_releases 发布单表
DROP TABLE IF EXISTS app_releases;

-- +goose Down
-- 按 20261223175000_init_schema.sql 与 20261223220000_release_signature.sql 的最终结构重建
CREATE TABLE IF NOT EXISTS app_releases (
  id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  version        VARCHAR(32)  NOT NULL,
  channel        VARCHAR(16)  NOT NULL DEFAULT 'prod',
  native_version VARCHAR(32)  NOT NULL DEFAULT '',
  web_version    VARCHAR(32)  NOT NULL DEFAULT '',
  min_native     VARCHAR(32)  NOT NULL DEFAULT '',
  mandatory      TINYINT      NOT NULL DEFAULT 0,
  notes          TEXT         NULL,
  file_url       VARCHAR(255) NOT NULL DEFAULT '',
  sha256         CHAR(64)     NOT NULL DEFAULT '',
  signature      VARCHAR(255) NOT NULL DEFAULT '',
  published_by   BIGINT UNSIGNED NULL,
  published_at   DATETIME     NULL,
  created_at     DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_releases_version_channel (version, channel)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='发布单与版本';
