// nodes/logic/module/mistakebook/handler.go
package mistakebook

import (
	"github.com/Necolas1024/math-mentor/internal/code"
	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	"github.com/Necolas1024/math-mentor/internal/errs"
	"github.com/Necolas1024/math-mentor/internal/pb"
	cproto "github.com/cherry-game/cherry/net/proto"

	"github.com/Necolas1024/math-mentor/nodes/logic/db"
)

// ======== 工具函数 ========

func getMistakeBookComp(ctx ecs.IEntityActor) (*MistakeBookComponent, bool) {
	e := ctx.Entity()
	if e == nil {
		return nil, false
	}
	return e.GetComponentT[*MistakeBookComponent]()
}

func notLogin(ctx ecs.IEntityActor, session *cproto.Session) {
	ctx.ResponseCode(session, code.PlayerNotLogin)
}

func handleBizErr(ctx ecs.IEntityActor, session *cproto.Session, err error) {
	be := errs.AsBiz(err)
	if be == nil {
		ctx.ResponseCode(session, code.Error)
		return
	}
	ctx.ResponseCode(session, int32(be.Code))
}

// ======== 7.1 从对话加入错题本 ========

func MistakeBookAddFromDialogueHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.MistakeBookAddFromDialogueRequest) {
	return func(session *cproto.Session, req *pb.MistakeBookAddFromDialogueRequest) {
		comp, ok := getMistakeBookComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if req == nil || req.RelatedDialogueId == "" {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).SetDetail("nil request or empty relatedDialogueId"))
			return
		}

		// 1. 校验关联的对话消息存在且归属当前用户
		// （mistakebook 不主动依赖 dialogue 业务包，但可通过 db 包查询 DialogueMsgTable）
		msg, err := db.LoadDialogueMsgByID(req.RelatedDialogueId)
		if err != nil || msg == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookRelatedDialogueNotFound).SetDetailf("related dialogue msg not found: %s", req.RelatedDialogueId))
			return
		}
		// 通过 session 反查归属：先拿会话 → 比对 UID
		sessionTable, found := db.GetDialogueSession(msg.SessionID)
		if !found || sessionTable == nil || sessionTable.UID != comp.UID() {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookBelongsToOtherUser).SetDetail("related dialogue does not belong to current user"))
			return
		}

		// 2. 防重复：同一对话消息不能重复加入
		exists, err := db.ExistsMistakeBookByDialogue(comp.UID(), req.RelatedDialogueId)
		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("ExistsMistakeBookByDialogue fail: %v", err).SetCause(err))
			return
		}
		if exists {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookAlreadyAdded).SetDetailf("dialogue already added to mistakebook: %s", req.RelatedDialogueId))
			return
		}

		// 2. 校验标签（用户传入），无效则回退为自动打标
		finalTags := filterValidTags(req.MistakeTags)
		if len(finalTags) == 0 {
			finalTags = BuildMistakeTags(req.UserAnswer, "", "")
		}

		// 3. 上限校验（1203 全局配置）
		cfgMax, _ := config.GetGlobalConstCfg(config.GlobalConstMistakeBookMaxTagCount)
		maxTagCount := int(cfgMax.DefaultValue)
		if maxTagCount <= 0 {
			maxTagCount = 5 // 兜底：最多 5 个标签
		}
		if len(finalTags) > maxTagCount {
			finalTags = finalTags[:maxTagCount]
		}

		// 4. 通过 DAO 构造方法初始化 Table（统一生成 MistakeID / CreateTime fallback / IsDeleted=false）
		table := db.NewMistakeBookForAdd(comp.UID())
		table.RelatedDialogueID = req.RelatedDialogueId
		table.UserAnswer = req.UserAnswer
		table.MistakeTags = finalTags
		table.KnowledgeTags = req.KnowledgeTags
		table.Subject = req.Subject
		created, err := db.CreateMistakeBook(table)
		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookAddFail).SetDetailf("CreateMistakeBook fail: %v", err).SetCause(err))
			return
		}

		// 5. 学情画像联动：同步薄弱知识点 + 错题标签分布（+1）
		if len(finalTags) > 0 || len(req.KnowledgeTags) > 0 {
			_ = db.SyncMistakeBookWeakPoints(comp.UID(), req.KnowledgeTags, finalTags, +1)
		}

		// 6. 失效用户统计缓存
		db.InvalidateMistakeBookStatCache(comp.UID())

		ctx.Response(session, &pb.MistakeBookAddFromDialogueResponse{
			MistakeBook: buildPBMistakeBook(created),
		})
	}
}

// ======== 7.2 错题列表分页 ========

func MistakeBookListHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.MistakeBookListRequest) {
	return func(session *cproto.Session, req *pb.MistakeBookListRequest) {
		comp, ok := getMistakeBookComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}

		offset := int64(0)
		cfgDefault, _ := config.GetGlobalConstCfg(config.GlobalConstMistakeBookListDefaultPageSize)
		limit := int64(cfgDefault.DefaultValue)
		if limit <= 0 {
			limit = 20 // 兜底
		}
		if req != nil {
			if req.Offset > 0 {
				offset = int64(req.Offset)
			}
			if req.Limit > 0 && req.Limit <= 100 {
				limit = int64(req.Limit)
			}
		}

		// 标签筛选：过滤无效标签
		var filterTags []pb.MistakeBookTag
		if req != nil {
			filterTags = filterValidTags(req.FilterTags)
		}

		list, total, err := db.ListMistakeBooks(comp.UID(), filterTags, offset, limit)
		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("ListMistakeBooks fail: %v", err).SetCause(err))
			return
		}

		ctx.Response(session, &pb.MistakeBookListResponse{
			Total:        total,
			MistakeBooks: buildPBMistakeBookList(list),
		})
	}
}

// ======== 7.3 错题详情 ========

func MistakeBookDetailHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.MistakeBookDetailRequest) {
	return func(session *cproto.Session, req *pb.MistakeBookDetailRequest) {
		comp, ok := getMistakeBookComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if req == nil || req.MistakeId == "" {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).SetDetail("nil request or empty mistakeId"))
			return
		}

		// 1. 按 mistakeId 查询
		table, err := db.LoadMistakeBookByID(req.MistakeId)
		if err != nil || table == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookNotFound).SetDetailf("mistake not found: %s", req.MistakeId))
			return
		}
		// 2. 归属校验
		if table.UID != comp.UID() {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookBelongsToOtherUser).SetDetail("mistake does not belong to current user"))
			return
		}

		ctx.Response(session, &pb.MistakeBookDetailResponse{
			MistakeBook: buildPBMistakeBook(table),
		})
	}
}

// ======== 7.4 更新错题标签 ========

func MistakeBookTagUpdateHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.MistakeBookTagUpdateRequest) {
	return func(session *cproto.Session, req *pb.MistakeBookTagUpdateRequest) {
		comp, ok := getMistakeBookComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if req == nil || req.MistakeId == "" {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).SetDetail("nil request or empty mistakeId"))
			return
		}

		// 1. 先查现有记录（用于归属校验 + diff delta）
		table, err := db.LoadMistakeBookByID(req.MistakeId)
		if err != nil || table == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookNotFound).SetDetailf("mistake not found: %s", req.MistakeId))
			return
		}
		if table.UID != comp.UID() {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookBelongsToOtherUser).SetDetail("mistake does not belong to current user"))
			return
		}

		// 2. 标签校验 + 去重
		finalTags := filterValidTags(req.MistakeTags)
		cfgMax, _ := config.GetGlobalConstCfg(config.GlobalConstMistakeBookMaxTagCount)
		maxTagCount := int(cfgMax.DefaultValue)
		if maxTagCount <= 0 {
			maxTagCount = 5
		}
		if len(finalTags) > maxTagCount {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookTagExceedLimit).SetDetailf("tag count %d exceeds max %d", len(finalTags), maxTagCount))
			return
		}
		// 空标签不允许
		if len(finalTags) == 0 {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookTagEmpty).SetDetail("at least one valid mistakeTag required"))
			return
		}

		// 3. DAO 层更新
		if err := db.UpdateMistakeBookTags(req.MistakeId, finalTags, req.KnowledgeTags); err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("UpdateMistakeBookTags fail: %v", err).SetCause(err))
			return
		}

		// 4. 学情画像联动：按 diff 回滚旧标签 + 累加新标签
		toRollback, toAdd := diffTags(table.MistakeTags, finalTags)
		for _, tag := range toRollback {
			_ = db.SyncMistakeBookWeakPoints(comp.UID(), nil, []pb.MistakeBookTag{tag}, -1)
		}
		for _, tag := range toAdd {
			_ = db.SyncMistakeBookWeakPoints(comp.UID(), nil, []pb.MistakeBookTag{tag}, +1)
		}
		// 知识点标签也做 diff：先查旧 KnowledgeTags（table.KnowledgeTags），回滚旧的 + 累加新的
		ktRollback, ktAdd := diffStringTags(table.KnowledgeTags, req.KnowledgeTags)
		for _, kt := range ktRollback {
			_ = db.SyncMistakeBookWeakPoints(comp.UID(), []string{kt}, nil, -1)
		}
		for _, kt := range ktAdd {
			_ = db.SyncMistakeBookWeakPoints(comp.UID(), []string{kt}, nil, +1)
		}

		// 5. 失效统计缓存
		db.InvalidateMistakeBookStatCache(comp.UID())

		// 6. 返回更新后的详情
		updated, _ := db.LoadMistakeBookByID(req.MistakeId)
		ctx.Response(session, &pb.MistakeBookTagUpdateResponse{
			MistakeBook: buildPBMistakeBook(updated),
		})
	}
}

// ======== 7.5 软删除错题 ========

func MistakeBookDeleteHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.MistakeBookDeleteRequest) {
	return func(session *cproto.Session, req *pb.MistakeBookDeleteRequest) {
		comp, ok := getMistakeBookComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if req == nil || req.MistakeId == "" {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).SetDetail("nil request or empty mistakeId"))
			return
		}

		// 1. 查询 + 归属校验
		table, err := db.LoadMistakeBookByID(req.MistakeId)
		if err != nil || table == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookNotFound).SetDetailf("mistake not found: %s", req.MistakeId))
			return
		}
		if table.UID != comp.UID() {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookBelongsToOtherUser).SetDetail("mistake does not belong to current user"))
			return
		}

		// 2. 软删除
		if err := db.SoftDeleteMistakeBook(req.MistakeId); err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookDeleteFail).SetDetailf("SoftDeleteMistakeBook fail: %v", err).SetCause(err))
			return
		}

		// 3. 学情画像联动：回滚（-1）该错题的所有标签和知识点
		if len(table.MistakeTags) > 0 || len(table.KnowledgeTags) > 0 {
			_ = db.SyncMistakeBookWeakPoints(comp.UID(), table.KnowledgeTags, table.MistakeTags, -1)
		}

		// 4. 失效统计缓存
		db.InvalidateMistakeBookStatCache(comp.UID())

		ctx.Response(session, &pb.MistakeBookDeleteResponse{})
	}
}

// ======== 7.6 错题统计摘要 ========

func MistakeBookStatSummaryHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.MistakeBookStatSummaryRequest) {
	return func(session *cproto.Session, req *pb.MistakeBookStatSummaryRequest) {
		comp, ok := getMistakeBookComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}

		var stat *db.MistakeBookTagStat
		var err error

		scope := pb.MistakeBookStatScope_MBSS_USER // 默认单用户
		if req != nil {
			scope = req.Scope
		}

		switch scope {
		case pb.MistakeBookStatScope_MBSS_USER:
			// 先查缓存，不命中则聚合
			if cached, found := db.GetMistakeBookStatCache(comp.UID()); found && cached != nil {
				stat = cached
			} else {
				stat, err = db.AggregateMistakeBookTagStat(comp.UID())
				if err == nil && stat != nil {
					db.PutMistakeBookStatCache(comp.UID(), stat)
				}
			}
		case pb.MistakeBookStatScope_MBSS_GLOBAL:
			// 🔒 安全收敛：全局错题统计统一归 admin 节点（见 docs/后台权限模块-详细落地实现方案 5.7）
			// 玩家侧此分支无管理员鉴权，已被关闭防止越权；admin 节点独立提供 /admin/stats/mistake-tags
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).
				SetDetailf("MBSS_GLOBAL 已下线，请使用 admin 节点 /admin/stats/mistake-tags"))
			return
		default:
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).SetDetailf("invalid scope: %d", scope))
			return
		}

		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeMistakeBookStatQueryFail).SetDetailf("stat agg fail: %v", err).SetCause(err))
			return
		}

		ctx.Response(session, &pb.MistakeBookStatSummaryResponse{
			Stat: buildPBMistakeBookStat(stat),
		})
	}
}
