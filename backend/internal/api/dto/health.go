package dto

// HealthResponse 客户端健康检查响应。
type HealthResponse struct {
	App string `json:"app"`
	DB  string `json:"db"`
}

// HealthzResponse 公共探测响应（/healthz，保持裸 JSON，不进业务信封）。
type HealthzResponse struct {
	OK      bool   `json:"ok"`
	DB      string `json:"db"`
	Version string `json:"version"`
}

// PingResponse 存活探测响应。
type PingResponse struct {
	Pong bool   `json:"pong"`
	Time string `json:"time"`
}
