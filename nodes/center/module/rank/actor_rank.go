package rank

import (
	"sort"
	"sync"

	"github.com/Necolas1024/math-mentor/internal/code"
	"github.com/Necolas1024/math-mentor/internal/pb"
	db "github.com/Necolas1024/math-mentor/nodes/center/db"
	clog "github.com/cherry-game/cherry/logger"
	cactor "github.com/cherry-game/cherry/net/actor"
)

// ActorRank 全局排行榜 Actor（Center 节点独有）
//
// 排序规则：分数降序 → playerId 升序
// 数据流转：Game → RPC updateScore → Center 内存更新 → 停止/定时 flush MongoDB
type ActorRank struct {
	cactor.Base
	mu    sync.RWMutex
	items []*RankEntry // 内存有序切片
}

// RankEntry 内存排序结构（纯业务层类型，不带 db tag）
type RankEntry struct {
	PlayerId int64
	Nick     string
	Score    int64
}

func (p *ActorRank) AliasID() string { return "rank" }

func (p *ActorRank) OnInit() {
	p.Remote().Register("updateScore", p.updateScore)
	p.Remote().Register("getRankList", p.getRankList)
	p.Remote().Register("getMyRank", p.getMyRank)

	// 从 DB 加载 → 拿到 db.RankDoc → 转成 RankEntry
	if docs, err := db.LoadRankAll(); err != nil {
		clog.Warnf("[ActorRank] load from db fail: %v", err)
	} else {
		p.items = make([]*RankEntry, 0, len(docs))
		for _, d := range docs {
			p.items = append(p.items, &RankEntry{
				PlayerId: d.PlayerId,
				Nick:     d.Nick,
				Score:    d.Score,
			})
		}
		p.sortLocked()
		clog.Infof("[ActorRank] loaded %d entries from db", len(p.items))
	}
}

func (p *ActorRank) OnStop() {
	p.flushToDB()
	clog.Infof("[ActorRank] stop, rank size=%d", len(p.items))
}

// ===== Remote RPC Handler =====

func (p *ActorRank) updateScore(req *pb.RankScoreUpdateReq) (*pb.Int32, int32) {
	if req == nil || req.PlayerId <= 0 || req.Score < 0 {
		return &pb.Int32{Value: 0}, code.Error
	}
	p.mu.Lock()
	found := false
	for i, e := range p.items {
		if e.PlayerId == req.PlayerId {
			if e.Score == req.Score && e.Nick == req.Nick {
				p.mu.Unlock()
				return &pb.Int32{Value: int32(i + 1)}, code.OK
			}
			e.Score = req.Score
			if req.Nick != "" {
				e.Nick = req.Nick
			}
			found = true
			break
		}
	}
	if !found {
		p.items = append(p.items, &RankEntry{PlayerId: req.PlayerId, Nick: req.Nick, Score: req.Score})
	}
	p.sortLocked()
	rankNo := int32(0)
	for i, e := range p.items {
		if e.PlayerId == req.PlayerId {
			rankNo = int32(i + 1)
			break
		}
	}
	p.mu.Unlock()
	return &pb.Int32{Value: rankNo}, code.OK
}

func (p *ActorRank) getRankList(req *pb.GetRankListReq) (*pb.GetRankListResp, int32) {
	page, pageSize := int32(1), int32(20)
	if req.Page != nil && req.Page.Page > 0 {
		page = req.Page.Page
	}
	if req.Page != nil && req.Page.PageSize > 0 && req.Page.PageSize <= 100 {
		pageSize = req.Page.PageSize
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	total := int64(len(p.items))
	start := int((page - 1) * pageSize)
	if start >= len(p.items) {
		return &pb.GetRankListResp{
			Resp: &pb.CommonResp{Code: code.RankDataEmpty},
			Page: &pb.PageResp{Page: page, PageSize: pageSize, Total: total},
		}, code.RankDataEmpty
	}
	end := start + int(pageSize)
	if end > len(p.items) {
		end = len(p.items)
	}
	list := make([]*pb.RankItem, 0, end-start)
	for i := start; i < end; i++ {
		list = append(list, &pb.RankItem{
			PlayerId: p.items[i].PlayerId,
			Nick:     p.items[i].Nick,
			Score:    p.items[i].Score,
			RankNo:   int32(i + 1),
		})
	}
	return &pb.GetRankListResp{
		Resp: &pb.CommonResp{Code: code.OK},
		Page: &pb.PageResp{Page: page, PageSize: pageSize, Total: total},
		List: list,
	}, code.OK
}

func (p *ActorRank) getMyRank(req *pb.GetMyRankReq) (*pb.GetMyRankResp, int32) {
	if req.PlayerId <= 0 {
		return &pb.GetMyRankResp{Resp: &pb.CommonResp{Code: code.PlayerIDError}}, code.PlayerIDError
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	for i, e := range p.items {
		if e.PlayerId == req.PlayerId {
			return &pb.GetMyRankResp{
				Resp:   &pb.CommonResp{Code: code.OK},
				RankNo: int32(i + 1),
				Score:  e.Score,
			}, code.OK
		}
	}
	return &pb.GetMyRankResp{Resp: &pb.CommonResp{Code: code.RankDataEmpty}}, code.RankDataEmpty
}

// ===== 内部辅助 =====

func (p *ActorRank) sortLocked() {
	sort.SliceStable(p.items, func(i, j int) bool {
		if p.items[i].Score != p.items[j].Score {
			return p.items[i].Score > p.items[j].Score
		}
		return p.items[i].PlayerId < p.items[j].PlayerId
	})
}

// flushToDB 把内存 RankEntry 转成 db.RankDoc 再落地
func (p *ActorRank) flushToDB() {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.items) == 0 {
		return
	}
	docs := make([]db.RankDoc, 0, len(p.items))
	for _, e := range p.items {
		docs = append(docs, db.RankDoc{
			PlayerId: e.PlayerId, Nick: e.Nick, Score: e.Score,
		})
	}
	if err := db.SaveRankAll(docs); err != nil {
		clog.Errorf("[ActorRank] flush fail: %v", err)
	}
}

// Size 当前榜单条目数
func (p *ActorRank) Size() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.items)
}
