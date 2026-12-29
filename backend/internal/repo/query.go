package repo

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	"monitoring/backend/internal/domain"
)

// 排序白名单：键是外部可传的值，值是真实列名 + 方向；未知键回退默认排序（19 号 M3）。
var deviceOrderWhitelist = map[string]string{
	"created_at":    "created_at DESC, id DESC",
	"created_asc":   "created_at ASC, id ASC",
	"updated_at":    "updated_at DESC, id DESC",
	"alias":         "alias ASC, id ASC",
	"alias_desc":    "alias DESC, id DESC",
	"last_seen":     "last_seen_at DESC, id DESC",
	"last_seen_asc": "last_seen_at ASC, id ASC",
	"status":        "status DESC, id DESC",
	"id":            "id DESC",
}

const (
	deviceDefaultOrder = "created_at DESC, id DESC"
	deviceMaxLimit     = 200
	deviceDefaultLimit = 20
	deviceMaxOffset    = 100000
)

// likeEscaper 用 '!' 作为 LIKE 转义符：与 MySQL 的 sql_mode（NO_BACKSLASH_ESCAPES）无关。
var likeEscaper = strings.NewReplacer(`!`, `!!`, `%`, `!%`, `_`, `!_`)

// escapeLike 把用户输入里的 LIKE 通配符转义成字面量；配合 `LIKE ? ESCAPE '!'` 使用。
func escapeLike(kw string) string {
	return likeEscaper.Replace(kw)
}

func normalizeOrder(key string) string {
	if order, ok := deviceOrderWhitelist[key]; ok {
		return order
	}
	return deviceDefaultOrder
}

func normalizeLimit(limit int) int {
	switch {
	case limit <= 0:
		return deviceDefaultLimit
	case limit > deviceMaxLimit:
		return deviceMaxLimit
	default:
		return limit
	}
}

// normalizeOffset 归一化偏移：负数归零，超大值封顶，避免深分页拖库。
func normalizeOffset(offset int) int {
	switch {
	case offset < 0:
		return 0
	case offset > deviceMaxOffset:
		return deviceMaxOffset
	default:
		return offset
	}
}

// mapErr 把 GORM 错误归一成领域错误（21 号 M5）。
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrNotFound
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return domain.ErrConflict
	}
	return err
}
