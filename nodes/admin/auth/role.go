package auth

// ====== AdminRole 枚举 ======
// int32 常量（后台走 JSON REST，不强制走 pb）
// 与文档第七章 7.0 角色常量表完全一致
const (
	AdminRoleNone    int32 = 0
	AdminRoleData    int32 = 1 // 数据查看员：仅日志/统计只读 + 标记
	AdminRoleContent int32 = 2 // 内容管理员：知识库上传/删除/重跑 + Data 全部
	AdminRoleSuper   int32 = 3 // 超级管理员：账号/角色管理 + 全部权限
)

// ====== 权限矩阵 ======
// 路由所需最低角色（role >= minRole）
// RequirePermission 方法在 middleware.go 里实现
//
// 路由 → 最低角色映射（内联在 RequirePermission 调用处，不在此文件重复）：
//   POST /admin/login            → 无（鉴权前）
//   POST /admin/logout           → AdminRoleData+（任意已登录）
//   GET  /admin/me               → AdminRoleData+
//   POST /admin/refresh          → AdminRoleData+
//   POST /admin/kb/upload        → AdminRoleContent+
//   GET  /admin/kb/list          → AdminRoleData+
//   GET  /admin/kb/doc/{id}      → AdminRoleData+
//   DELETE /admin/kb/doc/{id}    → AdminRoleContent+
//   POST /admin/kb/reindex/{id}  → AdminRoleContent+
//   GET  /admin/log/dialogue     → AdminRoleData+
//   GET  /admin/log/dialogue/{id} → AdminRoleData+
//   POST /admin/log/dialogue/flag → AdminRoleData+
//   GET  /admin/stats/mistake-tags → AdminRoleData+
//   GET  /admin/stats/weak-knowledge → AdminRoleData+
//   GET  /admin/stats/overview   → AdminRoleData+
//   POST /admin/account/create   → AdminRoleSuper
//   POST /admin/account/role     → AdminRoleSuper
//   POST /admin/account/disable  → AdminRoleSuper

// IsRoleAtLeast 角色下限比较（role >= minRole）
func IsRoleAtLeast(role, minRole int32) bool {
	return role >= minRole
}

// RoleName 角色常量 → 可读名（日志/审计用）
func RoleName(role int32) string {
	switch role {
	case AdminRoleData:
		return "Data"
	case AdminRoleContent:
		return "Content"
	case AdminRoleSuper:
		return "Super"
	default:
		return "Unknown"
	}
}
