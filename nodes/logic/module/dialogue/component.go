// nodes/logic/module/dialogue/component.go
package dialogue

import (
	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	"github.com/Necolas1024/math-mentor/internal/errs"
	clog "github.com/cherry-game/cherry/logger"

	"github.com/Necolas1024/math-mentor/nodes/logic/db"
)

// DialogueComponent 对话管理 ECS 组件 - 纯数据容器
type DialogueComponent struct {
	ecs.BaseComponent

	uid   int64
	dirty bool
}

// NewDialogueComponent 创建组件
func NewDialogueComponent(uid int64) *DialogueComponent {
	return &DialogueComponent{
		BaseComponent: ecs.NewBaseComponent[*DialogueComponent](),
		uid:           uid,
	}
}

// OnInit 组件生命周期：挂载时预加载用户会话元数据
func (c *DialogueComponent) OnInit() {
	clog.Debugf("[DialogueComponent] uid=%d mounted", c.uid)
}

// OnDestroy 组件生命周期：从实体移除
func (c *DialogueComponent) OnDestroy() {}

// UID 返回用户 uid
func (c *DialogueComponent) UID() int64 { return c.uid }

// IsDirty / MarkDirty / ClearDirty
func (c *DialogueComponent) IsDirty() bool { return c.dirty }
func (c *DialogueComponent) MarkDirty()    { c.dirty = true }
func (c *DialogueComponent) ClearDirty()   { c.dirty = false }

// ======== Sys 全局单例（实现 IPlayerModule）========

// Sys 对话管理模块全局单例，实现 IPlayerModule
var Sys = &DialogueSys{}

type DialogueSys struct{}

func (s *DialogueSys) Name() string { return "Dialogue" }

// MountToEntity 挂载组件：参数顺序 (entity, playerID)
// 通过 db.GetPlayerTable(playerID) 拿到 UID，对话全部按 UID 维度存储
func (s *DialogueSys) MountToEntity(entity *ecs.Entity, playerID uint64) error {
	if entity == nil {
		return errs.New(config.ErrorCodeParamInvalid).SetDetail("dialogue: entity is nil")
	}
	pt, found := db.GetPlayerTable(playerID)
	if !found {
		return errs.New(config.ErrorCodeUserNotFound).SetDetailf("dialogue: player not found for playerID=%d", playerID)
	}
	if !entity.AddComponent(NewDialogueComponent(pt.UID)) {
		return errs.New(config.ErrorCodeParamInvalid).SetDetail("dialogue: duplicate component id")
	}
	return nil
}

// FlushDirty 玩家下线时落地脏数据
// 对话模块消息全部直写 MongoDB，不在 ECS 组件缓存消息
// FlushDirty 仅职责：失效当前用户全部会话元数据缓存；不做消息落盘
func (s *DialogueSys) FlushDirty(entity *ecs.Entity, playerID uint64) error {
	if entity == nil {
		return nil
	}
	comp, found := entity.GetComponentT[*DialogueComponent]()
	if !found || comp == nil {
		return nil
	}
	// 对话模块无内存脏数据需要落盘（消息全部直写 DB）
	// 仅失效用户会话缓存，确保下次登录从 DB 全量加载
	if comp.IsDirty() {
		comp.ClearDirty()
	}
	return nil
}

// RegisterHandlers 注册 6 个接口 handler
func (s *DialogueSys) RegisterHandlers(actor ecs.IEntityActor, register func(string, interface{})) {
	register("dialogueSessionCreate", DialogueSessionCreateHandler(actor))
	register("dialogueQuestionSubmit", DialogueQuestionSubmitHandler(actor))
	register("dialogueSessionList", DialogueSessionListHandler(actor))
	register("dialogueMsgList", DialogueMsgListHandler(actor))
	register("dialogueMsgDelete", DialogueMsgDeleteHandler(actor))
	register("dialogueSessionClear", DialogueSessionClearHandler(actor))
}
