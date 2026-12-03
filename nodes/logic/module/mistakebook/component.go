// nodes/logic/module/mistakebook/component.go
package mistakebook

import (
	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	"github.com/Necolas1024/math-mentor/internal/errs"
	clog "github.com/cherry-game/cherry/logger"

	"github.com/Necolas1024/math-mentor/nodes/logic/db"
)

// MistakeBookComponent 错题管理 ECS 组件 - 纯数据容器
type MistakeBookComponent struct {
	ecs.BaseComponent

	uid   int64
	dirty bool
}

// NewMistakeBookComponent 创建组件
func NewMistakeBookComponent(uid int64) *MistakeBookComponent {
	return &MistakeBookComponent{
		BaseComponent: ecs.NewBaseComponent[*MistakeBookComponent](),
		uid:           uid,
	}
}

// OnInit 组件生命周期：挂载时日志记录
func (c *MistakeBookComponent) OnInit() {
	clog.Debugf("[MistakeBookComponent] uid=%d mounted", c.uid)
}

// OnDestroy 组件生命周期：从实体移除
func (c *MistakeBookComponent) OnDestroy() {}

// UID 返回用户 uid
func (c *MistakeBookComponent) UID() int64 { return c.uid }

// IsDirty / MarkDirty / ClearDirty
func (c *MistakeBookComponent) IsDirty() bool { return c.dirty }
func (c *MistakeBookComponent) MarkDirty()    { c.dirty = true }
func (c *MistakeBookComponent) ClearDirty()   { c.dirty = false }

// ======== Sys 全局单例（实现 IPlayerModule）========

// Sys 错题管理模块全局单例，实现 IPlayerModule
var Sys = &MistakeBookSys{}

type MistakeBookSys struct{}

func (s *MistakeBookSys) Name() string { return "MistakeBook" }

// MountToEntity 挂载组件：参数顺序 (entity, playerID uint64)
// 通过 db.GetPlayerTable(playerID) 拿到 UID，错题全部按 UID 维度存储
func (s *MistakeBookSys) MountToEntity(entity *ecs.Entity, playerID uint64) error {
	if entity == nil {
		return errs.New(config.ErrorCodeParamInvalid).SetDetail("mistakebook: entity is nil")
	}
	pt, found := db.GetPlayerTable(playerID)
	if !found {
		return errs.New(config.ErrorCodeUserNotFound).SetDetailf("mistakebook: player not found for playerID=%d", playerID)
	}
	if !entity.AddComponent(NewMistakeBookComponent(pt.UID)) {
		return errs.New(config.ErrorCodeParamInvalid).SetDetail("mistakebook: duplicate component id")
	}
	return nil
}

// FlushDirty 玩家下线时落地脏数据
// 错题模块直写 MongoDB，ECS 组件不缓存错题内容；FlushDirty 仅失效统计缓存
func (s *MistakeBookSys) FlushDirty(entity *ecs.Entity, playerID uint64) error {
	if entity == nil {
		return nil
	}
	comp, found := entity.GetComponentT[*MistakeBookComponent]()
	if !found || comp == nil {
		return nil
	}
	// 错题模块无内存脏数据需要落盘（全部直写 DB）
	// 仅失效统计缓存，确保下次登录重新聚合
	db.InvalidateMistakeBookStatCache(comp.UID())
	if comp.IsDirty() {
		comp.ClearDirty()
	}
	return nil
}

// RegisterHandlers 注册 6 个接口 handler
func (s *MistakeBookSys) RegisterHandlers(actor ecs.IEntityActor, register func(string, interface{})) {
	register("mistakeBookAddFromDialogue", MistakeBookAddFromDialogueHandler(actor))
	register("mistakeBookList", MistakeBookListHandler(actor))
	register("mistakeBookDetail", MistakeBookDetailHandler(actor))
	register("mistakeBookTagUpdate", MistakeBookTagUpdateHandler(actor))
	register("mistakeBookDelete", MistakeBookDeleteHandler(actor))
	register("mistakeBookStatSummary", MistakeBookStatSummaryHandler(actor))
}
