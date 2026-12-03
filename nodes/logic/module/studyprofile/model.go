package studyprofile

import "github.com/Necolas1024/math-mentor/internal/pb"

// ====== 枚举统一来源 pb 包，此处不再重复定义 ======
// 使用方式：pb.StudyGrade_SG_Senior1 / pb.StudyStage_SS_FirstReview / pb.ScoreLevel_SL_90To120 / pb.MasteryLevel_ML_Weak
// 参考：pb.InventoryOperateType_OPERATE_USE（InventorySystem.go:25）

// RawQuestionnaireData 前端原始问卷数据（入参模型，未经清洗）
// calculator 接收此结构，输出 *db.StudyProfileTable
// 注意：枚举字段直接用 pb 枚举类型，和 Proto 定义一一对应
type RawQuestionnaireData struct {
	Grade            pb.StudyGrade            `json:"grade"`              // 年级枚举
	StudyStage       pb.StudyStage            `json:"study_stage"`        // 学习阶段枚举
	ScoreLevel       pb.ScoreLevel            `json:"score_level"`        // 分数区间枚举
	GlobalPainPoints []string                 `json:"global_pain_points"` // 全局痛点
	RawModules       []RawModuleQuestionnaire `json:"modules"`            // 各模块原始问卷数据
}

// RawModuleQuestionnaire 单个模块的原始问卷
type RawModuleQuestionnaire struct {
	ModuleName   string          `json:"module_name"`
	MasteryLevel pb.MasteryLevel `json:"mastery_level"`
	PainPoints   []string        `json:"pain_points"`
}
