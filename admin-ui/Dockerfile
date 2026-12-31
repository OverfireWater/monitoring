# 15 号 M3：admin-ui 静态镜像（Nginx，非 root），托管构建产物 + CSP 头。
FROM node:22-alpine AS build
WORKDIR /src
ENV npm_config_registry=https://registry.npmmirror.com
ARG VITE_APP_BASE_API=/admin/v1
ENV VITE_APP_BASE_API=${VITE_APP_BASE_API}
COPY package.json package-lock.json .npmrc ./
RUN npm ci --no-audit --no-fund
COPY . .
RUN npm run build

FROM nginxinc/nginx-unprivileged:1.27-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/dist /usr/share/nginx/html
EXPOSE 8081
