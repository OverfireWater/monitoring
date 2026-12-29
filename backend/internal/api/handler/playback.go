package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/httpapi"
)

// PlaybackHandler 回放与告警入口（12 号 M4/M5 / 13 号 M5 的接口位）。
//
// 当前实现只做到「能力判定 + 可读原因」：
// 真正取流依赖 13 号 R4 的品牌适配层（internal/brand，尚未创建）与 16 号取流方案，
// 因此这里不伪造成功，按 12 号 M8 明确返回「功能未实现 + 原因」。
// 注意：GET 请求不进 audit_logs（见 httpapi.Audit 对 GET/HEAD 的跳过），
// 监控操作审计（12 号 V9）要等取流/云台真正发生后才能落点。
type PlaybackHandler struct{ svc DeviceService }

// NewPlaybackHandler 构造回放入口处理器。
func NewPlaybackHandler(svc DeviceService) *PlaybackHandler { return &PlaybackHandler{svc: svc} }

// Playback 按设备能力返回可播类型；取流未就绪时给出明确原因。
func (h *PlaybackHandler) Playback(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		httpapi.BadRequest(c, "设备 id 不合法")
		return
	}
	device, err := h.svc.Get(c.Request.Context(), c.GetUint64("clientDeviceID"), id)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	kind, ok := playbackKindOf(c.Query("type"))
	if !ok {
		httpapi.BadRequest(c, "type 只支持 live、cloud、alert、sd")
		return
	}
	// 停用判定先于一切功能判定：停用是「禁止被看」的闸门（13 号 M6）
	if device.Status != domain.DeviceStatusEnabled {
		httpapi.Fail(c, http.StatusBadRequest, httpapi.CodeClientNotReady, "设备已停用，无法播放")
		return
	}
	if kind == domain.PlaySd {
		// D12-3 定案：本期不实现 SD 回放，属「确定性未实现」而非「能力不足」→ 与取流一致用 501/10005
		httpapi.Fail(c, http.StatusNotImplemented, httpapi.CodeFeatureUnimplemented,
			"SD 卡回放本期不实现（12 号 D12-3：暂无带 SD 卡的设备可验证）")
		return
	}
	if !supportsKind(device, kind) {
		httpapi.Fail(c, http.StatusBadRequest, httpapi.CodeClientNotReady,
			"该设备不支持"+domain.PlaybackTypeName(kind)+"（能力位未开启）")
		return
	}
	httpapi.Fail(c, http.StatusNotImplemented, httpapi.CodeFeatureUnimplemented,
		"取流功能尚未实现：依赖品牌适配层（13 号 R4）与取流方案（16 号）")
}

// Alerts 告警列表入口：先判「该客户端是否有任何支持告警的设备」，再给未实现原因。
func (h *PlaybackHandler) Alerts(c *gin.Context) {
	has, err := h.svc.HasEnabledCapability(c.Request.Context(), c.GetUint64("clientDeviceID"), domain.CapAlert)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	if has {
		httpapi.Fail(c, http.StatusNotImplemented, httpapi.CodeFeatureUnimplemented,
			"告警功能尚未实现：依赖品牌适配层（13 号 R4）")
		return
	}
	httpapi.Fail(c, http.StatusBadRequest, httpapi.CodeClientNotReady,
		"当前没有任何支持告警的设备（能力位未开启）")
}

// playbackKindOf 解析 type 参数：空值默认实时，非法值返回 ok=false（由 handler 回 400）。
func playbackKindOf(raw string) (int8, bool) {
	switch raw {
	case "", "live":
		return domain.PlayLive, true
	case "sd":
		return domain.PlaySd, true
	case "cloud":
		return domain.PlayCloud, true
	case "alert":
		return domain.PlayAlertVid, true
	default:
		return 0, false
	}
}

// supportsKind 按能力位判定设备是否支持该播放类型；SD 回放本期一律不支持（12 号 D12-3）。
func supportsKind(d domain.Device, kind int8) bool {
	switch kind {
	case domain.PlayLive:
		return d.Capabilities&domain.CapLive != 0
	case domain.PlayCloud:
		return d.Capabilities&domain.CapCloud != 0
	case domain.PlayAlertVid:
		return d.Capabilities&domain.CapAlert != 0
	default:
		return false
	}
}
