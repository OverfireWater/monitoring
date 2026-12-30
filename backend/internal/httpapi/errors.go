package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/domain"
)

// FromError 把领域错误映射成 HTTP 状态与业务码（21 号 M5 / V6）。
// scope 决定「无权限」落客户端段（1xxxx）还是管理端段（2xxxx），见 20 号 M4。
func FromError(c *gin.Context, scope int, err error) {
	forbiddenCode := CodeClientForbidden
	if scope == ScopeAdmin {
		forbiddenCode = CodeAdminForbidden
	}
	switch {
	case errors.Is(err, domain.ErrValidation):
		Fail(c, http.StatusBadRequest, CodeBadRequest, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		Fail(c, http.StatusNotFound, CodeNotFound, err.Error())
	case errors.Is(err, domain.ErrForbidden):
		Fail(c, http.StatusForbidden, forbiddenCode, err.Error())
	case errors.Is(err, domain.ErrConflict):
		Fail(c, http.StatusConflict, CodeConflict, err.Error())
	case errors.Is(err, domain.ErrPasswordIncorrect):
		Fail(c, http.StatusBadRequest, CodeBadRequest, err.Error())
	case errors.Is(err, domain.ErrNotImplemented):
		// 装配期 stub 或明确未实现的能力：501 而不是 500，避免被当成内部错误（review-12b S7）
		Fail(c, http.StatusNotImplemented, CodeFeatureUnimplemented, err.Error())
	default:
		Fail(c, http.StatusInternalServerError, CodeInternal, "internal error")
	}
}

// BadRequest 参数错误的便捷返回（0xxx）。
func BadRequest(c *gin.Context, msg string) {
	Fail(c, http.StatusBadRequest, CodeBadRequest, msg)
}
