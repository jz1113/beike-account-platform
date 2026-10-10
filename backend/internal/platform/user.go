package platform

// 角色常量。数据库 users_role_check 仅允许这三种角色。
const (
	RoleSuperAdmin = "SUPER_ADMIN"
	RoleOrgAdmin   = "ORG_ADMIN"
	RoleOperator   = "OPERATOR"
)

// User 是当前登录用户（含所属机构）。
type User struct {
	ID                 int64  `json:"id"`
	OrgID              int64  `json:"org_id"`
	GroupID            *int64 `json:"group_id"`
	Username           string `json:"username"`
	Nickname           string `json:"nickname"`
	RealName           string `json:"real_name"`
	Alipay             string `json:"alipay"`
	Role               string `json:"role"`
	CanImport          bool   `json:"can_import"`
	Active             bool   `json:"active"`
	MustChangePassword bool   `json:"must_change_password"`
	OrgName            string `json:"org_name"`
	OrgKind            string `json:"org_kind"`
	CSRF               string `json:"csrf,omitempty"`
}

// Global 表示贝壳端高级管理员，可跨机构访问。
func (u User) Global() bool { return u.Role == RoleSuperAdmin }

// Manage 表示可管理用户的角色。
func (u User) Manage() bool { return u.Role == RoleSuperAdmin || u.Role == RoleOrgAdmin }

// RequireSuper 仅高级管理员（贝壳端）可通过。
func RequireSuper(u User) error {
	if u.Role != RoleSuperAdmin {
		return ErrForbidden
	}
	return nil
}
