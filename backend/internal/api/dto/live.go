package dto

// LiveStartRequest 开始实时取流。
type LiveStartRequest struct {
	DeviceID  uint64 `json:"deviceId" binding:"required,min=1"`
	Transport string `json:"transport" binding:"omitempty,oneof=webrtc ws-mse snapshot"`
}

// LiveSessionItem 实时会话展示字段。
type LiveSessionItem struct {
	ID         uint64 `json:"id"`
	DeviceID   uint64 `json:"deviceId"`
	Transport  string `json:"transport"`
	StartedAt  string `json:"startedAt"`
	EndedAt    string `json:"endedAt,omitempty"`
	EndReason  string `json:"endReason,omitempty"`
	BytesOut   uint64 `json:"bytesOut"`
	Degraded   bool   `json:"degraded"`
	DegradeWhy string `json:"degradeReason,omitempty"`
}
