// Package inventory
package inventory

import (
	"github.com/Necolas1024/math-mentor/internal/code"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	"github.com/Necolas1024/math-mentor/internal/errs"
	"github.com/Necolas1024/math-mentor/internal/pb"
	cproto "github.com/cherry-game/cherry/net/proto"
)

// RegisterHandlers 把所有背包相关路由注册到 pomelo actor
// 内部逐个调用 register，handler 通过闭包捕获 ctx
func (s *InventorySystem) RegisterHandlers(ctx ecs.IEntityActor, register func(string, interface{})) {
	register("getInventoryList", s.GetInventoryListHandler(ctx))
	register("useItem", s.UseItemHandler(ctx))
	register("useItemByCfg", s.UseItemByCfgHandler(ctx))
	register("discardItem", s.DiscardItemHandler(ctx))
	register("lockItem", s.LockItemHandler(ctx))
	register("splitItem", s.SplitItemHandler(ctx))
	register("getItemCountByCfg", s.GetItemCountByCfgHandler(ctx))
}

// getInventoryComp 从 Entity 中自取 InventoryComponent，避免每个 handler 重复样板
func getInventoryComp(ctx ecs.IEntityActor) (*InventoryComponent, bool) {
	e := ctx.Entity()
	if e == nil {
		return nil, false
	}
	return e.GetComponentT[*InventoryComponent]()
}

// ============ 内部工具 ============

// PushRouteInventoryChange 背包变更推送 route，客户端 pomelo 端需按此 route 订阅
// 取自 proto 通知消息 InventoryChangeNotify 去掉 Notify 后的小驼峰
const PushRouteInventoryChange = "inventoryChange"

// pushInventoryChange 统一推送背包变更通知给客户端
func pushInventoryChange(ctx ecs.IEntityActor, session *cproto.Session, change *InventoryChange, opType pb.InventoryOperateType) {
	if change == nil {
		return
	}
	notify := change.ToPBNotify(opType)
	if len(notify.UpdateItems) == 0 && len(notify.DelItemIDs) == 0 {
		return
	}
	ctx.Push(session, PushRouteInventoryChange, notify)
}

// notLogin 统一的未登录错误响应
func notLogin(ctx ecs.IEntityActor, session *cproto.Session) {
	ctx.ResponseCode(session, code.PlayerNotLogin)
}

// handleBizErr 统一把 BizError 透传给客户端：
//   - 如果 err 是 *BizError → 直接透传 be.Code（ErrorCode 配置表值）
//   - 否则（非业务错误，如 DB error） → 兜底 code.Error(1)
func handleBizErr(ctx ecs.IEntityActor, session *cproto.Session, err error) {
	be := errs.AsBiz(err)
	if be == nil {
		ctx.ResponseCode(session, code.Error)
		return
	}
	ctx.ResponseCode(session, int32(be.Code))
}

// ============ 协议 Handler 工厂 ============

// GetInventoryListHandler 获取背包列表
func (s *InventorySystem) GetInventoryListHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.GetInventoryListReq) {
	return func(session *cproto.Session, _ *pb.GetInventoryListReq) {
		comp, ok := getInventoryComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		ctx.Response(session, &pb.GetInventoryListResp{
			Resp:  &pb.CommonResp{Code: code.OK},
			Items: Sys.ToPBItems(comp),
		})
	}
}

// UseItemHandler 按实例ID使用道具
func (s *InventorySystem) UseItemHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.UseItemReq) {
	return func(session *cproto.Session, req *pb.UseItemReq) {
		comp, ok := getInventoryComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		// UseItem: 玩家使用 → 检查 locked + expired
		change, err := Sys.SubItem(comp, req.ItemID, req.UseNum, true, true)
		if err != nil {
			handleBizErr(ctx, session, err)
			return
		}
		pushInventoryChange(ctx, session, change, pb.InventoryOperateType_OPERATE_USE)
		ctx.Response(session, &pb.UseItemResp{
			Resp:            &pb.CommonResp{Code: code.OK},
			ConsumedItemIDs: change.DelItemIDs,
		})
	}
}

// UseItemByCfgHandler 按配置ID批量使用（跳过锁定道具，优先 expireTime 早的）
func (s *InventorySystem) UseItemByCfgHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.UseItemByCfgReq) {
	return func(session *cproto.Session, req *pb.UseItemByCfgReq) {
		comp, ok := getInventoryComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		// UseItemByCfg: skipLocked=true 已在 System 内部同时跳过 expired
		change, err := Sys.SubByCfgID(comp, req.ItemCfgID, req.UseNum, true)
		if err != nil {
			handleBizErr(ctx, session, err)
			return
		}
		pushInventoryChange(ctx, session, change, pb.InventoryOperateType_OPERATE_USE)
		ctx.Response(session, &pb.UseItemByCfgResp{
			Resp:            &pb.CommonResp{Code: code.OK},
			ConsumedItemIDs: change.DelItemIDs,
		})
	}
}

// DiscardItemHandler 丢弃道具
func (s *InventorySystem) DiscardItemHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.DiscardItemReq) {
	return func(session *cproto.Session, req *pb.DiscardItemReq) {
		comp, ok := getInventoryComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		// DiscardItem: 玩家丢弃 → 不检查 locked/expired（允许删任何物品）
		change, err := Sys.SubItem(comp, req.ItemID, req.Num, false, false)
		if err != nil {
			handleBizErr(ctx, session, err)
			return
		}
		pushInventoryChange(ctx, session, change, pb.InventoryOperateType_OPERATE_DISCARD)
		ctx.Response(session, &pb.DiscardItemResp{
			Resp:            &pb.CommonResp{Code: code.OK},
			ConsumedItemIDs: change.DelItemIDs,
		})
	}
}

// LockItemHandler 锁定/解锁道具
func (s *InventorySystem) LockItemHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.LockItemReq) {
	return func(session *cproto.Session, req *pb.LockItemReq) {
		comp, ok := getInventoryComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		change, err := Sys.LockItem(comp, req.ItemID, req.Locked)
		if err != nil {
			handleBizErr(ctx, session, err)
			return
		}
		pushInventoryChange(ctx, session, change, pb.InventoryOperateType_OPERATE_LOCK)
		ctx.Response(session, &pb.LockItemResp{Resp: &pb.CommonResp{Code: code.OK}})
	}
}

// SplitItemHandler 物品拆分
func (s *InventorySystem) SplitItemHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.SplitItemReq) {
	return func(session *cproto.Session, req *pb.SplitItemReq) {
		comp, ok := getInventoryComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		change, newItem, err := Sys.SplitItem(comp, req.SrcItemID, req.SplitNum)
		if err != nil {
			handleBizErr(ctx, session, err)
			return
		}
		pushInventoryChange(ctx, session, change, pb.InventoryOperateType_OPERATE_ADD)
		ctx.Response(session, &pb.SplitItemResp{
			Resp: &pb.CommonResp{Code: code.OK},
			NewItems: []*pb.InventoryItem{
				{
					ItemID:     newItem.ItemID,
					ItemCfgID:  newItem.ItemCfgID,
					Num:        newItem.Num,
					CreateTime: newItem.CreateTime,
					Locked:     newItem.Locked,
					ExpireTime: newItem.ExpireTime,
					ItemType:   newItem.ItemType,
					Extra:      newItem.Extra,
				},
			},
		})
	}
}

// GetItemCountByCfgHandler 查询配置物品总数量
func (s *InventorySystem) GetItemCountByCfgHandler(ctx ecs.IEntityActor) func(*cproto.Session, *pb.GetItemCountByCfgReq) {
	return func(session *cproto.Session, req *pb.GetItemCountByCfgReq) {
		comp, ok := getInventoryComp(ctx)
		if !ok {
			notLogin(ctx, session)
			return
		}
		total := Sys.GetNum(comp, req.ItemCfgID)
		ctx.Response(session, &pb.GetItemCountByCfgResp{
			Resp:     &pb.CommonResp{Code: code.OK},
			TotalNum: int32(total),
		})
	}
}
