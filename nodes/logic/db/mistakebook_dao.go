package db

// 错题管理模块 DAO 骨架（MistakeBook）
//
// 工程约定对齐 dialogue_dao.go / study_profile_dao.go：
//   1. 内部 mistakeBookDoc 仅用于 BSON 序列化（私有）；对外 MistakeBookTable 定义在 db 包内；
//   2. doc ⇄ Table 双向转换；枚举字段用 pb.MistakeBookTag（与 DialogueTable 用 pb 枚举一致）；
//   3. init() 通过 addOnload(ensureMistakeBookIndexes) 注册索引；业务模块不直接 import mistakebook 业务包；
//   4. 软删除统一用 isDeleted=true；CreateTime 由 MongoDB $currentDate 写入（设计文档 8.2）。
//
// 前置依赖（开发前需完成，否则编译报错）：
//   - 执行 build_go_protocol.bat 生成 internal/pb 下的 MistakeBook* 类型；
//   - 在 config/Excels/GlobalConst.xlsx 新增 1201-1204 并导出 GlobalConstMistakeBook* 常量；
//   - 在 config/Excels/ErrorCode.xlsx 新增 61001 段并导出 ErrorCodeMistakeBook*（供 handler 使用，DAO 不直接引用）。
//
// 集成提示：缓存变量 mistakeBookStatCache 与 InitMistakeBookStatCache 按现有约定应迁移到 db/cache.go，
// 并在 db/component.go 的 Component.Init() 中紧接 InitDialogueSessionCache() 之后调用。

import (
	"errors"
	"fmt"
	"time"

	"github.com/Necolas1024/math-mentor/internal/guid"
	"github.com/Necolas1024/math-mentor/internal/pb"
	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const mistakeBookCollectionName = "user_mistake_book"

// ======== 内部 doc：仅用于 BSON 序列化，私有不对外 ========

type mistakeBookDoc struct {
	MistakeID         string   `bson:"mistakeId"`
	UID               int64    `bson:"uid"`
	QuestionContent   string   `bson:"questionContent"`
	UserAnswer        string   `bson:"userAnswer"`
	AiAnalysis        string   `bson:"aiAnalysis"`
	MistakeTags       []int32  `bson:"mistakeTags"`
	KnowledgeTags     []string `bson:"knowledgeTags"`
	RelatedDialogueID string   `bson:"relatedDialogueId"`
	RelatedSessionID  string   `bson:"relatedSessionId"`
	Subject           int32    `bson:"subject"`
	CreateTime        int64    `bson:"createTime"`
	IsDeleted         bool     `bson:"isDeleted"`
	DeleteTime        int64    `bson:"deleteTime"`
}

// ======== 对外领域模型：定义在 db 包内（枚举字段用 pb 类型，与 DialogueTable 对齐）========

type MistakeBookTable struct {
	MistakeID         string                `json:"mistakeId"`
	UID               int64                 `json:"uid"`
	QuestionContent   string                `json:"questionContent"`
	UserAnswer        string                `json:"userAnswer"`
	AiAnalysis        string                `json:"aiAnalysis"`
	MistakeTags       []pb.MistakeBookTag   `json:"mistakeTags"`
	KnowledgeTags     []string              `json:"knowledgeTags"`
	RelatedDialogueID string                `json:"relatedDialogueId"`
	RelatedSessionID  string                `json:"relatedSessionId"`
	Subject           pb.MistakeBookSubject `json:"subject"`
	CreateTime        int64                 `json:"createTime"`
	IsDeleted         bool                  `json:"isDeleted"`
	DeleteTime        int64                 `json:"deleteTime"`
}

// ======== doc ⇄ Table 转换 ========

func docToMistakeBookTable(doc *mistakeBookDoc) *MistakeBookTable {
	if doc == nil {
		return nil
	}
	t := &MistakeBookTable{
		MistakeID:         doc.MistakeID,
		UID:               doc.UID,
		QuestionContent:   doc.QuestionContent,
		UserAnswer:        doc.UserAnswer,
		AiAnalysis:        doc.AiAnalysis,
		KnowledgeTags:     doc.KnowledgeTags,
		RelatedDialogueID: doc.RelatedDialogueID,
		RelatedSessionID:  doc.RelatedSessionID,
		Subject:           pb.MistakeBookSubject(doc.Subject),
		CreateTime:        doc.CreateTime,
		IsDeleted:         doc.IsDeleted,
		DeleteTime:        doc.DeleteTime,
	}
	if len(doc.MistakeTags) > 0 {
		t.MistakeTags = make([]pb.MistakeBookTag, 0, len(doc.MistakeTags))
		for _, e := range doc.MistakeTags {
			t.MistakeTags = append(t.MistakeTags, pb.MistakeBookTag(e))
		}
	}
	return t
}

func tableToMistakeBookDoc(t *MistakeBookTable) *mistakeBookDoc {
	if t == nil {
		return nil
	}
	doc := &mistakeBookDoc{
		MistakeID:         t.MistakeID,
		UID:               t.UID,
		QuestionContent:   t.QuestionContent,
		UserAnswer:        t.UserAnswer,
		AiAnalysis:        t.AiAnalysis,
		KnowledgeTags:     t.KnowledgeTags,
		RelatedDialogueID: t.RelatedDialogueID,
		RelatedSessionID:  t.RelatedSessionID,
		Subject:           int32(t.Subject),
		CreateTime:        t.CreateTime,
		IsDeleted:         t.IsDeleted,
		DeleteTime:        t.DeleteTime,
	}
	if len(t.MistakeTags) > 0 {
		doc.MistakeTags = make([]int32, 0, len(t.MistakeTags))
		for _, e := range t.MistakeTags {
			doc.MistakeTags = append(doc.MistakeTags, int32(e))
		}
	}
	return doc
}

func toInt32Slice(tags []pb.MistakeBookTag) []int32 {
	ints := make([]int32, 0, len(tags))
	for _, t := range tags {
		ints = append(ints, int32(t))
	}
	return ints
}

// ======== 单用户统计缓存（变量声明 + Init 函数已迁移至 db/cache.go）========

// MistakeBookTagStat 单用户错题标签分布统计（缓存值）
type MistakeBookTagStat struct {
	TagCounts map[pb.MistakeBookTag]int64 `json:"tagCounts"`
	Total     int64                       `json:"total"`
}

// GetMistakeBookStatCache 缓存优先获取单用户统计
func GetMistakeBookStatCache(uid int64) (*MistakeBookTagStat, bool) {
	if mistakeBookStatCache == nil {
		return nil, false
	}
	val, found := mistakeBookStatCache.GetIfPresent(uid)
	if !found {
		return nil, false
	}
	return val.(*MistakeBookTagStat), true
}

// PutMistakeBookStatCache 写入单用户错题统计缓存（handler 调用）
func PutMistakeBookStatCache(uid int64, stat *MistakeBookTagStat) {
	if mistakeBookStatCache != nil && stat != nil {
		mistakeBookStatCache.Put(uid, stat)
	}
}

// InvalidateMistakeBookStatCache 主动失效指定 uid 的统计缓存
func InvalidateMistakeBookStatCache(uid int64) {
	if mistakeBookStatCache != nil {
		mistakeBookStatCache.Invalidate(uid)
	}
}

// ======== 工具：生成错题唯一ID ========

func genMistakeBookID(ts int64) string {
	return fmt.Sprintf("m_%d_%d", ts, guid.Next())
}

// NewMistakeBookForAdd 构造一条待写入的错题记录骨架
// 负责基础设施初始化：MistakeID（带时间戳前缀）、CreateTime Go 侧 fallback、IsDeleted=false
// 业务属性（RelatedDialogueID / UserAnswer / MistakeTags / KnowledgeTags / Subject）由 handler 调用方补填
// 设计意图：让 CreateMistakeBook 的 fallback 逻辑与 ID 生成统一收口在 DAO 层
func NewMistakeBookForAdd(uid int64) *MistakeBookTable {
	nowMs := time.Now().UnixMilli()
	return &MistakeBookTable{
		UID:        uid,
		MistakeID:  genMistakeBookID(nowMs),
		CreateTime: nowMs,     // InsertOne 的 Go 侧 fallback（$currentDate 会覆盖为 MongoDB 权威时间）
		IsDeleted:  false,     // 软删除初始化
		DeleteTime: 0,
	}
}

// ======== DAO：写入 / 防重复 / 查询 ========

// ExistsMistakeBookByDialogue 判断某对话题目是否已加入错题本（防重复归档，设计文档 5.2 步骤3）
func ExistsMistakeBookByDialogue(uid int64, relatedDialogueID string) (bool, error) {
	if mongoClient == nil {
		return false, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	filter := bson.M{"uid": uid, "relatedDialogueId": relatedDialogueID, "isDeleted": false}
	count, err := collection(mistakeBookCollectionName).CountDocuments(ctx, filter)
	if err != nil {
		clog.Errorf("[ExistsMistakeBookByDialogue] uid=%d relatedDialogueId=%s err=%v", uid, relatedDialogueID, err)
		return false, err
	}
	return count > 0, nil
}

// CreateMistakeBook 写入一条错题（新文档）。
// CreateTime 由 MongoDB $currentDate 写入权威服务器时间（设计文档 8.2 并发防护）。
// 调用方（handler）需先通过 ExistsMistakeBookByDialogue 做防重复校验。
func CreateMistakeBook(t *MistakeBookTable) (*MistakeBookTable, error) {
	if mongoClient == nil || t == nil {
		return nil, nil
	}
	if t.MistakeID == "" {
		t.MistakeID = genMistakeBookID(time.Now().UnixMilli())
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	doc := tableToMistakeBookDoc(t)
	// Fallback：先用 Go 侧写入一个合理时间戳；下面 FindOneAndUpdate 的 $currentDate 会覆盖为 MongoDB 服务器时间
	// 这样即使 InsertOne 成功后进程崩溃（FindOneAndUpdate 未执行），文档也不会 createTime=0 导致列表排序异常
	doc.CreateTime = time.Now().UnixMilli()
	if _, err := collection(mistakeBookCollectionName).InsertOne(ctx, doc); err != nil {
		clog.Errorf("[CreateMistakeBook] uid=%d relatedDialogueId=%s err=%v", t.UID, t.RelatedDialogueID, err)
		return nil, err
	}
	// $currentDate 由 MongoDB 服务器写入权威创建时间，规避进程时钟竞态（会覆盖上面的 fallback 值）
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated mistakeBookDoc
	if err := collection(mistakeBookCollectionName).FindOneAndUpdate(
		ctx,
		bson.M{"mistakeId": doc.MistakeID},
		bson.M{"$currentDate": bson.M{"createTime": true}},
		opts,
	).Decode(&updated); err != nil {
		clog.Errorf("[CreateMistakeBook] load after create mistakeId=%s err=%v", doc.MistakeID, err)
		// FindOneAndUpdate 失败不代表 InsertOne 失败——文档已入库，只是 createTime 还是 fallback 值
		// 这种降级情况下直接返回带 fallback 时间的 doc 构造的 Table，避免 handler 误判为失败
		clog.Warnf("[CreateMistakeBook] $currentDate fallback used for mistakeId=%s", doc.MistakeID)
		return docToMistakeBookTable(doc), nil
	}
	return docToMistakeBookTable(&updated), nil
}

// LoadMistakeBookByID 按 mistakeId 加载单条错题（含软删除的，用于归属校验）
func LoadMistakeBookByID(mistakeID string) (*MistakeBookTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	var doc mistakeBookDoc
	err := collection(mistakeBookCollectionName).FindOne(ctx, bson.M{"mistakeId": mistakeID}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return docToMistakeBookTable(&doc), nil
}

// ListMistakeBooks 分页查询用户错题（过滤 isDeleted=false），支持按错题标签筛选。
// filterTags 为空则查全部；非空时命中任一标签即返回（$in）。按 createTime 倒序。
func ListMistakeBooks(uid int64, filterTags []pb.MistakeBookTag, offset, limit int64) ([]*MistakeBookTable, int64, error) {
	if mongoClient == nil {
		return nil, 0, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	filter := bson.M{"uid": uid, "isDeleted": false}
	if len(filterTags) > 0 {
		filter["mistakeTags"] = bson.M{"$in": toInt32Slice(filterTags)}
	}

	total, err := collection(mistakeBookCollectionName).CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	opts := options.Find().
		SetSort(bson.M{"createTime": -1}).
		SetSkip(offset).
		SetLimit(limit)
	cur, err := collection(mistakeBookCollectionName).Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	var docs []mistakeBookDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, 0, err
	}
	result := make([]*MistakeBookTable, 0, len(docs))
	for i := range docs {
		result = append(result, docToMistakeBookTable(&docs[i]))
	}
	return result, total, nil
}

// SoftDeleteMistakeBook 单条错题软删除（设置 isDeleted=true 与 deleteTime）
func SoftDeleteMistakeBook(mistakeID string) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	_, err := collection(mistakeBookCollectionName).UpdateOne(
		ctx,
		bson.M{"mistakeId": mistakeID},
		bson.M{"$set": bson.M{
			"isDeleted":  true,
			"deleteTime": time.Now().UnixMilli(),
		}},
	)
	if err != nil {
		clog.Errorf("[SoftDeleteMistakeBook] mistakeID=%s err=%v", mistakeID, err)
	}
	return err
}

// UpdateMistakeBookTags 校正错题的错题标签与关联知识点标签
func UpdateMistakeBookTags(mistakeID string, mistakeTags []pb.MistakeBookTag, knowledgeTags []string) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	update := bson.M{"$set": bson.M{
		"mistakeTags":   toInt32Slice(mistakeTags),
		"knowledgeTags": knowledgeTags,
	}}
	_, err := collection(mistakeBookCollectionName).UpdateOne(ctx, bson.M{"mistakeId": mistakeID}, update)
	if err != nil {
		clog.Errorf("[UpdateMistakeBookTags] mistakeID=%s err=%v", mistakeID, err)
	}
	return err
}

// ======== DAO：统计聚合 ========

// AggregateMistakeBookTagStat 聚合单用户错题标签分布（优先走缓存）
func AggregateMistakeBookTagStat(uid int64) (*MistakeBookTagStat, error) {
	if stat, found := GetMistakeBookStatCache(uid); found {
		return stat, nil
	}
	stat, err := aggregateTagStat(bson.M{"uid": uid, "isDeleted": false})
	if err != nil {
		return nil, err
	}
	if stat == nil {
		stat = &MistakeBookTagStat{TagCounts: map[pb.MistakeBookTag]int64{}}
	}
	PutMistakeBookStatCache(uid, stat)
	return stat, nil
}

// AggregateMistakeBookTagStatGlobal 聚合全局错题标签分布（后台使用，不进单用户缓存）
func AggregateMistakeBookTagStatGlobal() (*MistakeBookTagStat, error) {
	return aggregateTagStat(bson.M{"isDeleted": false})
}

func aggregateTagStat(match bson.M) (*MistakeBookTagStat, error) {
	if mongoClient == nil {
		return &MistakeBookTagStat{TagCounts: map[pb.MistakeBookTag]int64{}}, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$unwind", Value: "$mistakeTags"}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: "$mistakeTags"},
			{Key: "count", Value: bson.M{"$sum": 1}},
		}}},
	}
	cur, err := collection(mistakeBookCollectionName).Aggregate(ctx, pipeline)
	if err != nil {
		clog.Errorf("[aggregateTagStat] err=%v", err)
		return nil, err
	}
	defer cur.Close(ctx)
	var rows []struct {
		ID    int32 `bson:"_id"`
		Count int64 `bson:"count"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	stat := &MistakeBookTagStat{TagCounts: make(map[pb.MistakeBookTag]int64, len(rows))}
	for _, r := range rows {
		stat.TagCounts[pb.MistakeBookTag(r.ID)] = r.Count
		stat.Total += r.Count
	}
	return stat, nil
}

// ======== DAO：学情画像联动 ========

// SyncMistakeBookWeakPoints 增量同步错题标签与知识点至学情画像薄弱知识点。
// delta: +1 新增 / -1 删除 / 校正时按新旧差量传入（int64 避免反复类型转换）。
// profile.WeakKnowledgePoints / MistakeTagDistribution 字段需已存在于 StudyProfileTable（study_profile_dao.go）。
// 计数 ≤0 时自动清理对应 key，保持 map 干净、避免 MongoDB 存零值。
func SyncMistakeBookWeakPoints(uid int64, knowledgeTags []string, mistakeTags []pb.MistakeBookTag, delta int64) error {
	if mongoClient == nil {
		return nil
	}
	profile, found := GetStudyProfileTable(uid)
	if !found || profile == nil {
		// 首登未建画像时不强制创建，跳过同步；业务可按需先初始化画像
		return nil
	}

	// ---- 初始化 nil map ----
	if profile.WeakKnowledgePoints == nil {
		profile.WeakKnowledgePoints = make(map[string]int64)
	}
	if profile.MistakeTagDistribution == nil {
		profile.MistakeTagDistribution = make(map[pb.MistakeBookTag]int64)
	}

	// ---- 累加减量（计数 ≤0 自动清理）----
	for _, kt := range knowledgeTags {
		if kt == "" {
			continue
		}
		profile.WeakKnowledgePoints[kt] += delta
		if profile.WeakKnowledgePoints[kt] <= 0 {
			delete(profile.WeakKnowledgePoints, kt)
		}
	}
	for _, mt := range mistakeTags {
		if mt == pb.MistakeBookTag_MBT_NONE {
			continue // 跳过 0 值枚举（未使用占位）
		}
		profile.MistakeTagDistribution[mt] += delta
		if profile.MistakeTagDistribution[mt] <= 0 {
			delete(profile.MistakeTagDistribution, mt)
		}
	}

	if err := SaveStudyProfileToDB(profile); err != nil {
		clog.Errorf("[SyncMistakeBookWeakPoints] uid=%d err=%v", uid, err)
		return err
	}
	InvalidateStudyProfileCache(uid)
	return nil
}

// ======== 索引注册 ========

func ensureMistakeBookIndexes() {
	if mongoClient == nil {
		return
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	col := collection(mistakeBookCollectionName)
	models := []mongo.IndexModel{
		{Keys: bson.D{{Key: "mistakeId", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "uid", Value: 1}, {Key: "createTime", Value: -1}}},
		{Keys: bson.D{{Key: "uid", Value: 1}, {Key: "mistakeTags", Value: 1}, {Key: "createTime", Value: -1}}},
		{Keys: bson.D{{Key: "relatedDialogueId", Value: 1}}},
		{Keys: bson.D{{Key: "uid", Value: 1}, {Key: "knowledgeTags", Value: 1}}},
	}
	if _, err := col.Indexes().CreateMany(ctx, models); err != nil {
		clog.Warnf("[ensureMistakeBookIndexes] err=%v", err)
	}
}

func init() {
	addOnload(ensureMistakeBookIndexes)
}
