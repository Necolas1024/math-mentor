# 错题管理模块-详细落地实现方案（MVP）

**适配节点**：Logic 业务节点

**技术栈**：Golang、MongoDB、Go原生内存缓存（无Redis）

**模块定位**：用户错题数据底座，负责错题归档、自动标签匹配与错题数据管理，为前端错题复盘、学情薄弱点统计提供结构化错题数据支撑，并持续向用户学情画像同步错题标签与薄弱知识点，为后续智能复习计划迭代预留数据基础。

# 一、模块核心职责

服务端接收用户「将对话题目加入错题本」「手动校正标签」「删除错题」等请求，完成参数校验、错题结构化组装、自动标签匹配后持久化存储。统一对外提供错题录入、错题列表分页与标签筛选、错题详情查询、错题单条删除、错题标签校正、错题标签分布统计能力；为前端错题本页面、学情薄弱点看板提供数据；将错题标签与关联知识点增量同步至用户学情画像，持续更新薄弱知识点画像。

**核心约束**：错题录入合法性、自动标签匹配、删除/统计操作权限 **全部由服务端唯一判定**，前端无任何业务判断权限。

1. 对话题目加入错题本时，无论来源是 AI 对话还是手动录入，必须全量落库，用于用户复盘、学情统计、智能复习迭代。
2. MVP 阶段错题记录采用**软删除机制，禁止物理删除原始数据**，保证学习行为数据可追溯。
3. 错题标签严格限定在 5 类固定标签内，禁止写入非法标签值产生脏数据。

# 二、核心功能清单

- 对话题目手动加入错题本，错题数据强校验、结构化入库（关联对话ID）
- 错题自动打标签（5 类固定标签：概念不清 / 公式记错 / 审题失误 / 计算错误 / 题型模型不会），支持用户手动校正
- 错题列表分页查询，支持按单个 / 多个错题标签筛选错题
- 错题详情查询（原题、用户作答、AI解析、标签、关联对话）
- 错题单条删除（软删除）
- 错题标签校正（用户修改错题的错题标签）
- 错题数据统计汇总：单用户错题标签分布、全局错题标签分布
- 错题标签与关联知识点增量同步至用户学情画像，更新薄弱知识点数据

# 三、Go项目模块包结构（工程化目录）

整体归属：`nodes/logic/module/mistakebook`（与 inventory / player / studyprofile / dialogue 模块同级，统一受 IPlayerModule 接口约束）

- **模块注册约束**：本模块必须实现 `nodes/logic/module/player/actor_player.go` 中定义的 `IPlayerModule` 接口（`Name()` / `MountToEntity()` / `FlushDirty()` / `RegisterHandlers()`），并加入 `playerModules` 切片，由玩家进入游戏时自动挂载。
  - `MistakeBookSys.Name()` 返回 **`"MistakeBook"`**（驼峰，与 `StudyProfileSys.Name() → "StudyProfile"`、`DialogueSys.Name() → "Dialogue"` 风格一致）
  - `playerModules` 切片新增一行 `mistakebook.Sys`（建议插在 `dialogue.Sys` 之后）

```
nodes/
└── logic/
    ├── db/                          // 已有公共层（MongoDB连接、goburrow/cache实例）
    │   ├── cache.go                 // ← mistakeBookStatCache 变量声明 + InitMistakeBookStatCache() 初始化函数**从此处迁移**（严禁留在 DAO 文件内）
    │   ├── component.go             // ← Component.Init() 中紧接 InitDialogueSessionCache() 之后调用 InitMistakeBookStatCache()
    │   ├── db.go                    // 已有 mongoClient / mongoCtx() / collection()
    │   ├── study_profile_dao.go     // 已有 GetStudyProfileTable / SaveStudyProfileToDB；需新增 SyncMistakeBookWeakPoints 对外方法；**StudyProfileTable 需补 WeakKnowledgePoints + MistakeTagDistribution 字段（跨模块前置依赖）**
    │   ├── dialogue_dao.go          // 已有 LoadDialogueMsgByID(msgID)，错题录入复用拉取对话题目
    │   └── mistakebook_dao.go       // 【新增】MongoDB读写 + MistakeBookTable 领域模型定义 + ensureIndexes；**DAO 文件内不含缓存变量**（缓存必须在 cache.go）
    └── module/
        ├── player/
        │   └── actor_player.go      // ← 新增 mistakebook.Sys 到 playerModules 切片
        └── mistakebook/             // 【新增】错题管理业务模块（与 dialogue / studyprofile 完全对齐，无子包）
            ├── handler.go           // 路由注册：RegisterHandlers 实现
            ├── component.go         // ECS组件：MistakeBookComponent + var Sys = &MistakeBookSys{}（实现 IPlayerModule）
            ├── model.go             // 对外入参出参结构体；**枚举统一引用 pb 包**（pb.MistakeBookTag / pb.MistakeBookSubject），不重复定义
            └── tag_calc.go          // 【核心】标签匹配组件：纯规则层，不操作DB/缓存/网络；内部使用 pb 枚举常量匹配
```

**import path 统一前缀**：`github.com/Necolas1024/math-mentor/...`（与 go.mod 一致）

**包职责拆分**

- **tag_calc.go（标签匹配组件）**：纯规则层，不操作 DB、不操作缓存；接收原题、AI解析、用户作答，输出推荐的错题标签（5 类固定标签子集）。MVP 采用关键词启发式匹配，后续可替换为 AI 模型判定。

- **db/mistakebook_dao.go**：db包内部实现，持有 mongoClient 连接；对外暴露错题创建、分页查询、按标签筛选、详情查询、软删除、标签更新、统计聚合 DAO 方法；定义 `MistakeBookTable` 对外领域模型，避免循环依赖。

- **db/cache.go**：定义 `mistakeBookStatCache` 变量 + `InitMistakeBookStatCache()` 初始化函数（**从此处迁移，严禁留在 DAO 文件内**），复用 goburrow/cache，WithExpireAfterAccess 过期策略，缓存单用户错题标签统计摘要，**不缓存完整错题列表内容**。

- **db/study_profile_dao.go**：新增 `SyncMistakeBookWeakPoints(uid, knowledgeTags, mistakeTags, delta)` 对外方法，由 mistakebook 模块调用完成学情画像薄弱知识点增量同步；mistakebook 业务包不直接 import studyprofile 业务包。

- **component.go**：包含 `MistakeBookComponent`（ECS 纯数据容器）+ `var Sys = &MistakeBookSys{}`（全局单例，实现 IPlayerModule）。

  > `Name() string`：固定返回驼峰 `"MistakeBook"`，与 `StudyProfileSys.Name() → "StudyProfile"`、`DialogueSys.Name() → "Dialogue"` 风格一致。
  > `FlushDirty(entity *ecs.Entity, playerID uint64) error`：
  > 错题记录全部直写 MongoDB，不在 ECS 玩家组件内存缓存完整错题。
  > FlushDirty 仅职责：失效当前用户错题统计本地缓存（`InvalidateMistakeBookStatCache(uid)`）；不做错题落盘。
  > **参数顺序与类型必须严格对齐** `actor_player.go` 中 `IPlayerModule` 接口定义：`(entity *ecs.Entity, playerID uint64)`，playerID 为 uint64 且大写 I。

- **playerModules 注册**（`nodes/logic/module/player/actor_player.go`）：将 `mistakebook.Sys` 加入 `playerModules` 切片，玩家登录自动挂载模块。

# 四、数据模型设计（Go结构体 + MongoDB集合）

## 4.1 MongoDB集合信息

集合1：`user_mistake_book` 用户错题主集合

完整索引清单：

```
集合 user_mistake_book：
1. 唯一索引：{mistakeId:1}
2. 复合索引：{uid:1, createTime:-1}        【用户错题列表分页，按创建时间倒序】
3. 复合索引：{uid:1, mistakeTags:1, createTime:-1} 【按标签筛选 + 时间倒序】
4. 普通索引：{relatedDialogueId:1}         【按对话消息追溯错题来源】
5. 普通索引：{uid:1, knowledgeTags:1}      【按知识点筛选错题】
```

> 索引说明：`mistakeId` 已由第 1 条唯一索引覆盖，按 id 的单点查询（如 `LoadMistakeBookByID` 后归属校验）直接走唯一索引即可，无需再建 `{uid, mistakeId}` 冗余索引，避免无谓的写入开销。

> relatedDialogueId 说明：当用户从对话题目加入错题本时，写入对应的对话消息 msgId，用于回跳对话、溯源原题上下文。
>
> **防重复加入机制**：
> 写入错题前，先按 `{uid, relatedDialogueId, isDeleted:false}` 查询是否已存在该对话题目对应的错题；已存在则直接返回 `ErrorCodeMistakeBookAlreadyAdded`，避免同一对话题目重复归档产生脏数据。
>
> **并发竞态兜底**：DAO 层 `ExistsMistakeBookByDialogue` + `InsertOne` 在极短窗口内存在双请求竞态（两请求同时 CountDocuments 返回 0 后都写入）。MVP 阶段采用"先查询后写入"即可，后续可考虑在 `{uid, relatedDialogueId, isDeleted}` 上建唯一索引做数据库级强约束。

### DAO层工程约定（对齐 dialogue_dao.go、study_profile_dao.go）

遵循项目三层模式，不新建独立 package，直接在 `nodes/logic/db/mistakebook_dao.go` 实现。

- 内部 doc 结构体：仅用于 BSON 序列化，私有不对外；
- 对外领域模型 `MistakeBookTable` 定义在 db 包内；
- doc 与 Table 双向转换函数；
- DAO 方法：错题创建、分页查询、标签筛选查询、详情查询、软删除、标签更新、统计聚合；
- init 函数自动注册集合索引。

#### user_mistake_book（错题主文档）核心字段

| 字段              | 类型                       | 说明                                                                                                                               |
| ----------------- | -------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| MistakeId         | string                     | 错题唯一ID，业务生成                                                                                                               |
| UID               | int64                      | 用户uid                                                                                                                            |
| QuestionContent   | string                     | 错题原题（题目文本 / 题干）                                                                                                        |
| UserAnswer        | string                     | 用户作答内容，手动录入时填写，可空                                                                                                  |
| AiAnalysis        | string                     | AI解析内容（正确答案 / 解题思路 / 错因分析）                                                                                        |
| MistakeTags       | []pb.MistakeBookTag (int32) | 错题标签数组，取值限定 5 类固定标签（底层 BSON 存储为 int32 枚举值）；MVP 每道错题最多 `GlobalConstMistakeBookMaxTagCount` 个       |
| KnowledgeTags     | []string                   | 关联知识点标签数组（学科知识点维度，用于学情薄弱点聚合）                                                                            |
| RelatedDialogueId | string                     | 关联对话消息ID（msgId），无则为空                                                                                                   |
| RelatedSessionId  | string                     | 关联会话ID（sessionId），便于回跳对话                                                                                               |
| Subject           | pb.MistakeBookSubject (int32) | 学科枚举（底层 BSON 存储为 int32）                                                                                                  |
| CreateTime        | int64                      | 创建毫秒时间戳（**由 MongoDB `$currentDate` 写入**，不使用 Go 侧 time.Now()）                                                       |
| IsDeleted         | bool                       | 软删除标记，默认 false                                                                                                              |
| DeleteTime        | int64                      | 软删除毫秒时间戳，未删除为 0；MVP 允许 Go 侧 `time.Now().UnixMilli()` 写入（与 CreateTime 不完全一致，语义上可接受，见 8.2 节说明） |

存储说明：错题独立集合存储，与对话消息集合解耦；同一用户错题通过 uid 维度聚合查询；标签筛选、知识点筛选、对话溯源分别通过独立索引支撑。

## 4.2 Go核心数据模型（mistakebook/model.go）

> 模型分层说明：对外存储模型 `db.MistakeBookTable` 定义在 db 包内（db 包只 import pb + mongo driver，**严禁 import mistakebook 业务包**，规避循环依赖）。mistakebook/model.go 仅定义业务层**对外入参结构体**，枚举类型**统一来源 pb 包**（由 `msg_mistakebook.proto` 定义并编译生成），此处不重复定义枚举常量。
> 设计对齐 `studyprofile/model.go` 既有模式：所有枚举字段直接使用 `pb.*` 枚举类型，参考 `pb.StudyGrade_SG_Senior1`、`pb.InventoryOperateType_OPERATE_USE` 的用法。
> db 包的 `MistakeBookTable` 结构体枚举字段使用 pb 枚举存储（底层 BSON 为 int32），与 `DialogueTable`、`StudyProfileTable` 风格一致。

```go
package mistakebook

import "github.com/Necolas1024/math-mentor/internal/pb"

// ====== 枚举统一来源 pb 包，此处不再重复定义 ======
// 使用方式：pb.MistakeBookTag_MBT_CONCEPT_UNCLEAR / pb.MistakeBookSubject_MBS_MATH
// 注意：protoc-gen-go 原样保留 proto 中的枚举值名（全大写下划线），不会转驼峰；
//       0 值 MBT_NONE 表示"未使用"，白名单校验时必须排除，仅允许 1~5 这 5 类。
// 参考：studyprofile/model.go 注释、InventorySystem.go:25

// MistakeBookAddRaw 从对话题目加入错题本入参
type MistakeBookAddRaw struct {
	RelatedDialogueId string                      `json:"relatedDialogueId"` // 关联对话消息ID，必填
	UserAnswer        string                      `json:"userAnswer"`        // 用户作答，可空
	MistakeTags       []pb.MistakeBookTag         `json:"mistakeTags"`       // 用户校正后的错题标签，可空（空则由系统自动打标）
	KnowledgeTags     []string                    `json:"knowledgeTags"`     // 关联知识点标签，可空
	Subject           pb.MistakeBookSubject       `json:"subject"`
}

// MistakeBookListQuery 错题列表查询入参
type MistakeBookListQuery struct {
	MistakeTags []pb.MistakeBookTag `json:"mistakeTags"` // 按标签筛选，可空（空代表全部）
	Offset      int64                `json:"offset"`
	Limit       int64                `json:"limit"`
}

// MistakeBookTagUpdateRaw 错题标签校正入参
type MistakeBookTagUpdateRaw struct {
	MistakeId       string               `json:"mistakeId"`
	MistakeTags     []pb.MistakeBookTag  `json:"mistakeTags"`     // 校正后的错题标签
	KnowledgeTags   []string             `json:"knowledgeTags"`   // 校正后的知识点标签，可空
}
```

# 五、核心业务流程

## 5.1 整体业务链路

用户从对话题目加入错题本 → 前端调用错题录入接口（携带 relatedDialogueId）→ 服务端鉴权校验 → 校验对话消息归属当前 UID → 复用 `db.LoadDialogueMsgByID` 拉取原题与 AI解析 → 调用标签匹配组件 `tag_calc` 生成推荐标签（用户传了则以其为准）→ 组装错题记录入库（MongoDB `$currentDate` 写 CreateTime）→ 同步错题标签与知识点至学情画像（`db.SyncMistakeBookWeakPoints`）→ 失效当前用户错题统计缓存 → 返回错题详情。

用户查看错题本：前端调用错题列表接口（可带 mistakeTags 筛选）→ 返回分页错题概要；点击查看调用详情接口 → 返回完整错题（原题、作答、AI解析、标签、关联对话）。

用户复盘统计：前端调用统计接口 → 服务端按 uid 聚合或全局聚合错题标签分布 → 返回各标签错题数量与占比。

## 5.2 对话题目加入错题本核心执行步骤

1. 权限校验：校验用户登录态、Token 合法性，校验对话消息归属当前 UID（调用 `db.LoadDialogueMsgByID` 后比对 UID），禁止越权归档他人对话题目。
2. 参数强校验：relatedDialogueId 非空且格式合法；mistakeTags（若传入）全部落在 5 类固定标签内；标签数量不超过 `GlobalConstMistakeBookMaxTagCount`；内容长度上限校验。
3. 防重复校验：按 `{uid, relatedDialogueId, isDeleted:false}` 查询，已存在则返回 `ErrorCodeMistakeBookAlreadyAdded`。
4. 拉取原题与解析：复用 `db.LoadDialogueMsgByID(relatedDialogueId)` 取 UserContent 作为 QuestionContent、AiAnswer 作为 AiAnalysis；对话消息不存在返回 `ErrorCodeMistakeBookRelatedDialogueNotFound`。
5. 标签匹配：入参 mistakeTags 为空时，调用 `tag_calc.BuildMistakeTags` 组件基于原题 + AI解析 + 用户作答生成推荐标签；用户传入则以其传入为准，组件结果仅作兜底。
6. 错题记录结构化组装写入错题集合，CreateTime 使用 MongoDB `$currentDate` 写入。
7. 学情联动：调用 `db.SyncMistakeBookWeakPoints(uid, knowledgeTags, mistakeTags, +1)` 增量更新学情画像薄弱知识点与错题标签分布。
8. 失效 `InvalidateMistakeBookStatCache(uid)`，保证统计摘要下次读取重新聚合。
9. 返回本次写入的错题详情。

> 业务联动约束：**所有加入错题本的记录必须全量落库**；无论标签来自自动匹配还是用户校正，最终写入的标签必须经过后端 5 类固定标签白名单校验，非法标签直接拒绝入库。

## 5.3 标签匹配流程（tag_calc.go）

1. 接收原题文本、AI解析文本、用户作答文本（纯字符串入参，无 DB / 网络 IO）。
2. 按 5 类固定标签分别匹配启发式规则（如「概念 / 定义 / 不理解」→ 概念不清；「公式 / 记错 / 记混」→ 公式记错；「看错条件 / 漏看 / 审题」→ 审题失误；「算错 / 计算 / 数值」→ 计算错误；「题型 / 模型 / 没思路」→ 题型模型不会）。
3. 输出命中的标签子集（最多 `GlobalConstMistakeBookMaxTagCount` 个）；未命中任何规则时返回空数组，由前端引导用户手动勾选。
4. 组件为纯计算层，便于后续替换 AI 判定而不动业务流程。

## 5.4 错题列表分页 + 标签筛选流程

1. 入参 mistakeTags 为空：按 `uid + createTime` 倒序分页查询全部错题。
2. 入参 mistakeTags 非空：使用 `{uid, mistakeTags, createTime}` 复合索引，按命中标签过滤并倒序分页（多标签时为「包含任一」语义，具体由 DAO 层 `$in` 实现）。
3. 过滤 `IsDeleted=false` 记录，返回错题概要数组（mistakeId、原题摘要、错题标签、学科、创建时间）与总条数。

## 5.5 错题统计汇总流程

1. 单用户统计：优先读 `mistakeBookStatCache(uid)` 缓存；未命中则按 uid 聚合错题标签分布（各标签计数、总错题数、知识点分布），回填缓存。
2. 全局统计：按 mistakeTags 全集合聚合（后台 / 运营使用），不进入单用户缓存。
3. 返回结构：标签 → 数量映射、总量、各类占比。

## 5.6 与学情画像模块联动流程

错题写入 / 删除 / 标签校正时：

1. mistakebook 模块拿到本次错题的 knowledgeTags 与 mistakeTags，以及操作方向（新增 +1 / 删除 -1 / 校正按差量）。
2. 调用 db 包对外方法 `db.SyncMistakeBookWeakPoints(uid, knowledgeTags, mistakeTags, delta)`。
3. 该方法内部加载 `db.GetStudyProfileTable(uid)`、增量更新薄弱知识点计数与错题标签分布字段、调用 `db.SaveStudyProfileToDB` 落库。

> ⚠️ **跨模块前置依赖**：`StudyProfileTable` 结构（定义在 `db/study_profile_dao.go`）需新增以下字段，否则 `SyncMistakeBookWeakPoints` 内部仅存在 TODO 标记不做实际更新：
> - `WeakKnowledgePoints map[string]int64` —— 薄弱知识点计数（key 为知识点标签，value 为错题次数）
> - `MistakeTagDistribution map[string]int64` —— 错题标签分布计数（key 为枚举 int 值字符串，如 `"1"`~`"5"`；**BSON 仅支持字符串 key，禁止用数值枚举做 map key，否则 SaveStudyProfileToDB 序列化失败**）
> 开发前必须先补齐这两个字段，再实现 `SyncMistakeBookWeakPoints` 的增量更新逻辑。

依赖约束：mistakebook 模块只调用 db 包对外导出函数，**不直接 import studyprofile 业务包**，规避 go 循环依赖。

# 六、标签匹配组件（tag_calc.go）核心业务规则

该文件为**纯规则层**，不操作 DB、缓存、网络请求；负责错题标签的自动匹配，统一收敛打标策略。

## 6.1 核心能力

- 基于原题、AI解析、用户作答三类文本，按 5 类固定标签做启发式匹配；
- 输出推荐标签子集，受 `GlobalConstMistakeBookMaxTagCount` 上限约束；
- 纯计算、可单测，后续可无缝替换为 AI 模型判定。

## 6.2 核心方法定义

```go
package mistakebook

import "github.com/Necolas1024/math-mentor/internal/pb"

// BuildMistakeTags 输入原题、AI解析、用户作答，输出推荐错题标签（5类固定标签子集）
// 纯计算逻辑，无 DB / 缓存 / 网络 IO
// 读取配置：config.GlobalConstMistakeBookMaxTagCount（1203）
func BuildMistakeTags(question, aiAnalysis, userAnswer string, maxTag int) []pb.MistakeBookTag {
	// 1. 逐类匹配启发式关键词规则（规则内使用 pb.MistakeBookTag 枚举常量）
	// 2. 命中标签去重
	// 3. 截断至 maxTag 个
	// 4. 返回推荐标签数组（可能为空，交由前端手动勾选）
}
```

> 调用方（mistakebook handler）在调用 `BuildMistakeTags` 前，已通过 `db.LoadDialogueMsgByID` 拉取原题与解析。tag_calc.go **不访问 db 包的 DAO 方法**，只接收传入的字符串做纯计算，内部使用 pb 枚举常量匹配规则。

# 七、接口定义（MVP 6个核心接口）

## 7.0 Proto协议定义（**开发第零步，必须先完成**）

> ⚠️ **所有 Go 代码开发前，必须先完成 Proto 定义并执行编译**。否则 mistakebook_dao.go 中引用的 `pb.MistakeBookTag` / `pb.MistakeBookSubject` 等类型均不存在，项目无法编译。

新建文件：`internal/protocol/msg_mistakebook.proto`，遵循现有 `msg_player.proto`、`msg_study_profile.proto`、`msg_dialogue.proto` 风格。

- 属性名 snake_case 小写开头（如 mistake_id、related_dialogue_id；与 msg_dialogue.proto 风格一致）
- 枚举值全大写下划线（如 MBT_CONCEPT_UNCLEAR、DST_USER；与 msg_dialogue.proto 风格一致）
- `option go_package = "/pb";`

### 接口清单

1. **mistakeBookAddFromDialogue** 从对话题目加入错题本（核心入口，自动打标 / 接受用户校正标签）
2. **mistakeBookList** 获取用户错题列表，分页 + 按标签筛选
3. **mistakeBookDetail** 获取单条错题详情
4. **mistakeBookDelete** 删除单条错题（软删除）
5. **mistakeBookTagUpdate** 校正错题标签 / 知识点标签
6. **mistakeBookStatSummary** 错题标签分布统计（单用户 / 全局）

> Proto 同步新增枚举：5 类错题标签、学科枚举；错题结构包含 mistakeTags / knowledgeTags / relatedDialogueId 等字段。
>
> **前置配置导出流程（开发前必须完成）**：
>
> 1. 在 `config/Excels/GlobalConst.xlsx` 中新增 4 行（1201-1204，与学情 1001-1002、对话 1101-1104 错开）：
>    | id   | ConstantName                           | DefaultValue | Desc                                        |
>    | ---- | -------------------------------------- | ------------ | ------------------------------------------- |
>    | 1201 | GlobalConstMistakeBookStatCacheLimit   | 500          | 单用户错题统计缓存最大条目，-1 代表无上限    |
>    | 1202 | GlobalConstMistakeBookStatCacheExpireTime | 30         | 单用户错题统计缓存访问过期时间，单位分钟     |
>    | 1203 | GlobalConstMistakeBookMaxTagCount      | 3            | 单道错题最多可选错题标签数                   |
>    | 1204 | GlobalConstMistakeBookListDefaultPageSize | 20         | 错题列表默认分页大小                         |
> 2. 运行项目 ETConfigExporter 导出脚本，自动生成 `internal/config/GlobalConst_enum.go`（枚举常量）和 `GlobalConst_cfg.go`（配置读取）。
> 3. 在 `config/Excels/ErrorCode.xlsx` 中新增错题模块专用错误码（详见第八节 8.5 章节），同样用 ETConfigExporter 导出。
>
> **Proto 编译**：执行项目现有脚本 `build_go_protocol.bat` 重新生成 `internal/pb/` 下 Go 文件。

## 7.1 mistakeBookAddFromDialogue 从对话题目加入错题本

用途：用户将某条对话题目归档进错题本，系统自动打标或接受用户校正标签，同步学情画像。

入参：relatedDialogueId（必填）、userAnswer（可空）、mistakeTags（可空，用户校正）、knowledgeTags（可空）、subject。

返回：写入的错题详情完整结构体。

## 7.2 mistakeBookList 获取错题列表（分页 + 标签筛选）

用途：前端错题本首页，展示用户错题概要，支持按标签过滤。

入参：mistakeTags（可空数组）、分页 offset、limit（缺省取 GlobalConstMistakeBookListDefaultPageSize）；UID 自动注入。

返回：错题总条数、分页错题概要数组（mistakeId、原题摘要、错题标签、学科、创建时间）。

## 7.3 mistakeBookDetail 获取错题详情

用途：查看单条错题完整内容（原题、作答、AI解析、标签、关联对话）。

入参：mistakeId；服务端校验 uid 与错题归属关系。

返回：错题完整结构体。

## 7.4 mistakeBookDelete 删除单条错题

用途：用户删除某条错题记录。

入参：mistakeId；服务端校验 uid 与错题归属关系。

返回：操作成功状态（软删除，设置 IsDeleted=true 与 DeleteTime）。

## 7.5 mistakeBookTagUpdate 校正错题标签

用途：用户修改错题的错题标签或知识点标签（校正自动打标结果）。

入参：mistakeId、mistakeTags（校正后）、knowledgeTags（校正后，可空）；服务端校验归属与标签白名单。

返回：操作成功状态；同步按差量更新学情画像薄弱知识点。

## 7.6 mistakeBookStatSummary 错题标签分布统计

用途：前端学情薄弱点看板，展示错题标签分布。

入参：scope（user 单用户 / global 全局）；UID 自动注入（global 由后台触发）。

返回：标签 → 数量映射、总量、各类占比；单用户走缓存。

# 八、关键设计要点 & 风险控制

## 8.1 权限控制

- 所有接口必须携带合法 Token，统一鉴权拦截。
- 用户仅允许读写自身 UID 下的错题，禁止跨 UID 越权查询、修改、删除他人错题数据。
- 错题录入、标签匹配、删除与统计逻辑全部由服务端实现，前端仅负责入参传入与结果展示。
- **全局统计接口（scope=global）需管理员权限校验**，普通用户仅允许查询自身 scope=user 的标签分布统计，避免泄露平台整体错题数据。

## 8.2 数据校验（防脏数据核心策略）

- **标签白名单强校验**：错题标签严格限定 5 类固定值，后端枚举校验，非法值直接拦截。

> 风险点：前端传入非法标签值直接入库，产生脏数据、学情统计失真。
> 规避方案：所有入参 mistakeTags 必须经过后端 5 类固定标签白名单校验，不直接透传前端原始数据入库。

- **标签数量上限校验**：单道错题错题标签数量不超过 `GlobalConstMistakeBookMaxTagCount`。

> 风险点：单道错题打过多标签，弱化薄弱点定位精度。
> 规避方案：接口层前置数量校验，超限请求直接返回 `ErrorCodeMistakeBookTagExceedLimit`。

- **标签去重**：同一次写入的 mistakeTags / knowledgeTags 内部去重。

> 风险点：重复标签导致统计计数虚高。
> 规避方案：写入前对标签数组做去重处理。

- **关联对话存在性与归属校验**：从对话加入错题本时，必须校验 relatedDialogueId 对应的对话消息存在且归属当前 UID。

> 风险点：归档不存在 / 他人对话题目。
> 规避方案：调用 `db.LoadDialogueMsgByID` 校验存在性并比对 UID，异常返回对应错误码。

- **防重复加入**：同一对话题目（uid + relatedDialogueId）已归档则拒绝重复写入。

> 风险点：重复归档导致统计翻倍、错题本冗余。
> 规避方案：写入前按 `{uid, relatedDialogueId, isDeleted:false}` 查询，已存在返回 `ErrorCodeMistakeBookAlreadyAdded`。

- **内容清洗与长度限制**：原题、用户作答、AI解析文本做长度截断与高危字符过滤。

> 风险点：超大文本、恶意特殊字符造成 MongoDB 文档异常。
> 规避方案：业务层做内容过滤与长度截断，超限请求直接拦截。

- **软删除语义**：错题删除统一设置 `IsDeleted=true` 与 `DeleteTime`，禁止物理删除。

> 风险点：物理删除导致学习行为数据不可追溯。
> 规避方案：所有查询过滤 `IsDeleted=false`；删除仅做标记。

- **并发写冲突防护**：错题创建 `CreateTime` 采用 MongoDB `$currentDate` 操作符更新（服务器端原子写入）。

> 风险点：Go 侧 `time.Now()` 在并发请求下可能因进程内时钟读取先后产生时序错乱，导致错题列表排序不准。
> 规避方案：写入错题主表 `CreateTime` 统一使用 `$currentDate: {createTime: true}` 操作符，由 MongoDB 服务器在执行时写入精确时间。**严禁用 `$set: {createTime: time.Now().UnixMilli()}` 方式更新**。
>
> **deleteTime 时间源说明**：软删除的 `DeleteTime` 语义上属于用户操作时间，不要求毫秒级精确，MVP 阶段允许用 Go 侧 `time.Now().UnixMilli()` 写入；若未来对删除时序一致性有更高要求，可同样改用 `$currentDate`。

## 8.3 缓存策略（复用 goburrow/cache，与现有模块完全一致）

现有约定：`nodes/logic/db/cache.go` 已引入 `github.com/goburrow/cache`，学情、玩家、对话缓存统一使用 `cache.WithExpireAfterAccess` 过期策略。错题模块仅缓存单用户错题标签统计摘要，完整错题列表不进入内存缓存。

### 缓存初始化（完全对齐 studyprofile / dialogue）

1. **缓存变量与初始化函数必须在 `db/cache.go` 中定义**（严禁留在 DAO 文件内）：

   ```go
   // 声明位置在 cache.go 的 var 块中，与 studyProfileCache / dialogueSessionCache 并列
   var mistakeBookStatCache cache.Cache

   // 初始化函数紧接 InitDialogueSessionCache() 下方
   func InitMistakeBookStatCache() {
       cfgMaxSize, _ := config.GetGlobalConstCfg(config.GlobalConstMistakeBookStatCacheLimit)
       cfgExpire, _ := config.GetGlobalConstCfg(config.GlobalConstMistakeBookStatCacheExpireTime)
       maxSize := cfgMaxSize.DefaultValue
       expireMin := cfgExpire.DefaultValue
       if expireMin <= 0 { expireMin = 30 }
       mistakeBookStatCache = cache.New(
           cache.WithMaximumSize(int(maxSize)),
           cache.WithExpireAfterAccess(time.Duration(expireMin)*time.Minute),
       )
   }
   ```

2. **`nodes/logic/db/component.go` 的 `Component.Init()` 中**，紧接 `InitDialogueSessionCache()` 之后调用 `InitMistakeBookStatCache()`。
3. 缓存读写方法（`GetMistakeBookStatCache` / `InvalidateMistakeBookStatCache`）可保留在 `mistakebook_dao.go`，但**缓存变量声明和 Init 函数必须在 cache.go**。

> ⚠️ 迁移注意：现有 `mistakebook_dao.go` 已包含完整缓存实现，开发时需将 `mistakeBookStatCache` 变量 + `InitMistakeBookStatCache()` 函数**剪切到 cache.go**，DAO 文件只保留读写调用方法。

### 缓存配置来源

通过 `internal/config` 包的 `GlobalConstCfg` 配置表读取，配置由 `config/Excels/GlobalConst.xlsx` 导出，服务启动时加载。

| ID   | 枚举名                                   | DefaultValue | 说明                                           |
| ---- | ---------------------------------------- | ------------ | ---------------------------------------------- |
| 1201 | GlobalConstMistakeBookStatCacheLimit     | 500          | 单用户错题统计缓存最大条目，-1 代表无上限      |
| 1202 | GlobalConstMistakeBookStatCacheExpireTime| 30           | 单用户错题统计缓存访问过期时间，单位分钟       |
| 1203 | GlobalConstMistakeBookMaxTagCount        | 3            | 单道错题最多可选错题标签数                     |
| 1204 | GlobalConstMistakeBookListDefaultPageSize| 20           | 错题列表默认分页大小                           |

- 缓存 Key：`uid` (int64，go 侧直接以 int64 作为 key，见 `mistakebook_dao.go:166 GetIfPresent(uid)`)；缓存 Value：`*MistakeBookTagStat`（各标签计数、总量）。
- 更新策略：错题录入、删除、标签校正执行时，主动调用 `InvalidateMistakeBookStatCache(uid)` 使缓存失效。
- 击穿兜底：缓存未命中则按 uid 聚合统计并回填缓存。
- 架构安全：ET 框架 UID 分片绑定单一 Logic 节点，内存缓存无跨节点丢失问题，无需 Redis。

重要约束：完整错题列表与详情**禁止进入内存缓存**；列表 / 详情查询直接访问 MongoDB，避免大量错题占用服务内存。

## 8.4 核心设计优势与风险规避

- **业务收敛**：自动打标策略收敛在 `tag_calc.go`，后续替换 AI 判定仅修改该纯规则组件。
- **数据解耦**：错题独立集合存储，与对话消息解耦；列表查询按 uid 维度，筛选按独立索引。
- **全量归档兜底**：对话题目无论来源均全量落库，支撑复盘、学情统计、复习迭代。
- **越权风险规避**：所有错题操作强制校验 UID 归属与关联对话归属。
- **脏数据规避**：5 类固定标签白名单 + 数量上限 + 去重 + 防重复加入，多重校验保障数据质量。
- **内存风险规避**：仅缓存单用户统计摘要，错题列表 / 详情不进入内存缓存，防止内存溢出。
- **学情联动解耦**：通过 db 层 `SyncMistakeBookWeakPoints` 增量同步，业务模块不直接依赖 studyprofile，规避循环依赖。

## 8.5 错题模块专用错误码（ErrorCode.xlsx 需提前定义）

在 `config/Excels/ErrorCode.xlsx` 中新增以下错题模块错误码（61001 段，与对话 60001-60011 错开），开发前必须通过 ETConfigExporter 导出 `internal/config/ErrorCode_enum.go`：

| Code   | ErrorCode 常量名                          | 说明                                          |
| ------ | ----------------------------------------- | --------------------------------------------- |
| 61001  | `ErrorCodeMistakeBookNotFound`            | 指定 mistakeId 不存在                         |
| 61002  | `ErrorCodeMistakeBookBelongsToOtherUser`  | 越权访问他人错题                              |
| 61003  | `ErrorCodeMistakeBookInvalidTag`          | 错题标签不在 5 类固定标签内                   |
| 61004  | `ErrorCodeMistakeBookTagEmpty`            | 未选择任何错题标签（自动打标也未命中）        |
| 61005  | `ErrorCodeMistakeBookTagExceedLimit`      | 错题标签数量超过上限                          |
| 61006  | `ErrorCodeMistakeBookRelatedDialogueNotFound` | 关联对话消息不存在                     |
| 61007  | `ErrorCodeMistakeBookAddFail`             | 加入错题本失败（DB 写入异常）                 |
| 61008  | `ErrorCodeMistakeBookDeleteFail`          | 删除错题失败（DB 写入异常）                   |
| 61009  | `ErrorCodeMistakeBookAlreadyAdded`        | 该对话题目已加入错题本，禁止重复归档          |
| 61010  | `ErrorCodeMistakeBookStatQueryFail`       | 统计聚合查询失败                              |

> 所有 handler 通过 `handleBizErr`（与 studyprofile/handler.go、dialogue/handler.go 同构的工具函数）统一返回错误码。

# 九、MVP 功能边界

- ✅ 实现：对话题目加入错题本（关联对话ID）；自动打标（5 类固定标签）+ 用户手动校正；错题列表分页 + 标签筛选；错题详情查询；错题单条软删除；标签校正；单用户 / 全局标签分布统计；错题标签与知识点增量同步学情画像；防重复归档；权限校验；配置驱动标签上限与分页大小。
- ❌ 不实现：错题图片 / 手写公式识别与结构化存储；相似错题推荐；错题导出 PDF / 打印；智能复习计划生成（仅预留数据，不做排期）；基于深度学习的 AI 打标模型（MVP 用规则启发式替代）；错题组卷；后台运营全局看板前端。

# 十、工程约定对齐速查表

| 原文档问题            | 修正后                                                                                                                       | 参考现有代码                                      |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------- |
| UID类型               | UID统一使用`int64`                                                                                                           | `actor_player.go`，studyprofile模块               |
| playerID类型          | IPlayerModule接口playerID参数为`uint64`（不是int64），与db.PlayerTable.PlayerID类型对齐                                      | `actor_player.go:28`、`actor_player.go:38-39`      |
| 模块目录              | `nodes/logic/module/mistakebook`，与inventory、studyprofile、dialogue同级                                                   | `nodes/logic/module/inventory/`                   |
| IPlayerModule接口约束 | 实现`Name() / MountToEntity(entity, playerID) / FlushDirty(entity, playerID) / RegisterHandlers()`，注册进`playerModules`切片 | `actor_player.go:36-41 IPlayerModule`             |
| FlushDirty参数顺序    | `FlushDirty(entity *ecs.Entity, playerID uint64)` —— entity在前，playerID在后；playerID大写I、uint64                            | **项目硬约束（memory已记录）** |
| FlushDirty实现        | 错题全部直写DB，不在ECS缓存错题；FlushDirty仅负责失效用户错题统计缓存                                                        | studyprofile `component.go`、dialogue `component.go` |
| 枚举来源              | **枚举统一引用 pb 包**，model.go 不重复定义：`pb.MistakeBookTag` / `pb.MistakeBookSubject`                                    | studyprofile `model.go` 注释、`InventorySystem.go:25` |
| Proto协议             | 新建`msg_mistakebook.proto`（**开发第零步**），执行脚本生成pb代码，否则 DAO 无法编译                                          | `msg_study_profile.proto`、`msg_dialogue.proto`   |
| 缓存库/位置           | goburrow/cache；变量声明 + Init 函数**必须在 db/cache.go**（不在 DAO 文件内）；仅缓存单用户统计摘要，错题列表/详情不缓存       | nodes/logic/db/cache.go                           |
| 缓存初始化调用        | `db/component.go` 的 `Component.Init()` 中紧接 `InitDialogueSessionCache()` 之后调用 `InitMistakeBookStatCache()`              | dialogue模块 cache 初始化模式                     |
| 时间字段              | `CreateTime`使用`int64`毫秒时间戳，MongoDB `$currentDate` 写入；`DeleteTime` MVP 允许 Go 侧 time.Now() 写入                    | player_table、study_profile_dao、dialogue_dao     |
| DAO模式               | db包定义对外Table模型 + 内部doc双向转换 + init自动注册索引，业务模块不直接操作mongoClient                                    | mistakebook_dao.go、study_profile_dao.go、dialogue_dao.go |
| 循环依赖规避          | `MistakeBookTable`定义在db包；业务模块引用db导出结构体，db不import业务模块；学情联动走`db.SyncMistakeBookWeakPoints`         | studyprofile模块循环依赖注释、dialogue模块        |
| 学情画像前置依赖      | `StudyProfileTable`需新增 `WeakKnowledgePoints map[string]int64` + `MistakeTagDistribution map[string]int64` 字段（BSON 仅支持字符串 key，分布计数 key 用枚举 int 值字符串） | studyprofile模块、`SyncMistakeBookWeakPoints` TODO |
| 对话数据复用          | 录入错题复用`db.LoadDialogueMsgByID(msgID)`拉取原题与AI解析                                                                  | dialogue_dao.go:305                               |
| 纯规则组件            | tag_calc为纯计算层，无DB/缓存IO；内部使用 pb 枚举常量做启发式匹配                                                              | studyprofile calculator/profile_calc.go、dialogue context_calc.go |
| 配置段                | GlobalConst 用 1201-1204；ErrorCode 用 61001 段，与学情1001-1002、对话1101-1104 / 60001-60011 错开                           | GlobalConst_enum.go、ErrorCode_enum.go            |
| 全局统计权限          | scope=global 统计接口需管理员权限校验，普通用户仅允许 scope=user                                                              | actor_player.go 权限拦截模式                      |

# 十一、后续迭代规划（非MVP）

> 该部分需求不纳入MVP开发范围，作为后续迭代储备。

1. AI智能打标：将 `tag_calc.go` 规则启发式替换为 AI 模型判定，提升自动打标准确率。
2. 智能复习计划：基于学情画像薄弱知识点与错题标签分布，自动生成周期性复习排期与提醒。
3. 相似错题聚类与推荐：基于知识点与标签对历史错题做聚类，推荐同类题强化训练。
4. 错题导出与打印：支持错题本按知识点 / 标签导出 PDF，便于线下复习。
5. 错题图片 / 公式结构化：支持图片题目 OCR 与公式结构化存储，丰富错题原题维度。
6. 全局学情看板：运营后台全局错题标签分布、学科薄弱点可视化。

---

文档说明：

1. 完全对齐《对话管理模块-详细落地实现方案（MVP）》文档格式、术语、章节结构；
2. 已补齐错题模块全部业务要点：5类固定标签白名单、自动打标组件、标签筛选索引、防重复归档、软删除语义、完整Mongo索引、GlobalConst配表（1201-1204）、ErrorCode（61001段）、学情画像联动；
3. 口语化描述全部替换为技术书面表述，风险点统一使用「风险点+规避方案」格式；
4. 非MVP需求统一收纳在「后续迭代规划」章节，不混入MVP正文；
5. 所有与对话 / 学情模块的交互均通过 db 包对外方法完成，规避 go 循环依赖。
