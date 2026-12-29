// device-pwd 写入设备的取流凭据（25 日 4 号 M2，一次性执行）。
// 推荐用法（口令不进 shell 历史与进程列表）：
//
//	echo '<设备口令>' | go run ./cmd/device-pwd -id 123
//
// -pass 参数仅用于本地联调，口令会出现在进程列表，生产不要使用。
// 只写 AES-GCM 密文到 devices.pwd_enc，不打印口令。
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"monitoring/backend/internal/config"
	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/repo"
)

// maxPwdLen 设备登录载荷 64 字节，设备口令不能超过它。
const maxPwdLen = 64

func main() {
	id := flag.Uint64("id", 0, "设备 id（必填）")
	pass := flag.String("pass", "", "设备口令（留空则从 stdin 读取一行；建议用 stdin）")
	flag.Parse()

	if *id == 0 {
		log.Fatal("-id 必填")
	}
	pwd, err := readPassword(*pass)
	if err != nil {
		log.Fatalf("读取口令失败: %v", err)
	}
	if len(pwd) < 1 || len(pwd) > maxPwdLen {
		log.Fatalf("设备口令长度必须在 1..%d 字节之间", maxPwdLen)
	}
	dr, key := openStore()
	ctx := context.Background()
	if _, err := dr.Get(ctx, *id); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			log.Fatalf("设备不存在: id=%d", *id)
		}
		log.Fatalf("读取设备失败: %v", err)
	}
	if err := saveCredential(ctx, dr, key, *id, pwd); err != nil {
		log.Fatalf("写入失败: %v", err)
	}
	fmt.Printf("已写入设备 %d 的取流凭据（口令未打印）\n", *id)
}

// readPassword 取 -pass；为空时从 stdin 读一行并去掉首尾空白。
func readPassword(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// openStore 读配置 → 校验 APP_ENC_KEY → 连库，任一失败直接退出（不静默降级）。
func openStore() (*repo.DeviceRepo, []byte) {
	cfg := config.Load()
	if cfg.DBDSN == "" {
		log.Fatal("DB_DSN 未配置（检查 backend/.env）")
	}
	key, err := crypto.ParseKey(cfg.EncKey)
	if err != nil {
		log.Fatalf("APP_ENC_KEY 配置非法: %v", err)
	}
	db, err := repo.Open(cfg.DBDSN, "prod", nil)
	if err != nil {
		log.Fatalf("连接数据库失败: %v", err)
	}
	return repo.NewDeviceRepo(db), key
}

// saveCredential 加密口令并只更新 devices.pwd_enc。
func saveCredential(ctx context.Context, dr *repo.DeviceRepo, key []byte, id uint64, pwd string) error {
	enc, err := crypto.EncryptGCM(key, pwd)
	if err != nil {
		return err
	}
	return dr.SetPwdEnc(ctx, id, enc)
}
