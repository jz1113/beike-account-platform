package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const legacyDefaultJWTSecret = "meituan-novel-admin-hmac-secret-2026"

// loadOptionalDotEnvFiles 按优先级静默加载本地非冲突扩展配置（例如万邦采集、模型绘图兜底配置），绝不在日志打印任何配置值。
func loadOptionalDotEnvFiles(paths ...string) {
	blockedKeys := map[string]struct{}{
		"PORT":                         {},
		"HOSTNAME":                     {},
		"NODE_ENV":                     {},
		"DB_PATH":                      {},
		"SERVER_ADDR":                  {},
		"STATIC_DIR":                   {},
		"DATABASE_URL":                 {},
		"LOCAL_ACCESS_TOKEN":           {},
		"ADMIN_ACCESS_TOKEN":           {},
		"BEIKE_ADMIN_USERNAME":         {},
		"BEIKE_ADMIN_PASSWORD_HASH":    {},
		"BEIKE_RELAY_SECRET":           {},
		"BEIKE_RELAY_PREVIOUS_SECRETS": {},
	}
	// 独立创作实例的环境不应接管融合主服务的数据库根目录、账号密钥或运行模式。
	hostKeys := map[string]struct{}{
		"BEIKE_DATA_DIR": {}, "NOVEL_JWT_SECRET": {}, "BEIKE_ENV": {}, "APP_ENV": {},
		"BEIKE_CONFIG_FILE": {}, "DB_MAX_OPEN_CONNS": {},
	}
	for _, p := range paths {
		parent := filepath.Base(filepath.Dir(p))
		creatorFile := parent == "creator" || parent == "yuntu"
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		loadedCount := 0
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
			key, rawVal, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			_, hostOnly := hostKeys[key]
			if _, blocked := blockedKeys[key]; blocked || (creatorFile && hostOnly) {
				continue
			}
			val := strings.TrimSpace(rawVal)
			if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
				val = val[1 : len(val)-1]
			}
			if val == "" || strings.TrimSpace(os.Getenv(key)) != "" {
				continue
			}
			if setErr := os.Setenv(key, val); setErr == nil {
				loadedCount++
			}
		}
		_ = f.Close()
		if loadedCount > 0 {
			log.Printf("已从 %s 载入 %d 项非冲突扩展环境配置", p, loadedCount)
		}
	}
}

func resolveJWTSecret(dbPath string) string {
	envMode := strings.ToLower(strings.TrimSpace(os.Getenv("BEIKE_ENV")))
	if envMode == "" {
		envMode = strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	}
	secret := strings.TrimSpace(os.Getenv("NOVEL_JWT_SECRET"))
	if envMode == "production" {
		if len(secret) < 32 || secret == legacyDefaultJWTSecret {
			log.Fatalf("生产环境启动拒绝：必须通过环境变量 NOVEL_JWT_SECRET 配置至少 32 字符的强随机密钥")
		}
		return secret
	}
	if secret != "" {
		return secret
	}
	secretFile := filepath.Join(filepath.Dir(dbPath), ".jwt_secret")
	key, err := readOrCreateJWTSecret(secretFile)
	if err != nil {
		log.Fatalf("读取或持久化本地 JWT 密钥失败: %v", err)
	}
	return key
}

func readOrCreateJWTSecret(name string) (string, error) {
	read := func() (string, error) {
		b, err := os.ReadFile(name)
		if err != nil {
			return "", err
		}
		key := strings.TrimSpace(string(b))
		if len(key) < 32 {
			return "", errors.New("本地 JWT 密钥文件无效")
		}
		return key, nil
	}
	if key, err := read(); err == nil || !os.IsNotExist(err) {
		return key, err
	}
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	key := hex.EncodeToString(buf)
	tmp, err := os.CreateTemp(dir, ".jwt-key-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err = fmt.Fprintln(tmp, key); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := os.Link(tmp.Name(), name); err != nil {
		if os.IsExist(err) {
			return read()
		}
		return "", err
	}
	return key, nil
}

func envDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func firstExistingDir(candidates ...string) string {
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			return c
		}
	}
	return ""
}
