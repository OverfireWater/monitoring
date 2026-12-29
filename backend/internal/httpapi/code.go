package httpapi

// 业务码分段（20 号 M4）：0xxx 公共 / 1xxxx 客户端 / 2xxxx 管理端。
// 前端按区间判断来源，日志按区间过滤——公共段必须是 3 位，否则会与 1xxxx 混淆。
const (
	CodeOK = 0

	// 0xxx 公共
	CodeBadRequest     = 100 // 参数错误
	CodeInternal       = 101 // 内部错误
	CodeUnavailable    = 102 // 依赖不可用（数据库等）
	CodeNotFound       = 104 // 资源不存在
	CodeConflict       = 105 // 状态冲突
	CodeTooManyRequest = 106 // 限流

	// 1xxxx 客户端
	CodeClientTicketMissing  = 10001 // 未带客户端票据
	CodeClientTicketInvalid  = 10002 // 票据无效或过期
	CodeClientForbidden      = 10003 // 客户端设备被禁用/待审核
	CodeClientNotReady       = 10004 // 能力未就绪（设备停用/能力位未开，属确定性拒绝）
	CodeFeatureUnimplemented = 10005 // 功能未实现（依赖尚未落地的模块，不是暂时性故障）

	// 2xxxx 管理端
	CodeAdminForbidden      = 20001 // 管理端无权限
	CodeAdminSessionInvalid = 20002 // 会话无效或过期
	CodeAdminCSRFInvalid    = 20003 // CSRF 校验失败
	CodeAdminSourceDenied   = 20004 // 来源不在白名单
)

// 作用域：决定 ErrForbidden 落 1xxxx 还是 2xxxx。
const (
	ScopeClient = iota
	ScopeAdmin
)
