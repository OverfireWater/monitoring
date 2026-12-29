// 4 号 M3：宿主构建守卫——桌面包与 Android 包必须带 VITE_API_BASE，缺了直接失败。
const base = (process.env.VITE_API_BASE ?? '').trim()
if (!base) {
  console.error('缺少环境变量 VITE_API_BASE（例：VITE_API_BASE=http://[LAN_IP]:8080 npm run build:host）')
  process.exit(1)
}
console.log(`VITE_API_BASE = ${base}`)
