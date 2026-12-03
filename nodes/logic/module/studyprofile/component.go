// Package studyprofile ECS 组件：学情画像
package studyprofile

import (
	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	"github.com/Necolas1024/math-mentor/internal/errs"
	clog "github.com/cherry-game/cherry/logger"

	"github.com/Necolas1024/math-mentor/nodes/logic/db"
)

// StudyProfileComponent 学情画像 ECS 组件 - 纯数据容器
type StudyProfileComponent struct {
	ecs.BaseComponent

	uid     int64
	profile *db.StudyProfileTable
	dirty   bool
}

// NewStudyProfileComponent 创建组件
func NewStudyProfileComponent(uid int64) *StudyProfileComponent {
	return &StudyProfileComponent{
		BaseComponent: ecs.NewBaseComponent[*StudyProfileComponent](),
		uid:           uid,
	}
}

// OnInit 组件生命周期：挂载时预加载画像数据
func (c *StudyProfileComponent) OnInit() {
	c.profile, _ = db.GetStudyProfileTable(c.uid)
	if c.profile == nil {
		clog.Debugf("[StudyProfileComponent] uid=%d no profile yet (first login)", c.uid)
	} else {
		clog.Debugf("[StudyProfileComponent] uid=%d profile loaded, grade=%s", c.uid, c.profile.Grade)
	}
}

// OnDestroy 组件生命周期：从实体移除
func (c *StudyProfileComponent) OnDestroy() {}

// UID 返回用户 uid
func (c *StudyProfileComponent) UID() int64 { return c.uid }

// Profile 返回已加载的画像数据，可能为 nil（首登未填写问卷）
func (c *StudyProfileComponent) Profile() *db.StudyProfileTable { return c.profile }

// HasSubmitted 是否已填写问卷
func (c *StudyProfileComponent) HasSubmitted() bool { return c.profile != nil }

// SetProfile 设置画像数据并标记 dirty
func (c *StudyProfileComponent) SetProfile(p *db.StudyProfileTable) {
	c.profile = p
	c.dirty = true
}

// IsDirty / MarkDirty / ClearDirty
func (c *StudyProfileComponent) IsDirty() bool { return c.dirty }
func (c *StudyProfileComponent) MarkDirty()    { c.dirty = true }
func (c *StudyProfileComponent) ClearDirty()   { c.dirty = false }

// ======== Sys 全局单例（实现 IPlayerModule）========

// Sys 学情画像模块全局单例，实现 IPlayerModule
var Sys = &StudyProfileSys{}

type StudyProfileSys struct{}

func (s *StudyProfileSys) Name() string { return "StudyProfile" }

// MountToEntity 挂载组件：ECS 参数是 playerID，学情画像按 uid 存储
// 所以必须先通过 db.GetPlayerTable(playerID) 拿到 UID
func (s *StudyProfileSys) MountToEntity(entity *ecs.Entity, playerID uint64) error {
	if entity == nil {
		return errs.New(config.ErrorCodeParamInvalid).SetDetail("studyprofile: entity is nil")
	}
	pt, found := db.GetPlayerTable(playerID)
	if !found {
		return errs.New(config.ErrorCodeUserNotFound).SetDetailf("studyprofile: player not found for playerID=%d", playerID)
	}
	if !entity.AddComponent(NewStudyProfileComponent(pt.UID)) {
		return errs.New(config.ErrorCodeParamInvalid).SetDetail("studyprofile: duplicate component id")
	}
	return nil
}

// FlushDirty 玩家下线时落地脏数据
func (s *StudyProfileSys) FlushDirty(entity *ecs.Entity, playerID uint64) error {
	if entity == nil {
		return nil
	}
	comp, found := entity.GetComponentT[*StudyProfileComponent]()
	if !found || comp == nil || !comp.IsDirty() {
		return nil
	}
	profile := comp.Profile()
	if profile == nil {
		return nil
	}
	if err := db.SaveStudyProfileToDB(profile); err != nil {
		return err
	}
	db.InvalidateStudyProfileCache(comp.UID())
	comp.ClearDirty()
	return nil
}

// RegisterHandlers 注册 4 个接口 handler
func (s *StudyProfileSys) RegisterHandlers(actor ecs.IEntityActor, register func(string, interface{})) {
	register("studyProfileStatus", StudyProfileStatusHandler(actor))
	register("studyProfileSubmit", StudyProfileSubmitHandler(actor))
	register("studyProfileGet", StudyProfileGetHandler(actor))
	register("studyProfileUpdate", StudyProfileUpdateHandler(actor))
}
