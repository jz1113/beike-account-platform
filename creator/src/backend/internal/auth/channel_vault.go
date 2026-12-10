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
	"sync"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
)

const (
	ChannelKeyPool                = "key-pool"
	ChannelSystemToken            = "system-token"
	channelRefPrefix              = "vault:v1:"
	DefaultChannelVaultPruneGrace = 5 * time.Minute
)

var channelVaultMu sync.Mutex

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
	channelVaultMu.Lock()
	defer channelVaultMu.Unlock()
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

func isHexDigest64(name string) bool {
	if len(name) != 64 || strings.ToLower(name) != name {
		return false
	}
	_, err := hex.DecodeString(name)
	return err == nil
}

func wipeAndRemoveVaultFile(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode().IsRegular() && info.Size() > 0 {
		if f, err := root.OpenFile(name, os.O_WRONLY, 0o600); err == nil {
			zeros := make([]byte, min(int(info.Size()), 64*1024))
			for remaining := info.Size(); remaining > 0; {
				chunk := zeros
				if int64(len(chunk)) > remaining {
					chunk = zeros[:remaining]
				}
				n, wErr := f.Write(chunk)
				remaining -= int64(n)
				if wErr != nil || n == 0 {
					break
				}
			}
			_ = f.Sync()
			_ = f.Close()
		}
	}
	if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// DeleteChannelCredential 覆写并物理删除指定 vault:v1:<hash> 凭据文件，确保换钥或删渠道后旧密钥不再残留。
func DeleteChannelCredential(cfg config.Config, ref string) error {
	if strings.TrimSpace(ref) == "" || !validChannelRef(ref) {
		return nil
	}
	channelVaultMu.Lock()
	defer channelVaultMu.Unlock()
	root, err := openChannelVault(cfg, false)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "缺失") {
			return nil
		}
		return err
	}
	defer root.Close()
	name := strings.TrimPrefix(ref, channelRefPrefix)
	if err := wipeAndRemoveVaultFile(root, name); err != nil {
		return err
	}
	return syncVaultDirectory(root.Name())
}

// PruneChannelCredentials 扫描 channel-secrets 目录并物理擦除所有未被 activeRefs 引用且超过安全宽限期的历史凭据文件。
func PruneChannelCredentials(cfg config.Config, activeRefs map[string]struct{}) (int, error) {
	return PruneChannelCredentialsWithMinAge(cfg, activeRefs, DefaultChannelVaultPruneGrace)
}

// PruneChannelCredentialsWithMinAge 扫描并擦除未被 activeRefs 引用且 mtime 距今不小于 minAge 的历史凭据文件。
func PruneChannelCredentialsWithMinAge(cfg config.Config, activeRefs map[string]struct{}, minAge time.Duration) (int, error) {
	dataDir := cfg.DataDir()
	if dataDir == "" {
		return 0, nil
	}
	channelVaultMu.Lock()
	defer channelVaultMu.Unlock()
	dir := filepath.Join(dataDir, "channel-secrets")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	root, err := openChannelVault(cfg, false)
	if err != nil {
		return 0, err
	}
	defer root.Close()

	now := time.Now()
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".tmp") || !isHexDigest64(name) {
			continue
		}
		ref := channelRefPrefix + name
		if _, ok := activeRefs[ref]; ok {
			continue
		}
		if minAge > 0 {
			info, statErr := root.Lstat(name)
			if statErr != nil {
				continue
			}
			if now.Sub(info.ModTime()) < minAge {
				continue
			}
		}
		if err := wipeAndRemoveVaultFile(root, name); err == nil {
			removed++
		}
	}
	if removed > 0 {
		_ = syncVaultDirectory(root.Name())
	}
	return removed, nil
}
