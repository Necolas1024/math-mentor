# 学情画像模块\-详细落地实现方案（MVP）

**适配节点**：Logic 业务节点

**技术栈**：Golang、MongoDB、Go原生内存缓存（无Redis）

**模块定位**：全局用户学情数据底座，为AI智能体分层答疑、个性化讲解、精准错题复习提供结构化用户画像数据支撑，是项目差异化教学的核心依赖模块。

# 一、模块核心职责

服务端采集用户首次登录的学情问卷数据，经过参数校验、结构化解析、标签归一化、画像规则计算后，生成**用户专属精细化学情画像**并持久化存储。统一对外提供学情查询、学情更新能力，支撑前端个人中心展示、AI智能体问答上下文适配，实现基于用户真实学情的分层答疑与精准复习能力。

**核心约束**：用户问卷填写状态、学情数据合法性、数据读写权限 **全部由服务端唯一判定**，前端无任何判断权限。

# 二、核心功能清单

- 首次登录学情问卷数据提交、强校验、结构化入库

- 用户学情画像数据查询（AI接口调用 \+ 前端个人中心复用）

- 学情数据更新（预留迭代能力，支持后期问卷重填、画像迭代）

- 学情标签结构化归一化存储：年级、复习阶段、分数区间、分模块薄弱点、模块独立学习痛点

- 独立画像计算器：统一问卷数据规整、标签映射、学情等级计算业务规则

# 三、Go项目模块包结构（工程化目录）

整体归属：`nodes/logic/module/studyprofile`（与现有 inventory/player 模块同级，统一受 IPlayerModule 接口约束）

**模块注册约束**：本模块必须实现 `nodes/logic/module/player/actor_player.go` 中定义的 `IPlayerModule` 接口（`Name()` / `MountToEntity()` / `FlushDirty()` / `RegisterHandlers()`），并加入 `playerModules` 切片，由玩家进入游戏时自动挂载。

```
nodes/
└── logic/
    ├── db/                          // 已有公共层（MongoDB连接、goburrow/cache实例）
    │   ├── cache.go                 // ← 新增 studyProfileCache 实例，复用 goburrow/cache
    │   ├── db.go                    // 已有 mongoClient / mongoCtx() / collection()
    │   └── study_profile_dao.go     // 【新增】MongoDB 读写 + StudyProfileTable 领域模型定义 + ensureIndexes
    └── module/
        ├── player/
        │   └── actor_player.go       // ← 新增 studyprofile.Sys 到 playerModules 切片
        └── studyprofile/            // 【新增】学情画像业务模块
            ├── handler.go            // 路由注册：RegisterHandlers 实现
            ├── component.go          // ECS 组件：StudyProfileComponent
            ├── model.go              // Go 枚举常量（Grade/StudyStage/ScoreLevel/MasteryLevel）+ RawQuestionnaireData 入参结构
            └── calculator/
                └── profile_calc.go  // 【核心】纯规则层：接收 RawQuestionnaireData，输出 *db.StudyProfileTable
```

**import path 统一前缀**：`github.com/Necolas1024/math-mentor/...`（与 go.mod 一致）

**包职责拆分**

- **profile_calc\.go（画像计算器）**：纯业务规则层，不操作DB、不操作缓存，接收 `*studyprofile.RawQuestionnaireData`，输出 `*db.StudyProfileTable`。负责原始问卷数据清洗、标签校验、学情等级计算、结构化数据规整。

- **db/study_profile_dao\.go**：db 包内部实现，持有 `mongoClient` 连接，对外暴露 `LoadStudyProfileByUIDFromDB` / `SaveStudyProfileToDB`，并定义 `StudyProfileTable` / `StudyModuleProfile` 对外领域模型（避免循环依赖）。

- **db/cache.go**：新增 `studyProfileCache`（复用 goburrow/cache，WithExpireAfterAccess 统一过期策略）。

- **component.go**：包含 `StudyProfileComponent`（ECS 纯数据容器）+ `var Sys = &StudyProfileSys{}`（全局单例，实现 IPlayerModule）。

  ```go
  // nodes/logic/module/studyprofile/component.go
  package studyprofile

  import (
      "errors"
      "github.com/Necolas1024/math-mentor/internal/ecs"
      "github.com/Necolas1024/math-mentor/nodes/logic/db"
  )

  // Sys 学情画像模块全局单例，实现 IPlayerModule
  var Sys = &StudyProfileSys{}

  type StudyProfileSys struct{}

  func (s *StudyProfileSys) Name() string { return "StudyProfile" }

  // MountToEntity 挂载组件：ECS 参数是 playerId，学情画像按 uid 存储
  // 所以必须先通过 db.GetPlayerTable(playerId) 拿到 UID
  func (s *StudyProfileSys) MountToEntity(entity *ecs.Entity, playerId int64) error {
      pt, found := db.GetPlayerTable(playerId)
      if !found { return errors.New("player not found") }
      uid := pt.UID
      comp := NewStudyProfileComponent(uid)
      entity.AddComponent(comp)
      // 预加载：db.GetStudyProfileTable(uid)
      return nil
  }

  func (s *StudyProfileSys) FlushDirty(playerId int64, entity *ecs.Entity) error {
      // 玩家下线时落地脏数据：StudyProfileComponent → SaveStudyProfileToDB + 清缓存
      return nil
  }

  func (s *StudyProfileSys) RegisterHandlers(actor ecs.IEntityActor, register func(string, interface{})) {
      // 4 个 handler：studyProfileStatus / studyProfileSubmit / studyProfileGet / studyProfileUpdate
  }
  ```

- **playerModules 注册**（`nodes/logic/module/player/actor_player.go:44-46`）：

  ```go
  var playerModules = []IPlayerModule{
      inventory.Sys,
      studyprofile.Sys,  // ← 新增
  }
  ```

# 四、数据模型设计（Go结构体 \+ MongoDB集合）

## 4\.1 MongoDB 集合信息

集合名称：`user_study_profile`

唯一索引：`uid`（保证单用户唯一学情档案）

### DAO 层工程约定（与 player_dao\.go 完全对齐）

遵循项目 `nodes/logic/db/player_dao.go` 的三层模式，**不新建独立 package**，直接在 `nodes/logic/db/study_profile_dao.go` 中实现：

```go
// nodes/logic/db/study_profile_dao.go
package db

const studyProfileCollectionName = "user_study_profile"

// ======== 内部 doc：仅用于 BSON 序列化，私有不对外 ========

type studyProfileDoc struct {
	UID              int64            `bson:"uid"`
	Grade            string           `bson:"grade"`
	StudyStage       string           `bson:"study_stage"`
	ScoreLevel       string           `bson:"score_level"`
	GlobalPainPoints []string         `bson:"global_pain_points"`
	ModuleList       []studyModuleDoc `bson:"module_list"`
	CreateTime       int64            `bson:"create_time"`
	UpdateTime       int64            `bson:"update_time"`
}

type studyModuleDoc struct {
	ModuleName   string   `bson:"module_name"`
	MasteryLevel string   `bson:"mastery_level"`
	PainPoints   []string `bson:"pain_points"`
}

// ======== 对外领域模型：定义在 db 包内（像 PlayerTable 一样）=======
// 关键：db 包不 import 任何业务模块，所以领域模型必须自包含

type StudyProfileTable struct {
	UID              int64                `json:"uid"`
	Grade            string               `json:"grade"`
	StudyStage       string               `json:"studyStage"`
	ScoreLevel       string               `json:"scoreLevel"`
	GlobalPainPoints []string             `json:"globalPainPoints"`
	ModuleList       []StudyModuleProfile `json:"moduleList"`
	CreateTime       int64                `json:"createTime"`
	UpdateTime       int64                `json:"updateTime"`
}

type StudyModuleProfile struct {
	ModuleName   string   `json:"moduleName"`
	MasteryLevel string   `json:"masteryLevel"`
	PainPoints   []string `json:"painPoints"`
}

// ======== doc ⇄ Table 转换 ========

func docToStudyProfileTable(doc *studyProfileDoc) *StudyProfileTable { ... }
func tableToStudyProfileDoc(t *StudyProfileTable) *studyProfileDoc { ... }

// ======== Get / Load / Save（模式同 player_table.go + player_dao.go）=======
// 关键：函数签名只引用 db 包自己定义的类型，不 import studyprofile

// GetStudyProfileTable 业务查询入口：缓存优先 + DB 兜底 + 回填缓存
// 模式同 GetPlayerTable(playerId)（player_table.go:132-149）
// studyprofile 业务模块应调用此函数，而非直接调 LoadStudyProfileByUIDFromDB
func GetStudyProfileTable(uid int64) (*StudyProfileTable, bool) {
	val, found := studyProfileCache.GetIfPresent(uid)
	if found {
		return val.(*StudyProfileTable), true
	}
	// 缓存未命中 → 查 DB → 回填缓存
	if mongoClient != nil {
		if t, err := LoadStudyProfileByUIDFromDB(uid); err == nil && t != nil {
			studyProfileCache.Put(uid, t)
			return t, true
		}
	}
	return nil, false
}

func LoadStudyProfileByUIDFromDB(uid int64) (*StudyProfileTable, error) {
	// mongoClient == nil 判断（同 player_dao.go:30）
	// FindOne → Decode 到 studyProfileDoc → docToStudyProfileTable
	// 无记录返回 nil, nil（同 player_dao.go:38-39）
}

func SaveStudyProfileToDB(t *StudyProfileTable) error {
	// tableToStudyProfileDoc → UpdateOne with upsert
}

// ======== 索引注册（init 自动执行）=======

func ensureStudyProfileIndexes() {
	// 注册 uid 唯一索引
}

func init() {
	addOnload(ensureStudyProfileIndexes)
}
```

> **为什么不在 studyprofile 模块内部做 DB 读写？** 因为现有约定是 `nodes/logic/db/` 包统一持有 `mongoClient`、`collection()`、`addOnload()` 等基础能力（见 `nodes/logic/db/db.go`），业务模块通过调用 db 包的函数完成持久化。这样索引管理、连接池、错误处理都集中在 db 包，业务模块不需要关心。

## 4\.2 Go 核心数据模型（studyprofile/model.go）

> **模型分层说明**：对外存储模型 `db.StudyProfileTable` 定义在 `nodes/logic/db/study_profile_dao.go`（db 包），studyprofile 模块只负责枚举常量和原始问卷入参结构，避免 db→业务模块循环依赖。
>
> **类型对齐**：UID `int64`，时间字段 `CreateTime int64` + `UpdateTime int64`（毫秒时间戳，两字段类型对称一致）

```go
package studyprofile

// 全局学情枚举（calculator 归一化时的目标值）
type Grade string
const (
	GradeSenior1 Grade = "高一"
	GradeSenior2 Grade = "高二"
	GradeSenior3 Grade = "高三"
)

type StudyStage string
const (
	StageNewLearn     StudyStage = "新课学习"
	StageFirstReview  StudyStage = "一轮复习"
	StageSecondReview StudyStage = "二轮复习"
	StageSprint       StudyStage = "冲刺刷题"
)

type ScoreLevel string
const (
	ScoreBelow60  ScoreLevel = "60以下"
	Score60To90   ScoreLevel = "60-90"
	Score90To120  ScoreLevel = "90-120"
	Score120To150 ScoreLevel = "120-150"
)

type MasteryLevel string
const (
	LevelWeak    MasteryLevel = "薄弱"
	LevelNormal  MasteryLevel = "一般"
	LevelSkilled MasteryLevel = "熟练"
)

// RawQuestionnaireData 前端原始问卷数据（入参模型，未经清洗）
// calculator 接收此结构，输出 *db.StudyProfileTable
type RawQuestionnaireData struct {
	Grade            string                   `json:"grade"`             // 前端传入的原始年级文本
	StudyStage       string                   `json:"study_stage"`       // 前端传入的原始复习阶段文本
	ScoreLevel       string                   `json:"score_level"`       // 前端传入的原始分数区间文本
	GlobalPainPoints []string                 `json:"global_pain_points"` // 全局痛点
	RawModules       []RawModuleQuestionnaire `json:"modules"`           // 各模块原始问卷数据
}

// RawModuleQuestionnaire 单个模块的原始问卷
type RawModuleQuestionnaire struct {
	ModuleName   string   `json:"module_name"`
	MasteryLevel string   `json:"mastery_level"`
	PainPoints   []string `json:"pain_points"`
}
```

# 五、核心业务流程

## 5\.1 整体业务链路

用户登录 \-\> 前端调用【学情状态查询接口】 \-\> 服务端判断是否存在画像数据 \-\> 无数据则跳转问卷 \-\> 问卷提交 \-\> 服务端参数校验 \-\> **profile_calc 画像计算器规整计算** \-\> 结构化入库 \-\> 写入本地缓存 \-\> 对外提供查询与AI适配能力

## 5\.2 问卷提交核心执行步骤

1. 权限校验：校验用户登录态、Token合法性

2. 状态校验：查询UID档案，存在则拦截重复提交

3. 入参强校验：非空、枚举合法、模块与痛点匹配校验

4. 画像计算：调用 `profile_calc.go` 完成数据归一化、标签清洗、等级规整

5. 数据入库：组装标准模型写入MongoDB

6. 缓存写入：写入本地内存缓存，提升后续查询性能

## 5\.3 AI适配查询流程

1. AI问答请求携带UID

2. 优先读取Logic本地内存缓存

3. 缓存未命中则查询MongoDB，回填缓存

4. 根据题目所属模块，匹配对应模块掌握度、模块痛点、全局痛点

5. 组装个性化Prompt，实现分层答疑

# 六、画像计算器（profile_calc\.go）核心业务规则

该文件为**纯规则层**，所有学情规整、标签标准化、数据清洗统一收敛在此，避免业务逻辑分散。

## 6\.1 核心能力

- 原始问卷脏数据清洗：去除空值、去重、剔除非法字符

- 枚举值强制归一化：统一前端传入不规则文本为后端标准枚举

- 模块学情校验：保证每个模块必有掌握度、必有痛点，杜绝空数据

- **结构化组装**：输出标准 `*db.StudyProfileTable` 模型

## 6\.2 核心方法定义

```go
package calculator

import (
	"github.com/Necolas1024/math-mentor/nodes/logic/db"
	"github.com/Necolas1024/math-mentor/nodes/logic/module/studyprofile"
)

// CalcProfileByQuestionnaire 问卷数据 => 标准学情画像
// 纯计算、无DB、无缓存、无鉴权
// uid 使用 int64，与 session.Uid / PlayerTable.UID 保持一致
// 输出 *db.StudyProfileTable（定义在 db 包内，避免循环依赖）
func CalcProfileByQuestionnaire(uid int64, raw *studyprofile.RawQuestionnaireData) (*db.StudyProfileTable, error) {
	// 1. 清洗全局字段：去空值、去重、剔除非法字符
	// 2. 归一化枚举字段：Grade / StudyStage / ScoreLevel / MasteryLevel 强制映射为字符串存到 db.StudyProfileTable
	// 3. 校验并规整每个模块的掌握度、痛点（禁止空模块、空痛点）
	// 4. 时间填充：CreateTime = time.Now().UnixMilli(), UpdateTime = 同上（新建时两者相同）
	// 5. 返回 *db.StudyProfileTable
}
```

# 七、接口定义（MVP 4个核心接口）

## 7\.0 Proto 协议定义（新增文件）

**新建文件**：`internal/protocol/msg_study_profile.proto`，遵循现有 `msg_player.proto` 风格：

- 属性名驼峰小写开头
- 枚举值驼峰大写开头
- `option go_package = "/pb";`（与现有一致）

```proto
syntax = "proto3";
option go_package = "/pb";
package pb;

// ====== 学情画像枚举 ======

enum StudyGrade {
	SG_None = 0;
	SG_Senior1 = 1;  // 高一
	SG_Senior2 = 2;  // 高二
	SG_Senior3 = 3;  // 高三
}

enum StudyStage {
	SS_None = 0;
	SS_NewLearn = 1;      // 新课学习
	SS_FirstReview = 2;   // 一轮复习
	SS_SecondReview = 3;  // 二轮复习
	SS_Sprint = 4;        // 冲刺刷题
}

enum ScoreLevel {
	SL_None = 0;
	SL_Below60 = 1;   // 60以下
	SL_60To90 = 2;    // 60-90
	SL_90To120 = 3;   // 90-120
	SL_120To150 = 4;  // 120-150
}

enum MasteryLevel {
	ML_None = 0;
	ML_Weak = 1;    // 薄弱
	ML_Normal = 2;  // 一般
	ML_Skilled = 3; // 熟练
}

// ====== 问卷原始数据（提交入参）=======
// 注：请求和响应统一使用 Proto 枚举类型，保持 API 一致
// Handler 层**双向转换职责**：
// 请求方向：pb 枚举（StudyGrade/StudyStage/ScoreLevel/MasteryLevel）→ string（传给 calculator 的 RawQuestionnaireData）
// 响应方向：StudyProfileTable 的 string 字段 → pb 枚举（填到 StudyProfile 响应消息）
// calculator 内部始终用 string 做归一化校验，Proto 枚举只在通信层使用

message RawModuleQuestionnaire {
	string moduleName = 1;
	MasteryLevel masteryLevel = 2;  // ← 枚举
	repeated string painPoints = 3;
}

message StudyProfileSubmitRequest {
	StudyGrade grade = 1;           // ← 枚举
	StudyStage studyStage = 2;      // ← 枚举
	ScoreLevel scoreLevel = 3;      // ← 枚举
	repeated string globalPainPoints = 4;
	repeated RawModuleQuestionnaire modules = 5;
}

// ====== 学情画像查询响应 ======

message ModuleProfile {
	string moduleName = 1;
	MasteryLevel masteryLevel = 2;
	repeated string painPoints = 3;
}

message StudyProfile {
	int64 uid = 1;
	StudyGrade grade = 2;
	StudyStage studyStage = 3;
	ScoreLevel scoreLevel = 4;
	repeated string globalPainPoints = 5;
	repeated ModuleProfile moduleList = 6;
	int64 createTime = 7;
	int64 updateTime = 8;
}

// ====== 接口请求/响应 ======

// 7.1 学情状态查询
message StudyProfileStatusRequest {
	// 空即可，UID 由 session.Uid 自动注入
}

message StudyProfileStatusResponse {
	bool hasSubmitted = 1;  // 是否已填写问卷
}

// 7.2 问卷提交
message StudyProfileSubmitResponse {
	StudyProfile profile = 1;  // 返回生成的画像
}

// 7.3 学情画像查询
message StudyProfileGetRequest {
	// 空即可，UID 由 session.Uid 自动注入
}

message StudyProfileGetResponse {
	StudyProfile profile = 1;
}

// 7.4 学情数据更新（预留）
message StudyProfileUpdateRequest {
	StudyGrade grade = 1;           // ← 枚举
	StudyStage studyStage = 2;      // ← 枚举
	ScoreLevel scoreLevel = 3;      // ← 枚举
	repeated string globalPainPoints = 4;
	repeated RawModuleQuestionnaire modules = 5;
}

message StudyProfileUpdateResponse {
	StudyProfile profile = 1;
}
```

**编译**：执行项目现有脚本 `build_go_protocol.bat` 重新生成 `internal/pb/` 下的 Go 文件。

## 7\.1 学情状态查询接口

**用途**：服务端判定用户是否需要填写问卷，前端无条件依赖该接口展示页面

请求：UID \+ Token鉴权

返回：已填写/未填写

## 7\.2 问卷提交接口

**用途**：首次问卷提交、生成初始学情画像

核心逻辑：状态防重 \+ 参数校验 \+ calculator计算 \+ 入库 \+ 缓存写入

## 7\.3 学情画像查询接口

**用途**：个人中心展示 \+ AI问答动态获取学情

核心逻辑：缓存优先、DB兜底、统一结构化返回

## 7\.4 学情数据更新接口（预留）

**用途**：后期迭代问卷重填、学情修正

核心逻辑：更新DB \+ 强制清缓存，保证数据一致

# 八、关键设计要点 \& 风险控制

## 8\.1 权限控制

- 所有接口必须携带合法Token，统一鉴权拦截

- 用户只能读写自己UID的学情数据，禁止跨UID越权查询、修改

- 问卷提交状态**仅服务端判定**，前端无权限缓存、无权限自主判断

## 8\.2 数据校验（防脏数据核心策略）

- **枚举强校验**：年级、阶段、分数等级、掌握度全部后端枚举校验，非法值直接拦截

- **模块数据完整性校验**：每个薄弱模块必须同时存在掌握度\+痛点列表，禁止空模块、空痛点

- **防重复提交**：基于DB唯一索引\+业务状态双重拦截，杜绝重复建档

- **内容清洗**：所有文本痛点自动去重、过滤特殊字符、限制长度，防止恶意脏数据入库

- **结构化强制归一化**：前端原始数据不直接入库，必须经过 profile_calc 规整后才可落地

## 8\.3 缓存策略（复用 goburrow/cache，与现有模块完全一致）

> **现有约定**：`nodes/logic/db/cache.go` 已引入 `github.com/goburrow/cache`，uidCache / playerTableCache / playerNameCache 统一使用 `cache.WithExpireAfterAccess(60*time.Minute)` 过期策略。学情画像缓存直接在该文件追加。
>
> **配置来源**：通过 `internal/config` 包的 GlobalConstCfg 配置表读取（与 Inventory 背包容量 `GlobalConstInventoryCapacityLimit` 同方案），枚举 ID 已在 `GlobalConst_enum.go` 中预定义：
> - `GlobalConstStudyProfileCacheLimit = 1001`（最大条目数，-1 表示无上限）
> - `GlobalConstStudyProfileCacheExpireTime = 1002`（过期时间，单位分钟）

#### cache.go 新增缓存实例 + 初始化函数

```go
// nodes/logic/db/cache.go
package db

import (
	"time"

	"github.com/goburrow/cache"
	"github.com/Necolas1024/math-mentor/internal/config"  // ← 新增：读取 GlobalConstCfg
)

var (
	// uidCache / playerTableCache / playerNameCache — 保持不变

	// studyProfileCache 学情画像缓存 key:uid(int64), value:*db.StudyProfileTable
	// 配置从 GlobalConstCfg 1001 / 1002 读取，配置表由 Excel 导出，启动时加载
	studyProfileCache cache.Cache
)

// InitStudyProfileCache 延迟初始化，在 db.Component.Init() 中调用
// 配置表在游戏服启动时已加载完成，可安全读取
func InitStudyProfileCache() {
	cfgMaxSize, _ := config.GetGlobalConstCfg(config.GlobalConstStudyProfileCacheLimit)
	cfgExpire, _ := config.GetGlobalConstCfg(config.GlobalConstStudyProfileCacheExpireTime)
	maxSize := cfgMaxSize.DefaultValue   // 配表中 -1 = 无上限
	expireMin := cfgExpire.DefaultValue  // 配表中单位：分钟
	if expireMin <= 0 {
		expireMin = 60  // 兜底：配表没配时默认 60 分钟，与现有三个缓存一致
	}
	studyProfileCache = cache.New(
		cache.WithMaximumSize(maxSize),
		cache.WithExpireAfterAccess(time.Duration(expireMin)*time.Minute),
	)
}
```

#### 在 db.Component.Init() 中注入

```go
// nodes/logic/db/component.go
func (c *Component) Init() {
	uri := "mongodb://127.0.0.1:27017"
	database := mongoDatabaseName
	if c.App() != nil {
		if settings := c.App().Settings(); settings != nil {
			uri = settings.GetString("mongo_uri", uri)
			database = settings.GetString("mongo_database", database)
		}
	}
	InitStudyProfileCache()  // ← 新增（配置表已加载，直接调）
	if err := connectMongoDB(uri, database); err != nil {
		cherryLogger.Warnf("[GameDB] MongoDB connect fail: %v (continue without DB)", err)
	}
}
```

#### GlobalConst 配表数据（策划在 Excel 中配置后导出）

| ID | 枚举名 | DefaultValue | 说明 |
|----|--------|-------------|------|
| 1001 | GlobalConstStudyProfileCacheLimit | -1 | 最大缓存条目数，-1 无上限 |
| 1002 | GlobalConstStudyProfileCacheExpireTime | 60 | 访问过期时间，单位分钟 |

- **缓存Key**：`uid`（int64，与现有 uidCache 键类型一致）
- **缓存内容**：完整结构化学情画像 `*db.StudyProfileTable`
- **更新策略**：数据更新/重填/修改 主动 `studyProfileCache.Invalidate(uid)`
- **击穿兜底**：缓存未命中 → 查询 MongoDB → 回填缓存（GetStudyProfileTable 内完成，模式同 player_table.go:132-149）
- **架构安全**：ET 框架 UID 分片绑定单一 Logic 节点，缓存无跨节点丢失问题，无需 Redis

## 8\.4 核心设计优势与风险规避

- **业务收敛**：所有学情规则收敛在 profile_calc\.go，规则统一、迭代方便、无散落逻辑

- **数据解耦**：前端原始问卷数据与存储模型解耦，前端改版不影响底层存储结构

- **精准适配风险规避**：分模块独立痛点设计，彻底解决全局单一痛点无法适配多模块答疑的问题

- **数据不一致风险规避**：写DB必清缓存、读请求缓存优先，最终一致性可控

- **脏数据风险规避**：多层校验\+计算器归一化双重防护，杜绝非法数据落地

# 九、MVP 功能边界

- ✅ 实现：问卷状态服务端判定、首次提交建档、结构化画像计算、缓存优化、AI分层适配、预留更新接口、权限与数据校验防护

- ❌ 不实现：AI动态自动更新学情、多次自由重填问卷、学情统计报表、可视化画像

# 十、工程约定对齐速查表

| 原文档问题                                | 修正后                                                                                                                       | 参考现有代码                                                                   |
| ----------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `UID string`                              | `UID int64`                                                                                                                  | `actor_player.go:27`, `player_dao.go:17`                                       |
| `logic/service/studyprofile/`             | `nodes/logic/module/studyprofile/`                                                                                           | `nodes/logic/module/inventory/`                                                |
| 无 IPlayerModule 约束                     | 必须实现 `Name/MountToEntity/FlushDirty/RegisterHandlers`，加入 `playerModules`                                              | `actor_player.go:34-46`                                                        |
| 无 Proto 定义                             | 新建 `internal/protocol/msg_study_profile.proto`                                                                             | `internal/protocol/msg_player.proto`                                           |
| 缓存库未定                                | `goburrow/cache`, `WithExpireAfterAccess(60*time.Minute)`                                                                    | `nodes/logic/db/cache.go:7-26`                                                 |
| `CreateTime string` / `UpdateTime string` | `CreateTime int64` / `UpdateTime int64`（毫秒时间戳，两字段类型对称一致）                                                    | `player_table.go:26`（CreateTime 模式）                                        |
| DAO 模式未定                              | 内部 doc + 外部 Table + ensureIndexes + init() + db 包统一持有 mongoClient；**StudyProfileTable 定义在 db 包内**避免循环依赖 | `player_dao.go:14-27,95-113`, `inventory_dao.go:63`（循环依赖注释）            |
| import path `math-mentor/...`             | `github.com/Necolas1024/math-mentor/...`                                                                                     | `go.mod:1`                                                                     |
| `RawQuestionnaireData` 未定义             | 补充完整结构体定义（仅入参枚举 + 原始模块列表）                                                                              | —                                                                              |
| 循环依赖风险（db import studyprofile）    | **致命修正**：StudyProfileTable 定义在 db 包内，calculator 输出 `*db.StudyProfileTable`，与 PlayerTable 同模式               | `player_table.go`（Table 定义在 db 包）, `inventory_dao.go:63`（循环依赖注释） |
| 缺 GetStudyProfileTable 带缓存入口        | db 包新增 `GetStudyProfileTable(uid)`，模式同 `GetPlayerTable`（缓存优先+DB兜底+回填）                                     | `player_table.go:132-149`                                                      |
| 缺 studyprofile.Sys 单例 + playerModules 注册 | 模块必须有 `var Sys = &StudyProfileSys{}` 实现 IPlayerModule，加入 playerModules 切片                                       | `actor_player.go:44-46`                                                        |
| MountToEntity 给的是 playerId（画像按 uid 存储） | MountToEntity 内部先 `db.GetPlayerTable(playerId).UID` 拿到 uid 再用                                                    | `actor_player.go:36`                                                          |
| 缓存配置来源                              | 从 GlobalConstCfg 1001/1002 读取（枚举已在 `GlobalConst_enum.go` 预定义），cache.go 需 import config 包                      | `GlobalConst_enum.go:20-21`, `InventoryComponent.go:65`                        |
