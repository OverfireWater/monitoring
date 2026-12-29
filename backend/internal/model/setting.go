package model

import "time"

// Setting 对应 settings 表。
type Setting struct {
	Key       string    `gorm:"column:skey;primaryKey"`
	Value     string    `gorm:"column:svalue"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
	UpdatedBy *uint64   `gorm:"column:updated_by"`
}

// TableName 固定表名。
func (Setting) TableName() string { return "settings" }
