package server

import (
	"context"
	"errors"
	"log"

	"github.com/google/uuid"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
)

var _ yuntuembed.EnterpriseAuthenticator = (*YuntuBridge)(nil)

// RegisterCUser 创建宿主公众创作者，并同步云图账本后签发同源会话。
func (b *YuntuBridge) RegisterCUser(ctx context.Context, email, nickname, password string) (*yuntuembed.EnterpriseIdentity, string, error) {
	if b == nil || b.server == nil || b.runtime == nil {
		return nil, "", errors.New("注册服务尚未就绪")
	}
	if !b.runtime.AllowsPublicRegistration(ctx) {
		return nil, "", errors.New("公众自助注册未开放")
	}
	username := email
	if len(username) > 64 {
		username = "creator_" + uuid.NewString()
	}
	u, err := b.server.store.CreateUser(model.User{
		Username: username, Email: email, Nickname: nickname, Role: "c_user",
		Status: 1, HasExplicitYuntu: true, YuntuEnabled: true,
	}, password)
	if err != nil {
		if existing, findErr := b.server.store.GetUserByEmail(email); findErr == nil && existing != nil {
			return nil, "", errors.New("该邮箱已注册，请直接登录")
		}
		log.Printf("创建公众创作者账号失败：%v", err)
		return nil, "", errors.New("创建公众创作者账号失败")
	}
	if err := b.SyncUserQuota(ctx, u); err != nil {
		log.Printf("同步公众创作者账本失败：用户=%d，错误=%v", u.ID, err)
		return nil, "", errors.New("账号已创建，请稍后直接登录以完成云图账本同步")
	}
	token, err := auth.SignTokenWithVer(b.server.jwtSecret, u.ID, u.Username, u.Role, u.BizLine, u.TokenVersion)
	if err != nil {
		return nil, "", errors.New("签发注册会话失败，请直接登录")
	}
	return b.toEnterpriseIdentity(u), token, nil
}
