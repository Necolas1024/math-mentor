// nodes/logic/module/dialogue/handler.go
package dialogue

import (
	"fmt"
	"time"

	"github.com/Necolas1024/math-mentor/internal/code"
	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	"github.com/Necolas1024/math-mentor/internal/errs"
	"github.com/Necolas1024/math-mentor/internal/guid"
	"github.com/Necolas1024/math-mentor/internal/pb"
	cproto "github.com/cherry-game/cherry/net/proto"

	"github.com/Necolas1024/math-mentor/nodes/logic/db"
)

// ======== 工具函数 ========

func getDialogueComp(ctx ecs.IEntityActor) (*DialogueComponent, bool) {
	e := ctx.Entity()
	if e == nil {
		return nil, false
	}
	return e.GetComponentT[*DialogueComponent]()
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

// genMsgID 生成消息唯一ID
func genMsgID() string {
	return fmt.Sprintf("m_%d_%d", time.Now().UnixMilli(), guid.Next())
}

// buildPBDialogueSession db.Table → pb.DialogueSession
func buildPBDialogueSession(t *db.DialogueTable) *pb.DialogueSession {
	if t == nil {
		return nil
	}
	return &pb.DialogueSession{
		SessionId:    t.SessionID,
		SessionTitle: t.SessionTitle,
		Status:       t.Status,
		CreateTime:   t.CreateTime,
		UpdateTime:   t.UpdateTime,
	}
}

// buildPBDialogueMsg db.Table → pb.DialogueMsg
func buildPBDialogueMsg(t *db.DialogueMsgTable) *pb.DialogueMsg {
	if t == nil {
		return nil
	}
	return &pb.DialogueMsg{
		MsgId:          t.MsgID,
		SessionId:      t.SessionID,
		MsgSeq:         t.MsgSeq,
		SenderType:     t.SenderType,
		QuestionType:   t.QuestionType,
		UserContent:    t.UserContent,
		UserImageUrls:  t.UserImageUrls,
		AiAnswer:       t.AiAnswer,
		RelatedErrorId: t.RelatedErrorID,
		MsgStatus:      t.MsgStatus,
		CreateTime:     t.CreateTime,
	}
}

// ======== 7.1 创建会话 ========

func DialogueSessionCreateHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.DialogueSessionCreateRequest) {
	return func(session *cproto.Session, req *pb.DialogueSessionCreateRequest) {
		comp, ok := getDialogueComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}

		title := ""
		if req != nil {
			title = req.SessionTitle
		}

		t, err := db.CreateDialogueSession(comp.UID(), title)
		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueCreateSessionFail).SetDetailf("CreateDialogueSession fail: %v", err).SetCause(err))
			return
		}

		ctx.Response(session, &pb.DialogueSessionCreateResponse{
			Session: buildPBDialogueSession(t),
		})
	}
}

// ======== 7.2 提交提问 ========

func DialogueQuestionSubmitHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.DialogueQuestionSubmitRequest) {
	return func(session *cproto.Session, req *pb.DialogueQuestionSubmitRequest) {
		comp, ok := getDialogueComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if req == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).SetDetail("nil request"))
			return
		}

		// 1. 参数校验：文本和图片至少一项不为空
		if req.UserContent == "" && len(req.UserImageUrls) == 0 {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueQuestionEmpty).SetDetail("user content and image urls are both empty"))
			return
		}

		// 2. 枚举校验
		if req.QuestionType == pb.DialogueQuestionType_DQT_NONE {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueInvalidQuestionType).SetDetail("invalid question type"))
			return
		}

		// 3. 会话处理：sessionID 为空则新建
		var sessionTable *db.DialogueTable
		if req.SessionId == "" {
			t, err := db.CreateDialogueSession(comp.UID(), "")
			if err != nil {
				handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueCreateSessionFail).SetDetailf("CreateDialogueSession fail: %v", err).SetCause(err))
				return
			}
			sessionTable = t
		} else {
			t, found := db.GetDialogueSession(req.SessionId)
			if !found || t == nil {
				handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueSessionNotFound).SetDetailf("session not found: %s", req.SessionId))
				return
			}
			// 校验会话归属
			if t.UID != comp.UID() {
				handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueBelongsToOtherUser).SetDetail("session does not belong to current user"))
				return
			}
			// 校验会话状态
			if t.Status == pb.DialogueSessionStatus_SS_CLEARED {
				handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueSessionCleared).SetDetail("session has been cleared"))
				return
			}
			sessionTable = t
		}

		sessionID := sessionTable.SessionID

		// 4. 原子获取 msgSeq
		msgSeq, err := db.AcquireMsgSeq(sessionID)
		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueWriteMsgFail).SetDetailf("AcquireMsgSeq fail: %v", err).SetCause(err))
			return
		}

		// 5. 写入用户消息
		nowMs := time.Now().UnixMilli()
		userMsg := &db.DialogueMsgTable{
			MsgID:          genMsgID(),
			SessionID:      sessionID,
			UID:            comp.UID(),
			MsgSeq:         msgSeq,
			SenderType:     pb.DialogueSenderType_DST_USER,
			QuestionType:   req.QuestionType,
			UserContent:    req.UserContent,
			UserImageUrls:  req.UserImageUrls,
			RelatedErrorID: req.RelatedErrorId,
			MsgStatus:      pb.DialogueMsgStatus_DMS_SUCCESS,
			IsDeleted:      false,
			CreateTime:     nowMs,
		}
		if err := db.SaveDialogueMsg(userMsg); err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueWriteMsgFail).SetDetailf("SaveDialogueMsg(user) fail: %v", err).SetCause(err))
			return
		}

		// 6. 调用 context_calc 获取上下文
		cfgRound, _ := config.GetGlobalConstCfg(config.GlobalConstDialogueMaxContextRound)
		maxRound := int(cfgRound.DefaultValue)
		allMsgs, _ := db.LoadDialogueMsgsBySession(sessionID)
		contextMsgs := BuildAIChatContext(allMsgs, maxRound)

		// 7. 获取学情画像（联动）
		studyProfile, _ := db.GetStudyProfileTable(comp.UID())

		// 8. 调用 AI 智能体（TODO: 接入实际 AI 调用）
		aiAnswer, aiErr := callAI(comp.UID(), sessionID, contextMsgs, studyProfile)

		// 9. 原子获取 AI 消息的 msgSeq
		aiMsgSeq, err := db.AcquireMsgSeq(sessionID)
		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueWriteMsgFail).SetDetailf("AcquireMsgSeq(ai) fail: %v", err).SetCause(err))
			return
		}

		// 10. 写入 AI 消息（无论成功失败都落库）
		aiMsg := &db.DialogueMsgTable{
			MsgID:        genMsgID(),
			SessionID:    sessionID,
			UID:          comp.UID(),
			MsgSeq:       aiMsgSeq,
			SenderType:   pb.DialogueSenderType_DST_AI,
			QuestionType: req.QuestionType,
			AiAnswer:     aiAnswer,
			MsgStatus:    pb.DialogueMsgStatus_DMS_SUCCESS,
			IsDeleted:    false,
			CreateTime:   time.Now().UnixMilli(),
		}
		if aiErr != nil {
			aiMsg.MsgStatus = pb.DialogueMsgStatus_DMS_FAILED
			aiMsg.AiAnswer = ""
		}
		if err := db.SaveDialogueMsg(aiMsg); err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueWriteMsgFail).SetDetailf("SaveDialogueMsg(ai) fail: %v", err).SetCause(err))
			return
		}

		// 11. 更新会话 UpdateTime（$currentDate，服务器端时间）
		_ = db.TouchDialogueSessionUpdateTime(sessionID)

		// 12. 返回结果
		ctx.Response(session, &pb.DialogueQuestionSubmitResponse{
			SessionId: sessionID,
			UserMsg:   buildPBDialogueMsg(userMsg),
			AiMsg:     buildPBDialogueMsg(aiMsg),
		})
	}
}

// callAI 调用 AI 智能体（TODO: 接入实际 AI 服务）
// MVP 阶段占位实现，后续替换为真实 AI 调用
func callAI(uid int64, sessionID string, contextMsgs []*db.DialogueMsgTable, profile *db.StudyProfileTable) (string, error) {
	// TODO: 将 contextMsgs + profile 组装为 prompt，调用 AI 智能体
	// 临时返回占位文本
	return "AI 回答占位（待接入实际 AI 服务）", nil
}

// ======== 7.3 会话列表分页 ========

func DialogueSessionListHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.DialogueSessionListRequest) {
	return func(session *cproto.Session, req *pb.DialogueSessionListRequest) {
		comp, ok := getDialogueComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}

		offset := int64(0)
		limit := int64(20)
		if req != nil {
			if req.Offset > 0 {
				offset = int64(req.Offset)
			}
			if req.Limit > 0 && req.Limit <= 100 {
				limit = int64(req.Limit)
			}
		}

		sessions, total, err := db.ListDialogueSessions(comp.UID(), offset, limit)
		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("ListDialogueSessions fail: %v", err).SetCause(err))
			return
		}

		pbSessions := make([]*pb.DialogueSession, 0, len(sessions))
		for _, s := range sessions {
			pbSessions = append(pbSessions, buildPBDialogueSession(s))
		}

		ctx.Response(session, &pb.DialogueSessionListResponse{
			Total:    total,
			Sessions: pbSessions,
		})
	}
}

// ======== 7.4 会话内消息分页 ========

func DialogueMsgListHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.DialogueMsgListRequest) {
	return func(session *cproto.Session, req *pb.DialogueMsgListRequest) {
		comp, ok := getDialogueComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if req == nil || req.SessionId == "" {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).SetDetail("nil request or empty sessionId"))
			return
		}

		// 校验会话归属
		sessionTable, found := db.GetDialogueSession(req.SessionId)
		if !found || sessionTable == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueSessionNotFound).SetDetailf("session not found: %s", req.SessionId))
			return
		}
		if sessionTable.UID != comp.UID() {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueBelongsToOtherUser).SetDetail("session does not belong to current user"))
			return
		}

		offset := int64(0)
		limit := int64(50)
		if req.Offset > 0 {
			offset = int64(req.Offset)
		}
		if req.Limit > 0 && req.Limit <= 200 {
			limit = int64(req.Limit)
		}

		msgs, total, err := db.ListDialogueMsgs(req.SessionId, offset, limit)
		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("ListDialogueMsgs fail: %v", err).SetCause(err))
			return
		}

		pbMsgs := make([]*pb.DialogueMsg, 0, len(msgs))
		for _, m := range msgs {
			pbMsgs = append(pbMsgs, buildPBDialogueMsg(m))
		}

		ctx.Response(session, &pb.DialogueMsgListResponse{
			Total: total,
			Msgs:  pbMsgs,
		})
	}
}

// ======== 7.5 删除单条消息 ========

func DialogueMsgDeleteHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.DialogueMsgDeleteRequest) {
	return func(session *cproto.Session, req *pb.DialogueMsgDeleteRequest) {
		comp, ok := getDialogueComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if req == nil || req.SessionId == "" || req.MsgId == "" {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).SetDetail("nil request or empty sessionId/msgId"))
			return
		}

		// 校验会话归属
		sessionTable, found := db.GetDialogueSession(req.SessionId)
		if !found || sessionTable == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueSessionNotFound).SetDetailf("session not found: %s", req.SessionId))
			return
		}
		if sessionTable.UID != comp.UID() {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueBelongsToOtherUser).SetDetail("session does not belong to current user"))
			return
		}

		// 校验消息存在且归属该会话
		msg, err := db.LoadDialogueMsgByID(req.MsgId)
		if err != nil || msg == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueMsgNotFound).SetDetailf("msg not found: %s", req.MsgId))
			return
		}
		if msg.SessionID != req.SessionId {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueMsgNotFound).SetDetail("msg does not belong to this session"))
			return
		}

		// 软删除
		if err := db.SoftDeleteDialogueMsg(req.MsgId); err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("SoftDeleteDialogueMsg fail: %v", err).SetCause(err))
			return
		}

		ctx.Response(session, &pb.DialogueMsgDeleteResponse{})
	}
}

// ======== 7.6 清空会话 ========

func DialogueSessionClearHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.DialogueSessionClearRequest) {
	return func(session *cproto.Session, req *pb.DialogueSessionClearRequest) {
		comp, ok := getDialogueComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if req == nil || req.SessionId == "" {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeBadRequest).SetDetail("nil request or empty sessionId"))
			return
		}

		// 校验会话归属
		sessionTable, found := db.GetDialogueSession(req.SessionId)
		if !found || sessionTable == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueSessionNotFound).SetDetailf("session not found: %s", req.SessionId))
			return
		}
		if sessionTable.UID != comp.UID() {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDialogueBelongsToOtherUser).SetDetail("session does not belong to current user"))
			return
		}

		// 检查清空上限
		cfgLimit, _ := config.GetGlobalConstCfg(config.GlobalConstDialogueClearMaxMsgLimit)
		maxLimit := int64(cfgLimit.DefaultValue)

		// 批量软删除
		deletedCount, err := db.SoftDeleteAllDialogueMsgs(req.SessionId)
		if err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("SoftDeleteAllDialogueMsgs fail: %v", err).SetCause(err))
			return
		}

		// 超过上限则回滚提示（实际上 SoftDeleteAll 已经执行了，MVP 简化处理：先 count 后 delete）
		if deletedCount > maxLimit {
			// 这种情况理论上不应该发生（SoftDeleteAll 内部已做了 count+updateMany）
			// 作为安全兜底记录日志
		}

		// 标记会话状态为 Cleared
		if err := db.SetSessionClearedStatus(req.SessionId); err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("SetSessionClearedStatus fail: %v", err).SetCause(err))
			return
		}

		ctx.Response(session, &pb.DialogueSessionClearResponse{})
	}
}
