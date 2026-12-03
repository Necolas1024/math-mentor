package studyprofile

import (
	"strings"
	"time"

	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/Necolas1024/math-mentor/internal/errs"
	"github.com/Necolas1024/math-mentor/internal/pb"
	"github.com/Necolas1024/math-mentor/nodes/logic/db"
)

// CalcProfileByQuestionnaire 问卷数据 => 标准学情画像
// 纯计算、无DB、无缓存、无鉴权
// 枚举校验直接用 pb.XXX_None 值判断
func CalcProfileByQuestionnaire(uid int64, raw *RawQuestionnaireData) (*db.StudyProfileTable, error) {
	if raw == nil {
		return nil, errs.New(config.ErrorCodeRawNil).SetDetail("raw questionnaire data is nil")
	}

	// 1. 枚举强校验
	if raw.Grade == pb.StudyGrade_SG_None {
		return nil, errs.New(config.ErrorCodeInvalidGrade).SetDetail("invalid grade")
	}
	if raw.StudyStage == pb.StudyStage_SS_None {
		return nil, errs.New(config.ErrorCodeInvalidStudyStage).SetDetail("invalid studyStage")
	}
	if raw.ScoreLevel == pb.ScoreLevel_SL_None {
		return nil, errs.New(config.ErrorCodeInvalidScoreLevel).SetDetail("invalid scoreLevel")
	}

	// 2. 清洗全局痛点
	globalPainPoints := cleanStringList(raw.GlobalPainPoints)

	// 3. 校验并规整模块列表
	if len(raw.RawModules) == 0 {
		return nil, errs.New(config.ErrorCodeModulesEmpty).SetDetail("modules list is empty")
	}
	moduleList := make([]db.StudyModuleProfile, 0, len(raw.RawModules))
	moduleNameSet := make(map[string]bool, len(raw.RawModules))
	for _, rawMod := range raw.RawModules {
		modName := strings.TrimSpace(rawMod.ModuleName)
		if modName == "" {
			return nil, errs.New(config.ErrorCodeModuleNameEmpty).SetDetail("module name is empty")
		}
		if moduleNameSet[modName] {
			return nil, errs.New(config.ErrorCodeModuleDuplicate).SetDetailf("duplicate module: %s", modName)
		}
		moduleNameSet[modName] = true

		if rawMod.MasteryLevel == pb.MasteryLevel_ML_None {
			return nil, errs.New(config.ErrorCodeInvalidMastery).SetDetailf("invalid masteryLevel for module: %s", modName)
		}

		painPoints := cleanStringList(rawMod.PainPoints)
		if len(painPoints) == 0 {
			return nil, errs.New(config.ErrorCodeModulePainEmpty).SetDetailf("module painPoints is empty: %s", modName)
		}

		moduleList = append(moduleList, db.StudyModuleProfile{
			ModuleName:   modName,
			MasteryLevel: rawMod.MasteryLevel,
			PainPoints:   painPoints,
		})
	}

	// 4. 时间填充
	nowMs := time.Now().UnixMilli()

	return &db.StudyProfileTable{
		UID:              uid,
		Grade:            raw.Grade,
		StudyStage:       raw.StudyStage,
		ScoreLevel:       raw.ScoreLevel,
		GlobalPainPoints: globalPainPoints,
		ModuleList:       moduleList,
		CreateTime:       nowMs,
		UpdateTime:       nowMs,
	}, nil
}

// cleanStringList 字符串列表去重、去空
func cleanStringList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
