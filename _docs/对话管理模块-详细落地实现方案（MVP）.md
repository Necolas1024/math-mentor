# 对话管理模块-详细落地实现方案（MVP）

**适配节点**：Logic 业务节点

**技术栈**：Golang、MongoDB、Go原生内存缓存（无Redis）

**模块定位**：全局用户AI对话数据底座，为AI智能体连续对话、对话历史回看、问题复盘、后台行为统计提供结构化对话数据支撑，是AI问答链路的配套核心存储模块。

# 一、模块核心职责

服务端接收用户文字提问、图片/OCR搜题提问，完成参数校验、对话数据结构化组装后持久化存储。统一对外提供对话写入、对话历史分页查询、对话删除能力；为AI智能体输出会话上下文片段，支撑多轮连续对话；支撑前端对话历史页面展示、后台用户学习行为统计、问题复盘与模型迭代日志溯源。

**核心约束**：会话创建逻辑、上下文裁剪策略、数据读写权限、删除/清空操作合法性 **全部由服务端唯一判定**，前端无任何业务判断权限。

1. 所有AI问答、OCR搜题对话，无论AI调用成功或失败，必须全量落库，用于后台日志排查、用户学习行为统计、AI模型迭代优化。
2. MVP阶段全部对话记录采用**软删除机制，禁止物理删除原始数据**，保证学习行为数据可追溯。

# 二、核心功能清单

- 用户文字提问、图片/OCR搜题对话记录提交、强校验、结构化入库
- AI多轮对话上下文管理，提供会话上下文片段供AI智能体调用
- 单用户对话历史列表分页查询（前端历史页面使用）
- 单会话内单条对话记录软删除
- 用户指定会话清空全部对话记录（软标记）
- 对话结构化字段存储：用户问题、AI回答、提问时间、问题类型、关联错题ID、图片资源标识、会话元信息、消息执行状态、删除标记
- 上下文裁剪规则组件：控制传给AI的上下文最大轮数，避免prompt超长

# 三、Go项目模块包结构（工程化目录）

整体归属：`nodes/logic/module/dialogue`（与 inventory/player/studyprofile 模块同级，统一受 IPlayerModule 接口约束）

- **模块注册约束**：本模块必须实现 `nodes/logic/module/player/actor_player.go` 中定义的 `IPlayerModule` 接口（`Name()` / `MountToEntity()` / `FlushDirty()` / `RegisterHandlers()`），并加入 `playerModules` 切片，由玩家进入游戏时自动挂载。
  - `DialogueSys.Name()` 返回 **`"Dialogue"`**（驼峰，与 `StudyProfileSys.Name() → "StudyProfile"`、`InventorySys.Name()` 风格一致）
  - `playerModules` 切片新增一行 `dialogue.Sys`（建议插在 `studyprofile.Sys` 之后）

```
nodes/
└── logic/
    ├── db/                          // 已有公共层（MongoDB连接、goburrow/cache实例）
    │   ├── cache.go                 // ← 新增 dialogueSessionCache 实例 + InitDialogueSessionCache() 初始化函数，复用 goburrow/cache
    │   ├── component.go             // ← Init() 中新增 InitDialogueSessionCache() 调用
    │   ├── db.go                    // 已有 mongoClient / mongoCtx() / collection()
    │   └── dialogue_dao.go         // 【新增】MongoDB读写 + DialogueTable / DialogueMsgTable 领域模型定义 + ensureIndexes
    └── module/
        ├── player/
        │   └── actor_player.go      // ← 新增 dialogue.Sys 到 playerModules 切片
        └── dialogue/                // 【新增】对话管理业务模块（与 studyprofile 完全对齐，无子包）
            ├── handler.go           // 路由注册：RegisterHandlers 实现
            ├── component.go         // ECS组件：DialogueComponent + var Sys = &DialogueSys{}（实现 IPlayerModule）
            ├── model.go             // Go枚举常量（QuestionType、DialogueStatus、MsgStatus、SenderType等）+ 对外入参出参结构体
            └── context_calc.go      // 【核心】上下文裁剪组件：纯规则层，不操作DB/缓存/网络
```

**import path 统一前缀**：`github.com/Necolas1024/math-mentor/...`（与 go.mod 一致）

**包职责拆分**

- **context_calc.go（上下文裁剪组件）**：纯规则层，不操作DB、不操作缓存；接收会话消息列表，根据配置最大轮数做消息截断、过滤无效消息，输出供AI调用的上下文消息片段。

- **db/dialogue_dao.go**：db包内部实现，持有mongoClient连接；对外暴露会话创建、消息新增、分页查询、单条删除、会话清空DAO方法；定义`DialogueTable`会话主表、`DialogueMsgTable`消息子表对外领域模型，避免循环依赖。

- **db/cache.go**：新增`dialogueSessionCache`，复用goburrow/cache，WithExpireAfterAccess过期策略，缓存单会话简要元数据，**不缓存完整大消息内容**。

- **component.go**：包含`DialogueComponent`（ECS纯数据容器）+ `var Sys = &DialogueSys{}`（全局单例，实现IPlayerModule）。

  > `Name() string`：固定返回驼峰 `"Dialogue"`，与 `StudyProfileSys.Name() → "StudyProfile"`、`InventorySys.Name()` 风格一致。
  > `FlushDirty(playerId int64, entity *ecs.Entity) error`：
  > 对话模块消息全部直写MongoDB，不在ECS玩家组件内存缓存完整消息。
  > FlushDirty仅职责：会话元数据脏数据刷入DB；失效当前用户全部会话元数据本地缓存；不做消息落盘。

- **playerModules注册**（`nodes/logic/module/player/actor_player.go`）：将`dialogue.Sys`加入`playerModules`切片，玩家登录自动挂载模块。

# 四、数据模型设计（Go结构体 + MongoDB集合）

## 4.1 MongoDB集合信息

集合1：`user_dialogue_session` 用户会话主集合

集合2：`user_dialogue_msg` 会话消息明细集合

完整索引清单：

```
集合 user_dialogue_session：
1. 唯一索引：{sessionId:1}
2. 复合索引：{uid:1, updateTime:-1} 【用于用户会话列表分页，按更新时间倒序】

集合 user_dialogue_msg：
1. 复合唯一索引：{sessionId:1, msgSeq:1} 【保证同一个会话消息序号唯一，会话内排序查询】
2. 普通索引：{uid:1}
3. 普通索引：{relatedErrorId:1} 【后台按错题ID追溯对话】
```

> msgSeq说明：会话内消息自增序号，同一个sessionId内保证单调递增、唯一。
>
> **msgSeq 并发生成机制（防冲突核心）**：在 `user_dialogue_session` 文档中新增 `seqCounter` 字段（int64，初始值 0）。每次写入用户消息或 AI 消息时，先执行 MongoDB `FindOneAndUpdate` + `$inc` 原子递增获取本次 seq：
>
> ```
> FindOneAndUpdate(filter={sessionId: xxx}, update={$inc: {seqCounter: 1}}, returnDocument=after)
> → 返回的 session 文档的 seqCounter 即为本次写入的 msgSeq
> ```
>
> 原子操作保证即使同一会话短时间并发写入，也不会产生 seq 冲突，天然满足 `{sessionId, msgSeq}` 复合唯一索引约束。**严禁业务层先查最大 seq 再加 1 生成，存在并发覆盖风险**。

### DAO层工程约定（对齐player_dao.go、study_profile_dao.go）

遵循项目三层模式，不新建独立package，直接在`nodes/logic/db/dialogue_dao.go`实现。

- 内部doc结构体：仅用于BSON序列化，私有不对外；
- 对外领域模型`DialogueTable`、`DialogueMsgTable`定义在db包内；
- doc与Table双向转换函数；
- DAO方法：会话查询、消息写入、分页查询、删除、清空；
- init函数自动注册集合索引。

#### user_dialogue_session（会话主文档）核心字段

| 字段         | 类型   | 说明                                                                                      |
| ------------ | ------ | ----------------------------------------------------------------------------------------- |
| SessionId    | string | 会话唯一ID，业务生成                                                                      |
| UID          | int64  | 用户uid                                                                                   |
| SessionTitle | string | 会话标题，AI自动生成/前端传入                                                             |
| CreateTime   | int64  | 会话创建毫秒时间戳                                                                        |
| UpdateTime   | int64  | 会话最后消息更新毫秒时间戳（**由 MongoDB `$currentDate` 写入**，不使用 Go 侧 time.Now()） |
| Status       | string | 会话状态：正常/已归档/已清空                                                              |
| SeqCounter   | int64  | **新增**：会话内消息序号计数器，每次写入消息通过 `$inc` 原子递增，用于生成 msgSeq         |

#### user_dialogue_msg（消息明细文档）核心字段

| 字段           | 类型     | 说明                                       |
| -------------- | -------- | ------------------------------------------ |
| MsgId          | string   | 单条消息唯一ID                             |
| SessionId      | string   | 归属会话ID                                 |
| UID            | int64    | 用户uid                                    |
| MsgSeq         | int64    | 会话内消息自增序号，用于排序               |
| SenderType     | string   | 发送方：user用户 / ai智能体                |
| QuestionType   | string   | 问题类型：knowledge知识点 / exercise题目   |
| UserContent    | string   | 用户文本提问内容                           |
| UserImageUrls  | []string | 用户图片/OCR提问图片资源地址列表           |
| AiAnswer       | string   | AI返回回答完整文本                         |
| RelatedErrorId | string   | 关联错题ID，无则为空                       |
| MsgStatus      | string   | 消息状态：success正常 / failed调用失败超时 |
| IsDeleted      | bool     | 软删除标记，默认false                      |
| CreateTime     | int64    | 消息产生毫秒时间戳                         |

存储说明：会话与消息分集合存储，避免单文档消息无限膨胀；查询用户会话列表仅查会话主集合；会话内部问答历史通过sessionId查询消息明细集合。

## 4.2 Go核心数据模型（dialogue/model.go）

> 模型分层说明：对外存储模型 `db.DialogueTable`、`db.DialogueMsgTable` 定义在 db 包内（db 包只 import pb + mongo driver，**严禁 import dialogue 业务包**，规避循环依赖）。dialogue/model.go 仅定义业务层枚举常量（string 类型，用于 handler 层入参合法性校验）和对外入参结构体。db 包的 Table 结构体枚举字段统一使用 `string` 类型存储，与 dialogue 包的枚举常量在运行时通过字符串值对齐。

```go
package dialogue

// 会话状态枚举
type DialogueSessionStatus string
const (
	SessionStatusNormal   DialogueSessionStatus = "normal"   // 正常会话
	SessionStatusArchived DialogueSessionStatus = "archived" // 已归档
	SessionStatusCleared  DialogueSessionStatus = "cleared"  // 会话已清空消息
)

// 消息发送方
type SenderType string
const (
	SenderUser SenderType = "user"
	SenderAI   SenderType = "ai"
)

// 问题类型
type QuestionType string
const (
	QuestionKnowledge QuestionType = "knowledge" // 知识点提问
	QuestionExercise  QuestionType = "exercise"  // 题目/搜题提问
)

// 消息状态
type MsgStatus string
const (
	MsgStatusSuccess MsgStatus = "success" // 正常问答
	MsgStatusFailed  MsgStatus = "failed"  // AI调用失败/超时
)

// UserQuestionRaw 用户提交提问原始入参
type UserQuestionRaw struct {
	SessionId      string   `json:"sessionId"`      // 会话ID，新建会话传空
	UserContent    string   `json:"userContent"`    // 用户文字问题
	UserImageUrls  []string `json:"userImageUrls"`  // 图片OCR提问资源
	QuestionType   string   `json:"questionType"`
	RelatedErrorId string   `json:"relatedErrorId"` // 关联错题ID
}
```

# 五、核心业务流程

## 5.1 整体业务链路

用户发起提问（文字/图片OCR搜题）→ 前端调用对话提交接口 → 服务端鉴权校验 → 无sessionId则新建会话 → 组装用户消息记录入库 → 调用上下文裁剪组件获取历史上下文片段 → 携带上下文调用AI智能体 → AI返回回答 → AI回答消息落库 → 更新会话主文档updateTime → 返回结果给前端。

用户查看历史：前端调用会话列表分页接口 → 返回会话概要列表；选中会话调用消息分页接口 → 返回该会话问答历史。

删除/清空：服务端校验uid与会话归属关系；单条删除设置消息`IsDeleted=true`；清空会话标记会话状态，会话下全部消息设置`IsDeleted=true`，会话主记录保留。

## 5.2 提问&消息提交核心执行步骤

1. 权限校验：校验用户登录态、Token合法性，校验会话归属当前UID，禁止跨uid操作会话。
2. 参数强校验：用户问题非空校验、图片URL格式校验、枚举值校验、relatedErrorId格式校验。
3. 会话处理：入参sessionId为空，生成新sessionId创建会话主记录；sessionId存在则校验会话状态合法性。
4. 用户消息结构化组装写入消息集合。
5. 调用`context_calc`上下文裁剪组件，基于全局配置最大轮数，生成传给AI的精简上下文。
6. 将用户问题+裁剪后上下文提交AI智能体获取回答。
7. AI回答组装为AI消息记录写入消息集合；AI调用异常则写入MsgStatus=failed的消息记录。
8. 更新会话主文档 UpdateTime 字段，**使用 MongoDB `$currentDate` 操作符**（服务器端时间，不使用 Go 侧 `time.Now()` 内存变量时间戳），彻底规避并发请求时间戳覆盖问题。写入语句示例：
   ```
   col.UpdateOne(filter={sessionId: xxx}, update={$currentDate: {updateTime: true}})
   ```
9. 返回本次问答结果给前端。

> 业务联动约束：**所有AI问答、OCR搜题对话必须全量落库**，无论AI返回成功/失败；AI调用异常也要写入标记异常状态的消息记录，用于后台日志排查、行为统计、模型迭代优化。

## 5.3 AI上下文获取流程

1. AI智能体请求携带UID与sessionId。
2. 根据sessionId查询该会话下历史消息明细。
3. 调用`context_calc`组件，读取全局配置的上下文最大保留轮数，做消息裁剪，过滤无效、已软删除消息。
4. 返回裁剪后的消息片段作为AI多轮对话上下文，避免Prompt超长。

## 5.4 会话历史分页查询流程

1. 查询用户会话列表：按`uid+updateTime`倒序分页，返回会话概要（sessionId、标题、更新时间），不返回具体问答消息。
2. 查询会话内消息：传入sessionId，过滤`IsDeleted=false`记录，按msg_seq正序分页，返回该会话问答明细。

## 5.5 与学情画像模块联动流程

AI提问完整链路：

1. dialogue模块拿到会话消息，调用`context_calc`裁剪对话上下文；
2. 调用db包对外方法`db.GetStudyProfileTable(uid)`获取该用户学情画像；
3. 将【裁剪后对话上下文】+【db.StudyProfileTable学情数据】一并透传给AI智能体；
4. AI返回回答落库对话消息表。

依赖约束：dialogue模块只调用db包对外导出函数，**不直接import studyprofile业务包**，规避go循环依赖。

# 六、上下文裁剪组件（context_calc.go）核心业务规则

该文件为**纯规则层**，不操作DB、缓存、网络请求；负责会话消息的上下文过滤裁剪，统一收敛上下文策略。

## 6.1 核心能力

- 根据全局配置的上下文最大轮数对会话历史消息做裁剪；
- 过滤标记异常、已软删除的无效消息；
- 输出适配AI智能体输入格式的消息片段列表。

## 6.2 核心方法定义

```go
package dialogue

import "github.com/Necolas1024/math-mentor/nodes/logic/db"

// BuildAIChatContext 输入会话完整消息列表、配置最大轮数，输出AI可用上下文片段
// 纯计算逻辑，无 DB / 缓存 / 网络 IO
// 读取配置：config.GlobalConstDialogueMaxContextRound（1103）
func BuildAIChatContext(allMsg []*db.DialogueMsgTable, maxRound int) []*db.DialogueMsgTable {
	// 1. 过滤 IsDeleted=true、MsgStatus=failed 的无效消息
	// 2. 按 msgSeq 升序排序
	// 3. 从尾部往前截取 maxRound 轮（一轮 = 一条 user 消息 + 紧随其后的 AI 消息）
	// 4. 返回裁剪后的消息片段，供 AI 智能体拼装 prompt
}
```

> 调用方（dialogue handler）在调用 `BuildAIChatContext` 前，通过 `db.LoadDialogueMsgBySessionID(sessionId)` 从 MongoDB 拉取全量消息。context_calc.go **不访问 db 包的 DAO 方法**，只接收传入的切片做纯计算。

# 七、接口定义（MVP 6个核心接口）

## 7.0 Proto协议定义（新增文件）

新建文件：`internal/protocol/msg_dialogue.proto`，遵循现有`msg_player.proto`、`msg_study_profile.proto`风格。

- 属性名驼峰小写开头
- 枚举值驼峰大写开头
- `option go_package = "/pb";`

### 接口清单

1. **dialogueSessionCreate** 创建会话（可选，提问不传sessionId会自动创建）
2. **dialogueQuestionSubmit** 用户提交提问（文字/图片OCR），返回AI回答与消息ID
3. **dialogueSessionList** 获取用户会话列表，分页
4. **dialogueMsgList** 获取指定会话内消息历史，分页
5. **dialogueMsgDelete** 删除会话内单条消息（软删除）
6. **dialogueSessionClear** 清空某个会话下全部消息，保留会话本身（全部消息软删除）

> Proto同步新增枚举：会话状态、发送方、问题类型、消息状态；消息结构增加`isDeleted`、`msgStatus`字段。
>
> **前置配置导出流程（开发前必须完成）**：
>
> 1. 在 `config/Excels/GlobalConst.xlsx` 中新增 4 行（1101-1104）：
>    | id | ConstantName | DefaultValue | Desc |
>    |----|----|----|----|
>    | 1101 | GlobalConstDialogueSessionCacheLimit | 200 | 会话元数据缓存最大条目，-1 代表无上限 |
>    | 1102 | GlobalConstDialogueSessionCacheExpireTime | 60 | 会话元数据访问过期时间，单位分钟 |
>    | 1103 | GlobalConstDialogueMaxContextRound | 8 | AI 上下文最大保留轮数 |
>    | 1104 | GlobalConstDialogueClearMaxMsgLimit | 1000 | 单次清空会话消息数上限 |
> 2. 运行项目 ETConfigExporter 导出脚本，自动生成 `internal/config/GlobalConst_enum.go`（枚举常量）和 `GlobalConst_cfg.go`（配置读取）。
> 3. 在 `config/Excels/ErrorCode.xlsx` 中新增对话模块专用错误码（详见第八节 8.5 章节），同样用 ETConfigExporter 导出。
>
> **Proto 编译**：执行项目现有脚本 `build_go_protocol.bat` 重新生成 `internal/pb/` 下 Go 文件。

## 7.1 dialogueSessionCreate 创建会话

用途：手动创建空白会话；大部分场景提问接口不传sessionId自动创建。

入参：可选会话标题；UID由session自动注入。

返回：sessionId与会会话基础元信息。

## 7.2 dialogueQuestionSubmit 提交提问

用途：用户文字提问、图片OCR搜题提交，写入用户消息，调用AI，落库AI回答。

入参：sessionId（空代表新建会话）、用户文本、图片url数组、问题类型、关联错题ID。

返回：sessionId、本次用户消息、AI回答消息完整结构体。

## 7.3 dialogueSessionList 获取会话列表（分页）

用途：前端对话历史首页，展示用户全部会话概要。

入参：分页offset、limit；UID自动注入。

返回：会话列表总条数、分页会话概要数组（sessionId、标题、更新时间、状态）。

## 7.4 dialogueMsgList 获取会话内消息（分页）

用途：进入某个会话，加载该会话问答历史。

入参：sessionId、分页offset、limit；鉴权校验session归属uid。

返回：消息总条数，会话内消息明细列表（过滤软删除消息）。

## 7.5 dialogueMsgDelete 删除单条消息

用途：用户删除会话中某一条问答记录。

入参：sessionId、msgId；服务端校验uid与会话、消息归属关系。

返回：操作成功状态。

## 7.6 dialogueSessionClear 清空会话消息

用途：清空一个会话全部问答消息，会话本身保留。

入参：sessionId；鉴权校验归属。

返回：操作成功状态。

**批量性能约束**：MVP 阶段单条会话清空的消息上限设为 `GlobalConstDialogueClearMaxMsgLimit`（建议 1000）。超过上限时返回业务错误码 `ErrorCodeDialogueClearLimitExceeded`（定义见 8.5 章节），不执行操作，避免单次 updateMany 命中过多文档导致 MongoDB 超时。后续迭代可改为 `bulkWrite` 分批更新。

# 八、关键设计要点 & 风险控制

## 8.1 权限控制

- 所有接口必须携带合法Token，统一鉴权拦截。
- 用户仅允许读写自身UID下的会话与消息，禁止跨UID越权查询、修改、删除其他用户对话数据。
- 会话创建、上下文截断策略、删除与清空逻辑全部由服务端实现，前端仅负责入参传入与结果展示。

## 8.2 数据校验（防脏数据核心策略）

- **枚举强校验**：会话状态、发送方类型、问题类型、消息状态全部后端枚举校验，非法值直接拦截。

> 风险点：前端传入非法枚举值直接入库，产生脏数据。
> 规避方案：所有入参必须经过后端枚举合法性校验，不直接透传前端原始数据入库。

- **参数完整性校验**：用户提问文本、图片资源至少一项不为空；图片URL格式校验；关联错题ID格式合法性校验。

> 风险点：空提问、非法资源地址入库。
> 规避方案：接口层前置参数强校验，不合法请求直接返回错误。

- **会话归属校验**：所有会话操作，必须校验sessionId归属当前登录UID。

> 风险点：越权篡改他人会话数据。
> 规避方案：每一次会话/消息操作都校验UID归属关系，不相信前端传入的归属标识。

- **异常消息兜底**：AI调用超时、报错场景，仍然写入消息记录，标记失败状态。

> 风险点：AI异常时对话丢失，无法排查线上问题。
> 规避方案：无论AI返回成功或失败，对话记录必须完整落库，通过`MsgStatus`字段标记执行结果。

- **内容清洗**：用户输入文本过滤高危特殊字符，执行文本长度限制。

> 风险点：超大文本、恶意特殊字符造成MongoDB文档异常。
> 规避方案：业务层做内容过滤与长度截断，超限请求直接拦截。

- **并发写冲突防护**：用户短时间连续多次提交提问，会话主文档 `UpdateTime` 采用 MongoDB `$currentDate` 操作符更新（服务器端原子写入）。

> 风险点：Go 侧 `time.Now()` 在并发请求下可能因进程内时钟读取先后产生时序错乱，导致会话列表排序不准。
> 规避方案：更新会话主表 `UpdateTime` 统一使用 `$currentDate: {updateTime: true}` 操作符，由 MongoDB 服务器在执行时写入精确时间，彻底消除进程内竞态。**严禁用 `$set: {updateTime: time.Now().UnixMilli()}` 方式更新**。

## 8.3 缓存策略（复用 goburrow/cache，与现有模块完全一致）

现有约定：`nodes/logic/db/cache.go`已引入 `github.com/goburrow/cache`，学情、玩家缓存统一使用 `cache.WithExpireAfterAccess(60*time.Minute)` 过期策略。对话模块仅缓存会话元数据，完整消息明细不进入内存缓存。

### 缓存初始化（完全对齐 studyprofile）

对话缓存初始化复用 studyprofile 的延迟初始化模式：

1. 在 `nodes/logic/db/cache.go` 中新增：

   ```go
   var dialogueSessionCache cache.Cache // 延迟声明，与 studyProfileCache 同模式

   func InitDialogueSessionCache() {
       cfgMaxSize, _ := config.GetGlobalConstCfg(config.GlobalConstDialogueSessionCacheLimit)
       cfgExpire, _ := config.GetGlobalConstCfg(config.GlobalConstDialogueSessionCacheExpireTime)
       ... // cache.New() 创建，逻辑与 InitStudyProfileCache() 完全一致
   }
   ```

2. 在 `nodes/logic/db/component.go` 的 `Component.Init()` 中，紧接 `InitStudyProfileCache()` 之后调用 `InitDialogueSessionCache()`。
3. 对话 DAO 层通过 `dialogueSessionCache` 读写缓存，对外暴露 `GetDialogueSessionCache` / `InvalidateDialogueSessionCache` 方法。

### 缓存配置来源

通过 `internal/config` 包的 `GlobalConstCfg` 配置表读取，配置由 `config/Excels/GlobalConst.xlsx` 导出，服务启动时加载。

| ID   | 枚举名                                    | DefaultValue | 说明                                               |
| ---- | ----------------------------------------- | ------------ | -------------------------------------------------- |
| 1101 | GlobalConstDialogueSessionCacheLimit      | 200          | 会话元数据缓存最大条目，-1 代表无上限              |
| 1102 | GlobalConstDialogueSessionCacheExpireTime | 60           | 会话元数据访问过期时间，单位分钟                   |
| 1103 | GlobalConstDialogueMaxContextRound        | 8            | AI 上下文最大保留轮数，context_calc 组件读取该配置 |
| 1104 | GlobalConstDialogueClearMaxMsgLimit       | 1000         | 单次清空会话消息数上限                             |

- 缓存 Key：`sessionId` 字符串；缓存 Value：会话简要元数据 `db.DialogueTable`。
- 更新策略：会话更新、清空、删除操作执行时，主动调用 `InvalidateDialogueSessionCache(sessionId)` 使缓存失效。
- 击穿兜底：缓存未命中则查询 MongoDB 并回填缓存。
- 架构安全：ET 框架 UID 分片绑定单一 Logic 节点，内存缓存无跨节点丢失问题，无需 Redis。

重要约束：完整消息明细**禁止进入内存缓存**；历史消息回看直接查询MongoDB，避免大量长对话占用服务内存。

## 8.4 核心设计优势与风险规避

- **业务收敛**：AI上下文截断策略收敛在 `context_calc.go`，后续调整上下文轮数、过滤规则仅修改该纯规则组件。
- **数据解耦**：会话主文档、消息明细分集合存储，规避单文档消息无限膨胀问题；会话列表查询仅访问轻量会话主集合。
- **全量日志兜底**：AI调用无论成功失败对话全部落库，支撑后台排查、用户行为统计、AI模型迭代。
- **越权风险规避**：所有会话、消息操作强制校验UID归属。
- **内存风险规避**：仅缓存会话元信息，问答消息不进入内存缓存，防止内存溢出。
- **上下文超长风险规避**：统一裁剪组件，严格控制送入AI的消息轮数，避免Prompt超限。

## 8.5 对话模块专用错误码（ErrorCode.xlsx 需提前定义）

在 `config/Excels/ErrorCode.xlsx` 中新增以下对话模块错误码，开发前必须通过 ETConfigExporter 导出 `internal/config/ErrorCode_enum.go`：

| Code                         | ErrorCode 常量名                       | 说明                                    |
| ---------------------------- | -------------------------------------- | --------------------------------------- |
| 待定（选对话段 id，如 2xxx） | `ErrorCodeDialogueSessionNotFound`     | 指定 sessionId 不存在                   |
|                              | `ErrorCodeDialogueMsgNotFound`         | 指定 msgId 不存在                       |
|                              | `ErrorCodeDialogueSessionCleared`      | 会话已被清空                            |
|                              | `ErrorCodeDialogueBelongsToOtherUser`  | 越权访问他人会话/消息                   |
|                              | `ErrorCodeDialogueInvalidQuestionType` | 问题类型枚举非法                        |
|                              | `ErrorCodeDialogueInvalidSenderType`   | 发送方枚举非法                          |
|                              | `ErrorCodeDialogueQuestionEmpty`       | 用户文本和图片同时为空                  |
|                              | `ErrorCodeDialogueClearLimitExceeded`  | 单次清空消息数超过上限                  |
|                              | `ErrorCodeDialogueCreateSessionFail`   | 创建会话失败（DB 写入异常）             |
|                              | `ErrorCodeDialogueWriteMsgFail`        | 写入消息失败（DB 写入异常）             |
|                              | `ErrorCodeDialogueCallAIFail`          | AI 智能体调用失败（仅记录，消息仍落库） |

> 所有 handler 通过 `handleBizErr`（与 studyprofile/handler.go:31 同构的工具函数）统一返回错误码。

# 九、MVP 功能边界

- ✅ 实现：文字+图片OCR提问对话落库；会话创建；AI上下文裁剪；会话列表分页；会话内消息分页查询；单条消息软删除；会话清空（标记删除）；权限校验；异常对话记录兜底落库；配置驱动上下文最大轮数；与学情画像模块联动获取用户学情。
- ❌ 不实现：对话内容全文检索；会话批量导出；对话标签自动打标；后台管理端对话查看；复杂会话归档逻辑；内容敏感词检测。

# 十、工程约定对齐速查表

| 原文档问题            | 修正后                                                                                                                | 参考现有代码                                      |
| --------------------- | --------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------- |
| UID类型               | UID统一使用`int64`                                                                                                    | `actor_player.go`，studyprofile模块               |
| 模块目录              | `nodes/logic/module/dialogue`，与inventory、studyprofile同级                                                          | `nodes/logic/module/inventory/`                   |
| IPlayerModule接口约束 | 实现`Name() / MountToEntity() / FlushDirty() / RegisterHandlers()`，注册进`playerModules`切片                         | `actor_player.go IPlayerModule`                   |
| FlushDirty实现        | 消息全部直写DB，不在ECS缓存消息；FlushDirty仅负责刷会话元数据、失效用户会话缓存                                       | studyprofile `component.go`                       |
| Proto协议             | 新建`msg_dialogue.proto`，执行脚本生成pb代码                                                                          | `msg_study_profile.proto`、`msg_player.proto`     |
| 缓存库                | goburrow/cache；仅缓存会话元数据，消息明细不缓存                                                                      | nodes/logic/db/cache.go                           |
| 时间字段              | `CreateTime`、`UpdateTime`使用`int64`毫秒时间戳                                                                       | player_table、study_profile_dao                   |
| DAO模式               | db包定义对外Table模型 + 内部doc双向转换 + init自动注册索引，业务模块不直接操作mongoClient                             | study_profile_dao.go、player_dao.go               |
| 循环依赖规避          | `DialogueTable`、`DialogueMsgTable`定义在db包；业务模块引用db导出结构体，db不import业务模块                           | studyprofile模块循环依赖注释                      |
| MountToEntity         | 参数顺序 `(entity *ecs.Entity, playerId int64)`，内部通过 db.GetPlayerTable(playerId) 拿 UID，对话全部按 UID 维度存储 | studyprofile component.go:74 / actor_player.go:37 |
| 缓存与业务配置        | 缓存参数、AI上下文轮数均读取GlobalConstCfg配表                                                                        | studyprofile缓存配置方案                          |
| 纯规则组件            | context_calc为纯计算层，无DB/缓存IO                                                                                   | studyprofile calculator/profile_calc.go           |

# 十一、后续迭代规划（非MVP）

> 该部分需求不纳入MVP开发范围，作为后续迭代储备。

1. 请求幂等：前端传入requestId，后端实现提问幂等，避免重复提交产生重复问答。
2. 内容安全：预留用户提问、AI回答内容检测钩子，用于敏感内容识别拦截。
3. 会话自动归档：长时间无访问的会话自动归档，降低会话列表加载压力。
4. 游标分页：长会话场景替换offset分页，使用`msgSeq`游标分页提升查询性能。
5. AI自动生成会话标题：基于会话问答内容自动生成会话标题。

---

文档说明：

1. 完全对齐《学情画像模块-详细落地实现方案（MVP）》文档格式、术语、章节结构；
2. 已补齐全部业务修复点：FlushDirty职责、消息状态、软删除语义、完整Mongo索引、GlobalConst配表、并发防护、学情模块联动；
3. 口语化描述全部替换为技术书面表述，风险点统一使用「风险点+规避方案」格式；
4. 非MVP需求统一收纳在「后续迭代规划」章节，不混入MVP正文。
