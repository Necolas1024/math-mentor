// Package player
package player

import (
	"github.com/Necolas1024/math-mentor/internal/code"
	"github.com/Necolas1024/math-mentor/internal/data"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	"github.com/Necolas1024/math-mentor/internal/event"
	"github.com/Necolas1024/math-mentor/internal/pb"
	rpcCenter "github.com/Necolas1024/math-mentor/internal/rpc/center"
	sessionKey "github.com/Necolas1024/math-mentor/internal/session_key"
	"github.com/Necolas1024/math-mentor/nodes/logic/db"
	"github.com/Necolas1024/math-mentor/nodes/logic/module/dialogue"
	"github.com/Necolas1024/math-mentor/nodes/logic/module/inventory"
	"github.com/Necolas1024/math-mentor/nodes/logic/module/mistakebook"
	"github.com/Necolas1024/math-mentor/nodes/logic/module/online"
	"github.com/Necolas1024/math-mentor/nodes/logic/module/studyprofile"
	cstring "github.com/cherry-game/cherry/extend/string"
	clog "github.com/cherry-game/cherry/logger"
	"github.com/cherry-game/cherry/net/parser/pomelo"
	cproto "github.com/cherry-game/cherry/net/proto"
)

type (
	// actorPlayer 每位登录的玩家对应一个子actor
	actorPlayer struct {
		pomelo.ActorBase
		isOnline bool // 玩家是否在线
		playerId uint64
		uid      int64
		entity   *ecs.Entity // 玩家ECS实体，管理组件生命周期
	}

	// IPlayerModule 玩家业务模块接口：背包/英雄/邮件/任务等系统实现
	// 每个模块负责将自身组件挂载到玩家 Entity，并在玩家下线时落地脏数据
	// 接口定义在消费方（player 包），各模块隐式实现，无需反向依赖
	IPlayerModule interface {
		Name() string
		MountToEntity(entity *ecs.Entity, playerID uint64) error
		FlushDirty(entity *ecs.Entity, playerID uint64) error
		RegisterHandlers(actor ecs.IEntityActor, register func(string, interface{}))
	}
)

// playerModules 玩家进入游戏时需挂载的所有业务模块
// 新增模块只需在此追加，无需修改 playerEnter / OnStop
var playerModules = []IPlayerModule{
	inventory.Sys,
	studyprofile.Sys,
	dialogue.Sys,
	mistakebook.Sys,
}

func (p *actorPlayer) OnInit() {
	clog.Debugf("[actorPlayer] path = %s init!", p.PathString())

	// 注册 session关闭的remote函数(网关触发连接断开后，会调用RPC发送该消息)
	p.Remote().Register("sessionClose", p.sessionClose)

	// 玩家基础路由
	p.Local().Register("select", p.playerSelect)
	p.Local().Register("create", p.playerCreate)
	p.Local().Register("enter", p.playerEnter)

	// 注册所有业务模块路由（背包/英雄/邮件...）
	for _, m := range playerModules {
		m.RegisterHandlers(p, p.Local().Register)
	}

	// 排行榜模块路由（转发到 Center）
	p.Local().Register("getRankList", p.getRankList)
	p.Local().Register("getMyRank", p.getMyRank)
}

func (p *actorPlayer) OnStop() {
	if p.entity != nil {
		// 统一落地所有业务模块脏数据（模块内部自取组件）
		for _, m := range playerModules {
			if err := m.FlushDirty(p.entity, p.playerId); err != nil {
				clog.Errorf("[actorPlayer] playerId=%d flush %s fail: %v", p.playerId, m.Name(), err)
			}
		}
		// 销毁玩家Entity，递归触发所有组件OnDestroy
		p.entity.Destroy()
	}
	clog.Debugf("[actorPlayer] path = %s exit!", p.PathString())
}

// sessionClose 接收角色session关闭处理
func (p *actorPlayer) sessionClose() {
	online.UnBindPlayer(p.uid)
	p.isOnline = false
	p.Exit()

	clog.Debugf("[actorPlayer] exit! uis = %d", p.uid)
}

// playerSelect 玩家查询角色列表
func (p *actorPlayer) playerSelect(session *cproto.Session, _ *pb.None) {
	response := &pb.PlayerSelectResponse{}

	playerId := db.GetPlayerIDWithUID(session.Uid)
	if playerId > 0 {
		// 游戏设定单服单角色，协议设计成可返回多角色
		playerTable, found := db.GetPlayerTable(playerId)
		if found {
			playerInfo := buildPBPlayer(playerTable)
			response.List = append(response.List, &playerInfo)
		}
	}

	p.Response(session, response)
}

// playerCreate 玩家创角
func (p *actorPlayer) playerCreate(session *cproto.Session, req *pb.PlayerCreateRequest) {
	if req.Gender > 1 {
		p.ResponseCode(session, code.PlayerCreateFail)
		return
	}

	// 检查玩家昵称
	if len(req.PlayerName) < 1 {
		p.ResponseCode(session, code.PlayerCreateFail)
		return
	}

	// 帐号是否已经在当前游戏服存在角色
	if db.GetPlayerIDWithUID(session.Uid) > 0 {
		p.ResponseCode(session, code.PlayerCreateFail)
		return
	}

	// 获取创角初始化配置
	playerInitRow, found := data.PlayerInitConfig.Get(req.Gender)
	if !found {
		p.ResponseCode(session, code.PlayerCreateFail)
		return
	}

	// 创建角色&添加角色初始的资产
	serverId := session.GetInt32(sessionKey.ServerID)
	newPlayerTable, errCode := db.CreatePlayer(session, req.PlayerName, serverId, playerInitRow)
	if code.IsFail(errCode) {
		p.ResponseCode(session, errCode)
		return
	}

	// TODO 更新最后一次登陆的角色信息到中心节点

	// 抛出角色创建事件
	playerCreateEvent := event.NewPlayerCreate(newPlayerTable.PlayerID, req.PlayerName, req.Gender)
	p.PostEvent(&playerCreateEvent)

	playerInfo := buildPBPlayer(newPlayerTable)
	response := &pb.PlayerCreateResponse{
		Player: &playerInfo,
	}

	p.Response(session, response)
}

// playerEnter 玩家进入游戏
func (p *actorPlayer) playerEnter(session *cproto.Session, req *pb.Int64) {
	playerId := uint64(req.Value)
	if playerId < 1 {
		p.ResponseCode(session, code.PlayerIDError)
		return
	}

	// 检查并查找该用户下的该角色
	playerTable, found := db.GetPlayerTable(uint64(req.GetValue()))
	if !found {
		p.ResponseCode(session, code.PlayerIDError)
		return
	}

	// 保存进入游戏的玩家对应的agentPath
	online.BindPlayer(playerId, playerTable.UID, session.AgentPath)

	// 设置网关节点session的PlayerID属性
	p.Call(session.ActorPath(), "setSession", &pb.StringKeyValue{
		Key:   sessionKey.PlayerID,
		Value: cstring.ToString(playerId),
	})

	p.uid = playerTable.UID
	p.playerId = playerTable.PlayerID
	p.isOnline = true

	// 初始化玩家 Entity，并挂载所有业务模块组件（背包/英雄/邮件...）
	// 各模块 MountToEntity 内部完成 AddComponent + DB 加载 + 自身日志
	p.entity = ecs.NewEntity(ecs.EntityID(p.playerId))
	for _, m := range playerModules {
		if err := m.MountToEntity(p.entity, p.playerId); err != nil {
			clog.Errorf("[actorPlayer] playerId=%d mount %s fail: %v", p.playerId, m.Name(), err)
		}
	}

	// [01]推送角色 道具数据
	//module.Item.ListPush(session, playerId)
	// [02]推送角色 英雄数据
	//module.Hero.ListPush(session, playerId)
	// [03]推送角色 成就数据
	//module.Achieve.CheckNewAndPush(playerId, true, true)
	// [04]推送角色 邮件数据
	//module.Mail.ListPush(session, playerId)

	// [99]最后推送 角色进入游戏响应结果
	response := &pb.PlayerEnterResponse{}
	response.GuideMaps = map[int32]int32{}

	p.Response(session, response)

	// 角色登录事件
	loginEvent := event.NewPlayerLogin(p.ActorID(), playerId)
	p.PostEvent(&loginEvent)
}

func buildPBPlayer(playerTable *db.PlayerTable) pb.Player {
	return pb.Player{
		PlayerID:   playerTable.PlayerID,
		PlayerName: playerTable.Name,
		Level:      playerTable.Level,
		CreateTime: playerTable.CreateTime,
		Exp:        playerTable.Exp,
		Gender:     playerTable.Gender,
	}
}

// Entity 实现 ecs.IEntityActor 接口，handler 内部通过 Entity 泛型自取组件
// 仅暴露 Entity 一个方法 —— 以后新增英雄/任务/邮件等模块时无需再加 getter
func (p *actorPlayer) Entity() *ecs.Entity {
	return p.entity
}

// ========== 排行榜模块 Handler（转发到 Center）===========

func (p *actorPlayer) getRankList(session *cproto.Session, req *pb.GetRankListReq) {
	resp, _ := rpcCenter.GetRankList(p.App(), req)
	if resp == nil {
		p.ResponseCode(session, code.Error)
		return
	}
	p.Response(session, resp)
}

func (p *actorPlayer) getMyRank(session *cproto.Session, req *pb.GetMyRankReq) {
	resp, _ := rpcCenter.GetMyRank(p.App(), req)
	if resp == nil {
		p.ResponseCode(session, code.Error)
		return
	}
	p.Response(session, resp)
}
