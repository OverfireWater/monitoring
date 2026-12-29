-- +goose Up
-- 15 号 M2 / 8 号 manifest：发布单增加签名列（manifest 的 signature 字段）
ALTER TABLE app_releases ADD COLUMN signature VARCHAR(255) NOT NULL DEFAULT '' AFTER sha256;

-- +goose Down
ALTER TABLE app_releases DROP COLUMN signature;
