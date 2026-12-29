package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"monitoring/backend/internal/httpapi"
	"monitoring/backend/internal/livepipe"
)

// LivePipe 实时管线端口（实现见 internal/livepipe）。
type LivePipe interface {
	Subscribe(ctx context.Context, deviceID uint64, meta livepipe.Meta) (<-chan []byte, func(), error)
	SubscribePlayback(ctx context.Context, deviceID uint64, startUnix int64, meta livepipe.Meta) (
		<-chan []byte, func(), error)
	PTZ(ctx context.Context, deviceID uint64, action, speed int) error
}

// StreamHandler 实时画面（MJPEG over HTTP）与云台。
//
// 画面来源是 Android 桥接（厂商 PPCS 库）→ ffmpeg 转码后的 JPEG；
// 浏览器/WebView 用 <img src> 直接吃 multipart/x-mixed-replace，不依赖 MSE/HEVC 支持。
type StreamHandler struct {
	devices DeviceService
	pipe    LivePipe
}

// NewStreamHandler 构造实时画面处理器。
func NewStreamHandler(devices DeviceService, pipe LivePipe) *StreamHandler {
	return &StreamHandler{devices: devices, pipe: pipe}
}

// Live 输出 MJPEG 流。客户端断开即退订，空闲由管线回收。
func (h *StreamHandler) Live(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpapi.BadRequest(c, "设备 id 不合法")
		return
	}
	device, err := h.devices.Get(c.Request.Context(), c.GetUint64("clientDeviceID"), id)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	if !device.CanLive() {
		httpapi.Fail(c, http.StatusForbidden, httpapi.CodeClientForbidden,
			"该设备当前不可实时预览（已停用 / 未开实时能力 / 后台关闭了桥接）")
		return
	}
	frames, cancel, err := h.pipe.Subscribe(c.Request.Context(), id, pipeMeta(c))
	if err != nil {
		if errors.Is(err, livepipe.ErrNoBridge) {
			httpapi.Fail(c, http.StatusNotImplemented, httpapi.CodeFeatureUnimplemented,
				"该设备未配置桥接地址，实时画面不可用")
			return
		}
		slog.Warn("实时画面订阅失败", "device_id", id, "err", err.Error())
		httpapi.Fail(c, http.StatusBadGateway, httpapi.CodeFeatureUnimplemented,
			"实时画面暂不可用，请稍后重试")
		return
	}
	defer cancel()

	c.Header("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	c.Writer.Flush()
	writeMJPEG(c, frames)
}

// PlaybackStream 输出回放画面（设备侧的录像通道，MJPEG）。
func (h *StreamHandler) PlaybackStream(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpapi.BadRequest(c, "设备 id 不合法")
		return
	}
	start, err := strconv.ParseInt(c.Query("start"), 10, 64)
	if err != nil || start <= 0 {
		httpapi.BadRequest(c, "start 必须是 Unix 秒")
		return
	}
	device, err := h.devices.Get(c.Request.Context(), c.GetUint64("clientDeviceID"), id)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	if !device.CanPlayback() {
		httpapi.Fail(c, http.StatusForbidden, httpapi.CodeClientForbidden,
			"该设备当前不可回放（已停用 / 未开回放能力 / 没有云存储或 SD 卡）")
		return
	}
	frames, cancel, err := h.pipe.SubscribePlayback(c.Request.Context(), id, start, pipeMeta(c))
	if err != nil {
		if errors.Is(err, livepipe.ErrNoBridge) {
			httpapi.Fail(c, http.StatusNotImplemented, httpapi.CodeFeatureUnimplemented,
				"该设备未配置桥接地址，回放不可用")
			return
		}
		slog.Warn("回放订阅失败", "device_id", id, "start", start, "err", err.Error())
		httpapi.Fail(c, http.StatusBadGateway, httpapi.CodeFeatureUnimplemented,
			"回放暂不可用（该时段可能没有录像），请换一个时间再试")
		return
	}
	defer cancel()

	c.Header("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	c.Writer.Flush()
	writeMJPEG(c, frames)
}

// pipeMeta 订阅方身份，用于写 live_bridge_sessions 台账。
func pipeMeta(c *gin.Context) livepipe.Meta {
	return livepipe.Meta{ClientID: c.GetUint64("clientDeviceID"), IP: c.ClientIP()}
}

// writeMJPEG 把 JPEG 帧按 multipart 写出去，客户端断开即返回。
func writeMJPEG(c *gin.Context, frames <-chan []byte) {
	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-frames:
			if !ok {
				return
			}
			part := fmt.Sprintf("--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame))
			if _, err := c.Writer.WriteString(part); err != nil {
				return
			}
			if _, err := c.Writer.Write(frame); err != nil {
				return
			}
			if _, err := c.Writer.WriteString("\r\n"); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}

// PTZRequest 云台请求：action 0..8（0 停、1 上、2 下、3 左、4 左上、5 左下、6 右、7 右上、8 右下）。
type PTZRequest struct {
	Action int `json:"action"`
	Speed  int `json:"speed"`
}

// PTZ 下发云台命令。
func (h *StreamHandler) PTZ(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		httpapi.BadRequest(c, "设备 id 不合法")
		return
	}
	var req PTZRequest
	if err := httpapi.BindJSON(c, &req); err != nil {
		httpapi.BadRequest(c, "参数不合法")
		return
	}
	if req.Action < 0 || req.Action > 8 {
		httpapi.BadRequest(c, "action 只支持 0..8")
		return
	}
	if req.Speed < 0 || req.Speed > 8 {
		httpapi.BadRequest(c, "speed 只支持 0..8")
		return
	}
	device, err := h.devices.Get(c.Request.Context(), c.GetUint64("clientDeviceID"), id)
	if err != nil {
		httpapi.FromError(c, httpapi.ScopeClient, err)
		return
	}
	if !device.CanPTZ() {
		httpapi.Fail(c, http.StatusForbidden, httpapi.CodeClientForbidden,
			"该设备当前不可操作云台（已停用 / 未开云台能力 / 设备侧云台关闭）")
		return
	}
	if err := h.pipe.PTZ(c.Request.Context(), id, req.Action, req.Speed); err != nil {
		if errors.Is(err, livepipe.ErrNoBridge) {
			httpapi.Fail(c, http.StatusNotImplemented, httpapi.CodeFeatureUnimplemented,
				"该设备未配置桥接地址，云台不可用")
			return
		}
		slog.Warn("云台命令失败", "device_id", id, "err", err.Error())
		httpapi.Fail(c, http.StatusBadGateway, httpapi.CodeFeatureUnimplemented,
			"云台命令发送失败，请稍后重试")
		return
	}
	httpapi.MarkAudited(c) // 写操作：由中间件记 api:POST 审计
	httpapi.OK(c, gin.H{"action": req.Action, "speed": req.Speed})
}
