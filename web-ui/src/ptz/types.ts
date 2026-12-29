// 云台语义层（16 号 M3）：只定义「动作语义」。
//
// ⚠️ 本目录（src/ptz/*）目前**没有被任何页面引用**——它是给 22 号（PC 直连）与 26 号（网页经后端）
// 落地后接入用的契约层，现在不会在界面上生效。这一点在 16 号测试报告里同样写明，不要误以为已上线。
// 具体 CMD 数值必须从官方包提取（产物应记 runtime/YYYY/MM/DD/ptz-cmds/），本仓库**没有**这些数值，
// 因此这里不定义任何数字，由平台插件提供 CmdTable，缺失时按「命令表未就绪」拒绝下发。

export type PtzAction =
  | 'up'
  | 'down'
  | 'left'
  | 'right'
  | 'zoomIn'
  | 'zoomOut'
  | 'preset'
  | 'stop'

// 失败分类（16 号 M4 的五类 + 12 号 V8 的「设备停用」+ 指令超时）。
// 注意：12 号 M8 只列了四类（离线/无能力/会话失效/网络不可达），本模块在其上补两类，
// 差异在报告里写明，不假装「完全一致」。
export type PtzFailure =
  | 'offline' // 设备离线（连接态/心跳判定，不是后台启停位）
  | 'noCapability' // 设备硬件不具备云台
  | 'ptzDisabled' // 后台已禁用云台控制
  | 'deviceDisabled' // 后台已停用设备
  | 'sessionInvalid' // 会话失效
  | 'unreachable' // 网络不可达
  | 'timeout' // 指令超时（连续失败后提示「设备响应异常」）

export const FAILURE_TEXT: Record<PtzFailure, string> = {
  offline: '设备离线',
  noCapability: '该设备不支持云台',
  ptzDisabled: '后台已禁用云台控制',
  deviceDisabled: '设备已停用',
  sessionInvalid: '登录已失效，请重新进入',
  unreachable: '网络不可达，请检查网络',
  timeout: '设备响应异常',
}

// CmdTable 动作 → 设备私有 CMD 数值。语义层不持有数值。
export type CmdTable = Partial<Record<PtzAction, number>>

// PtzCommand 一条待下发指令（step 为步长/档位，preset 时是预设索引）。
export type PtzCommand = { action: PtzAction; step?: number }

// CmdResolver 取某动作的 CMD 数值；返回 undefined 表示「命令表未就绪」，调用方必须拒绝下发。
export type CmdResolver = (action: PtzAction) => number | undefined
