package db

import (
	"errors"
	"time"

	"github.com/Necolas1024/math-mentor/internal/pb"
	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	dialogueSessionCollectionName = "user_dialogue_session"
	dialogueMsgCollectionName     = "user_dialogue_msg"
)

// ======== 内部 doc：仅用于 BSON 序列化，私有不对外 ========

type dialogueSessionDoc struct {
	SessionID    string `bson:"sessionID"`
	UID          int64  `bson:"uid"`
	SessionTitle string `bson:"sessionTitle"`
	CreateTime   int64  `bson:"createTime"`
	UpdateTime   int64  `bson:"updateTime"`
	Status       int32  `bson:"status"`
	SeqCounter   int64  `bson:"seqCounter"`
}

type dialogueMsgDoc struct {
	MsgID          string   `bson:"msgID"`
	SessionID      string   `bson:"sessionID"`
	UID            int64    `bson:"uid"`
	MsgSeq         int64    `bson:"msgSeq"`
	SenderType     int32    `bson:"senderType"`
	QuestionType   int32    `bson:"questionType"`
	UserContent    string   `bson:"userContent"`
	UserImageUrls  []string `bson:"userImageUrls"`
	AiAnswer       string   `bson:"aiAnswer"`
	RelatedErrorID string   `bson:"relatedErrorId"`
	MsgStatus      int32    `bson:"msgStatus"`
	IsDeleted      bool     `bson:"isDeleted"`
	CreateTime     int64    `bson:"createTime"`
}

// ======== 对外领域模型：定义在 db 包内（像 StudyProfileTable 一样）=======
// 枚举字段直接用 pb 枚举类型（本质是 int32），和 StudyProfileTable.Grade 对齐
// 关键：db 包只 import pb（protobuf 自动生成），不 import 任何业务模块

type DialogueTable struct {
	SessionID    string                   `json:"sessionID"`
	UID          int64                    `json:"uid"`
	SessionTitle string                   `json:"sessionTitle"`
	CreateTime   int64                    `json:"createTime"`
	UpdateTime   int64                    `json:"updateTime"`
	Status       pb.DialogueSessionStatus `json:"status"`
}

type DialogueMsgTable struct {
	MsgID          string                  `json:"msgID"`
	SessionID      string                  `json:"sessionID"`
	UID            int64                   `json:"uid"`
	MsgSeq         int64                   `json:"msgSeq"`
	SenderType     pb.DialogueSenderType   `json:"senderType"`
	QuestionType   pb.DialogueQuestionType `json:"questionType"`
	UserContent    string                  `json:"userContent"`
	UserImageUrls  []string                `json:"userImageUrls"`
	AiAnswer       string                  `json:"aiAnswer"`
	RelatedErrorID string                  `json:"relatedErrorId"`
	MsgStatus      pb.DialogueMsgStatus    `json:"msgStatus"`
	IsDeleted      bool                    `json:"isDeleted"`
	CreateTime     int64                   `json:"createTime"`
}

// ======== doc ⇄ Table 转换 ========

func docToDialogueSessionTable(doc *dialogueSessionDoc) *DialogueTable {
	if doc == nil {
		return nil
	}
	return &DialogueTable{
		SessionID:    doc.SessionID,
		UID:          doc.UID,
		SessionTitle: doc.SessionTitle,
		CreateTime:   doc.CreateTime,
		UpdateTime:   doc.UpdateTime,
		Status:       pb.DialogueSessionStatus(doc.Status),
	}
}

func tableToDialogueSessionDoc(t *DialogueTable) *dialogueSessionDoc {
	if t == nil {
		return nil
	}
	return &dialogueSessionDoc{
		SessionID:    t.SessionID,
		UID:          t.UID,
		SessionTitle: t.SessionTitle,
		CreateTime:   t.CreateTime,
		UpdateTime:   t.UpdateTime,
		Status:       int32(t.Status),
		SeqCounter:   0, // 新建会话才需要，更新时不修改
	}
}

func docToDialogueMsgTable(doc *dialogueMsgDoc) *DialogueMsgTable {
	if doc == nil {
		return nil
	}
	return &DialogueMsgTable{
		MsgID:          doc.MsgID,
		SessionID:      doc.SessionID,
		UID:            doc.UID,
		MsgSeq:         doc.MsgSeq,
		SenderType:     pb.DialogueSenderType(doc.SenderType),
		QuestionType:   pb.DialogueQuestionType(doc.QuestionType),
		UserContent:    doc.UserContent,
		UserImageUrls:  doc.UserImageUrls,
		AiAnswer:       doc.AiAnswer,
		RelatedErrorID: doc.RelatedErrorID,
		MsgStatus:      pb.DialogueMsgStatus(doc.MsgStatus),
		IsDeleted:      doc.IsDeleted,
		CreateTime:     doc.CreateTime,
	}
}

func tableToDialogueMsgDoc(t *DialogueMsgTable) *dialogueMsgDoc {
	if t == nil {
		return nil
	}
	return &dialogueMsgDoc{
		MsgID:          t.MsgID,
		SessionID:      t.SessionID,
		UID:            t.UID,
		MsgSeq:         t.MsgSeq,
		SenderType:     int32(t.SenderType),
		QuestionType:   int32(t.QuestionType),
		UserContent:    t.UserContent,
		UserImageUrls:  t.UserImageUrls,
		AiAnswer:       t.AiAnswer,
		RelatedErrorID: t.RelatedErrorID,
		MsgStatus:      int32(t.MsgStatus),
		IsDeleted:      t.IsDeleted,
		CreateTime:     t.CreateTime,
	}
}

// ======== 会话缓存读写 ========

// GetDialogueSession 缓存优先获取会话
func GetDialogueSession(sessionID string) (*DialogueTable, bool) {
	if dialogueSessionCache != nil {
		val, found := dialogueSessionCache.GetIfPresent(sessionID)
		if found {
			return val.(*DialogueTable), true
		}
	}
	if mongoClient != nil {
		if t, err := LoadDialogueSessionFromDB(sessionID); err == nil && t != nil {
			putDialogueSessionCache(t)
			return t, true
		}
	}
	return nil, false
}

func putDialogueSessionCache(t *DialogueTable) {
	if dialogueSessionCache != nil && t != nil {
		dialogueSessionCache.Put(t.SessionID, t)
	}
}

// InvalidateDialogueSessionCache 主动失效指定会话缓存
func InvalidateDialogueSessionCache(sessionID string) {
	if dialogueSessionCache != nil {
		dialogueSessionCache.Invalidate(sessionID)
	}
}

// ======== DAO：会话 ========

// LoadDialogueSessionFromDB 从 MongoDB 加载会话
func LoadDialogueSessionFromDB(sessionID string) (*DialogueTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	var doc dialogueSessionDoc
	err := collection(dialogueSessionCollectionName).FindOne(ctx, bson.M{"sessionID": sessionID}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return docToDialogueSessionTable(&doc), nil
}

// CreateDialogueSession 创建新会话（自动设置 SeqCounter=0、Status=Normal、CreateTime=time.Now()）
func CreateDialogueSession(uid int64, title string) (*DialogueTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	nowMs := time.Now().UnixMilli()
	sessionID := genSessionID(uid, nowMs)
	doc := &dialogueSessionDoc{
		SessionID:    sessionID,
		UID:          uid,
		SessionTitle: title,
		CreateTime:   nowMs,
		UpdateTime:   nowMs,
		Status:       int32(pb.DialogueSessionStatus_SS_NORMAL),
		SeqCounter:   0,
	}
	if _, err := collection(dialogueSessionCollectionName).InsertOne(ctx, doc); err != nil {
		clog.Errorf("[CreateDialogueSession] uid=%d sessionID=%s err=%v", uid, sessionID, err)
		return nil, err
	}
	t := docToDialogueSessionTable(doc)
	putDialogueSessionCache(t)
	return t, nil
}

// TouchDialogueSessionUpdateTime 使用 $currentDate 更新会话 UpdateTime（服务器端时间）
func TouchDialogueSessionUpdateTime(sessionID string) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	update := bson.M{"$currentDate": bson.M{"updateTime": true}}
	_, err := collection(dialogueSessionCollectionName).UpdateOne(ctx, bson.M{"sessionID": sessionID}, update)
	if err != nil {
		clog.Errorf("[TouchDialogueSessionUpdateTime] sessionID=%s err=%v", sessionID, err)
	}
	InvalidateDialogueSessionCache(sessionID)
	return err
}

// SetSessionClearedStatus 标记会话状态为 Cleared
func SetSessionClearedStatus(sessionID string) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	filter := bson.M{"sessionID": sessionID}
	update := bson.M{"$set": bson.M{
		"status":     int32(pb.DialogueSessionStatus_SS_CLEARED),
		"updateTime": time.Now().UnixMilli(),
	}}
	_, err := collection(dialogueSessionCollectionName).UpdateOne(ctx, filter, update)
	if err != nil {
		clog.Errorf("[SetSessionClearedStatus] sessionID=%s err=%v", sessionID, err)
	}
	InvalidateDialogueSessionCache(sessionID)
	return err
}

// ======== DAO：msgSeq 原子获取（并发安全）========

// AcquireMsgSeq FindOneAndUpdate 原子递增会话的 seqCounter，返回新 seq 值
// 严禁业务层先查最大 seq 再加 1 —— 并发会冲突
func AcquireMsgSeq(sessionID string) (int64, error) {
	if mongoClient == nil {
		return 0, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	filter := bson.M{"sessionID": sessionID}
	update := bson.M{"$inc": bson.M{"seqCounter": 1}}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var doc dialogueSessionDoc
	err := collection(dialogueSessionCollectionName).FindOneAndUpdate(ctx, filter, update, opts).Decode(&doc)
	if err != nil {
		clog.Errorf("[AcquireMsgSeq] sessionID=%s err=%v", sessionID, err)
		return 0, err
	}
	return doc.SeqCounter, nil
}

// ======== DAO：消息 ========

// SaveDialogueMsg 写入单条消息（InsertOne）
// 传入的 t 必须已通过 AcquireMsgSeq 获得正确的 MsgSeq
func SaveDialogueMsg(t *DialogueMsgTable) error {
	if mongoClient == nil || t == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	doc := tableToDialogueMsgDoc(t)
	if _, err := collection(dialogueMsgCollectionName).InsertOne(ctx, doc); err != nil {
		clog.Errorf("[SaveDialogueMsg] sessionID=%s msgID=%s err=%v", t.SessionID, t.MsgID, err)
		return err
	}
	return nil
}

// LoadDialogueMsgByID 按 msgID 加载单条消息（含软删除的，用于归属校验）
func LoadDialogueMsgByID(msgID string) (*DialogueMsgTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	var doc dialogueMsgDoc
	err := collection(dialogueMsgCollectionName).FindOne(ctx, bson.M{"msgID": msgID}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return docToDialogueMsgTable(&doc), nil
}

// LoadDialogueMsgsBySession 加载会话全部消息（含软删除、按 msgSeq 升序）
// 用于 context_calc 裁剪
func LoadDialogueMsgsBySession(sessionID string) ([]*DialogueMsgTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	sort := bson.M{"msgSeq": 1}
	cur, err := collection(dialogueMsgCollectionName).Find(ctx, bson.M{"sessionID": sessionID}, options.Find().SetSort(sort))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var docs []dialogueMsgDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	result := make([]*DialogueMsgTable, 0, len(docs))
	for i := range docs {
		result = append(result, docToDialogueMsgTable(&docs[i]))
	}
	return result, nil
}

// ======== DAO：分页查询 ========

// ListDialogueSessions 分页查询用户会话列表，按 UpdateTime 倒序
// 返回：列表 + 总数
func ListDialogueSessions(uid int64, offset, limit int64) ([]*DialogueTable, int64, error) {
	if mongoClient == nil {
		return nil, 0, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	filter := bson.M{"uid": uid}

	total, err := collection(dialogueSessionCollectionName).CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	opts := options.Find().
		SetSort(bson.M{"updateTime": -1}).
		SetSkip(offset).
		SetLimit(limit)
	cur, err := collection(dialogueSessionCollectionName).Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	var docs []dialogueSessionDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, 0, err
	}
	result := make([]*DialogueTable, 0, len(docs))
	for i := range docs {
		result = append(result, docToDialogueSessionTable(&docs[i]))
	}
	return result, total, nil
}

// ListDialogueMsgs 分页查询会话内消息（过滤 IsDeleted=false），按 msgSeq 升序
// 返回：列表 + 总数（仅 IsDeleted=false 的）
func ListDialogueMsgs(sessionID string, offset, limit int64) ([]*DialogueMsgTable, int64, error) {
	if mongoClient == nil {
		return nil, 0, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	filter := bson.M{"sessionID": sessionID, "isDeleted": false}

	total, err := collection(dialogueMsgCollectionName).CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	opts := options.Find().
		SetSort(bson.M{"msgSeq": 1}).
		SetSkip(offset).
		SetLimit(limit)
	cur, err := collection(dialogueMsgCollectionName).Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	var docs []dialogueMsgDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, 0, err
	}
	result := make([]*DialogueMsgTable, 0, len(docs))
	for i := range docs {
		result = append(result, docToDialogueMsgTable(&docs[i]))
	}
	return result, total, nil
}

// ======== DAO：软删除 ========

// SoftDeleteDialogueMsg 单条消息软删除
func SoftDeleteDialogueMsg(msgID string) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	_, err := collection(dialogueMsgCollectionName).UpdateOne(
		ctx,
		bson.M{"msgID": msgID},
		bson.M{"$set": bson.M{"isDeleted": true}},
	)
	if err != nil {
		clog.Errorf("[SoftDeleteDialogueMsg] msgID=%s err=%v", msgID, err)
	}
	return err
}

// SoftDeleteAllDialogueMsgs 批量软删除会话全部消息（清空用）
// 返回：实际被删除的消息数（isDeleted=false 的数量）
func SoftDeleteAllDialogueMsgs(sessionID string) (int64, error) {
	if mongoClient == nil {
		return 0, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	// 先 count 未删除的消息数
	count, err := collection(dialogueMsgCollectionName).CountDocuments(
		ctx,
		bson.M{"sessionID": sessionID, "isDeleted": false},
	)
	if err != nil {
		return 0, err
	}

	_, err = collection(dialogueMsgCollectionName).UpdateMany(
		ctx,
		bson.M{"sessionID": sessionID, "isDeleted": false},
		bson.M{"$set": bson.M{"isDeleted": true}},
	)
	if err != nil {
		clog.Errorf("[SoftDeleteAllDialogueMsgs] sessionID=%s err=%v", sessionID, err)
		return 0, err
	}
	return count, nil
}

// ======== 索引注册 ========

func ensureDialogueIndexes() {
	if mongoClient == nil {
		return
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	// user_dialogue_session 索引
	sessionCol := collection(dialogueSessionCollectionName)
	sessionModels := []mongo.IndexModel{
		{Keys: bson.D{{Key: "sessionID", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "uid", Value: 1}, {Key: "updateTime", Value: -1}}},
	}
	if _, err := sessionCol.Indexes().CreateMany(ctx, sessionModels); err != nil {
		clog.Warnf("[ensureDialogueIndexes] session err=%v", err)
	}

	// user_dialogue_msg 索引
	msgCol := collection(dialogueMsgCollectionName)
	msgModels := []mongo.IndexModel{
		{Keys: bson.D{{Key: "sessionID", Value: 1}, {Key: "msgSeq", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "uid", Value: 1}}},
		{Keys: bson.D{{Key: "relatedErrorId", Value: 1}}},
	}
	if _, err := msgCol.Indexes().CreateMany(ctx, msgModels); err != nil {
		clog.Warnf("[ensureDialogueIndexes] msg err=%v", err)
	}
}

func init() {
	addOnload(ensureDialogueIndexes)
}
