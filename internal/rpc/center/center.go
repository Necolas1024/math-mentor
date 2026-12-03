package rpcCenter

import (
	"github.com/Necolas1024/math-mentor/internal/code"
	"github.com/Necolas1024/math-mentor/internal/pb"
	cfacade "github.com/cherry-game/cherry/facade"
	clog "github.com/cherry-game/cherry/logger"
)

// route = 节点类型.节点handler.remote函数

const (
	centerType = "center"
)

const (
	opsActor     = ".ops"
	accountActor = ".account"
)

const (
	ping               = "ping"
	registerDevAccount = "registerDevAccount"
	getDevAccount      = "getDevAccount"
	getUID             = "getUID"
)

const (
	sourcePath = ".system"
)

const (
	rankActor = ".rank"
)

const (
	updateRankScore = "updateScore"
	getRankList     = "getRankList"
	getMyRank       = "getMyRank"
)

// Ping 访问center节点，确认center已启动
func Ping(app cfacade.IApplication) bool {
	nodeID := GetCenterNodeID(app)
	if nodeID == "" {
		return false
	}

	rsp := &pb.Bool{}
	targetPath := nodeID + opsActor
	errCode := app.ActorSystem().CallWait(sourcePath, targetPath, ping, nil, rsp)
	if code.IsFail(errCode) {
		return false
	}

	return rsp.Value
}

// RegisterDevAccount 注册帐号
func RegisterDevAccount(app cfacade.IApplication, accountName, password, ip string) int32 {
	req := &pb.DevRegister{
		AccountName: accountName,
		Password:    password,
		Ip:          ip,
	}

	targetPath := GetTargetPath(app, accountActor)
	rsp := &pb.Int32{}
	errCode := app.ActorSystem().CallWait(sourcePath, targetPath, registerDevAccount, req, rsp)
	if code.IsFail(errCode) {
		clog.Warnf("[RegisterDevAccount] accountName = %s, errCode = %v", accountName, errCode)
		return errCode
	}

	return rsp.Value
}

// GetDevAccount 获取帐号信息
func GetDevAccount(app cfacade.IApplication, accountName, password string) int64 {
	req := &pb.DevRegister{
		AccountName: accountName,
		Password:    password,
	}

	targetPath := GetTargetPath(app, accountActor)
	rsp := &pb.Int64{}
	errCode := app.ActorSystem().CallWait(sourcePath, targetPath, getDevAccount, req, rsp)
	if code.IsFail(errCode) {
		clog.Warnf("[GetDevAccount] accountName = %s, errCode = %v", accountName, errCode)
		return 0
	}

	return rsp.Value
}

// GetUID 获取帐号UID
func GetUID(app cfacade.IApplication, sdkId, pid int32, openId string) (cfacade.UID, int32) {
	req := &pb.User{
		SdkId:  sdkId,
		Pid:    pid,
		OpenId: openId,
	}

	targetPath := GetTargetPath(app, accountActor)
	rsp := &pb.Int64{}
	errCode := app.ActorSystem().CallWait(sourcePath, targetPath, getUID, req, rsp)
	if code.IsFail(errCode) {
		clog.Warnf("[GetUID] errCode = %v", errCode)
		return 0, errCode
	}

	return rsp.Value, code.OK
}

func GetCenterNodeID(app cfacade.IApplication) string {
	list := app.Discovery().ListByType(centerType)
	if len(list) > 0 {
		return list[0].GetNodeID()
	}
	return ""
}

func GetTargetPath(app cfacade.IApplication, actorID string) string {
	nodeID := GetCenterNodeID(app)
	return nodeID + actorID
}

// ===== 排行榜相关 RPC =====

func UpdateRankScore(app cfacade.IApplication, playerId int64, nick string, score int64) int32 {
	nodeID := GetCenterNodeID(app)
	if nodeID == "" {
		return 0
	}
	req := &pb.RankScoreUpdateReq{PlayerId: playerId, Nick: nick, Score: score}
	targetPath := nodeID + rankActor
	rsp := &pb.Int32{}
	if code.IsFail(app.ActorSystem().CallWait(sourcePath, targetPath, updateRankScore, req, rsp)) {
		return 0
	}
	return rsp.Value
}

func GetRankList(app cfacade.IApplication, req *pb.GetRankListReq) (*pb.GetRankListResp, int32) {
	nodeID := GetCenterNodeID(app)
	if nodeID == "" {
		return nil, code.Error
	}
	targetPath := nodeID + rankActor
	rsp := &pb.GetRankListResp{}
	if code.IsFail(app.ActorSystem().CallWait(sourcePath, targetPath, getRankList, req, rsp)) {
		return nil, code.Error
	}
	return rsp, code.OK
}

func GetMyRank(app cfacade.IApplication, req *pb.GetMyRankReq) (*pb.GetMyRankResp, int32) {
	nodeID := GetCenterNodeID(app)
	if nodeID == "" {
		return nil, code.Error
	}
	targetPath := nodeID + rankActor
	rsp := &pb.GetMyRankResp{}
	if code.IsFail(app.ActorSystem().CallWait(sourcePath, targetPath, getMyRank, req, rsp)) {
		return nil, code.Error
	}
	return rsp, code.OK
}
