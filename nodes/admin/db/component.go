package db

import (
	cherryFacade "github.com/cherry-game/cherry/facade"
	cherryLogger "github.com/cherry-game/cherry/logger"

	"github.com/Necolas1024/math-mentor/nodes/admin/auth"
)

// Component admin 节点 DB 组件：直连 MongoDB cherry_server02
// 与 logic/db.Component / center/db.Component 范式完全同构
// 只负责 Admin 自身集合（admin_account、admin_audit_log、knowledge_doc/chunk、dialogue_msg_flag）
// 只读查询 logic 侧集合（user_dialogue_msg、user_mistake_book）— 同库直连，不复用 logic/db 包
type Component struct {
	cherryFacade.Component
}

func (c *Component) Name() string {
	// 与 logic 的 "db_game_component"、center 的 "db_center_component" 隔离
	return "db_admin_component"
}

// Init 组件初始化：读取 Settings → 连接 MongoDB → 初始化黑名单
func (c *Component) Init() {
	uri := "mongodb://127.0.0.1:27017"
	database := mongoDatabaseName // const = "cherry_server02"
	if c.App() != nil {
		if settings := c.App().Settings(); settings != nil {
			uri = settings.GetString("mongo_uri", uri)
			database = settings.GetString("mongo_database", database)
		}
	}

	// 初始化 auth 包黑名单（进程内 goburrow/cache）
	auth.InitAdminTokenBlacklist()

	// 连接 MongoDB（容错：admin 节点允许无 DB 启动，handler 里再报错）
	if err := connectMongoDB(uri, database); err != nil {
		cherryLogger.Warnf("[AdminDB] MongoDB connect fail: %v (continue without DB)", err)
	}
}

func (c *Component) OnAfterInit() {
	// TODO: 注册 admin 专属集合索引（admin_account.accountName 唯一、dialogue_msg_flag.msgId 唯一等）
	// 首次写入时创建即可，或此处显式建索引（MVP 可暂不做，MongoDB 首次 insert 自动建集合）
}

func (c *Component) OnStop() {
	disconnectMongoDB()
}

func New() *Component {
	return &Component{}
}
