// Package db
package db

import (
	"github.com/Necolas1024/math-mentor/internal/code"
	"github.com/Necolas1024/math-mentor/internal/data"
	"github.com/Necolas1024/math-mentor/internal/guid"
	sessionKey "github.com/Necolas1024/math-mentor/internal/session_key"
	ctime "github.com/cherry-game/cherry/extend/time"
	clog "github.com/cherry-game/cherry/logger"
	cproto "github.com/cherry-game/cherry/net/proto"
)

// PlayerTable 角色基础表
type PlayerTable struct {
	PID            int32  `gorm:"column:pid;comment:'平台id'" json:"pid"`
	OpenId         string `gorm:"column:open_id;comment:'平台open_id'" json:"openId"`
	UID            int64  `gorm:"column:uid;comment:'用户id'" json:"uid"`
	ServerId       int32  `gorm:"column:server_id;comment:'创角时的游戏服id'" json:"serverId"`
	MergedServerId int32  `gorm:"column:merged_server_id;comment:'合服后的游戏服id'" json:"mergedServerId"`
	PlayerID       uint64 `gorm:"column:player_id;primary_key;comment:'角色id'" json:"playerID"`
	Name           string `gorm:"column:player_name;comment:'角色名称'" json:"name"`
	Gender         int32  `gorm:"column:gender;comment:'角色性别'" json:"gender"`
	Level          int32  `gorm:"column:level;comment:'角色等级'" json:"level"`
	Exp            int64  `gorm:"column:exp;comment:'角色经验'" json:"exp"`
	CreateTime     int64  `gorm:"column:create_time;comment:'创建时间'" json:"createTime"`
}

func (*PlayerTable) TableName() string {
	return "player"
}

// InThisServerId 角色当前正在的游戏服(合服后serverId会变)
func (p *PlayerTable) InThisServerId() int32 {
	if p.MergedServerId > 0 {
		return p.MergedServerId
	}

	return p.ServerId
}

func CreatePlayer(session *cproto.Session, name string, serverId int32, playerInit *data.PlayerInitRow) (*PlayerTable, int32) {
	// 检测是否有重名角色
	if _, found := PlayerNameIsExist(name); found {
		return nil, code.PlayerNameExist
	}

	playerID := guid.Next() // new player id
	pid := session.GetInt32(sessionKey.PID)
	openId := session.GetString(sessionKey.OpenID)

	if session.Uid < 1 || pid < 1 || openId == "" {
		clog.Warnf("create playerTable fail. pid or openId is error. [name = %s, pid = %v, openId = %v]",
			name,
			pid,
			openId,
		)
		return nil, code.PlayerCreateFail
	}

	playerTable := &PlayerTable{
		PID:            pid,
		OpenId:         openId,
		UID:            session.Uid,
		ServerId:       serverId,
		MergedServerId: serverId,
		PlayerID:       playerID,
		Name:           name,
		Gender:         playerInit.Gender,
		Level:          playerInit.Level,
		Exp:            0,
		CreateTime:     ctime.Now().ToMillisecond(),
	}

	// 先进缓存
	playerTableCache.Put(playerID, playerTable)
	playerNameCache.Put(name, playerTable.PlayerID)
	uidCache.Put(playerTable.UID, playerID)

	// 保存到 MongoDB
	if err := SavePlayerToDB(playerTable); err != nil {
		clog.Warnf("[CreatePlayer] save to db fail: %v (cached only)", err)
	}

	return playerTable, code.OK
}

// PlayerNameIsExist 玩家角色名全局唯一
func PlayerNameIsExist(playerName string) (uint64, bool) {
	val, found := playerNameCache.GetIfPresent(playerName)
	if found {
		playerID := val.(uint64)
		return playerID, true
	}

	// 缓存未命中，查 DB 回填三份缓存
	if mongoClient != nil {
		if pt, err := LoadPlayerByNameFromDB(playerName); err == nil && pt != nil {
			playerTableCache.Put(pt.PlayerID, pt)
			playerNameCache.Put(pt.Name, pt.PlayerID)
			uidCache.Put(pt.UID, pt.PlayerID)
			return pt.PlayerID, true
		}
	}

	return 0, false
}

// GetPlayerIDs 批量查询玩家id(过滤不存在的)
func GetPlayerIDs(playerIDs []uint64) []uint64 {
	var list []uint64

	for _, playerID := range playerIDs {
		if _, found := GetPlayerTable(playerID); found {
			list = append(list, playerID)
		}
	}

	return list
}

// GetPlayerName 获取玩家角色名
func GetPlayerName(playerID uint64) string {
	playerTable, found := GetPlayerTable(playerID)
	if !found {
		return ""
	}

	return playerTable.Name
}

func GetPlayerTable(playerID uint64) (*PlayerTable, bool) {
	val, found := playerTableCache.GetIfPresent(playerID)
	if found {
		return val.(*PlayerTable), true
	}

	// 缓存未命中，查 DB 回填
	if mongoClient != nil {
		if pt, err := LoadPlayerFromDB(playerID); err == nil && pt != nil {
			playerTableCache.Put(playerID, pt)
			playerNameCache.Put(pt.Name, pt.PlayerID)
			uidCache.Put(pt.UID, pt.PlayerID)
			return pt, true
		}
	}

	return nil, false
}

func GetPlayerIDWithUID(uid int64) uint64 {
	val, found := uidCache.GetIfPresent(uid)
	if found {
		return val.(uint64)
	}

	// 缓存未命中，查 DB 回填三份缓存
	if mongoClient != nil {
		if pt, err := LoadPlayerByUIDFromDB(uid); err == nil && pt != nil {
			playerTableCache.Put(pt.PlayerID, pt)
			playerNameCache.Put(pt.Name, pt.PlayerID)
			uidCache.Put(pt.UID, pt.PlayerID)
			return pt.PlayerID
		}
	}

	return 0
}
