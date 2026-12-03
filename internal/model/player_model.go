package model

import (
	"github.com/Necolas1024/math-mentor/internal/pb"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// Player 玩家账号主表
// collection: player
type Player struct {
	ID             primitive.ObjectID `bson:"_id,omitempty"`
	PlayerID       uint64             `bson:"playerId"`      // 全局唯一玩家ID
	Account        string             `bson:"account"`       // 账号，唯一索引
	PwdHash        string             `bson:"pwdHash"`       // 密码加盐哈希，不存明文
	PlayerName     string             `bson:"nick"`          // 玩家昵称
	Gender         int32              `bson:"gender"`        // 性别：0未知，1男，2女
	Level          int32              `bson:"level"`         // 等级
	Exp            int64              `bson:"exp"`           // 经验值
	Score          int64              `bson:"score"`         // 积分（排行榜使用）
	CreateTimeUnix int64              `bson:"createTime"`    // 创建时间戳
	LastLoginUnix  int64              `bson:"lastLoginTime"` // 上次登录时间戳
	IsDel          bool               `bson:"isDel"`         // 软删除标记
}

// ModelPlayerToPB DB Player转protobuf PlayerData
func ModelPlayerToPB(p *Player) *pb.Player {
	return &pb.Player{
		PlayerID:      p.PlayerID,
		Account:       p.Account,
		PlayerName:    p.PlayerName,
		Gender:        p.Gender,
		Level:         p.Level,
		Exp:           p.Exp,
		Score:         p.Score,
		CreateTime:    p.CreateTimeUnix,
		LastLoginTime: p.LastLoginUnix,
	}
}
