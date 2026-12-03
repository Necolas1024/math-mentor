package auth

import (
	"fmt"
	"time"

	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/goburrow/cache"
)

// ====== Token 黑名单（进程内 goburrow/cache）======
// 💡 MVP 单实例：黑名单存 admin 节点进程内 cache
//    多实例部署时需换 Redis/共享存储（见文档 8.6 部署约束）
// key 格式："aid:timestamp" — 和 AdminToken 字段对齐，方便拦截时直接拼接匹配
// value 固定 true（仅做存在性判断），TTL = GlobalConstAdminTokenBlacklistExpireMin 分钟

var tokenBlacklist cache.Cache

// InitAdminTokenBlacklist 初始化黑名单 cache
// 调用时机：admin/db/component.go 的 Init() 里显式调用
func InitAdminTokenBlacklist() {
	expireMin := time.Duration(config.GlobalConstAdminTokenBlacklistExpireMin) * time.Minute
	tokenBlacklist = cache.New(
		cache.WithMaximumSize(-1),             // 不限制条目数
		cache.WithExpireAfterWrite(expireMin), // 写入后 TTL 自动过期（黑名单用 WithExpireAfterWrite 不是 AfterAccess）
	)
}

func blacklistKey(aid uint64, timestamp int64) string {
	return fmt.Sprintf("%d:%d", aid, timestamp)
}

// AddToBlacklist 将 Token 加入黑名单
// 使用场景：登出、刷新（旧 Token 立即失效）、角色变更/禁用（现有 Token 强制失效）、风控
func AddToBlacklist(aid uint64, timestamp int64) {
	if tokenBlacklist == nil {
		// 未初始化时保护（防止 Init 漏调）
		return
	}
	tokenBlacklist.Put(blacklistKey(aid, timestamp), true)
}

// IsTokenBlacklisted 判断 Token 是否命中黑名单
// 中间件鉴权时调用
func IsTokenBlacklisted(aid uint64, timestamp int64) bool {
	if tokenBlacklist == nil {
		return false // 未初始化视为无黑名单（开发期容错）
	}
	_, ok := tokenBlacklist.GetIfPresent(blacklistKey(aid, timestamp))
	return ok
}
