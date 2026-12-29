// 用 CDP 打开客户端页面、点进设备、等实时画面并截图。
// 用法：node tools/cdp-live-check.mjs <url> <out.png> [waitMs] [clickDevice]
const [, , url, out, waitMsRaw, clickDevice] = process.argv
const waitMs = Number(waitMsRaw ?? 8000)

const resp = await fetch('http://127.0.0.1:9222/json/new?' + encodeURIComponent(url), { method: 'PUT' })
const page = await resp.json()
const ws = new WebSocket(page.webSocketDebuggerUrl)
let id = 0
const pending = new Map()
ws.addEventListener('message', (ev) => {
  const msg = JSON.parse(ev.data)
  if (msg.id && pending.has(msg.id)) {
    pending.get(msg.id)(msg)
    pending.delete(msg.id)
  }
})
await new Promise((r) => ws.addEventListener('open', r))
const send = (method, params = {}) =>
  new Promise((resolve) => {
    const mid = ++id
    pending.set(mid, resolve)
    ws.send(JSON.stringify({ id: mid, method, params }))
  })

await send('Page.enable')
await send('Runtime.enable')
await new Promise((r) => setTimeout(r, 4000))
if (clickDevice === '1') {
  await send('Runtime.evaluate', {
    expression: "document.querySelector('.card-btn')?.click()",
    awaitPromise: true,
  })
}
await new Promise((r) => setTimeout(r, waitMs))
const text = await send('Runtime.evaluate', {
  expression: 'document.body.innerText.slice(0, 600)',
  returnByValue: true,
})
const img = await send('Page.captureScreenshot', { format: 'png' })
if (img.result?.data) {
  const fs = await import('node:fs')
  fs.writeFileSync(out, Buffer.from(img.result.data, 'base64'))
}
console.log('PAGE_TEXT>>>', text.result?.result?.value ?? '')
console.log('SHOT>>>', out)
ws.close()
process.exit(0)
