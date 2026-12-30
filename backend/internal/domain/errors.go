package domain

import "errors"

// 领域错误：repo 返回存储错误后由 service 归一成这些值，handler 映射 HTTP 状态与业务码（20 号 M4）。
var (
	ErrNotFound   = errors.New("资源不存在")
	ErrConflict   = errors.New("状态冲突")
	ErrForbidden  = errors.New("无权访问")
	ErrValidation = errors.New("参数不合法")
	// ErrPasswordIncorrect 修改口令时当前口令校验失败。
	ErrPasswordIncorrect = errors.New("当前口令不正确")
	// ErrNotImplemented 仅用于装配期 stub（如 cmd/routes 只打印路由清单），不进业务路径。
	ErrNotImplemented = errors.New("未实现")
)
