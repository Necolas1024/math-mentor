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

const inventoryCollectionName = "player_inventories"

type inventoryItemDoc struct {
	ItemID     int64  `bson:"itemId"`
	ItemCfgID  int32  `bson:"itemCfgId"`
	Num        int32  `bson:"num"`
	CreateTime int64  `bson:"createTime"`
	Locked     bool   `bson:"locked"`
	ExpireTime int64  `bson:"expireTime"`
	ItemType   int32  `bson:"itemType"`
	Extra      []byte `bson:"extra"`
}

type inventoryDoc struct {
	PlayerId   int64              `bson:"playerId"`
	Items      []inventoryItemDoc `bson:"items"`
	UpdateTime time.Time          `bson:"updateTime"`
}

// LoadInventoryItems 从 DB 加载背包数据
func LoadInventoryItems(playerId int64) ([]*pb.InventoryItem, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	var doc inventoryDoc
	err := collection(inventoryCollectionName).FindOne(ctx, bson.M{"playerId": playerId}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return []*pb.InventoryItem{}, nil
		}
		return nil, err
	}
	result := make([]*pb.InventoryItem, 0, len(doc.Items))
	for _, it := range doc.Items {
		result = append(result, &pb.InventoryItem{
			ItemID:     it.ItemID,
			ItemCfgID:  it.ItemCfgID,
			Num:        it.Num, // proto 是 int32
			CreateTime: it.CreateTime,
			Locked:     it.Locked,
			ExpireTime: it.ExpireTime,
			ItemType:   it.ItemType,
			Extra:      it.Extra,
		})
	}
	return result, nil
}

// SaveInventoryItems 将背包物品数据落库
// 改为接受 pb 列表，与 Component 解耦，避免 db → inventory 循环依赖
func SaveInventoryItems(playerId int64, items []*pb.InventoryItem) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	docs := make([]inventoryItemDoc, 0, len(items))
	for _, it := range items {
		docs = append(docs, inventoryItemDoc{
			ItemID:     it.ItemID,
			ItemCfgID:  it.ItemCfgID,
			Num:        it.Num, // proto 是 int32
			CreateTime: it.CreateTime,
			Locked:     it.Locked,
			ExpireTime: it.ExpireTime,
			ItemType:   it.ItemType,
			Extra:      it.Extra,
		})
	}
	filter := bson.M{"playerId": playerId}
	update := bson.M{"$set": bson.M{
		"playerId":   playerId,
		"items":      docs,
		"updateTime": time.Now(),
	}}
	_, err := collection(inventoryCollectionName).UpdateOne(ctx, filter, update, options.Update().SetUpsert(true))
	if err != nil {
		clog.Errorf("[SaveInventoryItems] playerId=%d err=%v", playerId, err)
	}
	return err
}
