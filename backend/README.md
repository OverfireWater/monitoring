# backend（Go API）

服务端：Gin + GORM v2 + MySQL 5.7。规范见 `AGENTS.md`，实施依据见 `docs/计划文档/2026年12月/23日/`（13/19/20/21/23 号）。

## 分层与依赖（21 号 M1/M2）

| 层 | 目录 | 职责 | 禁止 |
| --- | --- | --- | --- |
| handler | `internal/{api,admin}/handler/` | 绑定 DTO、调 service 接口、映射错误与 DTO | 查库、持有 `*gorm.DB`、写业务规则 |
| service | `internal/{api,admin}/service/` | 业务用例、校验、事务边界、审计事件 | 解析 HTTP、拼 SQL、直接返回 ORM 模型 |
| repo | `internal/repo/` | 唯一允许 GORM 的地方；模型 ↔ 领域转换 | 业务判断、HTTP 语义、开事务 |
| domain | `internal/domain/` | 领域模型、查询条件、领域错误、令牌哈希 | 依赖本项目其它层或第三方（仅标准库） |
| infra/httpapi | `internal/sqlstats/`、`internal/httpapi/`、`internal/config/` | 统计、信封与错误码、中间件、配置 | 反向依赖 handler/service |

依赖方向：`handler → service 接口 → repo 接口（service 自己声明）→ domain`；`api/` 与 `admin/` 互不 import。
DTO 在 `internal/{api,admin}/dto/`，handler 里 `toDeviceItem` 显式映射（字段白名单，密文列不出响应）。

## 目录

```
cmd/api/            唯一进程：装配与生命周期（不写业务判断）
cmd/migrate/        goose 迁移：-cmd up|down|status|version
cmd/routes/         路由清单导出 + 断言（20 号 M6）
cmd/sqlgate/        19 号 SQL 门禁（go/ast 静态分析）
cmd/schema-export/  导出真实表结构快照 → database/schema.sql（SHOW CREATE TABLE）
internal/api/       客户端接口 /api/v1（router + handler/dto/service）
internal/admin/     管理端接口 /admin/v1（router + handler/dto/service）
internal/domain/    领域模型、查询条件、领域错误、HashToken
internal/repo/      GORM 仓储（唯一持有 *gorm.DB 的业务层）
internal/model/     GORM 表结构声明（与迁移一致，含类型与索引标签）
internal/sqlstats/  单请求 SQL 计数 / 耗时 / 慢查询日志（参数脱敏）
internal/httpapi/   信封、错误码、中间件（票据/会话/CSRF/白名单/限流/审计/访问日志/预算）
internal/config/    .env 与环境变量
database/           migrations/（goose 时间戳迁移）+ schema.sql（导出快照）
scripts/            门禁脚本
```

## 数据访问硬规则（19 号）

1. 只有 `internal/repo/**` 可以持有 `*gorm.DB`；handler/service/httpapi 不得出现 `*gorm.DB`。
2. 业务代码禁止 `.Raw(` / `.Exec(` / 数据库 `.Scan(`；禁止变量拼接 / `fmt.Sprintf` / 形参直传进 `Where/Order/Select/Join/Table/...`；`gorm.Expr`/`clause.Expr` 禁止；裸 `Query*` 仅 `cmd/schema-export` 允许。
3. 排序走白名单（`internal/repo/query.go`），LIKE 用 `ESCAPE '!'` + 转义，分页 `Limit` ≤200、`Offset` ≤100000。
4. 列表查询固定 2 条 SQL（count + page），需要关联用 `Preload` 或 `WHERE id IN ?`；禁止循环内查询。
5. 查询预算：单请求 ≤5 条、列表 ≤3；**管理端受保护接口白名单 8 条**（会话校验 + 续期查询 + 业务 + 业务审计 + 中间件审计，见 19 号修订记录）；
   单条 >100 ms 记 `warn`（只记占位符 SQL，不含参数值）；`SQLBudget` 在审计外层，审计 SQL 也计入。

## 迁移与快照

```bash
go run ./cmd/migrate -cmd up       # 应用迁移（幂等）
go run ./cmd/migrate -cmd status   # 版本表 goose_db_version
go run ./cmd/schema-export > database/schema.sql   # 快照（只读，禁止手改）
```

迁移文件名：`database/migrations/<YYYYMMDDHHMMSS>_<名称>.sql`（时间戳，不用序号），含 `-- +goose Up` / `-- +goose Down`。

## 检查与测试

```bash
gofmt -l . && go vet ./... && go build ./...
bash scripts/check-sql.sh        # 19 号：AST 门禁（原生 SQL / 拼接 / 跨层 *gorm.DB）
bash scripts/check-size.sh       # 21 号：≤300 行/文件、≤60 行/函数、≤12 文件/包、禁用聚合式文件名
bash scripts/check-layers.sh     # 21 号：五层依赖方向（go list + grep）
bash scripts/test-gates.sh       # 门禁自测（违规样例必须被拦）+ gofmt + 路由断言
golangci-lint run ./...          # funlen 60/40、gocyclo 15、lll 120、depguard
go run ./cmd/routes              # 路由清单（方法 | 路径 | handler | 中间件）
go run ./cmd/routes -assert      # 前缀 / 中间件矩阵 / 票据豁免断言
go test ./...                    # 单元测试（handler httptest / service fake / httpapi 中间件）
DB_DSN_TEST='...monitoring_itest' go test -tags integration ./internal/repo/   # 注入 / N+1 / 慢查询 / 冲突 / 会话
```

## 本地开发

端口与启动方式见 `docs/计划文档/2026年12月/23日/23-本地开发服务与端口约定计划文档.md`；
`backend/.env`（0600）保存 `DB_DSN`，不入库、不进日志；`backend/.env.example` 只列键名。
`ADMIN_ALLOW_CIDRS` 为管理端来源白名单（非法或为空时拒绝启动）；`TRUSTED_PROXIES` 为空表示不信任任何转发头。
反代拓扑对照：`TRUSTED_PROXIES` 留空但实际有反代 → 来源白名单看到的是反代 IP（不在白名单则管理端全 403，在白名单则白名单形同虚设且所有客户端共享一个限流桶）；
有反代时必须填反代地址段，白名单与限流才能按真实客户端 IP 生效。
初始化管理员口令（新库）：`echo '<口令>' | go run ./cmd/admin-passwd -username admin`；容器内：`echo '<口令>' | docker compose run --rm --entrypoint /usr/local/bin/admin-passwd api -username admin`。
