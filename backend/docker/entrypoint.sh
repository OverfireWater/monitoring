#!/bin/sh
# 启动即迁移；迁移失败直接退出（不带着半截结构对外服务，见 13 号 M9）。
set -eu
cd /app
migrate -dir /app/database/migrations -cmd up
exec api
