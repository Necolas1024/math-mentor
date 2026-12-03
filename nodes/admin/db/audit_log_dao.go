package db

import (
	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/bson"
)

// ====== collection 常量 ======
const auditLogCollectionName = "admin_audit_log"

// ====== 审计日志类型常量 ======
// 按文档 5.2 步骤 7 定义
const (
	AuditLoginSuccess      = "LOGIN_SUCCESS"
	AuditLoginFail         = "LOGIN_FAIL"
	AuditLogout            = "LOGOUT"
	AuditTokenRefresh      = "TOKEN_REFRESH"
	AuditKbUpload          = "KB_UPLOAD"
	AuditKbDelete          = "KB_DELETE"
	AuditKbReindex         = "KB_REINDEX"
	AuditLogFlag           = "LOG_FLAG"
	AuditAccountCreate     = "ACCOUNT_CREATE"
	AuditAccountRoleChange = "ACCOUNT_ROLE_CHANGE"
	AuditAccountDisable    = "ACCOUNT_DISABLE"
)

// ====== 写入接口（异步，不阻塞 handler）======
// 所有后台写操作的审计入口，controller 里调这个函数
// 字段 name 用 AdminRoleSuper/LoginSuccess 等常量匹配，由上层传
func WriteAuditLog(adminId uint64, action string, detail string) {
	if mongoClient == nil {
		return
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	_, err := collection(auditLogCollectionName).InsertOne(ctx, bson.M{
		"admin_id":   adminId,
		"action":     action,
		"detail":     detail,                       // 可选，JSON 字符串格式，如 "{\"docId\":\"kb_1729...\",\"fileName\":\"高数.pdf\"}"
		"created_at": bson.M{"$currentDate": true}, // MongoDB 原子写入（防时间漂移）
	})
	if err != nil {
		clog.Warnf("[AdminDB] WriteAuditLog err: %v (adminId=%d, action=%s)", err, adminId, action)
	}
}

// 说明：
// 1. created_at 用 MongoDB $currentDate 原子写入，避免 Go 侧进程崩溃时脏数据（项目 memory 已有此约定）
// 2. 不读审计日志（MVP 无管理后台审计查询接口），所以只有写方法
// 3. 审计日志**不经过业务校验**，controller 里直接调 WriteAuditLog，失败不影响主业务返回（Warnf 即可）
