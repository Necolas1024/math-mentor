package db

import (
	"time"

	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/bson"
)

const rankCollectionName = "rank_scores"

// RankDoc 排行榜纯数据文档（db 包私有类型，不引用任何业务包）
// DAO 层只负责 Mongo ↔ RankDoc，不关心上层业务结构
// 业务层（rank 包）调用 DAO 后自行做 RankDoc → RankEntry 的转换
type RankDoc struct {
	PlayerId int64     `bson:"player_id"`
	Nick     string    `bson:"nick"`
	Score    int64     `bson:"score"`
	UpdateAt time.Time `bson:"update_at"`
}

// LoadRankAll 加载全量榜单，返回 db 自己的 RankDoc 切片
func LoadRankAll() ([]RankDoc, error) {
	if MongoClient == nil { return nil, nil }
	ctx, cancel := mongoCtx()
	defer cancel()

	cursor, err := collection(rankCollectionName).Find(ctx, bson.M{})
	if err != nil { return nil, err }
	defer cursor.Close(ctx)

	var docs []RankDoc
	if err := cursor.All(ctx, &docs); err != nil { return nil, err }

	clog.Infof("[LoadRankAll] loaded %d docs", len(docs))
	return docs, nil
}

// SaveRankAll 全量覆盖落地，接收 db 自己的 RankDoc 切片
func SaveRankAll(docs []RankDoc) error {
	if MongoClient == nil { return nil }
	ctx, cancel := mongoCtx()
	defer cancel()

	if _, err := collection(rankCollectionName).DeleteMany(ctx, bson.M{}); err != nil {
		return err
	}
	if len(docs) == 0 { return nil }

	// 统一补 UpdateAt
	now := time.Now()
	for i := range docs {
		docs[i].UpdateAt = now
	}

	// 转成 []interface{} 给 InsertMany
	interfaces := make([]interface{}, len(docs))
	for i, d := range docs { interfaces[i] = d }

	_, err := collection(rankCollectionName).InsertMany(ctx, interfaces)
	if err != nil {
		clog.Errorf("[SaveRankAll] err=%v", err)
	}
	return err
}
