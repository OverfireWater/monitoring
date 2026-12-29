// livecheck 是实时管线的冒烟工具：连桥接、转码、存一帧 JPEG。
//
//	LIVE_BRIDGE=127.0.0.1:18082 go run ./cmd/livecheck -out /tmp/frame.jpg
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"monitoring/backend/internal/livepipe"
)

func main() {
	addr := flag.String("bridge", os.Getenv("LIVE_BRIDGE"), "桥接地址 host:port")
	out := flag.String("out", "/tmp/livecheck.jpg", "首帧输出路径")
	deviceID := flag.Uint64("device", 1, "设备 id（只用于日志）")
	wait := flag.Duration("wait", 15*time.Second, "等首帧的最长时间")
	flag.Parse()

	if *addr == "" {
		fmt.Fprintln(os.Stderr, "缺少 -bridge 或 LIVE_BRIDGE")
		os.Exit(2)
	}
	mgr := livepipe.NewManager(livepipe.Config{Height: "360", FPS: 12}, func(uint64) (string, bool) {
		return *addr, true
	}, nil)
	defer mgr.Close()

	frames, cancel, err := mgr.Subscribe(context.Background(), *deviceID, livepipe.Meta{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "订阅失败:", err)
		os.Exit(1)
	}
	defer cancel()

	start := time.Now()
	deadline := time.After(*wait)
	count := 0
	for {
		select {
		case f, ok := <-frames:
			if !ok {
				fmt.Fprintln(os.Stderr, "流已关闭")
				os.Exit(1)
			}
			count++
			if count == 1 {
				if err := os.WriteFile(*out, f, 0o600); err != nil {
					fmt.Fprintln(os.Stderr, "写首帧失败:", err)
					os.Exit(1)
				}
				fmt.Printf("首帧 %d 字节 → %s（耗时 %.2fs）\n", len(f), *out, time.Since(start).Seconds())
			}
			if count >= 30 {
				fmt.Printf("共收到 %d 帧\n", count)
				return
			}
		case <-deadline:
			fmt.Fprintf(os.Stderr, "等超时，已收 %d 帧\n", count)
			os.Exit(1)
		}
	}
}
