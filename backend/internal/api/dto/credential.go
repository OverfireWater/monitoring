package dto

// CredentialResponse 设备取流凭据（25 日 4 号 M2）：只有本接口下发 uid 与设备口令，
// /devices 与 /devices/:id 的字段白名单保持不变。
type CredentialResponse struct {
	UID string `json:"uid"`
	Pwd string `json:"pwd"`
}
