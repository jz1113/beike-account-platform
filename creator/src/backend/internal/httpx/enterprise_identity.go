package httpx

import (
	"context"
	"strings"
)

type enterpriseIdentityKey struct{}

type enterpriseIdentity struct {
	accountType string
	admin       bool
}

// WithEnterpriseIdentity 将宿主认证后的账号类型与超管身份传递给下游。
func WithEnterpriseIdentity(ctx context.Context, accountType, role string) context.Context {
	accountType = strings.ToLower(strings.TrimSpace(accountType))
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "c_user" || accountType == "" {
		accountType = role
	}
	return context.WithValue(ctx, enterpriseIdentityKey{}, enterpriseIdentity{accountType: accountType, admin: role == "admin"})
}

func EnterpriseAccountType(ctx context.Context) string {
	identity, _ := ctx.Value(enterpriseIdentityKey{}).(enterpriseIdentity)
	return identity.accountType
}

func EnterpriseAdmin(ctx context.Context) (admin, authenticated bool) {
	identity, ok := ctx.Value(enterpriseIdentityKey{}).(enterpriseIdentity)
	return identity.admin, ok
}
