package db

import (
	"errors"

	"github.com/Necolas1024/math-mentor/internal/pb"
	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const studyProfileCollectionName = "user_study_profile"

// ======== 内部 doc：仅用于 BSON 序列化，私有不对外 ========

type studyProfileDoc struct {
	UID                    int64             `bson:"uid"`
	Grade                  int32             `bson:"grade"`
	StudyStage             int32             `bson:"study_stage"`
	ScoreLevel             int32             `bson:"score_level"`
	GlobalPainPoints       []string          `bson:"global_pain_points"`
	ModuleList             []studyModuleDoc  `bson:"module_list"`
	WeakKnowledgePoints    map[string]int64  `bson:"weak_knowledge_points"`    // 薄弱知识点计数（key=知识点标签）
	MistakeTagDistribution map[int32]int64   `bson:"mistake_tag_distribution"` // 错题标签分布（key=int32 枚举值，BSON 不支持 enum 作 map key）
	CreateTime             int64             `bson:"create_time"`
	UpdateTime             int64             `bson:"update_time"`
}

type studyModuleDoc struct {
	ModuleName   string   `bson:"module_name"`
	MasteryLevel int32    `bson:"mastery_level"`
	PainPoints   []string `bson:"pain_points"`
}

// ======== 对外领域模型：定义在 db 包内（像 PlayerTable 一样）=======
// 枚举字段直接用 pb 枚举类型（本质是 int32），和 PlayerTable.Gender int32 对齐
// 关键：db 包只 import pb（protobuf 自动生成），不 import 任何业务模块

type StudyProfileTable struct {
	UID                    int64                     `json:"uid"`
	Grade                  pb.StudyGrade             `json:"grade"`
	StudyStage             pb.StudyStage             `json:"studyStage"`
	ScoreLevel             pb.ScoreLevel             `json:"scoreLevel"`
	GlobalPainPoints       []string                  `json:"globalPainPoints"`
	ModuleList             []StudyModuleProfile      `json:"moduleList"`
	WeakKnowledgePoints    map[string]int64          `json:"weakKnowledgePoints"`    // 薄弱知识点计数（key=知识点标签）
	MistakeTagDistribution map[pb.MistakeBookTag]int64 `json:"mistakeTagDistribution"` // 错题标签分布
	CreateTime             int64                     `json:"createTime"`
	UpdateTime             int64                     `json:"updateTime"`
}

type StudyModuleProfile struct {
	ModuleName   string          `json:"moduleName"`
	MasteryLevel pb.MasteryLevel `json:"masteryLevel"`
	PainPoints   []string        `json:"painPoints"`
}

// ======== doc ⇄ Table 转换 ========

func docToStudyProfileTable(doc *studyProfileDoc) *StudyProfileTable {
	if doc == nil {
		return nil
	}
	t := &StudyProfileTable{
		UID:                    doc.UID,
		Grade:                  pb.StudyGrade(doc.Grade),
		StudyStage:             pb.StudyStage(doc.StudyStage),
		ScoreLevel:             pb.ScoreLevel(doc.ScoreLevel),
		GlobalPainPoints:       doc.GlobalPainPoints,
		WeakKnowledgePoints:    doc.WeakKnowledgePoints, // map[string]int64 直接透传
		MistakeTagDistribution: make(map[pb.MistakeBookTag]int64, len(doc.MistakeTagDistribution)),
		CreateTime:             doc.CreateTime,
		UpdateTime:             doc.UpdateTime,
	}
	// int32 → pb 枚举 map key 转换
	for k, v := range doc.MistakeTagDistribution {
		t.MistakeTagDistribution[pb.MistakeBookTag(k)] = v
	}
	if len(doc.ModuleList) > 0 {
		t.ModuleList = make([]StudyModuleProfile, 0, len(doc.ModuleList))
		for _, m := range doc.ModuleList {
			t.ModuleList = append(t.ModuleList, StudyModuleProfile{
				ModuleName:   m.ModuleName,
				MasteryLevel: pb.MasteryLevel(m.MasteryLevel),
				PainPoints:   m.PainPoints,
			})
		}
	}
	return t
}

func tableToStudyProfileDoc(t *StudyProfileTable) *studyProfileDoc {
	if t == nil {
		return nil
	}
	doc := &studyProfileDoc{
		UID:                    t.UID,
		Grade:                  int32(t.Grade),
		StudyStage:             int32(t.StudyStage),
		ScoreLevel:             int32(t.ScoreLevel),
		GlobalPainPoints:       t.GlobalPainPoints,
		WeakKnowledgePoints:    t.WeakKnowledgePoints, // map[string]int64 直接透传
		MistakeTagDistribution: make(map[int32]int64, len(t.MistakeTagDistribution)),
		CreateTime:             t.CreateTime,
		UpdateTime:             t.UpdateTime,
	}
	// pb 枚举 → int32 map key 转换（BSON 不支持 enum 作 map key）
	for k, v := range t.MistakeTagDistribution {
		doc.MistakeTagDistribution[int32(k)] = v
	}
	if len(t.ModuleList) > 0 {
		doc.ModuleList = make([]studyModuleDoc, 0, len(t.ModuleList))
		for _, m := range t.ModuleList {
			doc.ModuleList = append(doc.ModuleList, studyModuleDoc{
				ModuleName:   m.ModuleName,
				MasteryLevel: int32(m.MasteryLevel),
				PainPoints:   m.PainPoints,
			})
		}
	}
	return doc
}

// ======== Get / Load / Save ========

func GetStudyProfileTable(uid int64) (*StudyProfileTable, bool) {
	val, found := studyProfileCache.GetIfPresent(uid)
	if found {
		return val.(*StudyProfileTable), true
	}
	if mongoClient != nil {
		if t, err := LoadStudyProfileByUIDFromDB(uid); err == nil && t != nil {
			studyProfileCache.Put(uid, t)
			return t, true
		}
	}
	return nil, false
}

func LoadStudyProfileByUIDFromDB(uid int64) (*StudyProfileTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	var doc studyProfileDoc
	err := collection(studyProfileCollectionName).FindOne(ctx, bson.M{"uid": uid}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return docToStudyProfileTable(&doc), nil
}

func SaveStudyProfileToDB(t *StudyProfileTable) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	doc := tableToStudyProfileDoc(t)
	filter := bson.M{"uid": t.UID}
	update := bson.M{"$set": bson.M{
		"uid":                     doc.UID,
		"grade":                   doc.Grade,
		"study_stage":             doc.StudyStage,
		"score_level":             doc.ScoreLevel,
		"global_pain_points":      doc.GlobalPainPoints,
		"module_list":             doc.ModuleList,
		"weak_knowledge_points":   doc.WeakKnowledgePoints,
		"mistake_tag_distribution": doc.MistakeTagDistribution,
		"create_time":             doc.CreateTime,
		"update_time":             doc.UpdateTime,
	}}
	_, err := collection(studyProfileCollectionName).UpdateOne(ctx, filter, update, options.Update().SetUpsert(true))
	if err != nil {
		clog.Errorf("[SaveStudyProfileToDB] uid=%d err=%v", t.UID, err)
	}
	return err
}

// InvalidateStudyProfileCache 主动失效指定 uid 的学情画像缓存
func InvalidateStudyProfileCache(uid int64) {
	if studyProfileCache != nil {
		studyProfileCache.Invalidate(uid)
	}
}

// ======== 索引注册 ========

func ensureStudyProfileIndexes() {
	if mongoClient == nil {
		return
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	col := collection(studyProfileCollectionName)
	models := []mongo.IndexModel{
		{Keys: bson.D{{Key: "uid", Value: 1}}, Options: options.Index().SetUnique(true)},
	}
	if _, err := col.Indexes().CreateMany(ctx, models); err != nil {
		clog.Warnf("[ensureStudyProfileIndexes] err=%v", err)
	}
}

func init() {
	addOnload(ensureStudyProfileIndexes)
}
