package model

import (
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// InventoryItem 背包物品子结构（内嵌数组）
type InventoryItem struct {
	ItemId     int32 `bson:"itemId"`     // 物品ID
	ItemCfgId  int32 `bson:"itemCfgId"`  // 物品配置ID
	Num        int64 `bson:"num"`        // 物品数量
	CreateTime int64 `bson:"createTime"` // 物品获取时间戳
}

// Inventory 背包集合，一个playerId对应一条文档
// collection: player_inventories
type Inventory struct {
	ID       primitive.ObjectID `bson:"_id,omitempty"`
	PlayerId int64              `bson:"playerId"` // 玩家playerId，唯一索引
	Items    []InventoryItem    `bson:"items"`
}
