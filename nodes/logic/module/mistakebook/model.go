// nodes/logic/module/mistakebook/model.go
package mistakebook

import (
	"github.com/Necolas1024/math-mentor/internal/pb"
	"github.com/Necolas1024/math-mentor/nodes/logic/db"
)

// ======== 工具函数：pb ↔ db.Table 转换 ========

// buildPBMistakeBook db.MistakeBookTable → pb.MistakeBook
func buildPBMistakeBook(t *db.MistakeBookTable) *pb.MistakeBook {
	if t == nil {
		return nil
	}
	return &pb.MistakeBook{
		MistakeId:         t.MistakeID,
		QuestionContent:   t.QuestionContent,
		UserAnswer:        t.UserAnswer,
		AiAnalysis:        t.AiAnalysis,
		MistakeTags:       t.MistakeTags, // []pb.MistakeBookTag 同类型直接透传
		KnowledgeTags:     t.KnowledgeTags,
		RelatedDialogueId: t.RelatedDialogueID,
		RelatedSessionId:  t.RelatedSessionID,
		Subject:           t.Subject,
		CreateTime:        t.CreateTime,
	}
}

// buildPBMistakeBookList 批量转换
func buildPBMistakeBookList(list []*db.MistakeBookTable) []*pb.MistakeBook {
	if len(list) == 0 {
		return nil
	}
	result := make([]*pb.MistakeBook, 0, len(list))
	for _, t := range list {
		result = append(result, buildPBMistakeBook(t))
	}
	return result
}

// buildPBMistakeBookStat db.MistakeBookTagStat → pb.MistakeBookTagStat
// db.TagCounts 是 map[pb.MistakeBookTag]int64，pb.TagCounts 是 map[int32]int64，需转换 key
func buildPBMistakeBookStat(s *db.MistakeBookTagStat) *pb.MistakeBookTagStat {
	if s == nil {
		return nil
	}
	pbTagCounts := make(map[int32]int64, len(s.TagCounts))
	for k, v := range s.TagCounts {
		pbTagCounts[int32(k)] = v
	}
	return &pb.MistakeBookTagStat{
		Total:     s.Total,
		TagCounts: pbTagCounts,
	}
}

// ======== 标签校验辅助 ========

// isValidMistakeTag 检查标签是否在合法枚举值内（排除 MBT_NONE=0）
func isValidMistakeTag(tag pb.MistakeBookTag) bool {
	switch tag {
	case pb.MistakeBookTag_MBT_CONCEPT_UNCLEAR,
		pb.MistakeBookTag_MBT_WRONG_FORMULA,
		pb.MistakeBookTag_MBT_MISREAD,
		pb.MistakeBookTag_MBT_CALCULATION,
		pb.MistakeBookTag_MBT_MODEL_UNKNOWN:
		return true
	default:
		return false
	}
}

// filterValidTags 过滤掉无效标签并去重，保持顺序
func filterValidTags(tags []pb.MistakeBookTag) []pb.MistakeBookTag {
	seen := make(map[pb.MistakeBookTag]struct{}, len(tags))
	result := make([]pb.MistakeBookTag, 0, len(tags))
	for _, t := range tags {
		if !isValidMistakeTag(t) {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		result = append(result, t)
	}
	return result
}

// diffTags 计算新旧标签的差量：返回需要回滚（-1）和新增（+1）的 pb 枚举标签
// 返回 (toRollback, toAdd)
func diffTags(oldTags, newTags []pb.MistakeBookTag) (toRollback []pb.MistakeBookTag, toAdd []pb.MistakeBookTag) {
	oldSet := make(map[pb.MistakeBookTag]struct{}, len(oldTags))
	for _, t := range oldTags {
		oldSet[t] = struct{}{}
	}
	newSet := make(map[pb.MistakeBookTag]struct{}, len(newTags))
	for _, t := range newTags {
		newSet[t] = struct{}{}
	}
	for t := range oldSet {
		if _, ok := newSet[t]; !ok {
			toRollback = append(toRollback, t)
		}
	}
	for t := range newSet {
		if _, ok := oldSet[t]; !ok {
			toAdd = append(toAdd, t)
		}
	}
	return
}

// diffStringTags 计算新旧知识点标签（string）的差量：返回需要回滚（-1）和新增（+1）的知识点
// 返回 (toRollback, toAdd)
func diffStringTags(old, new []string) (toRollback []string, toAdd []string) {
	oldSet := make(map[string]struct{}, len(old))
	for _, t := range old {
		oldSet[t] = struct{}{}
	}
	newSet := make(map[string]struct{}, len(new))
	for _, t := range new {
		newSet[t] = struct{}{}
	}
	for t := range oldSet {
		if _, ok := newSet[t]; !ok {
			toRollback = append(toRollback, t)
		}
	}
	for t := range newSet {
		if _, ok := oldSet[t]; !ok {
			toAdd = append(toAdd, t)
		}
	}
	return
}
