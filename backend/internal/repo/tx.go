package repo

import (
	"context"

	"gorm.io/gorm"
)

type txKey struct{}

// conn 取当前 context 里的事务句柄；没有则用仓储自己的连接。
func conn(ctx context.Context, db *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return db.WithContext(ctx)
}

// TxManager 事务边界：service 用它包住一个业务用例，仓储通过 context 复用同一事务。
type TxManager struct{ db *gorm.DB }

// NewTxManager 构造事务管理器。
func NewTxManager(db *gorm.DB) *TxManager { return &TxManager{db: db} }

// Transaction 在一个事务里执行 fn；fn 返回错误即回滚（21 号 R6/M5）。
func (m *TxManager) Transaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, txKey{}, tx))
	})
}
