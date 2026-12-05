package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const platformObjectStorageConfigKey = "platform_object_storage"

// PlatformStorageConfig 保存管理台统一配置的对象存储参数（支持火山引擎 TOS / 阿里云 OSS / 七牛云 Kodo）。
type PlatformStorageConfig struct {
	Enabled         bool   `json:"enabled"`
	PersistResults  bool   `json:"persistResults"`
	Provider        string `json:"provider"`
	Region          string `json:"region"`
	Endpoint        string `json:"endpoint"`
	BucketName      string `json:"bucketName"`
	PublicDomain    string `json:"publicDomain"`
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
	ApiPrefix       string `json:"apiPrefix"`
	MaterialsPrefix string `json:"materialsPrefix"`
	JdPrefix        string `json:"jdPrefix"`
	JdAssetsPrefix  string `json:"jdAssetsPrefix"`
	Zone            string `json:"zone"`
	UpdatedBy       string `json:"updatedBy"`
	UpdatedAt       int64  `json:"updatedAt"`
}

// GetPlatformStorageConfig 读取保存在 biz_rule_configs 中的平台统一对象存储配置。
func (s *Store) GetPlatformStorageConfig() (PlatformStorageConfig, bool, error) {
	cfg := PlatformStorageConfig{
		Provider:        "tos",
		Region:          "cn-beijing",
		ApiPrefix:       "seedance/",
		MaterialsPrefix: "canvas-materials/",
		JdPrefix:        "产出图文内容/",
		JdAssetsPrefix:  "资产库/",
		Zone:            "z2",
	}
	if s == nil || s.db == nil {
		return cfg, false, nil
	}
	var rawJSON, updatedBy string
	var updatedAt int64
	err := s.db.QueryRow(
		`SELECT config_json, updated_by, updated_at FROM biz_rule_configs WHERE biz_line = ?`,
		platformObjectStorageConfigKey,
	).Scan(&rawJSON, &updatedBy, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return cfg, false, nil
		}
		return cfg, false, err
	}
	if strings.TrimSpace(rawJSON) != "" {
		if err := json.Unmarshal([]byte(rawJSON), &cfg); err != nil {
			return cfg, false, err
		}
	}
	if strings.TrimSpace(cfg.Provider) == "" {
		cfg.Provider = "tos"
	}
	if strings.TrimSpace(cfg.ApiPrefix) == "" {
		cfg.ApiPrefix = "seedance/"
	}
	if strings.TrimSpace(cfg.MaterialsPrefix) == "" {
		cfg.MaterialsPrefix = "canvas-materials/"
	}
	if strings.TrimSpace(cfg.JdPrefix) == "" {
		cfg.JdPrefix = "产出图文内容/"
	}
	if strings.TrimSpace(cfg.JdAssetsPrefix) == "" {
		cfg.JdAssetsPrefix = "资产库/"
	}
	if strings.TrimSpace(cfg.Zone) == "" {
		cfg.Zone = "z2"
	}
	cfg.UpdatedBy = updatedBy
	cfg.UpdatedAt = updatedAt
	return cfg, true, nil
}

// SavePlatformStorageConfig 持久化平台统一对象存储配置。
func (s *Store) SavePlatformStorageConfig(cfg PlatformStorageConfig) error {
	if s == nil || s.db == nil {
		return errors.New("数据库未初始化")
	}
	if strings.TrimSpace(cfg.Provider) == "" {
		cfg.Provider = "tos"
	}
	if strings.TrimSpace(cfg.ApiPrefix) == "" {
		cfg.ApiPrefix = "seedance/"
	}
	if strings.TrimSpace(cfg.MaterialsPrefix) == "" {
		cfg.MaterialsPrefix = "canvas-materials/"
	}
	if strings.TrimSpace(cfg.JdPrefix) == "" {
		cfg.JdPrefix = "产出图文内容/"
	}
	if strings.TrimSpace(cfg.JdAssetsPrefix) == "" {
		cfg.JdAssetsPrefix = "资产库/"
	}
	if strings.TrimSpace(cfg.Zone) == "" {
		cfg.Zone = "z2"
	}
	now := time.Now().UnixMilli()
	cfg.UpdatedAt = now
	rawBytes, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		INSERT INTO biz_rule_configs (biz_line, config_json, updated_by, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(biz_line) DO UPDATE SET
			config_json = excluded.config_json,
			updated_by = excluded.updated_by,
			updated_at = excluded.updated_at`,
		platformObjectStorageConfigKey, string(rawBytes), cfg.UpdatedBy, now,
	)
	return err
}
