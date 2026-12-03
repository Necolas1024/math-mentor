package admin

import (
	"os"

	adminAuth "github.com/Necolas1024/math-mentor/nodes/admin/auth"
	"github.com/Necolas1024/math-mentor/nodes/admin/controller"
	adminDb "github.com/Necolas1024/math-mentor/nodes/admin/db"

	"github.com/cherry-game/cherry"
	cherryGin "github.com/cherry-game/components/gin"
	"github.com/gin-gonic/gin"
)

// Run admin 节点启动入口
// 与所有节点同范式：profileFilePath 是 cherry profile 配置路径，nodeID 是当前节点在 cluster 里的 ID
func Run(profileFilePath, nodeID string) {
	// ========== 1. cherry 引擎初始化 ==========
	app := cherry.Configure(profileFilePath, nodeID, false, cherry.Cluster)

	// ========== 2. admin 专属密钥（必须在所有组件启动前注入 auth 包）==========
	// admin_app_key 只来自环境变量（fail-closed），禁止硬编码/写 JSON
	adminAppKey := os.Getenv("ADMIN_APP_KEY")
	if adminAppKey == "" {
		panic("[Admin] ADMIN_APP_KEY 环境变量未设置，admin 节点拒绝启动（fail-closed）")
	}
	adminAuth.InitAppKey(adminAppKey)

	// ========== 3. 注册 DB 组件（直连 MongoDB）==========
	// 💡 admin 节点和 web 不同——web 是 HTTP 网关不碰 DB，admin 是后台节点需要直连 MongoDB
	//    但和 center/logic 同——都要 Register(db.New())
	app.Register(adminDb.New())

	// ========== 4. 注册 HTTP 组件 ==========
	httpComponent := buildHttpComponent()
	app.Register(httpComponent)

	// ========== 5. 启动 ==========
	app.Startup()
}

// buildHttpComponent 构建 cherryGin HTTP 组件
// admin 节点端口由 profileFilePath 配置文件里的 node 段指定，不在代码里硬编码
func buildHttpComponent() *cherryGin.Component {
	gin.SetMode(gin.DebugMode)

	httpServer := cherryGin.NewHttp("admin_http", "")
	httpServer.Use(cherryGin.Cors())
	httpServer.Use(cherryGin.RecoveryWithZap(true))

	// 注册 admin controller（路由组 /admin/* + AdminAuthMiddleware + RequirePermission）
	httpServer.Register(new(controller.AdminController))

	return httpServer
}
