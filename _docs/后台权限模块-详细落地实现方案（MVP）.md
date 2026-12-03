# 后台权限模块-详细落地实现方案（MVP）

**适配节点**：`nodes/admin`（新增 HTTP 管理后台节点，与 `nodes/web` 同级，独立端口 / 独立鉴权体系，强隔离普通用户与管理员流量）

**技术栈**：Golang、gin（HTTP，复用 `github.com/cherry-game/components/gin`）、MongoDB、Qdrant（向量库，MVP 经 REST API 接入）、Go 原生内存缓存 goburrow/cache（管理员 Token 黑名单 / 登录锁）

**模块定位**：内部管理后台的唯一入口与权限中枢。负责管理员账号登录、权限校验、管理员 Token 全生命周期管理；在此之上收敛三类后台业务能力——知识库管理（高中数学讲义/真题文档上传、切片、入库 Qdrant 向量库）、日志排查（按用户/时间/问题类型筛选对话日志，定位 AI 回答错误/幻觉）、学情统计（全局错题标签分布、高频薄弱知识点统计）。所有后台操作强制管理员身份与 RBAC 角色校验，普通用户 Token 与后台接口完全隔离，杜绝非法访问与越权操作。

# 一、模块核心职责

后台权限模块是管理后台的「门禁 + 业务底座」：

1. **鉴权中枢**：管理员账号登录、密码校验、管理员 Token 签发/校验/续期/吊销，全量后台接口统一经鉴权中间件拦截。
2. **权限隔离**：基于 RBAC（角色：超级管理员 / 内容管理员 / 数据查看员）做路由级 + 资源级权限控制，普通用户（玩家）Token 与后台 Token 双体系隔离，互不通用。
3. **知识库管理**：管理员上传高中数学讲义/真题文档 → 服务端解析 → 按策略切片 → 调用向量化服务 → 批量写入 Qdrant 向量库，支撑 AI 检索增强（RAG）。
4. **日志排查**：管理员按用户 UID、时间区间、问题类型、消息状态筛选 `user_dialogue_msg` 对话日志，定位 AI 回答失败（DMS_FAILED）与人工/自动标记的幻觉问题。
5. **学情统计**：对 `user_mistake_book` 做全局聚合，输出全局错题标签分布、高频薄弱知识点 TopN，支撑运营决策。
6. **审计兜底**：所有管理员写操作（登录、上传、删除、标记、统计导出）落 `admin_audit_log`，可追溯、可反查越权。

**核心约束**：所有后台接口默认拒绝匿名访问；管理员 Token 与玩家 Token 采用**两套独立签名密钥与结构体**，玩家 Token 一律无法访问后台接口；任何后台写操作必须记录审计日志；知识库删除/覆盖、管理员账号/角色变更等高危操作仅限更高角色。

# 二、核心功能清单

- 管理员账号登录（账号名 + 密码），签发管理员 Token；登录失败计数与锁定
- 管理员 Token 校验（中间件）、续期、吊销（黑名单）
- 当前管理员信息查询（/admin/me）
- RBAC 角色模型与路由级权限中间件（超级管理员 / 内容管理员 / 数据查看员）
- 知识库文档上传（PDF/Word/TXT/MD，类型白名单 + 大小限制），异步解析→切片→向量化→入库 Qdrant
- 知识库文档列表查询（分页 + 状态/学科筛选）、文档详情、文档删除（级联清理 Qdrant 向量点）、失败重跑（reindex，幂等）
- 对话日志筛选查询（uid / 时间区间 / 问题类型 / 消息状态），单条日志详情
- 对话日志 AI 错误/幻觉标记（写入独立标记集合，不侵入 logic 节点对话表结构）
- 学情统计：全局错题标签分布、高频薄弱知识点 TopN、平台概览（用户数/对话数/错题数/文档数）
- 后台接口防非法访问（统一鉴权中间件、参数强校验、防 NoSQL 注入）、防越权操作（RBAC、资源归属校验、高危操作角色下限）
- 管理员操作审计日志落库

# 三、工程化目录（nodes/admin 节点 + internal/admin 业务包）

> 设计原则：**后台权限模块不属于玩家 ECS 模块，不实现 `IPlayerModule`，不注册进 `playerModules` 切片**（与错题/学情/对话模块本质不同——后台是全局、跨用户的运营能力）。落地为独立 HTTP 节点 `nodes/admin`，与 `nodes/web` 同构（gin + JSON REST），最大程度复用既有 web 节点的工程范式与中间件写法。
>
> 备选落点说明：中心节点 `nodes/center/module/ops` 当前仅为占位 `ping`，团队若希望减少节点数，也可把后台业务逻辑放进 `ops` 并通过 `nodes/web` 的 `/admin` 路由组转发 RPC。但 MVP **推荐独立 `nodes/admin` 节点**——独立端口/证书/鉴权即可实现与普通用户流量的最强隔离，且知识库摄取涉及大文件与向量库写，独立节点避免拖累玩家网关与对战中心。

```
math-mentor/
├── nodes/
│   ├── web/                         // 已有：玩家 HTTP 网关（登录/SDK），不改动
│   ├── logic/                       // 已有：玩家 ECS 业务模块（mistakebook/dialogue/studyprofile...）
│   ├── center/                      // 已有：全局模块（account/ops/rank）
│   └── admin/                       // 【新增】管理后台 HTTP 节点（与 web 同级）
│       ├── admin.go                 // Run(profileFilePath, nodeID)：装配 gin + data + 中间件 + controller
│       ├── controller/
│       │   └── admin_controller.go  // gin 路由组 /admin/* + AdminAuthMiddleware + RequirePermission
│       └── db/
│           ├── db.go                // mongoClient 初始化（连接 logic/center 同一 MongoDB 数据库 cherry_server02，复用项目 mongo 配置）
│           ├── admin_account_dao.go // 管理员账号 CRUD + 登录失败计数/锁定 + ensureIndexes
│           ├── knowledge_dao.go     // knowledge_doc / knowledge_chunk 读写 + ensureIndexes
│           ├── dialogue_log_dao.go  // 只读：user_dialogue_msg 筛选查询（与 logic 节点同集合名，独立 DAO 防跨节点耦合）
│           ├── mistake_stat_dao.go  // 只读：user_mistake_book 全局聚合
│           └── audit_log_dao.go     // admin_audit_log 写 + 查询
└── internal/
    ├── admin/
    │   │   ├── auth/                    // 【新增】管理员鉴权：Token 签发/校验/黑名单、RBAC 角色、中间件
│   │   │   ├── token.go             // AdminToken 结构体 + Sign/Decode/Validate + appKey 包级变量（独立 admin 密钥）
│   │   │   ├── blacklist.go         // goburrow/cache 封装：Token 黑名单（登出/吊销写入，鉴权时命中拒绝）
│   │   │   ├── role.go              // AdminRole 枚举（超级/内容/数据）+ 权限矩阵
│   │   │   └── middleware.go        // cherryGin 中间件：AdminAuthMiddleware + RequirePermission
│   │                                // 💡 黑名单合入 auth 包而非独立 blacklist 包，减少包数量；Token 黑名单与 appKey 同属鉴权基础设施，放在一起更合理
    │   ├── knowledge/               // 【新增】知识库管线：解析→切片→向量化→Qdrant
    │   │   ├── pipeline.go          // 上传后异步管线编排（parser→slicer→embedder→qdrant）
    │   │   ├── parser.go            // 文档解析（pdf/docx/txt/md → 纯文本）
    │   │   ├── slicer.go            // 文本切片（定长 + 段落边界 + overlap）
    │   │   └── config.go            // 切片参数（来自 GlobalConst 1305/1306）
    │   └── logquery/                // 【新增】日志排查业务（筛选条件组装 + 标记）
    └── vector/                      // 【新增】向量基础设施（MVP 新增基建）
        ├── qdrant/                  // Qdrant REST 客户端（建集合/upsert/search/delete，net/http 实现，无重依赖）
        └── embed/                   // Embedder 接口 + HTTP 向量化服务 Provider + 本地 Mock（开发/测试）
```

**import path 统一前缀**：`github.com/Necolas1024/math-mentor/...`（与 go.mod 一致）

**节点装配约束**：后台节点作为独立类型加入集群，需同步改动三处（节点 Run 入口、CLI 命令、集群配置），并复用 logic/center 同一 MongoDB 数据库 `cherry_server02`。详细落地步骤见 **3.1 节点装配与启动**。

**包职责拆分**

- **internal/admin/auth**：纯鉴权与权限层，不依赖 db（token 校验无 DB IO；账号校验由 controller 调 `admin_account_dao`）。产出 `AdminToken`、角色枚举、gin 中间件，供 `admin_controller` 复用。管理员 Token 与玩家 `internal/token.Token` **完全独立**（不同结构体、不同签名密钥、不同有效期配置），确保双体系隔离。

- **internal/admin/knowledge**：知识库摄取管线，纯业务编排，向下调用 `db/knowledge_dao` 与 `internal/vector`。切片为纯函数（无 IO），向量化与 Qdrant 写为外部 IO。

- **internal/vector/qdrant**：Qdrant REST 封装。`pointId` 采用 `hash(docID + chunkSeq)` 保证幂等 upsert，重跑（reindex）不会重复建点。

- **internal/vector/embed**：`Embedder` 接口 `Embed(texts []string) ([][]float32, error)`；MVP Provider 调用内部向量化 HTTP 服务（配置 `EmbeddingServiceBaseURL`，建议部署中文数学 embedding 模型如 bge-m3）；提供 `MockEmbedder` 供本地开发/单测（固定维度向量），使管线在无真实模型时也可跑通。

- **nodes/admin/db/dialogue_log_dao.go / mistake_stat_dao.go**：对 `user_dialogue_msg` / `user_mistake_book` 仅做**只读**查询与聚合。刻意不复用 `nodes/logic/db`（避免 admin 节点反向依赖 logic 节点），通过相同集合名直连同一 MongoDB 数据库（库名 `cherry_server02`，与 logic/center 一致）实现，保持节点隔离。

- **nodes/admin/db/audit_log_dao.go**：所有后台写操作落审计；`admin_audit_log` 由本 DAO 独占写。

## 3.1 节点装配与启动（落地步骤）

后台节点作为 cherry 集群的一个**独立节点类型**，需在三处同步改动才能跑起来（参考 `center` / `web` 节点范式）：

**① 节点入口 `nodes/admin/admin.go`**
提供与 `center.Run` / `web.Run` 同签名的方法。admin 节点**架构上更像 center 而非 web**——它直连 MongoDB（只读查询 `user_dialogue_msg` / `user_mistake_book`，写 5 个新增集合），所以除 gin/httpServer 外还必须注册 db component：
```go
package admin

import (
    "os"

    adminDb "github.com/Necolas1024/math-mentor/nodes/admin/db"
    "github.com/Necolas1024/math-mentor/nodes/admin/controller"
    "github.com/Necolas1024/math-mentor/internal/admin/auth"
    "github.com/cherry-game/cherry"
    cherryCron "github.com/cherry-game/components/cron"
    cherryGin "github.com/cherry-game/components/gin"
    "github.com/gin-gonic/gin"
)

func Run(profileFilePath, nodeID string) {
    // 与 center/web/logic 完全一致的 cherry 启动范式
    app := cherry.Configure(profileFilePath, nodeID, false, cherry.Cluster)

    app.Register(cherryCron.New())
    // admin_db.New() 注册 admin 节点专属 MongoDB 组件
    // （Component.Name() 返回 "db_admin_component"，与 logic 的 "db_game_component"、center 的 "db_center_component" 隔离）
    app.Register(adminDb.New())

    // 初始化 Gin HTTP Server（复用 web 节点的 cherryGin 组件）
    adminAppKey := os.Getenv("ADMIN_APP_KEY") // 环境变量注入 admin 专属密钥
    if adminAppKey == "" {
        panic("ADMIN_APP_KEY env is required")
    }
    auth.InitAppKey(adminAppKey) // 将密钥注入 internal/admin/auth 包级变量

    gin.SetMode(gin.DebugMode)
    httpServer := cherryGin.NewHttp("admin_http_server", app.Address())
    httpServer.Use(cherryGin.Cors())
    httpServer.Use(cherryGin.RecoveryWithZap(true))
    httpServer.Register(new(controller.AdminController))
    app.Register(httpServer)

    // ensureIndexes + bootstrap（见 5.6）在 adminDb.Component.OnAfterInit 里触发
    app.Startup()
}
```
> 注意：`cherry.Configure(profileFilePath, nodeID, false, cherry.Cluster)` 是全项目统一入口，**不存在** `cherry.NewApp` 或 `cherry.DevelopMode`——严禁凭空造 cherry API。admin_db.Component 的 db 连接参数由它自己的 `Init()` 从 `App().Settings()` 读取（见下一个 P0 修正），并硬编码目标库名 `cherry_server02`（与 logic/center 一致）。

**② CLI 命令入口 `nodes/main.go`**
新增 import 与命令（与 `centerCommand()` / `webCommand()` 同构）：
```go
import "github.com/Necolas1024/math-mentor/nodes/admin"
// 在 Commands 切片追加：
adminCommand(),
// 新增函数：
func adminCommand() *cli.Command {
    return &cli.Command{
        Name:      "admin",
        Usage:     "run admin node",
        UsageText: "node admin --path=../../config/Json/config.json --node=gc-admin-1",
        Flags:     getFlag(),
        Action: func(c *cli.Context) error {
            path, node := getParameters(c)
            admin.Run(path, node)
            return nil
        },
    }
}
```

**③ 集群配置 `config/Json/config.json`**
在 `node` 对象下新增 `admin` 节点（与 `web` / `center` 并列），并在 `logger` 下新增 `admin_log`：
```json
"node": {
  "admin": [
    {
      "node_id": "gc-admin-1",
      "address": "127.0.0.1:8082",
      "__settings__": {
        "mongo_uri": "mongodb://127.0.0.1:27017",
        "mongo_database": "cherry_server02",
        "qdrant_address": "http://127.0.0.1:6333",
        "embedding_service_base_url": "http://127.0.0.1:8000"
      },
      "enable": true
    }
  ]
}
```
> **关于 db_id_list**：cherry 框架**当前不消费** `db_id_list` 这个键（搜索全项目无匹配）。`logic/db/component.go` 和 `center/db/component.go` 都是直接从 `App().Settings().GetString("mongo_uri", uri)` 读连接参数，admin 节点**必须严格复用同一范式**。因此 admin 的 `__settings__` 里直接填 `mongo_uri` 和 `mongo_database`，硬编码目标库名 `cherry_server02`（与 logic/center 完全一致）。
>
> admin_db.Component 的 `Init()` 写法与 logic/center 完全同构：
> ```go
> // nodes/admin/db/component.go
> func (c *Component) Init() {
>     uri := "mongodb://127.0.0.1:27017"
>     database := adminDatabaseName // const = "cherry_server02"
>     if c.App() != nil {
>         if settings := c.App().Settings(); settings != nil {
>             uri = settings.GetString("mongo_uri", uri)
>             database = settings.GetString("mongo_database", database)
>         }
>     }
>     InitAdminTokenBlacklist() // goburrow/cache Token 黑名单初始化
>     if err := connectMongoDB(uri, database); err != nil {
>         clog.Warnf("[AdminDB] MongoDB connect fail: %v (continue without DB)", err)
>     }
> }
> func (c *Component) Name() string { return "db_admin_component" }
> ```
> 💡 `InitAdminTokenBlacklist` 命名与其职责（Token 黑名单）对齐；`connectMongoDB` 加错误处理（clog.Warnf），对齐 logic/center 的容错风格
> 组件名刻意与 logic 的 `db_game_component`、center 的 `db_center_component` 隔离，避免同进程多节点组件名冲突。ensureIndexes 在 `OnAfterInit()` 里注册。

> `admin_app_key` 由 admin.go 的 `Run()` 直接从环境变量 `os.Getenv("ADMIN_APP_KEY")` 读取，然后注入 `internal/admin/auth` 包级变量 `auth.InitAppKey(key)`（见 admin.go 伪代码）。**不走 Settings 读取**（Settings 适合数值/结构化配置，密钥应只来自环境变量/密钥管理服务，禁止硬编码或写入 JSON）。多实例部署时各实例须配置同一 appKey，否则互验失败。

**启动命令**
```bash
go run nodes/main.go admin --path=../../config/Json/config.json --node=gc-admin-1
```
> 集群 discovery 为 nats，master 节点会自动发现并纳入 `gc-admin-1`；首次启动会执行 5.6 的 bootstrap 生成首个超级管理员。

# 四、数据模型设计（MongoDB 集合 + Go 结构体）

## 4.1 MongoDB 集合清单

| 集合名                | 用途                                   | 读写方                  |
| --------------------- | -------------------------------------- | ----------------------- |
| `admin_account`       | 管理员账号（账号名/密码哈希/角色/状态） | admin 节点独占          |
| `knowledge_doc`       | 知识库文档元数据（状态机）             | admin 节点独占          |
| `knowledge_chunk`     | 切片元数据（文本+归属，向量在 Qdrant） | admin 节点独占          |
| `admin_audit_log`     | 管理员操作审计                         | admin 节点独占          |
| `dialogue_msg_flag`   | 对话消息 AI 错误/幻觉标记（独立集合）  | admin 节点独占          |
| `user_dialogue_msg`   | 对话日志（只读查询，logic 节点写入）   | logic 写 / admin 只读   |
| `user_mistake_book`   | 错题主表（只读聚合，logic 节点写入）   | logic 写 / admin 只读   |

> 关键解耦：`dialogue_msg_flag` 独立建表，而非在 `user_dialogue_msg` 上加字段，避免后台标记侵入 logic 节点的对话表结构、规避跨节点 schema 耦合与发布联动。

### 4.1.1 admin_account（管理员账号）

完整索引：

```
1. 唯一索引：{accountName:1}              【登录按账号名定位】
2. 普通索引：{status:1}                  【启用/禁用筛选】
3. 普通索引：{role:1}                    【按角色统计/筛选】
```

核心字段：

| 字段            | 类型    | 说明                                                                       |
| --------------- | ------- | -------------------------------------------------------------------------- |
| AdminID         | uint64  | 管理员唯一ID，guid 生成                                                    |
| AccountName     | string  | 登录账号名，唯一                                                           |
| PasswordHash    | string  | 密码 bcrypt 哈希（**禁止明文存储**）                                        |
| Role            | int32   | 角色枚举：ADMIN_SUPER / ADMIN_CONTENT / ADMIN_DATA                         |
| Status          | int32   | 状态：ENABLED / DISABLED                                                   |
| FailedLoginCnt  | int32   | 连续登录失败计数（达上限锁定）                                             |
| LockUntil       | int64   | 锁定截止毫秒时间戳，0 表示未锁定                                           |
| LastLoginTime   | int64   | 上次登录时间                                                               |
| CreateTime      | int64   | 创建时间（Go 侧 `time.Now().UnixMilli()`，后台管理数据无并发时序要求）     |

### 4.1.2 knowledge_doc（知识库文档元数据，状态机）

完整索引：

```
1. 唯一索引：{docId:1}
2. 复合索引：{status:1, createTime:-1}    【按状态+时间筛选列表】
3. 普通索引：{subject:1}                  【按学科筛选】
```

核心字段：

| 字段         | 类型   | 说明                                                                    |
| ------------ | ------ | ----------------------------------------------------------------------- |
| DocID        | string | 文档唯一ID（业务生成）                                                  |
| FileName     | string | 原始文件名（存储时用随机名，此处保留原名展示）                          |
| Subject      | int32  | 学科枚举（**优先复用 `pb` 包现有枚举**，与对话模块 Subject 字段保持一致；若 pb 暂无合适枚举则暂以 `const AdminSubjectMath int32 = 1` 占位，后续 pb 补全后迁移，避免 admin 自造枚举与主业务漂移） |
| Status       | int32  | 状态机：UPLOADED→PARSING→SLICING→EMBEDDING→INDEXED / FAILED            |
| ChunkCount   | int32  | 切片总数（入库成功后回填）                                              |
| FileSize     | int64  | 文件字节数                                                              |
| UploadAdminID| uint64 | 上传者管理员ID（审计/归属）                                             |
| ParseError   | string | 失败原因（FAILED 时填充）                                               |
| CreateTime   | int64  | 创建时间                                                                |
| UpdateTime   | int64  | 更新时间                                                                |

### 4.1.3 knowledge_chunk（切片元数据）

完整索引：

```
1. 唯一索引：{docId:1, seq:1}            【同文档内切片序号唯一】
2. 普通索引：{docId:1}                   【按文档级联删除切片】
```

核心字段：`ChunkID string`、`DocID string`、`Seq int32`、`Content string`、`Subject int32`、`Section string`（章节/页码，便于溯源）、`CreateTime int64`。向量本体存于 Qdrant（pointId = `hash(docId+seq)`），本表仅存文本与元数据，供管理与回显。

### 4.1.4 admin_audit_log（审计日志）

完整索引：

```
1. 复合索引：{adminId:1, createTime:-1}  【按管理员追溯操作】
2. 复合索引：{action:1, createTime:-1}   【按操作类型审计】
```

核心字段：`LogID string`、`AdminID uint64`、`AdminName string`、`Action string`（如 admin_login/kb_upload/kb_delete/log_flag/stat_export）、`Target string`（docId/msgId/uid）、`Detail string`、`Result int32`、`ClientIP string`、`CreateTime int64`。

### 4.1.5 dialogue_msg_flag（对话标记，独立集合）

完整索引：

```
1. 唯一索引：{msgId:1}                   【单条消息一个标记（MVP 单类型标记）】
2. 普通索引：{flagType:1, createTime:-1} 【按标记类型（幻觉/错误）筛选排查】
```
> MVP 约束：单条消息仅允许标记**一种**类型（HALLUCINATION **或** AI_ERROR）。若运营发现同一消息既有幻觉又有 AI 回答错误，取更严重的 HALLUCINATION。重复标记同一 msgId 时 DAO 返回 `ErrorCodeAdminLogQueryFail`（或后续新增专用冲突码）避免静默覆盖。若未来需多类型并存，升级为复合唯一索引 `{msgId:1, flagType:1}` 即可。

核心字段：`MsgID string`、`FlagType int32`（HALLUCINATION / AI_ERROR）、`Note string`、`AdminID uint64`、`CreateTime int64`。

## 4.2 Go 核心数据模型（internal/admin/auth + nodes/admin/db）

> 模型分层：对外存储模型（如 `AdminAccountTable`、`KnowledgeDocTable`）定义在 `nodes/admin/db` 包内；`internal/admin/auth` 仅定义 `AdminToken` 与角色枚举（纯鉴权，不触 DB）。所有枚举优先复用 `pb` 包；本模块新增的 admin 专属枚举（角色、KB 状态、标记类型）在 `internal/admin/auth/role.go` 中以 `int32` 常量定义（因后台走 JSON REST，不强制走 pb，与 `nodes/web` controller 一致）。

```go
package auth

import (
    "encoding/json"
    "fmt"
    cherryCrypto "github.com/cherry-game/cherry/extend/crypto"
    cherryTime   "github.com/cherry-game/cherry/extend/time"
)

// ====== appKey 包级变量（admin.go Run() 启动时注入，middleware 通过 GetAppKey 读取）======
// 💡 adminAppKey 在 admin.go 的 Run() 里是局部变量，middleware.go 是另一个包/文件，访问不到局部变量
//    因此 auth 包暴露包级变量 + Init/Get 接口，admin.go 调 InitAppKey，middleware 调 GetAppKey
var appKey string

func InitAppKey(key string) { appKey = key }
func GetAppKey() string     { return appKey }

// ====== AdminToken ======
// 管理员令牌：与玩家 token.Token 完全独立的结构体与签名密钥
// 格式字符串用 "timestamp" 而非 "ts"，对齐玩家 token 字段命名，避免双体系对比时困惑
const adminTokenHashFormat = "aid:%d,role:%d,timestamp:%d"

type AdminToken struct {
    Aid       uint64 `json:"aid"`        // 管理员ID
    Role      int32  `json:"role"`       // AdminRole 枚举
    Timestamp int64  `json:"timestamp"`  // 签发毫秒时间戳
    Hash      string `json:"hash"`
}

func NewAdminToken(aid uint64, role int32, appKey string) *AdminToken {
    tok := &AdminToken{
        Aid:       aid,
        Role:      role,
        Timestamp: cherryTime.Now().ToMillisecond(),
    }
    tok.Sign(appKey)
    return tok
}
func (t *AdminToken) BuildHash(appKey string) string {
    value := fmt.Sprintf(adminTokenHashFormat, t.Aid, t.Role, t.Timestamp)
    return cherryCrypto.MD5(value + appKey)
}
func (t *AdminToken) Sign(appKey string)   { t.Hash = t.BuildHash(appKey) }
func (t *AdminToken) IsExpire() bool {
    expireMs := GlobalConstAdminTokenExpireMin * 60 * 1000
    return t.Timestamp+expireMs < cherryTime.Now().ToMillisecond()
}
func (t *AdminToken) Validate(appKey string) bool {
    if t.IsExpire() { return false }
    return t.BuildHash(appKey) == t.Hash
}
func (t *AdminToken) ToBase64() string {
    bytes, _ := json.Marshal(t)
    return cherryCrypto.Base64Encode(string(bytes))
}
func Decode(raw string) (*AdminToken, bool) {
    if raw == "" { return nil, false }
    bytes, err := cherryCrypto.Base64DecodeBytes(raw)
    if err != nil { return nil, false }
    tok := &AdminToken{}
    if err := json.Unmarshal(bytes, tok); err != nil { return nil, false }
    return tok, true
}

// ====== AdminRole ======
const (
    AdminRoleNone     int32 = 0
    AdminRoleData     int32 = 1 // 数据查看员：仅日志/统计只读
    AdminRoleContent  int32 = 2 // 内容管理员：知识库上传/删除/重跑
    AdminRoleSuper    int32 = 3 // 超级管理员：账号/角色管理 + 全部权限
)

// 权限矩阵：路由所需最低角色
//  kb_upload/kb_delete/kb_reindex        -> AdminRoleContent
//  log_query/log_flag/stat_query         -> AdminRoleData
//  admin_account_create/role_change/disable -> AdminRoleSuper
```
> **关键对齐**：AdminToken 的 hash/Base64/时间源**完全复用**玩家 token 所用的 `cherryCrypto.MD5` / `cherryCrypto.Base64Encode` / `cherryTime.Now()`（均来自 `github.com/cherry-game/cherry/extend/*`），不在 admin/auth 包内自行引另一套 MD4/sha1/第三方时间库。这样双体系代码风格一致、且跨节点时钟漂移时两个 Token 的过期判定基准完全相同。

```go
package db // nodes/admin/db

// AdminAccountTable 管理员账号（doc 与 Table 同构，内部私有 doc 仅做 BSON 序列化）
type AdminAccountTable struct {
	AdminID        uint64 `bson:"adminId" json:"adminId"`
	AccountName    string `bson:"accountName" json:"accountName"`
	PasswordHash   string `bson:"passwordHash" json:"-"`
	Role           int32  `bson:"role" json:"role"`
	Status         int32  `bson:"status" json:"status"`
	FailedLoginCnt int32  `bson:"failedLoginCnt" json:"failedLoginCnt"`
	LockUntil      int64  `bson:"lockUntil" json:"lockUntil"`
	LastLoginTime  int64  `bson:"lastLoginTime" json:"lastLoginTime"`
	CreateTime     int64  `bson:"createTime" json:"createTime"`
}

// KnowledgeDocTable 知识库文档元数据
type KnowledgeDocTable struct {
	DocID         string `bson:"docId" json:"docId"`
	FileName      string `bson:"fileName" json:"fileName"`
	Subject       int32  `bson:"subject" json:"subject"`
	Status        int32  `bson:"status" json:"status"`
	ChunkCount    int32  `bson:"chunkCount" json:"chunkCount"`
	FileSize      int64  `bson:"fileSize" json:"fileSize"`
	UploadAdminID uint64 `bson:"uploadAdminId" json:"uploadAdminId"`
	ParseError    string `bson:"parseError" json:"parseError"`
	CreateTime    int64  `bson:"createTime" json:"createTime"`
	UpdateTime    int64  `bson:"updateTime" json:"updateTime"`
}
```

# 五、核心业务流程

## 5.1 整体链路

管理员打开后台 → 调 `/admin/login`（账号名+密码）→ 校验账号存在/未禁用/密码/bcrypt/未锁定 → 签发 `AdminToken` → 后续所有 `/admin/*` 请求经 `AdminAuthMiddleware` 校验 Token 合法性+有效期 → 按路由 `RequirePermission(role)` 校验角色下限 → 执行业务（知识库/日志/统计）→ 写操作落 `admin_audit_log` → 返回 JSON。

## 5.2 管理员登录 + Token 签发

1. 入参校验：accountName / password 非空，长度上限。
2. 按 `accountName` 查 `admin_account`；不存在/禁用返回对应错误码。
3. 锁定判断：`LockUntil > now` 则拒绝并提示剩余锁定时间。
4. bcrypt 校验密码；失败则 `FailedLoginCnt+1`，达 `GlobalConstAdminLoginFailLockCount` 设 `LockUntil = now + LockMinutes`，返回 `ErrorCodeAdminPasswordErr`。
5. 成功：重置 `FailedLoginCnt=0`、`LastLoginTime=now`、`LockUntil=0`，签发 `AdminToken`（aid/role/tt + hash，密钥取 admin 专属 appKey），返回 `{adminToken, role, accountName}`。
6. 写审计 `admin_login`。

> Token 管理：有效期 `GlobalConstAdminTokenExpireMin`（默认 120 分钟）；`AdminAuthMiddleware` 每次请求 `auth.Validate`（重算 hash + 过期判断）。吊销走黑名单（goburrow/cache 存 `aid:tt` 或 `tokenHash`，登出/风控时写入），命中黑名单直接拒绝。续期由前端在过期前调轻量 `/admin/refresh` 重新签发（需旧 Token 仍有效且未黑名单）。

## 5.3 知识库摄取管线（上传 → 切片 → 向量化 → Qdrant）

1. 鉴权 + 角色校验（`AdminRoleContent` 及以上）。
2. 文件校验：类型白名单（`.pdf/.docx/.txt/.md`）、大小 ≤ `GlobalConstAdminUploadMaxFileSizeMB`、随机存储名（防路径遍历，存于非 web 根目录）。
3. 写 `knowledge_doc` 状态 `UPLOADED`，异步启动管线（不阻塞 HTTP 响应，先返回 `docId`）。
4. `parser`：按扩展名抽取纯文本（pdf/docx 用对应解析库；txt/md 直读）。
5. `slicer`：按 `GlobalConstAdminKbChunkSize` / `GlobalConstAdminKbChunkOverlap` 定长切片并尽量对齐段落边界 → 生成 `knowledge_chunk` 列表（seq 连续）。
6. `embed.Embed`：批量向量化 chunk 文本 → `[][]float32`。
7. `qdrant.Upsert`：以 `pointId = hash(docId+seq)` 幂等写入集合 `math_knowledge`，payload 携带 `docId/seq/content/subject`。
8. 全量成功后 `knowledge_doc` 置 `INDEXED` 并回填 `ChunkCount`；任一阶段失败置 `FAILED` 并记录 `ParseError`。
9. 写审计 `kb_upload`/`kb_reindex`。删除（`kb_delete`）：置文档 `DISABLED` + 删 `knowledge_chunk` + 批量删 Qdrant 点（按 docId 前缀），写审计。

> 幂等性：重跑（reindex）复用同一 `docId`，`pointId=hash(docId+seq)` 保证覆盖而非重复；切片前先清旧 chunk/Qdrant 点，避免孤儿向量。

## 5.4 日志排查流程

1. 鉴权 + 角色校验（`AdminRoleData` 及以上）。
2. 入参强校验：uid（>0 或空=全部）、startTime/endTime（endTime≥startTime、区间上限如 90 天）、questionType（`pb.DialogueQuestionType` 合法值或 0=全部）、msgStatus（`pb.DialogueMsgStatus` 或 0=全部）、分页 ≤ `GlobalConstAdminLogQueryMaxPageSize`。
3. 组装 MongoDB 过滤（**全类型化 filter，禁止字符串拼接，防 NoSQL 注入**），仅查 `IsDeleted=false`。
4. 返回分页日志概要（msgId/uid/sessionID/questionType/msgStatus/aiAnswer摘要/createTime）+ 总数。（字段名以 logic 节点 `DialogueMsgTable` 为准：`sessionID`/`userContent`/`aiAnswer`）
5. 单条详情：`LoadDialogueMsgByID`（复用查询语义）返回完整 `userContent`/`aiAnswer`。
6. 标记：`POST /admin/log/dialogue/flag` 写入 `dialogue_msg_flag`（HALLUCINATION / AI_ERROR + note），用于沉淀"AI 错误/幻觉"样本，供后续模型优化；标记本身不修改 logic 节点对话表。

## 5.5 学情统计流程

1. 鉴权 + 角色校验（`AdminRoleData` 及以上）。
2. 全局错题标签分布：聚合 `user_mistake_book`（过滤 `IsDeleted=false`）按 `mistakeTags` 展开计数 → 标签→数量、总量、占比。
3. 高频薄弱知识点 TopN：聚合 `knowledgeTags` 展开计数 → 取 `GlobalConstAdminStatTopN`。
4. 平台概览：对话数（`user_dialogue_msg` count）、错题数（`user_mistake_book` 过滤 `IsDeleted=false` count）、文档数（`knowledge_doc` INDEXED count）。**用户数**：`user_bind` 是 center 节点通过 GORM 管理的 **SQL 表**（非 MongoDB 集合），admin 节点不直连 SQL；MVP 建议用户数经 center RPC 获取（admin→center 一条只读 RPC，避免 admin 节点引入独立 SQL 连接导致双数据源耦合），或退化为「暂不纳入 MVP 概览」（仅统计 admin 自有 MongoDB 数据）。后续若需高频查询再为 admin 配置与 center 同源 SQL 只读连接。
5. 返回结构对齐错题模块 `mistakeBookStatSummary` 的"标签→数量/占比"语义，保证前后台统计口径一致。

## 5.6 初始超级管理员引导（Bootstrap）

文档约定"仅超级管理员可创建其他管理员"，因此**第一个超级管理员必须有明确的产生机制**，否则后台无法初始化。MVP 采用 fail-closed 的环境变量引导：

1. 进程启动时 `admin_account_dao.CountAll()==0` 判定为冷启动。
2. 读取引导配置（**仅环境变量**，不读 profile.json——cherry profile 文件当前即 config/Json/config.json，且其中无 admin_bootstrap 段，保留备选只会让开发者寻找不存在的配置源）：
   - `ADMIN_BOOTSTRAP_ACCOUNT`（默认如 `root`）
   - `ADMIN_BOOTSTRAP_PASSWORD`（**必须来自环境变量/密钥管理服务，禁止硬编码或入库明文**）
   - `ADMIN_BOOTSTRAP_FORCE`（默认 false，仅用于密码轮换）
3. 若集合为空且引导配置齐全 → 自动创建超级管理员（role=`AdminRoleSuper`、status=`ENABLED`、PasswordHash=bcrypt）。
4. 若集合为空但**缺少引导配置** → 节点启动失败（FATAL 并拒绝对外提供 login），强制运维注入，避免"无认证创建管理员"安全缺口。
5. `ADMIN_BOOTSTRAP_FORCE=true` 时，若账号已存在则仅覆写密码（不降级角色），用于定期轮换；正常冷启动后建议移除该环境变量。
6. 备选方案：提供一次性 CLI 子命令 `admin bootstrap --account=X --password=Y`（`nodes/main.go` 增 `bootstrapCommand`），在已启动节点上手动生成首超管。

> 安全建议：首次用引导账号登录后，应立即创建业务管理员并禁用/下线引导账号，再从环境移除 `ADMIN_BOOTSTRAP_PASSWORD`，完成"引导→交接"。

## 5.7 逻辑节点全局统计收敛（越权修复）

**决策**：全局错题统计**统一归后台 admin 节点**（见 5.5），不再由玩家侧 logic 节点暴露。

**现状问题**：`nodes/logic/module/mistakebook/handler.go` 的 `MistakeBookStatSummaryHandler` 已实现 `MBSS_GLOBAL` 分支并调用 `db.AggregateMistakeBookTagStatGlobal()`，但该分支**无任何管理员校验**，任何登录玩家均可拉取全局错题分布——既违反错题模块设计文档"全局统计需管理员权限"的约定，也与本后台文档"全局统计仅数据查看员+"矛盾，属现有越权缺口。

**MVP 处置（必须做，admin 上线前置 gate）**：

> admin 节点 MVP 已将全局错题统计作为正式功能（7.4 节 `/admin/stats/mistake-tags`），此时**玩家侧同时存在一个无鉴权的 `MBSS_GLOBAL` 分支**（`mistakebook/handler.go:344-346`），等于给攻击者留了绕过 admin 鉴权直接拉取全局错题分布的旁路。**必须在 admin 节点上线前关闭此缺口**，二选一，**推荐① 移除**：

1. **推荐 · 移除**：从玩家侧 `MistakeBookStatSummaryHandler` 删除 `case pb.MistakeBookStatScope_MBSS_GLOBAL` 分支，仅保留个人 `MBSS_USER`。全局聚合逻辑整体迁移至 admin 节点 `mistake_stat_dao.go`，保证单一口径、单一入口、单一鉴权。
2. **备选 · 冻结 + 校验**：若短期不能改玩家侧 proto（前端可能还在调），则 `MBSS_GLOBAL` 分支**必须**补鉴权。但玩家 handler 走的是 Session（普通玩家），admin 鉴权走 admin Token，handler 无法自证 admin 身份，此方案实际上不可行，仅作为"proto 已对外契约、短期无法下线"时的极端保底。

> 无论选哪种，admin 节点的聚合实现须与 `AggregateMistakeBookTagStatGlobal` **口径对齐**（同样的 `mistakeTags` / `knowledgeTags` 展开与计数语义），避免前后台统计漂移。admin 节点上线**必须**先完成此收敛动作，否则玩家侧仍暴露越权读全局数据的缺口。

# 六、权限模型与鉴权（RBAC + 中间件）

## 6.1 双 Token 体系隔离

| 维度         | 玩家 Token（`internal/token`） | 管理员 Token（`internal/admin/auth`） |
| ------------ | ----------------------------- | ------------------------------------ |
| 身份载体     | pid + openId                  | aid + role                           |
| 签名密钥     | 平台 Salt（按 pid）           | admin 专属 appKey                    |
| 有效期       | 3 天                          | `GlobalConstAdminTokenExpireMin`     |
| 作用域       | logic 玩家接口                | `nodes/admin` 后台接口               |
| 中间件       | 玩家网关会话校验              | `AdminAuthMiddleware`                |

> 玩家 Token 即使被截获，也无法调用任何 `/admin/*` 接口（中间件用 admin 密钥校验，结构不匹配直接拒绝），从机制上杜绝"玩家越权进后台"。

## 6.2 角色与权限矩阵

- `AdminRoleData`（数据查看员）：`log_query` / `log_flag` / `stat_query`（只读 + 标记）。
- `AdminRoleContent`（内容管理员）：在 Data 权限基础上 + `kb_upload` / `kb_delete` / `kb_reindex`。
- `AdminRoleSuper`（超级管理员）：全部权限 + `admin_account_create` / `role_change` / `disable`。

路由实现：`AdminAuthMiddleware` 解析 Token 后，业务 handler 调 `RequirePermission(minRole)` 做角色下限比较（`role >= minRole`）。越权返回 `ErrorCodeAdminPermissionDenied`。

## 6.3 中间件伪代码

```go
import (
    cherryGin "github.com/cherry-game/components/gin"
    "github.com/Necolas1024/math-mentor/internal/code"
    "github.com/Necolas1024/math-mentor/internal/config"
    "github.com/Necolas1024/math-mentor/internal/admin/auth"
)

// AdminAuthMiddleware：所有 /admin/* 必经
// 参数类型必须是 *cherryGin.Context（项目 gin 组件的封装），**不是**原生 *gin.Context
// 因为 internal/code.RenderResult 的第一个参数签名为 *cherryGin.Context，原生 gin.Context 传不进去
func AdminAuthMiddleware() cherryGin.HandlerFunc {
    return func(c *cherryGin.Context) {
        raw := c.GetHeader("X-Admin-Token")
        tok, ok := auth.Decode(raw)
        if !ok || !tok.Validate(auth.GetAppKey()) {  // 💡 Validate 是 *AdminToken 的方法，不是包级函数
            code.RenderResult(c, int32(config.ErrorCodeAdminTokenInvalid))
            c.Abort(); return
        }
        if auth.IsTokenBlacklisted(tok.Aid, tok.Timestamp) {  // 💡 黑名单合入 auth 包，IsTokenBlacklisted 在 auth/blacklist.go 中
            code.RenderResult(c, int32(config.ErrorCodeAdminTokenInvalid))
            c.Abort(); return
        }
        c.Set("adminID", tok.Aid)
        c.Set("adminRole", tok.Role)
        c.Next()
    }
}

// RequirePermission：handler 内二次角色校验
// 同样接收 *cherryGin.Context，角色比较用 "adminRole >= minRole" 保证 >= 语义
func RequirePermission(c *cherryGin.Context, minRole int32) bool {
    roleVal, _ := c.Get("adminRole")
    role, ok := roleVal.(int32)
    if !ok || role < minRole {
        code.RenderResult(c, int32(config.ErrorCodeAdminPermissionDenied))
        c.Abort(); return false
    }
    return true
}
```

# 七、接口定义（MVP REST 接口，JSON）

> 后台接口走 JSON REST（gin），与 `nodes/web` controller 一致，**不引入 pb proto**（玩家侧 pomelo pb 仅用于 logic 节点）。若未来后台需与 center 走 RPC，再按需补 proto。

## 7.0 全局约定（所有接口共享）

### 鉴权 Header
除 `/admin/login` 外，所有接口必须在 HTTP Header 带：
```
X-Admin-Token: eyJh...（AdminToken 的 Base64 编码）
```
- 缺失 / 非法 / 过期 / 命中黑名单 → `62004 ErrorCodeAdminTokenInvalid`
- 角色不足 → `62005 ErrorCodeAdminPermissionDenied`

### 审计 Header（可选，但建议前端透传）
```
X-Admin-Requester: userId（前端自身操作人标识，仅用于审计增强，后端以 Token 内 aid 为准）
```

### 统一响应格式
```json
// 成功
{ "code": 0, "data": { ... } }
// 失败
{ "code": 62001, "msg": "account not found or password wrong", "detail": "（可选，开发调试用）" }
// 无数据 GET 成功但为空
{ "code": 0, "data": null }
// 分页接口
{ "code": 0, "data": { "list": [...], "total": 128, "offset": 0, "limit": 20 } }
```

### 时间戳约定
- 请求时间参数：毫秒级 Unix 时间戳（int64），与玩家侧保持一致
- 响应时间字段：毫秒级 Unix 时间戳（int64）

### 角色常量
| int32 值 | 常量名 | 含义 |
|---------|--------|------|
| 1 | AdminRoleData | 数据查看员（只读 + 标记） |
| 2 | AdminRoleContent | 内容管理员（知识库 + 数据查看员全部） |
| 3 | AdminRoleSuper | 超级管理员（全部权限 + 账号管理） |

---

## 7.1 鉴权类

### POST /admin/login — 管理员登录
**最低角色**：无（鉴权前）
**审计**：成功记 `action=LOGIN`；失败记累计但**不逐条落审计**（防爆破反被攻击者刷爆审计表）

**请求体**（JSON）：
| 字段 | 类型 | 必填 | 校验 | 说明 |
|------|------|------|------|------|
| accountName | string | ✅ | trim 后 1≤len≤64 | 管理员账号名（唯一索引） |
| password | string | ✅ | 8≤len≤128 | bcrypt 哈希匹配（存的是 bcrypt hash） |

**成功响应 200**：
```json
{ "code": 0, "data": { "adminToken": "eyJh...", "role": 3, "accountName": "root", "expireIn": 7200 } }
```
`expireIn`：Token 有效期（秒），= GlobalConstAdminTokenExpireMin × 60

**错误码**：
| code | 常量 | 场景 |
|------|------|------|
| 62001 | ErrorCodeAdminLoginFail | 账号不存在 / 密码错（统一返回，防账号枚举） |
| 62002 | ErrorCodeAdminDisabled | 账号已禁用（disable 字段=true） |
| 62003 | ErrorCodeAdminLocked | 连续失败 GlobalConstAdminLockThreshold 次，锁定中 |

**特殊约束**：
- 连续失败 N 次（默认 5 次，`GlobalConstAdminLockThreshold`）→ 锁定 T 分钟（默认 30，`GlobalConstAdminLockMin`）
- 锁定期间仍返回 62003，前端可显示"账号已锁定，请联系超管或稍后再试"
- **禁止**返回"账号不存在" vs "密码错"的区分（防枚举）

---

### POST /admin/logout — 退出登录
**最低角色**：任意已登录（Data+）
**审计**：记 `action=LOGOUT`

**请求体**：无
**成功响应 200**：`{ "code": 0 }`
**错误码**：62004 Token 无效（含 Token 已过期、已黑名单）

**特殊约束**：
- 登出后 Token 立即写入 goburrow/cache 黑名单（key = `aid:timestamp`，按 GlobalConstAdminTokenExpireMin 过期）
- 黑名单写入与响应同步（不依赖异步，否则登出后仍有窗口可用）

---

### GET /admin/me — 当前管理员信息
**最低角色**：任意已登录（Data+）
**审计**：不记（高频查询）

**请求体**：无
**成功响应 200**：
```json
{ "code": 0, "data": { "adminId": 1, "accountName": "root", "role": 3, "createdAt": 1729600000000, "disabled": false } }
```

**错误码**：62004 Token 无效、62005 角色不足

---

### POST /admin/refresh — Token 续期
**最低角色**：任意已登录（Data+）
**审计**：记 `action=TOKEN_REFRESH`（但同一 Token 1 分钟内重复 refresh 只记一次）

**请求体**：无（Token 已在 header）
**成功响应 200**：同 `/admin/login` 的 `{adminToken, role, accountName, expireIn}`
**错误码**：62004 Token 无效（含 Token 已过期、已黑名单）

**特殊约束**：
- 旧 Token 必须**仍在有效期内且未黑名单**（过期后无法 refresh，必须重新登录）
- 签发新 Token 后，旧 Token **立即加入黑名单**（防止双 Token 并存）
- refresh 频率限制：同一旧 Token 最多连续 refresh 3 次（`GlobalConstAdminTokenRefreshMax`），超过强制重新登录（防无限续命）

## 7.2 知识库类（需 AdminRoleContent+，数据查看员只能 list 不能 upload/delete/reindex）

### POST /admin/kb/upload — 上传知识库文档
**最低角色**：Content+
**审计**：记 `action=KB_UPLOAD, docId=X, fileName=Y, subject=Z`

**请求体**（`multipart/form-data`）：
| 字段 | 类型 | 必填 | 校验 | 说明 |
|------|------|------|------|------|
| file | binary | ✅ | 扩展名在白名单 [pdf/docx/txt/md] 内；size ≤ GlobalConstKbMaxUploadSizeMB (默认 50MB) | 文档文件 |
| subject | int32 | ✅ | 1≤value≤N（学科枚举，复用 pb 或 AdminSubjectMath=1 占位） | 所属学科 |

**成功响应 202**（异步处理，立即返回）：
```json
{ "code": 0, "data": { "docId": "kb_1729600000", "status": "PENDING", "message": "文档已接收，后台解析中" } }
```
`status` 枚举：PENDING → PARSING → CHUNKING → VECTORIZING → DONE / FAILED

**错误码**：
| code | 常量 | 场景 |
|------|------|------|
| 62006 | ErrorCodeKbUploadFail | 文件类型不允许 / 文件过大 / I/O 异常 |
| 62007 | ErrorCodeKbDocExists | 同 subject 下同文件名已存在（可选，是否覆盖由实现决定） |

**特殊约束**：
- 文件类型白名单在 `internal/admin/knowledge/config.go` 的 Go 常量数组维护（非数值，不进 GlobalConst）
- 上传后立即进入异步管线（解析→切片→向量化→Qdrant 入库），handler 不等待
- 原始文件存 admin 节点本地（配置 `KbStorageDir`），**不存 MongoDB 原文**（文档可再次解析）
- Embedding 模型/维度**必须与对话侧 RAG 强一致**（见 8.5 跨模块向量契约），维度不匹配直接 FAILED

---

### GET /admin/kb/list — 知识库文档列表
**最低角色**：Data+
**审计**：不记（高频查询）

**查询参数**（URL query）：
| 参数 | 类型 | 必填 | 默认 | 说明 |
|------|------|------|------|------|
| status | string | ❌ | 全部 | 过滤：PENDING/PARSING/DONE/FAILED |
| subject | int32 | ❌ | 全部 | 学科过滤 |
| offset | int32 | ❌ | 0 | 分页起始 |
| limit | int32 | ❌ | 20 | 每页条数，上限 GlobalConstAdminLogQueryMaxPageSize (默认 100) |

**成功响应 200**：
```json
{ "code": 0, "data": { "list": [{ "docId": "kb_1729600000", "fileName": "高数上.pdf", "status": "DONE", "chunkCount": 128, "subject": 1, "uploadedAt": 1729600000000, "uploadedBy": 1 }], "total": 12 } }
```

**错误码**：62004 Token 无效、62005 角色不足、62008 参数非法（offset/limit 负数）

---

### GET /admin/kb/doc/{docId} — 文档详情
**最低角色**：Data+

**路径参数**：docId — 形如 `kb_1729600000` 的字符串 ID

**成功响应 200**：
```json
{ "code": 0, "data": { "docId": "kb_1729600000", "fileName": "高数上.pdf", "status": "DONE", "chunkCount": 128, "subject": 1, "uploadedAt": 1729600000000, "uploadedBy": 1, "failedReason": "" } }
```

**错误码**：62004、62005、62009 ErrorCodeKbDocNotFound（docId 不存在）

---

### DELETE /admin/kb/doc/{docId} — 删除文档
**最低角色**：Content+
**审计**：记 `action=KB_DELETE, docId=X, fileName=Y`

**路径参数**：docId
**请求体**：无（简单确认即可；高危操作可加 `confirm` 参数，MVP 可选）
**成功响应 200**：`{ "code": 0 }`

**级联清理范围**（全部成功才算成功）：
1. MongoDB `knowledge_doc` 集合记录 → 标记 deleted=true 或直接删除
2. MongoDB `knowledge_chunk` 集合中该 docId 的全部 chunk → 同上
3. Qdrant 向量库中该 docId 的全部 point → 按 docId filter 删除
4. admin 节点本地存储的原始文件 → os.Remove

**错误码**：62004、62005、62009 docId 不存在、62010 ErrorCodeKbDeleteFail（级联清理部分失败，返回已清理项与失败项明细）

**特殊约束**：级联清理必须事务性——任一步失败不影响已完成步骤的幂等重跑（按 docId 重删是安全的）

---

### POST /admin/kb/reindex/{docId} — 重跑解析/切片/向量化管线
**最低角色**：Content+
**审计**：记 `action=KB_REINDEX, docId=X`

**路径参数**：docId
**请求体**：无
**成功响应 202**：`{ "code": 0, "data": { "docId": "kb_1729600000", "status": "PENDING", "message": "管线已重新触发" } }`

**幂等性**：同一 docId 在管线运行中收到 reindex 请求 → 返回当前运行状态，**不重复触发**（避免并发写 Qdrant）

**错误码**：62004、62005、62009 docId 不存在、62006 管线重跑失败

**特殊约束**：重跑前须确保原始文件仍在本地存储（若被手动清理则返回 ErrorCodeKbDocFileMissing）

## 7.3 日志排查类（需 AdminRoleData+，全部只读 / 低侵入标记）

### GET /admin/log/dialogue — 对话日志分页查询
**最低角色**：Data+
**审计**：不记（高频查询）

**查询参数**（URL query）：
| 参数 | 类型 | 必填 | 默认 | 校验 | 说明 |
|------|------|------|------|------|------|
| uid | int64 | ❌ | 全部 | >0 或不填 | 用户 ID（MongoDB 是 string？按实际集合字段） |
| startTime | int64 | ❌ | 全部 | ≤ endTime | 起始毫秒时间戳 |
| endTime | int64 | ❌ | 全部 | ≥ startTime | 结束毫秒时间戳 |
| questionType | int32 | ❌ | 全部 | 合法枚举值 | pb.QuestionType 过滤 |
| msgStatus | int32 | ❌ | 全部 | 合法枚举值 | pb.DialogueMsgStatus 过滤 |
| offset | int32 | ❌ | 0 | ≥0 | 分页起始 |
| limit | int32 | ❌ | 20 | 1≤N≤GlobalConstAdminLogQueryMaxPageSize (默认100) | 每页条数 |

**成功响应 200**：
```json
{ "code": 0, "data": { "list": [ { "msgId": "msg_1729600001", "uid": "u_1001", "sessionID": "s_abc", "questionType": 1, "msgStatus": 0, "userContent": "这道题怎么解？", "aiAnswer": "...（截断前200字）...", "createdAt": 1729600001000 } ], "total": 543 } }
```
> AI 回答全文默认截断（防止响应过大）；需要全文走 `/admin/log/dialogue/{msgId}`

**错误码**：62004、62005、62008 ErrorCodeAdminBadRequest（参数非法）

**特殊约束**：
- 时间区间最大跨度：GlobalConstAdminLogQueryMaxSpanDays（默认 30 天），超过返回 62008 并提示缩小范围
- DAO 层**只查不写**，复用 logic 节点的同名集合 `user_dialogue_msg`（直连同一库 cherry_server02），不复用 logic/db 包

---

### GET /admin/log/dialogue/{msgId} — 单条对话详情
**最低角色**：Data+

**路径参数**：msgId（MongoDB ObjectId 或业务 string ID）

**成功响应 200**：
```json
{ "code": 0, "data": { "msgId": "msg_1729600001", "uid": "u_1001", "sessionID": "s_abc", "questionType": 1, "msgStatus": 0, "userContent": "这道题怎么解？", "aiAnswer": "AI 回答全文（不截断）", "createdAt": 1729600001000, "flagged": { "hasFlag": true, "flagType": "AI_ERROR", "note": "计算过程写错", "flaggedBy": 1, "flaggedAt": 1729600100000 } } }
```

**错误码**：62004、62005、62011 ErrorCodeAdminLogNotFound（msgId 不存在）

**特殊约束**：同时查询 `dialogue_msg_flag` 集合是否有标记记录（左联 / 两次查询）

---

### POST /admin/log/dialogue/flag — 标记 AI 错误 / 幻觉
**最低角色**：Data+
**审计**：记 `action=LOG_FLAG, msgId=X, flagType=Y, flag=Z`

**请求体**（JSON）：
| 字段 | 类型 | 必填 | 校验 | 说明 |
|------|------|------|------|------|
| msgId | string | ✅ | 非空 | 被标记的对话消息 ID |
| flagType | string | ✅ | 枚举 [HALLUCINATION, AI_ERROR] | 标记类型 |
| note | string | ❌ | trim 后 ≤500 字 | 备注说明（可选） |

**成功响应 200**：`{ "code": 0, "data": { "flagId": "flag_1729600100", "msgId": "msg_1729600001", "flagType": "AI_ERROR", "flaggedAt": 1729600100000 } }`

**错误码**：
| code | 常量 | 场景 |
|------|------|------|
| 62004/62005 | Token 无效 / 角色不足 |  |
| 62008 | ErrorCodeAdminBadRequest | flagType 非法枚举值 |
| 62011 | ErrorCodeAdminLogNotFound | msgId 在 `user_dialogue_msg` 中不存在 |
| 62012 | ErrorCodeAdminFlagConflict | msgId 已被标记（MVP 单标记，重复标记返回冲突） |

**MVP 单标记约束**：
- `dialogue_msg_flag` 集合唯一索引 `{msgId: 1}` → 同一 msgId 仅允许存在一条标记记录
- 若未来需支持多标记并存，改为复合唯一索引 `{msgId: 1, flagType: 1}` + 新增覆盖 API

**不侵入 logic 表**：标记写入独立 `dialogue_msg_flag` 集合，**绝不**修改 `user_dialogue_msg` 里的任何字段，避免污染玩家侧原始数据

---

## 7.4 学情统计类（需 AdminRoleData+，聚合查询重不拖库）

### GET /admin/stats/mistake-tags — 全局错题标签分布
**最低角色**：Data+
**审计**：不记（聚合查询）

**查询参数**：无（MVP 固定拉全量聚合；未来可加 subject/time range 过滤）

**成功响应 200**：
```json
{ "code": 0, "data": { "tags": [ { "tagId": "t_101", "tagName": "三角函数", "count": 5432, "ratio": 0.182 }, ... ], "total": 29845, "generatedAt": 1729600200000 } }
```
- `ratio` = count / total
- `generatedAt`：聚合计算时间戳（前端可用于展示"截至"）

**错误码**：62004、62005

**口径对齐**：admin 侧聚合实现必须与 logic 侧 `AggregateMistakeBookTagStatGlobal()` **统计口径一致**（同样按 `mistakeTags` int32 数组展开计数；同 `knowledgeTags` string 数组聚合），避免前后台统计漂移

**⚠️ 前置 Gate**：logic 侧 `MBSS_GLOBAL` 无鉴权分支（handler.go:344-346）**必须先移除**，否则本接口上线后玩家侧仍可绕过后台鉴权调全局统计（见 5.7）

---

### GET /admin/stats/weak-knowledge — 高频薄弱知识点 TopN
**最低角色**：Data+
**审计**：不记

**查询参数**：
| 参数 | 类型 | 必填 | 默认 | 说明 |
|------|------|------|------|------|
| topN | int32 | ❌ | 10 | Top N（1≤N≤GlobalConstAdminTopNMax，默认 50） |
| subject | int32 | ❌ | 全部 | 学科过滤（可选） |

**成功响应 200**：
```json
{ "code": 0, "data": { "items": [ { "knowledgeTag": "函数极限", "mistakeCount": 1234, "studentCount": 567, "avgAccuracy": 0.34 } ], "generatedAt": 1729600200000 } }
```
- `mistakeCount`：该知识点被标记为错题的总次数
- `studentCount`：涉及该知识点的不同用户数
- `avgAccuracy`：含此知识点的题目平均正确率（可由错题/对题聚合）

**错误码**：62004、62005、62008 参数非法

---

### GET /admin/stats/overview — 平台概览
**最低角色**：Data+
**审计**：不记

**查询参数**：无

**成功响应 200**：
```json
{ "code": 0, "data": {
    "userCount": 0,
    "dialogueCount": 128456,
    "mistakeCount": 29845,
    "kbDocCount": 12,
    "kbChunkCount": 1456,
    "flagCount": 876,
    "generatedAt": 1729600200000
} }
```

**⚠️ MVP 用户数决策**：
- `user_bind` 是 **center 节点 GORM 管理的 SQL 表**（非 MongoDB），admin 节点**不直连 SQL**（避免反向依赖 center 的 GORM 初始化）
- 因此 `userCount` 在 MVP 返回 **0**（或字段暂时不返回）
- 后续迭代：经 center RPC 调用 `UserBindService.Count()` 或 admin 节点挂一个 MySQL 只读连接（需在 8.7 依赖清单补 GORM）

## 7.5 账号管理类（需 AdminRoleSuper，仅超级管理员可调用）

### POST /admin/account/create — 创建管理员账号
**最低角色**：Super（role=3）
**审计**：记 `action=ACCOUNT_CREATE, newAccountName=X, newRole=Y, byAdminId=Z`

**请求体**（JSON）：
| 字段 | 类型 | 必填 | 校验 | 说明 |
|------|------|------|------|------|
| accountName | string | ✅ | trim 后 1≤len≤64, **唯一** | 新管理员账号名 |
| password | string | ✅ | 8≤len≤128 | 初始密码（handler 内部 bcrypt 后存，**绝不**明文落库/落审计） |
| role | int32 | ✅ | 必须是 1 或 2 | 新管理员角色（Data=1 / Content=2；**禁止**被创建为 Super） |

**成功响应 200**：
```json
{ "code": 0, "data": { "adminId": 12, "accountName": "kb_op", "role": 2, "createdAt": 1729600300000 } }
```

**错误码**：
| code | 常量 | 场景 |
|------|------|------|
| 62004/62005 | Token 无效 / 角色不足 |  |
| 62013 | ErrorCodeAdminAccountExists | accountName 已存在 |
| 62008 | ErrorCodeAdminBadRequest | role=3（禁止创建超管）或 role 非 1/2 |

**特殊约束**：
- 创建者自身**不能**把新账号 role 设为 Super（防止通过此接口"扩散"超管权限；超管只能由 bootstrap 环境变量产生）
- 初始密码**必须通过 bootstrap 环境变量强制超管首次登录改密**（MVP 简化可暂不强制，但建议加审计告警）

---

### POST /admin/account/role — 变更管理员角色
**最低角色**：Super
**审计**：记 `action=ACCOUNT_ROLE_CHANGE, targetAdminId=X, oldRole=Y, newRole=Z, byAdminId=A`

**请求体**（JSON）：
| 字段 | 类型 | 必填 | 校验 | 说明 |
|------|------|------|------|------|
| adminId | uint64 | ✅ | >0, 存在 | 目标管理员 ID |
| role | int32 | ✅ | 1/2/3 | 新角色 |

**成功响应 200**：`{ "code": 0 }`

**错误码**：
| code | 常量 | 场景 |
|------|------|------|
| 62004/62005 | Token 无效 / 角色不足 |  |
| 62014 | ErrorCodeAdminNoSuchAccount | adminId 不存在 |
| 62015 | ErrorCodeAdminSelfRoleChange | 不能修改**自己的**角色（防超管自降后无法恢复 / 防自提权限提升） |
| 62016 | ErrorCodeAdminRoleForbidden | 把 Super 降为低角色（MVP 简化可暂允许，但建议加二次确认） |

**关键越权防护**：
- **禁止自改**：`adminId == 当前 Token.aid` 直接返回 62015
- 降权后，被调管理员的**现有 Token 立即加入黑名单**（强制重登录，避免老 Token 继续以旧高权限操作）

---

### POST /admin/account/disable — 禁用 / 启用管理员账号
**最低角色**：Super
**审计**：记 `action=ACCOUNT_DISABLE, targetAdminId=X, disabled=true/false, byAdminId=A`

**请求体**（JSON）：
| 字段 | 类型 | 必填 | 校验 | 说明 |
|------|------|------|------|------|
| adminId | uint64 | ✅ | >0, 存在 | 目标管理员 ID |
| disabled | bool | ✅ | 无 | true=禁用 / false=启用 |

**成功响应 200**：`{ "code": 0 }`

**错误码**：
| code | 常量 | 场景 |
|------|------|------|
| 62004/62005 | Token 无效 / 角色不足 |  |
| 62014 | ErrorCodeAdminNoSuchAccount | adminId 不存在 |
| 62015 | ErrorCodeAdminSelfDisable | 不能禁用**自己**的账号（防把自己锁死） |

**禁用后的行为**：
- 禁用后，该管理员的**现有 Token 立即加入黑名单**（所有在途请求会在下一个中间件检查时被拒绝）
- 禁用后登录接口拒绝：返回 62002 ErrorCodeAdminDisabled
- 启用后登录恢复（不需要重新创建账号）

# 八、关键设计要点 & 风险控制

## 8.1 防非法访问（接口层）

- **统一中间件拦截**：所有 `/admin/*` 必经 `AdminAuthMiddleware`，无匿名接口；缺 Token/Token 非法 → `ErrorCodeAdminTokenInvalid`。
- **Token 完整性**：hash 由 admin 专属密钥签名，篡改即校验失败；有效期硬过期。
- **黑名单吊销**：登出/风控写入 goburrow/cache 黑名单，命中即拒（缓存按访问过期，与现有模块策略一致）。
- **参数强校验**：uid 必须为正整数或显式"全部"；时间区间合法且设上限；分页上限 `GlobalConstAdminLogQueryMaxPageSize`，防止全表拖库。
- **防 NoSQL 注入**：所有 MongoDB 过滤使用类型化 `bson.M`/结构体条件，禁止字符串拼接查询；uid 等外部输入先转 int64 再入参。

> 风险点：攻击者构造恶意 filter 注入（如 `{ "$gt": "" }`）拖库。
> 规避：DAO 层只用白名单字段 + 强类型条件组装，外部字符串不直透进 BSON。

## 8.2 防越权操作（权限层）

- **双 Token 隔离**：玩家 Token 与 admin Token 不同结构/密钥，玩家无法访问后台。
- **RBAC 角色下限**：每个路由 `RequirePermission(minRole)`，低角色调高权限接口返回 `ErrorCodeAdminPermissionDenied`。
- **高危操作角色下限**：账号创建/角色变更/禁用仅 `AdminRoleSuper`；知识库删除/重跑仅 `AdminRoleContent+`；数据查看员**仅有只读 + 标记**，无法删库/改账号。
- **资源归属校验**：知识库删除/重跑校验 `docId` 存在且未禁用；标记日志校验 `msgId` 存在。
- **自保护**：角色变更禁止管理员自我提权/降权（须由另一超级管理员操作），超级管理员不可被非超级禁用，防"删库跑路/锁死后台"。

> 风险点：数据查看员尝试调用 `kb_delete` 或 `account_create`。
> 规避：`RequirePermission` 在 handler 入口拦截，未达角色直接拒绝，不进入业务逻辑。

## 8.3 文件上传安全（知识库）

- **类型白名单**：仅 `.pdf/.docx/.txt/.md`，非白名单返回 `ErrorCodeAdminFileTypeUnsupported`。
- **大小限制**：≤ `GlobalConstAdminUploadMaxFileSizeMB`，超限 `ErrorCodeAdminFileTooLarge`。
- **存储隔离**：落盘使用随机文件名 + 非 web 根目录，禁绝对路径/路径遍历（`../`）。
- **异步非阻塞**：解析/切片/向量化走后台 goroutine，HTTP 立即返回 `docId`，状态机可查；避免大文件阻塞网关。
- **失败可观测**：状态机 FAILED + `ParseError`，前端可展示并重跑。

> 风险点：上传超大/恶意文件拖垮服务或路径遍历写 shell。
> 规避：大小硬限制 + 类型白名单 + 随机名 + 非 web 目录 + 解析失败不落库。

## 8.4 审计与可追溯

- 所有写操作（登录成功/上传/删除/重跑/标记/账号变更；统计导出为可选能力，启用时记 `stat_export`）落 `admin_audit_log`（谁/何时/何操作/目标/结果/IP）。
- 越权尝试（被 `RequirePermission` 拒绝）也记审计，便于安全反查。

## 8.5 向量库与切片

- **幂等 upsert**：`pointId = hash(docId+seq)`，reindex 覆盖不重复。
- **Qdrant 集合**：`math_knowledge`（向量维度与 Embedder 输出一致，MVP 由 Embedding 服务约定，如 1024 维）。
- **级联清理**：删文档同步清 `knowledge_chunk` 与 Qdrant 点，避免孤儿向量污染检索。
- **依赖说明**：Qdrant 与 Embedding 服务为 MVP 新增外部基建，需提前部署；开发/测试可用 `MockEmbedder` + Qdrant 内存/本地实例跑通管线。
- **跨模块向量契约（强约束）**：admin 入库所用的 Embedding 模型（模型名 + 维度 + 版本，如 `bge-m3` / 1024 维）必须与对话侧 RAG 检索的 query 向量化**完全一致**，否则召回失效。MVP 在 `internal/vector/embed/config.go` 中固化模型名与维度并由部署文档登记，禁止两侧各自配置；维度变更属于破坏性变更，需同步迁移/重建 Qdrant 集合。

## 8.6 缓存策略

- 仅缓存管理员 Token 黑名单（goburrow/cache，`WithExpireAfterAccess`），不缓存业务数据。
- 管理后台为运维低频操作，无需复杂缓存；统计聚合按需实时计算（或后续按需加缓存）。
- **部署约束（重要）**：goburrow/cache 为**进程内**缓存，Token 黑名单在 admin 多实例间**不共享**。MVP 阶段 **admin 节点单实例部署**即可（运维低频、无水平扩展诉求）；若未来需多实例，黑名单须迁移至共享存储（如 Redis 或 DB 表），否则在某实例登出/吊销后，另一实例仍可能命中旧 Token。玩家模块因 UID 分片保证单节点、无此问题；admin 节点无分片，须显式约束。

## 8.7 新增依赖与基建清单

本模块为 MVP 引入以下外部依赖（开发前须 `go get` 进 `go.mod`，当前工程均无）：

| 依赖                            | 用途                       | 引入方式 / 备注                                         |
| ------------------------------- | -------------------------- | ------------------------------------------------------- |
| `golang.org/x/crypto/bcrypt`    | 管理员密码哈希（bcrypt）   | 当前 go.mod 为 indirect，提升为 direct                  |
| `github.com/ledongthuc/pdf`     | PDF 文本抽取（解析管线）   | 纯 Go、MIT；MVP 轻量选型                                |
| `github.com/lukasjarosch/go-docx` | DOCX 文本抽取            | 纯 Go；TXT/MD 用标准库，无需依赖                        |
| Qdrant 客户端                   | 向量 upsert/search/delete  | **不引第三方库**，用 `net/http` 调 REST（沿用设计）     |
| Embedding Provider 客户端       | 文本向量化 HTTP 服务       | 外部服务，客户端用 `net/http`，无 Go 依赖               |

> 若后续需要更强 PDF 能力（版面/表格还原）可换 `github.com/pdfcpu/pdfcpu` 或商业 `unidoc`；DOCX 亦可换 `unioffice`。MVP 以"能抽纯文本"为及格线。
> Qdrant 与 Embedding 服务为**新增外部进程**，部署清单见 8.5；本地开发可用 `MockEmbedder` + Qdrant Docker 跑通管线。

# 九、错误码（ErrorCode.xlsx 需提前定义）

在 `config/Excels/ErrorCode.xlsx` 新增后台模块错误码（**62001 段**，与对话 60001-60011、错题 61001-61010 错开），开发前经 ETConfigExporter 导出 `internal/config/ErrorCode_enum.go`：

| Code  | ErrorCode 常量名                    | 说明                                   |
| ----- | ----------------------------------- | -------------------------------------- |
| 62001 | `ErrorCodeAdminAccountNotFound`     | 管理员账号不存在                       |
| 62002 | `ErrorCodeAdminPasswordErr`         | 密码错误（含锁定提示）                 |
| 62003 | `ErrorCodeAdminTokenInvalid`        | 管理员 Token 非法/过期/已吊销          |
| 62004 | `ErrorCodeAdminPermissionDenied`    | 角色不足，越权拒绝                     |
| 62005 | `ErrorCodeAdminAccountDisabled`     | 账号已禁用                             |
| 62006 | `ErrorCodeAdminAccountLocked`       | 账号登录锁定中                         |
| 62007 | `ErrorCodeAdminFileTooLarge`        | 上传文件超过大小限制                   |
| 62008 | `ErrorCodeAdminFileTypeUnsupported` | 文件类型不在白名单                     |
| 62009 | `ErrorCodeAdminDocParseFail`        | 文档解析失败                           |
| 62010 | `ErrorCodeAdminSliceFail`           | 切片失败                               |
| 62011 | `ErrorCodeAdminEmbedFail`           | 向量化失败（Embedding 服务异常）       |
| 62012 | `ErrorCodeAdminVectorUpsertFail`    | Qdrant 写入失败                        |
| 62013 | `ErrorCodeAdminDocNotFound`         | 知识库文档不存在                       |
| 62014 | `ErrorCodeAdminLogQueryFail`        | 日志查询失败                           |
| 62015 | `ErrorCodeAdminStatQueryFail`       | 统计聚合失败                           |
| 62016 | `ErrorCodeAdminParamInvalid`        | 入参非法（时间区间/分页/uid）          |
| 62017 | `ErrorCodeAdminRateLimited`         | 登录频繁被限流（MVP 预留，当前未启用） |

> 所有 controller 通过 `code.RenderResult(c, int32(config.ErrorCodeXxx))` 统一返回（与 `nodes/web/controller` 同构）。

> **错误码体系说明**：admin 控制器统一采用 `config.ErrorCode`（62001 段，与业务模块错误码同体系），**不混用 `internal/code` 的低号段**（`internal/code` 仅 `nodes/web/controller` 用于玩家侧 HTTP 接口，语义不同）。后续维护请勿交叉引用两套体系。

> **预留说明**：`ErrorCodeAdminRateLimited (62017)` 在 MVP 登录防爆破中**暂未使用**——当前采用「失败计数锁定」（见 5.2 步骤 4）而非独立 Token/接口级限流器。保留该码为后续限流能力预留；若上线限流中间件需启用，请勿删除以免错号段漂移。

# 十、GlobalConst 配置（config/Excels/GlobalConst.xlsx 需提前定义）

在 `config/Excels/GlobalConst.xlsx` 新增后台模块配置（**1301 段**，与学情 1001-1002、对话 1101-1104、错题 1201-1204 错开），开发前经 ETConfigExporter 导出：

| ID   | 枚举名                              | DefaultValue | 说明                                         |
| ---- | ----------------------------------- | ------------ | -------------------------------------------- |
| 1301 | GlobalConstAdminLoginFailLockCount  | 5            | 连续登录失败达到此数锁定账号                 |
| 1302 | GlobalConstAdminLoginLockDurationMin| 15           | 账号锁定时长（分钟）                         |
| 1303 | GlobalConstAdminTokenExpireMin      | 120          | 管理员 Token 有效期（分钟）                  |
| 1304 | GlobalConstAdminUploadMaxFileSizeMB | 50           | 单文件上传大小上限（MB）                     |
| 1305 | GlobalConstAdminKbChunkSize         | 500          | 切片长度（字符）                             |
| 1306 | GlobalConstAdminKbChunkOverlap      | 50           | 切片重叠（字符）                             |
| 1307 | GlobalConstAdminLogQueryMaxPageSize | 100          | 日志查询单页最大条数                         |
| 1308 | GlobalConstAdminStatTopN            | 20           | 高频薄弱知识点 TopN                          |
| 1309 | GlobalConstAdminTokenBlacklistExpireMin | 1440     | Token 黑名单过期（分钟），默认 1 天          |

> 文件类型白名单（`.pdf/.docx/.txt/.md`）因非数值，作为 `internal/admin/knowledge/config.go` 中的 Go 常量数组维护，不进 GlobalConst 数值表。

# 十一、MVP 功能边界

- ✅ 实现：管理员登录/Token 签发校验吊销/续期；RBAC 三角色 + 路由级权限中间件；知识库上传（4 类文档）+ 异步解析切片向量化入库 Qdrant + 列表/详情/删除/重跑；对话日志按 uid/时间/问题类型/状态筛选 + 单条详情 + AI 错误/幻觉标记；全局错题标签分布 + 高频薄弱知识点 TopN + 平台概览；统一鉴权中间件 + 参数强校验 + 防注入；管理员审计日志；登录失败锁定。
- ✅ **前置安全修复（admin 上线必需，不属于 admin 节点代码）**：移除 `nodes/logic/module/mistakebook/handler.go` 中 `MBSS_GLOBAL` 无鉴权分支（见 5.7），彻底关闭当前越权读全局错题分布的缺口。此修复不属于 admin 节点代码，但不做则 admin 上线后仍留有旁路。
- ❌ 不实现：管理员自助注册（仅超级管理员创建）；知识库细粒度段落级权限（MVP 全库共享）；日志/统计的前端可视化大屏（仅提供 JSON，前端另做）；Qdrant 向量检索召回链路（属 AI 对话侧 RAG，本模块只负责入库，检索由对话模块消费）；多租户/多机构隔离；操作二次确认/审批流；SSO/企业微信登录后台。

# 十二、工程约定对齐速查表

| 约定项            | 本模块做法                                                                                 | 参考现有代码                                       |
| ----------------- | ------------------------------------------------------------------------------------------ | -------------------------------------------------- |
| 节点形态          | 独立 `nodes/admin` HTTP 节点（gin），与 `nodes/web` 同级；**不实现 IPlayerModule**          | `nodes/web/web.go`、`nodes/center/center.go`        |
| 协议              | JSON REST（gin），不走 pb proto（与 web controller 一致）；仅当与 center RPC 才补 proto     | `nodes/web/controller/controller.go`               |
| 鉴权              | `AdminAuthMiddleware` + `RequirePermission`，独立 admin 密钥；与玩家 token 双体系隔离       | `internal/token/token.go`（玩家 Token 范式）       |
| 返回              | `code.RenderResult(c, int32(config.ErrorCodeXxx))`                                         | `nodes/web/controller/controller.go`               |
| DAO 模式          | `nodes/admin/db` 包内 Table 模型 + doc 双向转换 + init 注册索引；只读集合独立 DAO 不复用 logic | `nodes/logic/db/dialogue_dao.go`、`mistakebook_dao.go` |
| 跨节点解耦        | `user_dialogue_msg`/`user_mistake_book` 仅只读，admin 节点自建 DAO 直连同一 MongoDB 数据库 `cherry_server02`，不 import logic | `nodes/center/db/*`（center 亦直连 MongoDB）       |
| 缓存              | goburrow/cache 仅存 Token 黑名单（访问过期）；不缓存业务数据                                | `nodes/logic/db/cache.go`                          |
| 配置导出          | GlobalConst 1301-1309、ErrorCode 62001-62017，经 ETConfigExporter 导出                      | `internal/config/GlobalConst_enum.go`、错题/对话段 |
| 错误码分段        | 62001 段，与对话 60001、错题 61001 错开                                                    | `internal/config/ErrorCode_enum.go`                |
| 时间字段          | 后台管理数据用 Go 侧 `time.Now().UnixMilli()`（无并发时序要求）                             | `nodes/center/db/dev_account_table.go`             |
| 幂等              | Qdrant pointId = hash(docId+seq)，reindex 覆盖不重复                                        | —                                                  |
| 审计              | 所有写操作落 `admin_audit_log`；越权拒绝也记审计                                            | —                                                  |
| 新建基建          | `internal/vector/qdrant`（REST 客户端）、`internal/vector/embed`（接口+HTTP Provider+Mock）；新增依赖见 8.7 | go.mod 需新增 bcrypt/pdf/docx 依赖；Qdrant/Embedding 走 REST 无重依赖 |

# 十三、后续迭代规划（非 MVP）

1. **RAG 检索闭环**：对话模块消费 Qdrant 向量库做召回增强，后台负责入库质量（去重/置信度）。
2. **知识库可视化后台前端**：文档预览、切片高亮、检索效果评测页。
3. **AI 错误/幻觉样本回流**：标记数据自动生成评测集，驱动模型微调与效果看板。
4. **细粒度权限**：知识库按学科/年级分权，操作审批流与二次确认。
5. **SSO/企业微信后台登录**：对接企业身份源，替代账号名+密码。
6. **操作风控**：异常登录地/频次告警、敏感操作双人复核。

---

文档说明：

1. 完全对齐《错题管理模块-详细落地实现方案（MVP）》文档格式、术语与章节结构（职责/清单/目录/数据模型/流程/接口/风险/错误码/边界/速查表/迭代）；
2. 后台权限模块本质为**全局运营能力**，据此明确偏离玩家 ECS 模块范式——落地为独立 `nodes/admin` HTTP 节点（gin + JSON REST），与 `nodes/web` 同构，并通过双 Token 体系（管理员 Token 与玩家 Token 独立结构/密钥）实现强隔离；
3. 复用既有数据源：`user_dialogue_msg`（日志排查）、`user_mistake_book`（学情统计）以**只读**方式由 admin 节点自建 DAO 直连同一 MongoDB 消费，规避跨节点 import 耦合；新增标记独立建表 `dialogue_msg_flag` 不侵入 logic 节点对话表；
4. 知识库向量化依赖新增基建 `internal/vector`（Qdrant REST 客户端 + Embedder 接口 + Mock），MVP 经 REST 接入，避免引入重型依赖；
5. 风险点统一采用「风险点 + 规避方案」格式，重点覆盖防非法访问、防越权（RBAC）、上传安全、防注入、审计可追溯五大维度；
6. 错误码（62001 段）、GlobalConst（1301 段）与现有对话/错题模块错开，统一经 ETConfigExporter 导出。

---

**修订记录（review 后补强）**：经代码一致性 review，本次补充以下落地点，避免开发卡壳与设计歧义：

- **3.1 节点装配与启动**：明确新增 `nodes/admin` 节点需三处改动——`admin.go` 的 `Run` 入口、`nodes/main.go` 的 `adminCommand()` CLI 命令（对齐现有 center/web 命令范式）、`config/Json/config.json` 的 `node.admin` 注册 + `admin_log` logger；并给出启动命令。
- **MongoDB 库名显式化**：admin 节点直连的库名明确为 `cherry_server02`（与 logic/center 的 `db.go` 硬编码一致），避免连错库/双写。
- **5.6 初始超级管理员引导（Bootstrap）**：新增 fail-closed 的环境变量引导机制（`ADMIN_BOOTSTRAP_ACCOUNT/PASSWORD/FORCE`），解决"首超管来源"缺失问题，并给出一次性 CLI 备选方案。
- **8.7 新增依赖与基建清单**：列出 bcrypt / PDF / DOCX 解析库（及 Qdrant·Embedding 走 REST 免依赖），明确开发前须 `go get`。
- **错误码体系说明**：明确 admin 沿用 `config.ErrorCode`（62001 段），不混用 `internal/code` 低号段。
- **跨模块向量契约（8.5）**：将"入库与 RAG 检索 embedding 模型/维度必须一致"升级为强约束，纳入部署登记。
- **B 类设计点已拍板**：① 全局错题统计**统一归 admin 节点**，logic 节点 `MBSS_GLOBAL` 须移除或补 admin 校验（见 5.7，当前存在玩家越权缺口，上线前必改）；② 后台业务**维持独立 `nodes/admin` 节点**方案（物理隔离最强）。据此新增 5.7 收敛与越权修复指引。

- **打磨项（第二轮 review 补全）**：① 错误码 62017 `RateLimited` 标注为 MVP 预留（当前登录防爆破走失败计数锁定，未启用独立限流）；② 3.1 补充 `admin_app_key` 启动期注入 `auth` 包变量说明（密钥源自环境变量，禁止硬编码）；③ 8.6 新增部署约束：goburrow/cache 黑名单为进程内，admin 节点 MVP 单实例，多实例须换 Redis/共享存储；④ 3.1 注明 `logic_db_1` 连接参数定义在各 cherry profile 内（非 config.json 顶层）；⑤ 5.5 修正平台概览「用户数」：`user_bind` 实为 center 节点 GORM 管理的 **SQL 表**（非 MongoDB），admin 节点不直连，用户数建议经 center RPC 获取或 MVP 暂不从概览统计；⑥ 顺手修正 `nodes/main.go` 的 `--path` 默认值（`../../config/cluster.json` → `../../config/Json/config.json`，旧文件名已废弃，与现有节点命令 UsageText 同步更正）。

- **第三轮代码一致性 review 补全**：对照真实 cherry 项目代码逐行核实验证，修正文档中所有 cherry API/工程范式对不上现有代码的问题：
  - **cherry API 硬伤**：`cherry.NewApp(profileFilePath, nodeID, cherry.DevelopMode)` 不存在，改为全项目统一的 `cherry.Configure(profileFilePath, nodeID, false, cherry.Cluster)`（见 `web.go:17` / `center.go:14` / `logic.go:29` 佐证）；
  - **db_id_list 无效配置**：cherry 框架全项目零消费 `db_id_list`，`logic/db/component.go` 和 `center/db/component.go` 均直接从 `App().Settings().GetString("mongo_uri", uri)` 读取，admin `__settings__` 改为直接填 `mongo_uri` / `mongo_database`；
  - **admin.go 漏注册 db 组件**：admin 节点架构上更像 center（直连 MongoDB）而非 web（HTTP 网关），补 `app.Register(adminDb.New())` 并给出 `admin_db.Component` 完整 Init 示例；同时修复 import 漏 `os` 和 `auth`；
  - **中间件 gin.Context → cherryGin.Context**：`internal/code.RenderResult` 签名是 `*cherryGin.Context`，原生 gin.Context 传不进去，修正中间件/RequirePermission 参数类型并加行内注释说明原因；
  - **AdminToken 与玩家 token 范式对齐**：合并 auth 代码块为单个完整 Go 文件（import 放 package auth 之后），复用 `cherryCrypto.MD5/Base64Encode/Base64DecodeBytes` 和 `cherryTime.Now()`，字段名 `json:"tt"` → `json:"timestamp"`（对齐玩家 token），补全 `NewAdminToken/BuildHash/Sign/IsExpire/Validate/ToBase64/Decode` 全部方法实现；
  - **bootstrap 去掉 profile.json 备选**：cherry 项目无独立 profile.json，cherry.Configure 读取的即 `config/Json/config.json` 且其中无 admin_bootstrap 段，仅保留环境变量方式；
  - **dialogue_msg_flag MVP 单类型约束**：补充唯一索引 `{msgId:1}` 意味着单条消息仅标记一种类型（HALLUCINATION 优先），重复标记返回专用冲突码；
  - **Subject 枚举来源明确**：优先复用 pb 包现有枚举，暂无可复用则 `AdminSubjectMath = 1` 占位，后续迁移；
  - **MBSS_GLOBAL 从二选一改为必须修复**：admin MVP 已提供全局统计接口，玩家侧无鉴权分支等于留旁路，改为 admin 上线前置 gate；MVP 边界加 "✅ 前置安全修复" 条目，明确此修复不属于 admin 代码但不做则 admin 上线后仍有漏洞。
