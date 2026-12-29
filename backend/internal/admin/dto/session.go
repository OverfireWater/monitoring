package dto

// LoginRequest 管理端登录。
type LoginRequest struct {
	Username string `json:"username" binding:"required,min=1,max=64"`
	Password string `json:"password" binding:"required,min=8,max=128"`
}

// LoginResponse 登录成功响应（令牌只通过 Cookie 下发，响应体只回 CSRF 与主体信息）。
type LoginResponse struct {
	AdminID     uint64 `json:"adminId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	CSRFToken   string `json:"csrfToken"`
	ExpiresAt   string `json:"expiresAt"`
}

// MeResponse 当前管理员。
type MeResponse struct {
	AdminID     uint64 `json:"adminId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}
