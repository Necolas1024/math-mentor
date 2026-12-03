package db

import (
	"time"

	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/bson"
)

// ====== collection 常量（复用 mistakeBookCollectionName 定义）======
// 注意：本文件用的是 logic/db 里的同一集合 user_mistake_book
// admin 节点独立定义常量避免反向 import logic/db（减少依赖）
const statCollectionName = "user_mistake_book"

// ====== 聚合结果 struct ======

// MistakeTagStat 错题标签统计（admin 侧 /admin/stats/mistake-tags）
type MistakeTagStat struct {
	TagID   int32   `json:"tagId"`
	TagName string  `json:"tagName"` // 可从 pb.MistakeBookTag 映射，MVP 可省略
	Count   int64   `json:"count"`
	Ratio   float64 `json:"ratio"`
}

// MistakeTagStatsResult 统计接口返回
type MistakeTagStatsResult struct {
	Tags        []*MistakeTagStat `json:"tags"`
	Total       int64             `json:"total"`       // 总错题条目数
	GeneratedAt int64             `json:"generatedAt"` // 生成时间戳
}

// WeakKnowledgeItem 高频薄弱知识点 TopN
type WeakKnowledgeItem struct {
	KnowledgeTag string `json:"knowledgeTag"`
	MistakeCount int64  `json:"mistakeCount"`
	StudentCount int64  `json:"studentCount"` // 涉及该知识点的不同用户数
}

// PlatformOverview 平台概览
type PlatformOverview struct {
	UserCount     int64 `json:"userCount"`     // MVP 返回 0（user_bind 是 center SQL 表）
	DialogueCount int64 `json:"dialogueCount"` // user_dialogue_msg 总数（isDeleted=false）
	MistakeCount  int64 `json:"mistakeCount"`  // user_mistake_book 总数（isDeleted=false）
	FlagCount     int64 `json:"flagCount"`     // dialogue_msg_flag 总数
	GeneratedAt   int64 `json:"generatedAt"`
}

// ====== DAO 方法（全只读聚合，不写任何集合）======

// AggregateMistakeTags 全局错题标签分布
// 口径对齐 logic/db/mistakebook_dao.go 的 AggregateMistakeBookTagStatGlobal
func AggregateMistakeTags() (*MistakeTagStatsResult, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	// 聚合 pipeline：过滤 isDeleted=false → 展开 mistakeTags → 按 tag 计数
	pipeline := []bson.M{
		{"$match": bson.M{"isDeleted": false}},
		{"$unwind": "$mistakeTags"},
		{"$group": bson.M{
			"_id":   "$mistakeTags",
			"count": bson.M{"$sum": 1},
		}},
		{"$sort": bson.D{{Key: "count", Value: -1}}},
	}

	cur, err := collection(statCollectionName).Aggregate(ctx, pipeline)
	if err != nil {
		clog.Warnf("[AdminDB] AggregateMistakeTags err: %v", err)
		return nil, err
	}
	defer cur.Close(ctx)

	type groupResult struct {
		ID    int32 `bson:"_id"`
		Count int64 `bson:"count"`
	}
	var raw []groupResult
	if err := cur.All(ctx, &raw); err != nil {
		return nil, err
	}

	// 算 total（用于 ratio）
	total, _ := collection(statCollectionName).CountDocuments(ctx, bson.M{"isDeleted": false})
	// 展开 mistakeTags 后的实际总数（各 tag count 之和不一定等于条目总数，因为一条可以有多个 tag）
	var sumCount int64
	for _, r := range raw {
		sumCount += r.Count
	}

	tags := make([]*MistakeTagStat, 0, len(raw))
	for _, r := range raw {
		var ratio float64
		if sumCount > 0 {
			ratio = float64(r.Count) / float64(sumCount)
		}
		tags = append(tags, &MistakeTagStat{
			TagID: r.ID,
			Count: r.Count,
			Ratio: ratio,
		})
	}

	return &MistakeTagStatsResult{
		Tags:        tags,
		Total:       total, // 错题条目总数（非展开后）
		GeneratedAt: currentMilli(),
	}, nil
}

// AggregateWeakKnowledge 高频薄弱知识点 TopN
// 按 knowledgeTags 展开 → 按 tag 聚合 → 按 count 降序 → 取前 N
func AggregateWeakKnowledge(topN int32) ([]*WeakKnowledgeItem, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	pipeline := []bson.M{
		{"$match": bson.M{"isDeleted": false}},
		{"$unwind": "$knowledgeTags"},
		{"$group": bson.M{
			"_id":          "$knowledgeTags",
			"mistakeCount": bson.M{"$sum": 1},
			"students":     bson.M{"$addToSet": "$uid"}, // 去重学生
		}},
		{"$project": bson.M{
			"_id":          0,
			"knowledgeTag": "$_id",
			"mistakeCount": 1,
			"studentCount": bson.M{"$size": "$students"},
		}},
		{"$sort": bson.D{{Key: "mistakeCount", Value: -1}}},
	}
	if topN > 0 {
		pipeline = append(pipeline, bson.M{"$limit": topN})
	}

	cur, err := collection(statCollectionName).Aggregate(ctx, pipeline)
	if err != nil {
		clog.Warnf("[AdminDB] AggregateWeakKnowledge err: %v", err)
		return nil, err
	}
	defer cur.Close(ctx)

	var items []*WeakKnowledgeItem
	if err := cur.All(ctx, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// GetPlatformOverview 平台概览（多集合 CountDocuments）
func GetPlatformOverview() (*PlatformOverview, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	overview := &PlatformOverview{GeneratedAt: currentMilli()}

	// DialogueCount
	cnt, _ := collection(dialogueMsgCollectionName).CountDocuments(ctx, bson.M{"isDeleted": false})
	overview.DialogueCount = cnt

	// MistakeCount
	cnt, _ = collection(statCollectionName).CountDocuments(ctx, bson.M{"isDeleted": false})
	overview.MistakeCount = cnt

	// FlagCount（独立集合）
	cnt, _ = collection(dialogueMsgFlagCollectionName).CountDocuments(ctx, bson.M{})
	overview.FlagCount = cnt

	// UserCount：user_bind 是 center SQL 表，admin 不直连
	// MVP 先返回 0，后续可经 center RPC 或 admin 节点挂只读 MySQL 连接
	overview.UserCount = 0

	return overview, nil
}

// currentMilli 当前毫秒时间戳（helper）
func currentMilli() int64 {
	return time.Now().UnixMilli()
}
