-- +goose Up
-- 票据默认有效期从 15 分钟调整为 30 天；只替换旧默认值，保留用户自定义值。
UPDATE settings
SET svalue = '2592000'
WHERE skey = 'client.ticket.ttl_seconds' AND svalue = '900';

-- +goose Down
UPDATE settings
SET svalue = '900'
WHERE skey = 'client.ticket.ttl_seconds' AND svalue = '2592000';
