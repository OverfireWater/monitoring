package httpapi_test

import (
	"io"
	"log/slog"

	"github.com/gin-gonic/gin"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}

// dummy 测试用空 handler。
func dummy(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) }
