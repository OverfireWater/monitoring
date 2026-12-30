package dto

// EnrollRequest 客户端上报设备信息（指纹为 SHA-256 十六进制，MAC 已掩码）。
type EnrollRequest struct {
	FPHash      string `json:"fpHash" binding:"required,len=64,hexadecimal"`
	InstallHash string `json:"installHash" binding:"omitempty,len=64,hexadecimal"`
	Model       string `json:"model" binding:"max=64"`
	OSVersion   string `json:"osVersion" binding:"max=32"`
	AppVersion  string `json:"appVersion" binding:"max=32"`
	MACMasked   string `json:"macMasked" binding:"max=32"`
}

// EnrollResponse 准入状态：pending / approved / disabled。
// 已放行时同响应直接带票据（14 号 M3 第 2 条：避免二次请求）。
type EnrollResponse struct {
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	ClientNo  string `json:"clientNo"`
	CreatedAt string `json:"createdAt,omitempty"`
	Token     string `json:"token,omitempty"`
	ExpiresIn int    `json:"expiresIn,omitempty"`
}

// RebindRequest 换绑申请（禁用/待审核页的 6 位一次性码）。
type RebindRequest struct {
	FPHash      string `json:"fpHash" binding:"required,len=64,hexadecimal"`
	InstallHash string `json:"installHash" binding:"omitempty,len=64,hexadecimal"`
	Code        string `json:"code" binding:"required,len=6,numeric"`
}

// TicketRequest 用指纹换短期票据。
type TicketRequest struct {
	FPHash      string `json:"fpHash" binding:"required,len=64,hexadecimal"`
	InstallHash string `json:"installHash" binding:"omitempty,len=64,hexadecimal"`
}

// TicketResponse 短期票据（15 分钟）。
type TicketResponse struct {
	Token     string `json:"token"`
	ExpiresIn int    `json:"expiresIn"`
}
