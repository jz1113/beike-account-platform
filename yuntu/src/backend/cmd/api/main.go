package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"beike.local/cloud/src/backend/internal/app"
	"beike.local/cloud/src/backend/internal/assets"
	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/relay"
)

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "hash-password" {
		hashPassword(os.Args[2:])
		return
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("[API] 配置无效，已阻止启动: %v", err)
	}
	logging.Configure(os.Stderr, cfg.Environment("BEIKE_LOG_LEVEL"))
	if err := runCommand(cfg, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func hashPassword(args []string) {
	var password string
	if len(args) > 0 {
		password = args[0]
	} else {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		password = strings.TrimRight(line, "\r\n")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		log.Fatalf("生成管理员密码哈希失败: %v", err)
	}
	fmt.Printf("BEIKE_ADMIN_PASSWORD_HASH=%q\n", hash)
}

func runCommand(cfg config.Config, args []string) error {
	if len(args) == 1 && args[0] == "image-retention-preview" {
		files, records, err := assets.ExpireImages(context.Background(), cfg, time.Now(), true)
		if err != nil {
			return err
		}
		log.Printf("过期图片预览：文件 %d，记录 %d", files, records)
		return nil
	}
	if len(args) > 0 && args[0] == "migrate" {
		path := cfg.DatabasePath
		if len(args) > 1 {
			path = args[1]
		}
		return app.Migrate(context.Background(), cfg, path)
	}
	if len(args) > 0 && args[0] == "unlock-user" {
		return unlockUserCommand(cfg, args[1:])
	}
	if len(args) > 0 && args[0] == "reset-user-password" {
		return resetUserPasswordCommand(cfg, args[1:])
	}
	if len(args) > 0 && args[0] == "export-relay-bundle" {
		return exportRelayBundleCommand(cfg, args[1:])
	}
	if len(args) > 0 && args[0] == "import-relay-bundle" {
		return importRelayBundleCommand(cfg, args[1:])
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return app.Run(ctx, cfg)
}

func unlockUserCommand(cfg config.Config, args []string) error {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return fmt.Errorf("用法: unlock-user <email|--all>")
	}
	target := strings.TrimSpace(args[0])
	if target == "--all" {
		cleared, err := auth.UnlockAllUsers(context.Background(), cfg)
		if err != nil {
			return err
		}
		fmt.Printf("已解除全部账号的登录限制（清理记录 %d 条）\n", cleared)
		return nil
	}
	cleared, err := auth.UnlockUserByEmail(context.Background(), cfg, target)
	if err != nil {
		return err
	}
	fmt.Printf("已解除 %s 的登录限制（清理记录 %d 条）\n", target, cleared)
	return nil
}

func resetUserPasswordCommand(cfg config.Config, args []string) error {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		return fmt.Errorf("用法: reset-user-password <email> [newPassword]")
	}
	email := strings.TrimSpace(args[0])
	var password string
	if len(args) >= 2 {
		password = args[1]
	} else {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		password = strings.TrimRight(line, "\r\n")
	}
	if err := auth.ResetUserPasswordByEmail(context.Background(), cfg, email, password); err != nil {
		return err
	}
	fmt.Printf("已重置 %s 的登录密码并解除登录限制\n", email)
	return nil
}

func exportRelayBundleCommand(cfg config.Config, args []string) error {
	target := "-"
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		target = strings.TrimSpace(args[0])
	}
	bundle, err := relay.ExportRelayBundle(context.Background(), cfg)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(bundle)
	if err != nil {
		return err
	}
	if target == "-" {
		_, err = os.Stdout.Write(append(payload, '\n'))
		return err
	}
	if err := os.WriteFile(target, append(payload, '\n'), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "已导出算力配置快照至 %s\n", target)
	return nil
}

func importRelayBundleCommand(cfg config.Config, args []string) error {
	source := "-"
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		source = strings.TrimSpace(args[0])
	}
	var reader io.Reader = os.Stdin
	if source != "-" {
		f, err := os.Open(source)
		if err != nil {
			return err
		}
		defer f.Close()
		reader = f
	}
	const maxBundleBytes = 16 << 20
	raw, err := io.ReadAll(io.LimitReader(reader, maxBundleBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxBundleBytes {
		return fmt.Errorf("配置快照超过 16 MiB 上限")
	}
	var bundle relay.RelayBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return fmt.Errorf("解析算力配置快照失败: %w", err)
	}
	summary, err := relay.ImportRelayBundle(context.Background(), cfg, bundle)
	if err != nil {
		return err
	}
	fmt.Printf(
		"已同步算力目录配置：渠道 %d 个，模型映射 %d 条，广场定价 %d 条，当前前台可用云图模型 %d 个\n",
		summary.Channels, summary.Bindings, summary.ModelPrices, summary.ActiveCatalogModels,
	)
	return nil
}
