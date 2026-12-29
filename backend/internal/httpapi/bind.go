package httpapi

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// BindJSON 解析 JSON 请求体：拒绝未知字段并执行 binding 校验（13 号 M8）。
func BindJSON(c *gin.Context, dst any) error {
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return binding.Validator.ValidateStruct(dst)
}

// MarkAudited 标记本次请求已由业务代码在事务内写入审计，中间件不再重复记录。
func MarkAudited(c *gin.Context) { c.Set("auditWritten", true) }
