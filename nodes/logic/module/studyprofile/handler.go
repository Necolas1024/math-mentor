package studyprofile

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

func getStudyProfileComp(ctx ecs.IEntityActor) (*StudyProfileComponent, bool) {
	e := ctx.Entity()
	if e == nil {
		return nil, false
	}
	return e.GetComponentT[*StudyProfileComponent]()
}

func notLogin(ctx ecs.IEntityActor, session *cproto.Session) {
	ctx.ResponseCode(session, code.PlayerNotLogin)
}

// handleBizErr 统一把 error 透传给客户端：
//   - *BizError → 直接透传 be.Code（ErrorCode 配置表值）
//   - 其他 error（如 DB driver error） → 兜底 code.Error(1)
func handleBizErr(ctx ecs.IEntityActor, session *cproto.Session, err error) {
	be := errs.AsBiz(err)
	if be == nil {
		ctx.ResponseCode(session, code.Error)
		return
	}
	ctx.ResponseCode(session, int32(be.Code))
}

// ======== 请求 → RawQuestionnaireData ========
// 因为 pb 枚举和 StudyProfileTable 枚举字段类型一致，直接透传即可

func submitReqToRaw(req *pb.StudyProfileSubmitRequest) (*RawQuestionnaireData, error) {
	if req == nil {
		return nil, errs.New(config.ErrorCodeBadRequest).SetDetail("nil request")
	}
	if req.Grade == pb.StudyGrade_SG_None {
		return nil, errs.New(config.ErrorCodeInvalidGrade).SetDetail("invalid grade")
	}
	if req.StudyStage == pb.StudyStage_SS_None {
		return nil, errs.New(config.ErrorCodeInvalidStudyStage).SetDetail("invalid studyStage")
	}
	if req.ScoreLevel == pb.ScoreLevel_SL_None {
		return nil, errs.New(config.ErrorCodeInvalidScoreLevel).SetDetail("invalid scoreLevel")
	}
	raw := &RawQuestionnaireData{
		Grade:            req.Grade,
		StudyStage:       req.StudyStage,
		ScoreLevel:       req.ScoreLevel,
		GlobalPainPoints: req.GlobalPainPoints,
	}
	if len(req.Modules) > 0 {
		raw.RawModules = make([]RawModuleQuestionnaire, 0, len(req.Modules))
		for _, m := range req.Modules {
			if m.ModuleName == "" {
				return nil, errs.New(config.ErrorCodeModuleNameEmpty).SetDetail("empty module name")
			}
			raw.RawModules = append(raw.RawModules, RawModuleQuestionnaire{
				ModuleName:   m.ModuleName,
				MasteryLevel: m.MasteryLevel,
				PainPoints:   m.PainPoints,
			})
		}
	}
	return raw, nil
}

func updateReqToRaw(req *pb.StudyProfileUpdateRequest) (*RawQuestionnaireData, error) {
	return submitReqToRaw(&pb.StudyProfileSubmitRequest{
		Grade:            req.Grade,
		StudyStage:       req.StudyStage,
		ScoreLevel:       req.ScoreLevel,
		GlobalPainPoints: req.GlobalPainPoints,
		Modules:          req.Modules,
	})
}

// ======== StudyProfileTable → pb.StudyProfile 响应组装 ========
// 枚举字段类型完全一致，直接透传

func buildPBStudyProfile(t *db.StudyProfileTable) *pb.StudyProfile {
	p := &pb.StudyProfile{
		Uid:              t.UID,
		Grade:            t.Grade,
		StudyStage:       t.StudyStage,
		ScoreLevel:       t.ScoreLevel,
		GlobalPainPoints: t.GlobalPainPoints,
		CreateTime:       t.CreateTime,
		UpdateTime:       t.UpdateTime,
	}
	if len(t.ModuleList) > 0 {
		p.ModuleList = make([]*pb.ModuleProfile, 0, len(t.ModuleList))
		for _, m := range t.ModuleList {
			p.ModuleList = append(p.ModuleList, &pb.ModuleProfile{
				ModuleName:   m.ModuleName,
				MasteryLevel: m.MasteryLevel,
				PainPoints:   m.PainPoints,
			})
		}
	}
	return p
}

// ======== 4 个 Handler ========

func StudyProfileStatusHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.StudyProfileStatusRequest) {
	return func(session *cproto.Session, _ *pb.StudyProfileStatusRequest) {
		comp, ok := getStudyProfileComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		ctx.Response(session, &pb.StudyProfileStatusResponse{
			HasSubmitted: comp.HasSubmitted(),
		})
	}
}

func StudyProfileSubmitHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.StudyProfileSubmitRequest) {
	return func(session *cproto.Session, req *pb.StudyProfileSubmitRequest) {
		comp, ok := getStudyProfileComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if comp.HasSubmitted() {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeAlreadySubmitted).SetDetail("questionnaire already submitted, cannot submit again"))
			return
		}
		raw, err := submitReqToRaw(req)
		if err != nil {
			handleBizErr(ctx, session, err)
			return
		}
		profile, err := CalcProfileByQuestionnaire(comp.UID(), raw)
		if err != nil {
			handleBizErr(ctx, session, err)
			return
		}
		if err := db.SaveStudyProfileToDB(profile); err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("SaveStudyProfileToDB failed: %v", err).SetCause(err))
			return
		}
		comp.SetProfile(profile)
		db.InvalidateStudyProfileCache(comp.UID())
		ctx.Response(session, &pb.StudyProfileSubmitResponse{
			Profile: buildPBStudyProfile(profile),
		})
	}
}

func StudyProfileGetHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.StudyProfileGetRequest) {
	return func(session *cproto.Session, _ *pb.StudyProfileGetRequest) {
		comp, ok := getStudyProfileComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		profile := comp.Profile()
		if profile == nil {
			profile, _ = db.GetStudyProfileTable(comp.UID())
			if profile != nil {
				comp.SetProfile(profile)
			}
		}
		if profile == nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeProfileNotFound).SetDetailf("profile not found for uid=%d", comp.UID()))
			return
		}
		ctx.Response(session, &pb.StudyProfileGetResponse{
			Profile: buildPBStudyProfile(profile),
		})
	}
}

func StudyProfileUpdateHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.StudyProfileUpdateRequest) {
	return func(session *cproto.Session, req *pb.StudyProfileUpdateRequest) {
		comp, ok := getStudyProfileComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		if !comp.HasSubmitted() {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeNotSubmitted).SetDetailf("profile not submitted yet for uid=%d", comp.UID()))
			return
		}
		raw, err := updateReqToRaw(req)
		if err != nil {
			handleBizErr(ctx, session, err)
			return
		}
		profile, err := CalcProfileByQuestionnaire(comp.UID(), raw)
		if err != nil {
			handleBizErr(ctx, session, err)
			return
		}
		// 保留原始 CreateTime
		if old := comp.Profile(); old != nil {
			profile.CreateTime = old.CreateTime
		}
		if err := db.SaveStudyProfileToDB(profile); err != nil {
			handleBizErr(ctx, session, errs.New(config.ErrorCodeDBFail).SetDetailf("SaveStudyProfileToDB failed: %v", err).SetCause(err))
			return
		}
		comp.SetProfile(profile)
		db.InvalidateStudyProfileCache(comp.UID())
		ctx.Response(session, &pb.StudyProfileUpdateResponse{
			Profile: buildPBStudyProfile(profile),
		})
	}
}
