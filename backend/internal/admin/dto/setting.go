package dto

// SettingItem 单个设置项。
type SettingItem struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// SettingListResponse 设置列表。
type SettingListResponse struct {
	Items []SettingItem `json:"items"`
}

// SettingUpdateRequest 更新设置（只写传入的键）。
type SettingUpdateRequest struct {
	Values map[string]string `json:"values" binding:"required,min=1"`
}
