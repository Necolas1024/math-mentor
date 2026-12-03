package controller

import (
	"github.com/Necolas1024/math-mentor/internal/code"
	"github.com/Necolas1024/math-mentor/internal/config"
	adminAuth "github.com/Necolas1024/math-mentor/nodes/admin/auth"
	cherryGin "github.com/cherry-game/components/gin"
)

// AdminController 后台管理控制器
// 所有路由组 /admin/*
// 除 login 外全部经过 AdminAuthMiddleware + RequirePermission 校验
type AdminController struct {
	cherryGin.BaseController
}

// Init 路由注册入口
// 分两组：public（仅 login）+ protected（其他 17 个，带中间件）
func (p *AdminController) Init() {
	// ========== /admin 路由组 ==========
	group := p.Group("/admin")

	// 1. 匿名路由（唯一不需要 AuthMiddleware 的接口）
	group.POST("/login", p.Login)

	// 2. 挂鉴权中间件（之后 group 下注册的所有路由自动经过）
	group.Use(adminAuth.AdminAuthMiddleware())

	// ========== 7.1 鉴权类（剩余 3 个） ==========
	group.POST("/logout", p.Logout)
	group.GET("/me", p.Me)
	group.POST("/refresh", p.Refresh)

	// ========== 7.2 知识库类 ==========
	group.POST("/kb/upload", p.KbUpload)       // Content+
	group.GET("/kb/list", p.KbList)            // Data+
	group.GET("/kb/doc/:docId", p.KbDocDetail) // Data+
	// group.DELETE("/kb/doc/:docId", p.KbDocDelete)  // Content+
	group.POST("/kb/reindex/:docId", p.KbReindex) // Content+

	// ========== 7.3 日志排查类 ==========
	group.GET("/log/dialogue", p.DialogueLogList)          // Data+
	group.GET("/log/dialogue/:msgId", p.DialogueLogDetail) // Data+
	group.POST("/log/dialogue/flag", p.DialogueLogFlag)    // Data+

	// ========== 7.4 学情统计类 ==========
	group.GET("/stats/mistake-tags", p.MistakeTagStats)     // Data+
	group.GET("/stats/weak-knowledge", p.WeakKnowledgeTopN) // Data+
	group.GET("/stats/overview", p.PlatformOverview)        // Data+

	// ========== 7.5 账号管理类 ==========
	group.POST("/account/create", p.AccountCreate)   // Super
	group.POST("/account/role", p.AccountRoleChange) // Super
	group.POST("/account/disable", p.AccountDisable) // Super
}

// ========== 请求/响应 struct ==========
// 集中放在此处便于维护（与文档第七章 18 个接口的请求体字段表一一对应）

// --- 7.1 鉴权类 ---
type LoginReq struct {
	AccountName string `json:"accountName" binding:"required,max=64"`
	Password    string `json:"password"    binding:"required,min=8,max=128"`
}
type LoginResp struct {
	AdminToken  string `json:"adminToken"`
	Role        int32  `json:"role"`
	AccountName string `json:"accountName"`
	ExpireIn    int32  `json:"expireIn"` // 秒
}
type MeResp struct {
	AdminId     uint64 `json:"adminId"`
	AccountName string `json:"accountName"`
	Role        int32  `json:"role"`
	CreatedAt   int64  `json:"createdAt"`
	Disabled    bool   `json:"disabled"`
}

// RefreshResp 与 LoginResp 同结构

// --- 7.2 知识库类 ---
// KbUpload 用 multipart，不走 binding
// KbList 用 query params
type KbListQuery struct {
	Status  string `form:"status"`
	Subject int32  `form:"subject"`
	Offset  int32  `form:"offset"`
	Limit   int32  `form:"limit"`
}

// --- 7.3 日志排查类 ---
type DialogueLogQuery struct {
	Uid          string `form:"uid"`
	StartTime    int64  `form:"startTime"`
	EndTime      int64  `form:"endTime"`
	QuestionType int32  `form:"questionType"`
	MsgStatus    int32  `form:"msgStatus"`
	Offset       int32  `form:"offset"`
	Limit        int32  `form:"limit"`
}
type DialogueLogFlagReq struct {
	MsgId    string `json:"msgId"    binding:"required"`
	FlagType string `json:"flagType" binding:"required,oneof=HALLUCINATION AI_ERROR"`
	Note     string `json:"note"     binding:"max=500"`
}

// --- 7.4 学情统计类 ---
type WeakKnowledgeQuery struct {
	TopN    int32 `form:"topN"`
	Subject int32 `form:"subject"`
}

// --- 7.5 账号管理类 ---
type AccountCreateReq struct {
	AccountName string `json:"accountName" binding:"required,max=64"`
	Password    string `json:"password"    binding:"required,min=8,max=128"`
	Role        int32  `json:"role"        binding:"required,oneof=1 2"` // 禁止创建 Super
}
type AccountRoleChangeReq struct {
	AdminId uint64 `json:"adminId" binding:"required,gt=0"`
	Role    int32  `json:"role"    binding:"required,oneof=1 2 3"`
}
type AccountDisableReq struct {
	AdminId  uint64 `json:"adminId"  binding:"required,gt=0"`
	Disabled bool   `json:"disabled"`
}

// ========== Handler 实现 ==========
// 每个 handler 先做 RequirePermission 角色校验，再调对应 DAO/业务逻辑
// 返回统一用 code.RenderResult(c, int32(config.ErrorCodeXxx), data)

// ---- 7.1 鉴权类 ----

// POST /admin/login
func (p *AdminController) Login(c *cherryGin.Context) {
	var req LoginReq
	if err := c.ShouldBindJSON(&req); err != nil {
		code.RenderResult(c, int32(config.ErrorCodeAdminBadRequest))
		return
	}
	// TODO: 调 admin_account_dao 校验账号/密码/锁定状态，签发 AdminToken
	// dao.GetByAccountName → bcrypt 校验 → 检查 LockUntil → 重置 FailedLoginCnt →  NewAdminToken
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位，编译过即可
}

// POST /admin/logout
func (p *AdminController) Logout(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	// TODO: 从 c.Get("adminID") 和 c.Get("adminTokenTimestamp") 取出，调 AddToBlacklist
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// GET /admin/me
func (p *AdminController) Me(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	// TODO: 从 c.Get("adminID") 查 admin_account，返回 MeResp
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// POST /admin/refresh
func (p *AdminController) Refresh(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	// TODO: 旧 Token 加黑名单 → 签发新 Token（同 LoginResp）
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// ---- 7.2 知识库类 ----

// POST /admin/kb/upload
func (p *AdminController) KbUpload(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleContent) {
		return
	}
	// TODO: multipart 取 file + subject → 白名单校验 → 大小校验 → 写 knowledge_doc → 异步管线
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// GET /admin/kb/list
func (p *AdminController) KbList(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	var q KbListQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		code.RenderResult(c, int32(config.ErrorCodeAdminBadRequest))
		return
	}
	// TODO: 调 knowledge_doc_dao.List(q)
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// GET /admin/kb/doc/:docId
func (p *AdminController) KbDocDetail(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	// TODO: 调 knowledge_doc_dao.GetByID(c.Param("docId"))
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// DELETE /admin/kb/doc/:docId
func (p *AdminController) KbDocDelete(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleContent) {
		return
	}
	// TODO: 级联清理 doc + chunk + Qdrant 点 + 本地文件
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// POST /admin/kb/reindex/:docId
func (p *AdminController) KbReindex(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleContent) {
		return
	}
	// TODO: 幂等触发管线重跑
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// ---- 7.3 日志排查类 ----

// GET /admin/log/dialogue
func (p *AdminController) DialogueLogList(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	var q DialogueLogQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		code.RenderResult(c, int32(config.ErrorCodeAdminBadRequest))
		return
	}
	// TODO: 调 dialogue_log_dao.List(q) —— 只读 user_dialogue_msg 同库直连
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// GET /admin/log/dialogue/:msgId
func (p *AdminController) DialogueLogDetail(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	// TODO: 调 dialogue_log_dao.GetByMsgID + 左联 dialogue_msg_flag
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// POST /admin/log/dialogue/flag
func (p *AdminController) DialogueLogFlag(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	var req DialogueLogFlagReq
	if err := c.ShouldBindJSON(&req); err != nil {
		code.RenderResult(c, int32(config.ErrorCodeAdminBadRequest))
		return
	}
	// TODO: 写 dialogue_msg_flag 集合（MVP 单标记，唯一索引冲突返回 62012）
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// ---- 7.4 学情统计类 ----

// GET /admin/stats/mistake-tags
func (p *AdminController) MistakeTagStats(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	// TODO: 聚合 user_mistake_book 的 mistakeTags 展开计数
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// GET /admin/stats/weak-knowledge
func (p *AdminController) WeakKnowledgeTopN(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	var q WeakKnowledgeQuery
	c.ShouldBindQuery(&q) // TopN=0 时用 GlobalConstAdminStatTopN
	// TODO: 聚合 knowledgeTags → TopN
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// GET /admin/stats/overview
func (p *AdminController) PlatformOverview(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleData) {
		return
	}
	// TODO: 聚合 dialogue 数 / mistake 数 / kb doc 数 / chunk 数 / flag 数
	// ⚠️ userCount MVP 返回 0（user_bind 是 center SQL 表，admin 不直连）
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// ---- 7.5 账号管理类 ----

// POST /admin/account/create
func (p *AdminController) AccountCreate(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleSuper) {
		return
	}
	var req AccountCreateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		code.RenderResult(c, int32(config.ErrorCodeAdminBadRequest))
		return
	}
	// TODO: accountName 唯一校验 → bcrypt(password) → 写 admin_account
	// ⚠️ role 校验已由 binding oneof=1 2 覆盖（禁止创建 Super）
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// POST /admin/account/role
func (p *AdminController) AccountRoleChange(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleSuper) {
		return
	}
	var req AccountRoleChangeReq
	if err := c.ShouldBindJSON(&req); err != nil {
		code.RenderResult(c, int32(config.ErrorCodeAdminBadRequest))
		return
	}
	// TODO: adminId == 当前 aid → 返回 62015 SelfOperationForbidden
	//       降权后旧 Token 立即 AddToBlacklist
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}

// POST /admin/account/disable
func (p *AdminController) AccountDisable(c *cherryGin.Context) {
	if !adminAuth.RequirePermission(c, adminAuth.AdminRoleSuper) {
		return
	}
	var req AccountDisableReq
	if err := c.ShouldBindJSON(&req); err != nil {
		code.RenderResult(c, int32(config.ErrorCodeAdminBadRequest))
		return
	}
	// TODO: adminId == 当前 aid → 返回 62015
	//       disabled=true 时旧 Token 立即 AddToBlacklist
	code.RenderResult(c, int32(config.ErrorCodeAdminKbUploadFail)) // 临时占位
}
