// device-add 新增设备（管理端暂无新增设备接口/页面时的录入工具，25 日 4 号 M2 追加）。
// 推荐用法（口令不进 shell 历史与进程列表）：
//
//	echo '<设备口令>' | go run ./cmd/device-add -uid '<设备 DID>' -alias '门口'
//
// -pass 参数仅用于本地联调；DID 与口令都不打印。
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"strings"

	"monitoring/backend/internal/config"
	"monitoring/backend/internal/crypto"
	"monitoring/backend/internal/domain"
	"monitoring/backend/internal/repo"
)

// maxPwdLen 设备登录载荷 64 字节，设备口令不能超过它。
const maxPwdLen = 64

// addOptions 命令行参数（解析后）。
type addOptions struct {
	uid, alias, brand, serial, devType, connectMode string
	capabilities, channelCount                      uint64
	ptzEnabled, liveBridge                          bool
}

func main() {
	o, pass := parseFlags()
	device, err := buildDevice(o)
	if err != nil {
		log.Fatalf("参数不合法: %v", err)
	}
	pwd, err := readPassword(pass)
	if err != nil {
		log.Fatalf("读取口令失败: %v", err)
	}
	if len(pwd) > maxPwdLen {
		log.Fatalf("设备口令长度不能超过 %d 字节", maxPwdLen)
	}
	dr, key := openStore()
	ctx := context.Background()
	id, err := dr.Create(ctx, device)
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			log.Fatal("设备已存在（brand+uid 唯一索引冲突），未新增")
		}
		log.Fatalf("新增设备失败: %v", err)
	}
	if pwd != "" {
		if err := saveCredential(ctx, dr, key, id, pwd); err != nil {
			log.Fatalf("设备 %d 已创建，但写入取流凭据失败: %v（可用 cmd/device-pwd 重试）", id, err)
		}
	}
	printNextSteps(id, pwd != "")
}

func parseFlags() (addOptions, string) {
	o := addOptions{}
	flag.StringVar(&o.uid, "uid", "", "设备 DID（必填）")
	flag.StringVar(&o.alias, "alias", "", "设备别名")
	flag.StringVar(&o.brand, "brand", "cloudbirds", "品牌")
	flag.StringVar(&o.serial, "serial", "", "序列号")
	flag.StringVar(&o.devType, "dev-type", "29", "设备类型")
	flag.StringVar(&o.connectMode, "connect-mode", "1", "接入方式")
	flag.Uint64Var(&o.capabilities, "capabilities", 255, "能力位图")
	flag.Uint64Var(&o.channelCount, "channel-count", 1, "通道数")
	flag.BoolVar(&o.ptzEnabled, "ptz-enabled", true, "云台开关")
	flag.BoolVar(&o.liveBridge, "live-bridge-enabled", true, "桥接实时开关")
	pass := flag.String("pass", "", "设备口令（留空则从 stdin 读取一行；建议用 stdin）")
	flag.Parse()
	return o, *pass
}

// buildDevice 参数校验并转成领域模型（新增设备默认启用）。
func buildDevice(o addOptions) (domain.Device, error) {
	uid := strings.TrimSpace(o.uid)
	if uid == "" {
		return domain.Device{}, errors.New("-uid 必填")
	}
	if o.channelCount < 1 || o.channelCount > math.MaxUint8 {
		return domain.Device{}, fmt.Errorf("-channel-count 必须在 1..%d 之间", math.MaxUint8)
	}
	if o.capabilities > math.MaxUint32 {
		return domain.Device{}, fmt.Errorf("-capabilities 不能超过 %d", uint64(math.MaxUint32))
	}
	return domain.Device{
		Brand: o.brand, UID: uid, Serial: o.serial, Alias: o.alias,
		DevType: o.devType, ConnectMode: o.connectMode,
		Capabilities: uint32(o.capabilities), ChannelCount: uint8(o.channelCount),
		PTZEnabled: o.ptzEnabled, LiveBridge: o.liveBridge,
		Status: domain.DeviceStatusEnabled,
	}, nil
}

// readPassword 取 -pass；为空时从 stdin 读一行并去掉首尾空白（空行表示本次不写口令）。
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

// printNextSteps 输出设备 id 与放行/授权提示（不含 DID 与口令）。
func printNextSteps(id uint64, hasPwd bool) {
	fmt.Printf("已新增设备 id=%d（口令未打印）\n", id)
	fmt.Println("后续步骤：")
	fmt.Println("  1. 管理端放行客户端（POST /admin/v1/clients/:id/approve 或管理页面）")
	fmt.Println("  2. 已放行的客户端需「解绑 → 重新放行」才会获得该设备授权")
	if !hasPwd {
		fmt.Printf("  3. 尚未配置取流凭据：用 cmd/device-pwd -id %d 从 stdin 写入设备口令\n", id)
	}
}
