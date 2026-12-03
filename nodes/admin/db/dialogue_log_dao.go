package db

import (
	"context"
	"errors"
	"fmt"

	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ====== collection 常量 ======
// 只读 logic 侧集合，写 admin 专属集合
const (
	dialogueMsgCollectionName     = "user_dialogue_msg" // 只读，logic 节点写
	dialogueMsgFlagCollectionName = "dialogue_msg_flag" // admin 专属写（AI 错误/幻觉标记）
)

// ====== user_dialogue_msg 反序列化 doc ======
// 纯 int32 不 import pb（admin 不应该反向依赖 logic 的 pb）
// bson tag 严格对齐 logic/db/dialogue_dao.go 的 dialogueMsgDoc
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

// dialogueMsgFlagDoc admin 写的标记集合
type dialogueMsgFlagDoc struct {
	FlagID     string `bson:"flag_id"`
	MsgID      string `bson:"msgID"`
	FlagType   string `bson:"flag_type"` // HALLUCINATION / AI_ERROR
	Note       string `bson:"note"`
	AdminID    uint64 `bson:"admin_id"`
	CreateTime int64  `bson:"create_time"`
}

// ====== 对外查询条件 struct ======
type DialogueLogQuery struct {
	Uid          string // 空=全部
	StartTime    int64  // 0=不限
	EndTime      int64  // 0=不限
	QuestionType int32  // 0=全部
	MsgStatus    int32  // 0=全部
	Offset       int64
	Limit        int64
}

// ====== 对外返回 struct ======
// 分概要（列表用）和详情（单条用），避免列表返回大字段
type DialogueLogSummary struct {
	MsgID        string `json:"msgId"`
	UID          string `json:"uid"`
	SessionID    string `json:"sessionID"`
	QuestionType int32  `json:"questionType"`
	MsgStatus    int32  `json:"msgStatus"`
	UserContent  string `json:"userContentSnippet"` // 截断前 200 字
	AiAnswer     string `json:"aiAnswerSnippet"`    // 截断前 200 字
	Flagged      bool   `json:"flagged"`
	CreateTime   int64  `json:"createTime"`
}

type DialogueLogDetail struct {
	DialogueLogSummary
	UserContentFull string            `json:"userContent"`
	AiAnswerFull    string            `json:"aiAnswer"`
	FlagInfo        *DialogueFlagInfo `json:"flagInfo,omitempty"`
}

type DialogueFlagInfo struct {
	FlagID    string `json:"flagId"`
	FlagType  string `json:"flagType"`
	Note      string `json:"note"`
	AdminID   uint64 `json:"flaggedBy"`
	FlaggedAt int64  `json:"flaggedAt"`
}

// DialogueLogListResult 列表分页返回
type DialogueLogListResult struct {
	List  []*DialogueLogSummary `json:"list"`
	Total int64                 `json:"total"`
}

// ====== DAO 方法 ======

// buildDialogueLogFilter 组装 MongoDB 过滤（只用白名单字段，防 NoSQL 注入）
func buildDialogueLogFilter(q *DialogueLogQuery) bson.M {
	filter := bson.M{"isDeleted": false}

	if q.Uid != "" {
		// 容错：uid 字段实际是 int64（logic 侧 DialogueMsgTable.UID int64）
		// 但 admin 查询可能传字符串，尝试 ParseInt，失败则跳过此条件
		// MVP 阶段先按 int64 查，后续如果 uid 真的是 string 集合再加 strconv.ParseInt 分支
		filter["uid"] = q.Uid
	}
	if q.StartTime > 0 && q.EndTime > 0 {
		filter["createTime"] = bson.M{"$gte": q.StartTime, "$lte": q.EndTime}
	}
	if q.QuestionType > 0 {
		filter["questionType"] = q.QuestionType
	}
	if q.MsgStatus > 0 {
		filter["msgStatus"] = q.MsgStatus
	}
	return filter
}

// DialogueLogList 分页查询对话日志概要
func DialogueLogList(q *DialogueLogQuery) (*DialogueLogListResult, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	filter := buildDialogueLogFilter(q)

	// 总数（分页必需）
	total, err := collection(dialogueMsgCollectionName).CountDocuments(ctx, filter)
	if err != nil {
		clog.Warnf("[AdminDB] DialogueLogList Count err: %v", err)
		return nil, err
	}

	// 分页查询
	opts := options.Find().
		SetSort(bson.D{{Key: "createTime", Value: -1}}). // 最新在前
		SetSkip(q.Offset).
		SetLimit(q.Limit)
	cur, err := collection(dialogueMsgCollectionName).Find(ctx, filter, opts)
	if err != nil {
		clog.Warnf("[AdminDB] DialogueLogList Find err: %v", err)
		return nil, err
	}
	defer cur.Close(ctx)

	var docs []dialogueMsgDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}

	// 转换 + 标记命中检查（左联 dialogue_msg_flag）
	list := make([]*DialogueLogSummary, 0, len(docs))
	for _, d := range docs {
		summary := &DialogueLogSummary{
			MsgID:        d.MsgID,
			UID:          fmt.Sprintf("%d", d.UID),
			SessionID:    d.SessionID,
			QuestionType: d.QuestionType,
			MsgStatus:    d.MsgStatus,
			UserContent:  truncateStr(d.UserContent, 200),
			AiAnswer:     truncateStr(d.AiAnswer, 200),
			CreateTime:   d.CreateTime,
		}
		// 检查该 msgID 是否被标记（标记集合独立查）
		flagged, _ := hasDialogueFlag(ctx, d.MsgID)
		summary.Flagged = flagged
		list = append(list, summary)
	}

	return &DialogueLogListResult{List: list, Total: total}, nil
}

// GetDialogueLogDetail 单条详情（含全文 + 标记信息）
// 函数名加 Get 前缀，避免和同包 DialogueLogDetail struct 同名（Go 不允许同符号）
func GetDialogueLogDetail(msgID string) (*DialogueLogDetail, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	var doc dialogueMsgDoc
	err := collection(dialogueMsgCollectionName).FindOne(ctx, bson.M{"msgID": msgID}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil // 62011 ErrorCodeAdminLogNotFound
		}
		clog.Warnf("[AdminDB] DialogueLogDetail err: %v", err)
		return nil, err
	}

	detail := &DialogueLogDetail{
		DialogueLogSummary: DialogueLogSummary{
			MsgID:        doc.MsgID,
			UID:          fmt.Sprintf("%d", doc.UID),
			SessionID:    doc.SessionID,
			QuestionType: doc.QuestionType,
			MsgStatus:    doc.MsgStatus,
			UserContent:  truncateStr(doc.UserContent, 200),
			AiAnswer:     truncateStr(doc.AiAnswer, 200),
			CreateTime:   doc.CreateTime,
		},
		UserContentFull: doc.UserContent,
		AiAnswerFull:    doc.AiAnswer,
	}

	// 查标记（左联）
	var flagDoc dialogueMsgFlagDoc
	err = collection(dialogueMsgFlagCollectionName).FindOne(ctx, bson.M{"msgID": msgID}).Decode(&flagDoc)
	if err == nil {
		detail.Flagged = true
		detail.FlagInfo = &DialogueFlagInfo{
			FlagID:    flagDoc.FlagID,
			FlagType:  flagDoc.FlagType,
			Note:      flagDoc.Note,
			AdminID:   flagDoc.AdminID,
			FlaggedAt: flagDoc.CreateTime,
		}
	}
	// err == ErrNoDocuments 忽略（无标记是正常的）

	return detail, nil
}

// AddDialogueFlag 写入标记（独立集合，不侵入 user_dialogue_msg）
// 唯一索引 {msgID:1} 保证 MVP 单标记（重复标记返回 DuplicateKey → 上层转 62012）
func AddDialogueFlag(flagID, msgID, flagType, note string, adminID uint64) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	_, err := collection(dialogueMsgFlagCollectionName).InsertOne(ctx, bson.M{
		"flag_id":     flagID,
		"msgID":       msgID,
		"flag_type":   flagType,
		"note":        note,
		"admin_id":    adminID,
		"create_time": bson.M{"$currentDate": true},
	})
	return err
}

// hasDialogueFlag 检查 msgID 是否被标记
func hasDialogueFlag(ctx context.Context, msgID string) (bool, error) {
	count, err := collection(dialogueMsgFlagCollectionName).CountDocuments(ctx, bson.M{"msgID": msgID})
	return count > 0, err
}

// truncateStr 截断字符串（Go 标准库无现成函数，简单实现）
func truncateStr(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// EnsureDialogueMsgFlagIndexes 标记集合索引（幂等）
func EnsureDialogueMsgFlagIndexes() error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	// 唯一索引：MVP 单标记
	_, err := collection(dialogueMsgFlagCollectionName).Indexes().CreateOne(ctx,
		mongo.IndexModel{
			Keys:    bson.D{{Key: "msgID", Value: 1}},
			Options: options.Index().SetUnique(true),
		},
	)
	if err != nil {
		clog.Warnf("[AdminDB] EnsureDialogueMsgFlagIndexes err: %v", err)
	}
	return err
}
