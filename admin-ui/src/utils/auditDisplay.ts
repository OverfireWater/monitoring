// 审计事件码 → 中文路由；目标类型 → 中文主体。原始事件码在界面 tooltip 中保留。
export const ACTION_LABELS: Record<string, string> = {
    'admin.login': '管理员 / 登录',
    'admin.login.fail': '管理员 / 登录失败',
    'admin.login.rate_limit': '管理员 / 登录限流',
    'admin.logout': '管理员 / 退出登录',
    'admin.profile.update': '管理员 / 修改资料',
    'admin.password.change': '管理员 / 修改口令',
    'client.enroll': '客户端 / 申请准入',
    'client.approve': '客户端 / 放行',
    'client.disable': '客户端 / 禁用',
    'client.reset': '客户端 / 解绑',
    'client.rebind.request': '客户端 / 申请换绑',
    'client.ip.change': '客户端 / IP 变更',
    'client.pending.on_ip_change': '客户端 / 换网转待审',
    'client.ticket.issue': '客户端 / 签发票据',
    'client.ticket.chain_exceeded': '客户端 / 票据链超限',
    'client.device.grant': '客户端 / 授权设备',
    'client.device.revoke': '客户端 / 撤销设备授权',
    'device.alias.update': '设备 / 修改别名',
    'device.update': '设备 / 修改设备',
    'device.credential.read': '设备 / 读取连接凭据',
    'setting.update': '设置 / 修改',
    'live.start': '实时 / 开始观看',
    'live.stop': '实时 / 结束观看',
    'live.degrade': '实时 / 降级',
    'live.month_guard_error': '实时 / 月度配额校验失败',
}

const METHOD_LABELS: Record<string, string> = {POST: '写入', PUT: '更新', PATCH: '更新', DELETE: '删除'}

export const AUDIT_ACTION_OPTIONS = [
    ...Object.entries(ACTION_LABELS).map(([value, label]) => ({value, label})),
    ...['POST', 'PUT', 'PATCH', 'DELETE'].flatMap((method) => [
        {value: `admin:${method}`, label: `管理端接口 / ${METHOD_LABELS[method]}`},
        {value: `api:${method}`, label: `客户端接口 / ${METHOD_LABELS[method]}`},
    ]),
]

export const AUDIT_TARGET_TYPE_OPTIONS = [
    {value: 'admin', label: '管理员'},
    {value: 'client', label: '客户端'},
    {value: 'device', label: '设备'},
    {value: 'setting', label: '系统设置'},
    {value: 'route', label: '接口'},
]

const TARGET_LABELS: Record<string, string> = {
    admin: '管理员',
    client: '客户端',
    device: '设备',
    setting: '系统设置',
    route: '接口',
    system: '系统',
}

export function formatClientNo(clientNo: string): string {
    return /^\d{6}$/.test(clientNo) ? `${clientNo.slice(0, 3)} ${clientNo.slice(3)}` : clientNo
}

export function formatAuditAction(action: string): string {
    if (ACTION_LABELS[action]) return ACTION_LABELS[action]
    const generic = /^(admin|api):(POST|PUT|PATCH|DELETE)$/.exec(action)
    if (generic) {
        const side = generic[1] === 'admin' ? '管理端接口' : '客户端接口'
        return `${side} / ${METHOD_LABELS[generic[2]]}`
    }
    return action ? `其他 / ${action}` : '—'
}

export function formatAuditTarget(targetType: string, targetId: string): string {
    const label = TARGET_LABELS[targetType] ?? targetType
    if (!targetId) return label
    if (targetType === 'setting') return '系统设置'
    if (targetType === 'route') return `接口 / ${targetId}`
    if (targetType === 'client' && /^\d+$/.test(targetId)) {
        const id = Number(targetId)
        return `客户端 #${id}（${formatClientNo(String(id).padStart(6, '0'))}）`
    }
    return `${label} #${targetId}`
}
