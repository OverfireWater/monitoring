import type { CapacitorConfig } from '@capacitor/cli'

// 5 号 M2：Android 壳配置。
// 不设 server.cleartext：明文 HTTP 只由 res/xml/network_security_config.xml 的域名白名单放行。
const config: CapacitorConfig = {
  appId: 'com.monitoring.client',
  appName: 'monitoring',
  webDir: 'dist',
  server: {
    androidScheme: 'http',
  },
  plugins: {
    // 手动模式：更新源由应用代码从 Gitee 读取，不接 Capgo Cloud，也不发送统计。
    CapacitorUpdater: {
      autoUpdate: false,
      statsUrl: '',
      allowModifyUrl: false,
      resetWhenUpdate: true,
      appReadyTimeout: 10000,
    },
  },
}

export default config
