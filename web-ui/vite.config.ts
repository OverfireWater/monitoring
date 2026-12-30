import { readFileSync } from 'node:fs'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// 5 号 M3：原生版本号唯一真源是 package.json；Web 热更版本由 VITE_WEB_VERSION 覆盖。
const pkg = JSON.parse(readFileSync(new URL('./package.json', import.meta.url), 'utf-8')) as { version: string }
const build = JSON.parse(readFileSync(new URL('./build-number.json', import.meta.url), 'utf-8')) as { buildNumber: number }
const webVersion = (process.env.VITE_WEB_VERSION ?? pkg.version).trim() || pkg.version

// 固定端口 + 局域网访问 + 代理后端（见 docs/计划文档 20/23 号）
export default defineConfig({
  plugins: [react()],
  define: {
    __APP_VERSION__: JSON.stringify(pkg.version),
    __APP_BUILD__: JSON.stringify(String(build.buildNumber)),
    __WEB_VERSION__: JSON.stringify(webVersion),
  },
  server: {
    host: '0.0.0.0',
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': { target: 'http://127.0.0.1:8080', changeOrigin: true },
      '/admin': { target: 'http://127.0.0.1:8080', changeOrigin: true },
      '/healthz': { target: 'http://127.0.0.1:8080', changeOrigin: true },
    },
  },
})
