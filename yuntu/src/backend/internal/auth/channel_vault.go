package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
)

const (
	ChannelKeyPool     = "key-pool"
	ChannelSystemToken = "system-token"
	channelRefPrefix   = "vault:v1:"
)

type credentialScope struct {
	Channel, Origin, Purpose string
}

type channelEnvelope struct {
	Scope credentialScope
	Value string
}

func channelScope(channelID, baseURL, purpose string) (credentialScope, error) {
	if channelID == "" || purpose != ChannelKeyPool && purpose != ChannelSystemToken {
		return credentialScope{}, errors.New("渠道凭据用途无效")
	}
	origin, err := network.HTTPOrigin(baseURL)
	return credentialScope{Channel: channelID, Origin: origin, Purpose: purpose}, err
}

func openChannelVault(cfg config.Config, create bool) (*os.Root, error) {
	dataDir := cfg.DataDir()
	if dataDir == "" {
		return nil, errors.New("未配置渠道凭据数据目录")
	}
	dir := filepath.Join(dataDir, "channel-secrets")
	if err := checkChannelVaultPath(cfg, dir); err != nil {
		return nil, err
	}
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, errors.New("无法创建渠道凭据目录")
		}
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		return nil, errors.New("渠道凭据目录缺失或权限错误，需要私有目录")
	}
	return os.OpenRoot(dir)
}

func syncVaultDirectory(dir string) error {
	// Windows denies directory FlushFileBuffers through an ordinary read handle.
	if runtime.GOOS == "windows" {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func validChannelRef(ref string) bool {
	id, ok := strings.CutPrefix(ref, channelRefPrefix)
	if !ok || len(id) != 64 || strings.ToLower(id) != id {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// StoreChannelCredential publishes an immutable encrypted file before callers commit its reference.
func StoreChannelCredential(cfg config.Config, channelID, baseURL, purpose, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	scope, err := channelScope(channelID, baseURL, purpose)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(channelEnvelope{Scope: scope, Value: plaintext})
	if err != nil {
		return "", err
	}
	sealed, err := EncryptCredential(cfg, string(raw))
	if err != nil {
		return "", err
	}
	root, err := openChannelVault(cfg, true)
	if err != nil {
		return "", err
	}
	defer root.Close()
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	name := hex.EncodeToString(random[:])
	temp := name + ".tmp"
	file, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer root.Remove(temp)
	if _, err = file.WriteString(sealed); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := root.Rename(temp, name); err != nil {
		return "", err
	}
	// Persist the file rename and the vault's entry in its parent before SQLite can refer to it.
	if err := syncVaultDirectory(root.Name()); err != nil {
		return "", err
	}
	if err := syncVaultDirectory(filepath.Dir(root.Name())); err != nil {
		return "", err
	}
	return channelRefPrefix + name, nil
}

// LoadChannelCredential accepts only opaque references bound to this channel, origin and purpose.
func LoadChannelCredential(cfg config.Config, channelID, baseURL, purpose, ref string) (string, error) {
	if ref == "" {
		return "", nil
	}
	if !validChannelRef(ref) {
		return "", errors.New("渠道凭据引用无效")
	}
	scope, err := channelScope(channelID, baseURL, purpose)
	if err != nil {
		return "", err
	}
	root, err := openChannelVault(cfg, false)
	if err != nil {
		return "", err
	}
	defer root.Close()
	name := strings.TrimPrefix(ref, channelRefPrefix)
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		return "", errors.New("渠道凭据文件缺失或权限错误，请核对凭据目录备份")
	}
	sealed, err := root.ReadFile(name)
	if err != nil || !strings.HasPrefix(string(sealed), "v2:") {
		return "", errors.New("无法读取渠道凭据文件")
	}
	raw, err := DecryptCredential(cfg, string(sealed))
	if err != nil {
		return "", errors.New("无法解密渠道凭据，请核对服务端加密密钥")
	}
	var envelope channelEnvelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil || envelope.Scope != scope || envelope.Value == "" {
		return "", errors.New("渠道凭据与渠道、地址或用途不匹配")
	}
	return envelope.Value, nil
}
