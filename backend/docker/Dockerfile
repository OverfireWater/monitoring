# 13 号 M9：多阶段构建，非 root，只读根文件系统；MySQL 用宿主机现有实例（不起 db 容器）。
FROM golang:1.26-alpine AS build
WORKDIR /src
ARG VERSION=dev
ENV CGO_ENABLED=0 GOPROXY=https://goproxy.cn,direct
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w -X monitoring/backend/internal/api/handler.Version=${VERSION}" -o /out/api ./cmd/api \
 && go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate \
 && go build -trimpath -ldflags="-s -w" -o /out/audit-clean ./cmd/audit-clean \
 && go build -trimpath -ldflags="-s -w" -o /out/admin-passwd ./cmd/admin-passwd

FROM alpine:3.20
RUN adduser -D -H -u 10001 app && apk add --no-cache wget tzdata
ENV TZ=Asia/Shanghai
COPY --from=build /out/api /usr/local/bin/api
COPY --from=build /out/migrate /usr/local/bin/migrate
COPY --from=build /out/audit-clean /usr/local/bin/audit-clean
COPY --from=build /out/admin-passwd /usr/local/bin/admin-passwd
COPY --from=build /src/database/migrations /app/database/migrations
COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod 0555 /usr/local/bin/entrypoint.sh
USER 10001
WORKDIR /app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
