package inventory

import (
	"sort"

	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	"github.com/Necolas1024/math-mentor/internal/errs"
	"github.com/Necolas1024/math-mentor/internal/pb"
	"github.com/Necolas1024/math-mentor/nodes/logic/db"
	ctime "github.com/cherry-game/cherry/extend/time"
	clog "github.com/cherry-game/cherry/logger"
)

// InventoryChange 单次操作的变更明细，用于组装 InventoryChangeNotify 推送给客户端
// updateItems：本次有变动的所有物品（含新增、数量变更、锁定变更）
// delItemIDs：本次删除的物品实例ID（Num 扣到 0 时记录）
// 约定：两个 slice 永远非 nil（空则为 []T{}），调用方无需 nil 判断
type InventoryChange struct {
	UpdateItems []*InventoryItem
	DelItemIDs  []int64
}

// ToPBNotify 将 InventoryChange 转为 proto 推送结构
func (c *InventoryChange) ToPBNotify(operateType pb.InventoryOperateType) *pb.InventoryChangeNotify {
	if c == nil {
		return &pb.InventoryChangeNotify{OperateType: operateType}
	}
	updates := make([]*pb.InventoryItem, 0, len(c.UpdateItems))
	for _, it := range c.UpdateItems {
		updates = append(updates, &pb.InventoryItem{
			ItemID:     it.ItemID,
			ItemCfgID:  it.ItemCfgID,
			Num:        int32(it.Num),
			CreateTime: it.CreateTime,
			Locked:     it.Locked,
			ExpireTime: it.ExpireTime,
			ItemType:   it.ItemType,
			Extra:      it.Extra,
		})
	}
	return &pb.InventoryChangeNotify{
		UpdateItems: updates,
		DelItemIDs:  c.DelItemIDs,
		OperateType: operateType,
	}
}

// InventorySystem 背包业务系统 - 无状态 Service
// 所有业务逻辑在此实现：道具添加、删除、消耗、堆叠、格子校验等
// 统一操作 InventoryComponent 数据，业务逻辑与数据存储分离
type InventorySystem struct{}

// Name 实现 player.IPlayerModule，用于日志标识模块名
func (s *InventorySystem) Name() string { return "inventory" }

// Sys 全局唯一实例
var Sys = &InventorySystem{}

// InitCapacity ====== 初始化 ======
// 容量已由 InventoryComponent.OnInit 自动从 GlobalConstCfg ID=1 读取
// 本方法仅作为手动覆盖入口（GM/运营热更时调整容量）
func (s *InventorySystem) InitCapacity(comp *InventoryComponent) {
	cfg, ok := config.GetGlobalConstCfg(config.GlobalConstInventoryCapacityLimit)
	if !ok {
		clog.Warnf("[InventorySystem] GlobalConstCfg ID=1 not found")
		return
	}
	comp.SetCapacity(cfg.DefaultValue)
}

// MountToEntity 创建背包组件挂载到 entity，并从 DB 加载数据
// AddComponent 失败（重复 cid）返回 ErrorCodeBagDuplicateComponent；DB 加载失败仅 warn 不阻断
// 加载统计日志（slots/total/capacity）在此输出，调用方无需感知背包内部结构
func (s *InventorySystem) MountToEntity(entity *ecs.Entity, playerID uint64) error {
	if entity == nil {
		return errs.New(config.ErrorCodeParamInvalid).SetDetail("inventory: entity is nil")
	}
	comp := NewInventoryComponent()
	if !entity.AddComponent(comp) {
		return errs.New(config.ErrorCodeBagDuplicateComponent).SetDetail("inventory: duplicate component id")
	}
	playerId := int64(playerID)
	if items, err := db.LoadInventoryItems(playerId); err != nil {
		clog.Warnf("[InventorySystem] playerId=%d load inventory from db fail: %v", playerId, err)
	} else {
		s.LoadFromPBItems(comp, items)
	}
	clog.Infof("[InventorySystem] playerId=%d inventory loaded, slots=%d, total=%d, capacity=%d",
		playerId, comp.SlotCount(), comp.TotalCount(), comp.Capacity())
	return nil
}

// FlushDirty 落地脏数据：从 entity 自取 InventoryComponent，未脏变直接返回 nil
func (s *InventorySystem) FlushDirty(entity *ecs.Entity, playerID uint64) error {
	comp, ok := entity.GetComponentT[*InventoryComponent]()
	if !ok || comp == nil || !comp.IsDirty() {
		return nil
	}
	playerId := int64(playerID)
	if err := db.SaveInventoryItems(playerId, s.ToPBItems(comp)); err != nil {
		return err
	}
	comp.ClearDirty()
	clog.Infof("[InventorySystem] playerId=%d inventory flushed", playerId)
	return nil
}

// ====== 数据加载 / 序列化 ======

// LoadFromPBItems 从 pb 数据加载（DB 反序列化入口）
func (s *InventorySystem) LoadFromPBItems(comp *InventoryComponent, items []*pb.InventoryItem) {
	comp.items = make(map[int64]*InventoryItem, len(items))
	comp.itemIndex = make(map[int32][]int64)
	for _, it := range items {
		item := &InventoryItem{
			ItemID:     it.ItemID,
			ItemCfgID:  it.ItemCfgID,
			Num:        it.Num,
			CreateTime: it.CreateTime,
			Locked:     it.Locked,
			ExpireTime: it.ExpireTime,
			ItemType:   it.ItemType,
			Extra:      it.Extra,
		}
		comp.items[it.ItemID] = item
		comp.itemIndex[it.ItemCfgID] = append(comp.itemIndex[it.ItemCfgID], it.ItemID)
		if it.ItemID > nextItemID {
			nextItemID = it.ItemID
		}
	}
	comp.ClearDirty()
}

// ToPBItems 将组件数据序列化为 pb 列表（DB 落库 & 推送客户端）
func (s *InventorySystem) ToPBItems(comp *InventoryComponent) []*pb.InventoryItem {
	list := make([]*pb.InventoryItem, 0, len(comp.items))
	for _, it := range comp.items {
		list = append(list, &pb.InventoryItem{
			ItemID:     it.ItemID,
			ItemCfgID:  it.ItemCfgID,
			Num:        it.Num, // Component int32 → pb int32
			CreateTime: it.CreateTime,
			Locked:     it.Locked,
			ExpireTime: it.ExpireTime,
			ItemType:   it.ItemType,
			Extra:      it.Extra,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ItemID < list[j].ItemID })
	return list
}

// ====== 业务逻辑：校验 ======

// ValidateItemID 校验 itemID 是否存在于物品配置表
func (s *InventorySystem) ValidateItemID(itemCfgID int32) bool {
	if itemCfgID <= 0 {
		return false
	}
	_, ok := config.GetItemCfg(itemCfgID)
	return ok
}

// checkCapacityFor 检查是否还能新增 needSlots 个格子
func (s *InventorySystem) checkCapacityFor(comp *InventoryComponent, needSlots int32) bool {
	if comp.Capacity() <= 0 {
		return true // 无限制
	}
	return int32(comp.SlotCount())+needSlots <= comp.Capacity()
}

// removeItemIndex 内部辅助：从 itemIndex 中删除指定 itemID
func removeItemIndex(comp *InventoryComponent, itemCfgID int32, itemID int64) {
	ids, ok := comp.itemIndex[itemCfgID]
	if !ok {
		return
	}
	for i, id := range ids {
		if id == itemID {
			comp.itemIndex[itemCfgID] = append(ids[:i], ids[i+1:]...)
			if len(comp.itemIndex[itemCfgID]) == 0 {
				delete(comp.itemIndex, itemCfgID)
			}
			return
		}
	}
}

// ====== 业务逻辑：道具操作 ======

// AddItem 添加道具（多堆堆叠模型）
// 返回 (变更明细, error)；error != nil 时 change 为 nil
func (s *InventorySystem) AddItem(comp *InventoryComponent, itemCfgID int32, num int32) (*InventoryChange, error) {
	if itemCfgID <= 0 || num <= 0 {
		return nil, errs.New(config.ErrorCodeParamInvalid).SetDetailf("inventory: invalid param itemCfgID=%d num=%d", itemCfgID, num)
	}
	if !s.ValidateItemID(itemCfgID) {
		return nil, errs.New(config.ErrorCodeParamInvalid).SetDetailf("inventory: invalid itemCfgID=%d (not in config table)", itemCfgID)
	}

	cfg, _ := config.GetItemCfg(itemCfgID)
	stackMax := cfg.StackMax
	remaining := num
	change := &InventoryChange{UpdateItems: []*InventoryItem{}, DelItemIDs: []int64{}}

	// 第一步：填满已有堆
	if ids, hasIdx := comp.itemIndex[itemCfgID]; hasIdx {
		for _, id := range ids {
			if remaining <= 0 {
				break
			}
			existing := comp.items[id]
			if existing == nil {
				continue
			}
			if stackMax > 0 && existing.Num >= stackMax {
				continue
			}
			canAdd := remaining
			if stackMax > 0 {
				canAdd = stackMax - existing.Num
			}
			if canAdd > remaining {
				canAdd = remaining
			}
			existing.Num += canAdd
			remaining -= canAdd
			change.UpdateItems = append(change.UpdateItems, existing)
		}
	}

	// 第二步：剩余数量开新堆
	if remaining > 0 {
		needNewSlots := int32(1)
		if stackMax > 0 && remaining > stackMax {
			needNewSlots = int32((remaining + stackMax - 1) / stackMax)
		}
		if !s.checkCapacityFor(comp, needNewSlots) {
			return nil, errs.New(config.ErrorCodeBagSlotFull).SetDetailf("inventory: slot full, need %d slots", needNewSlots)
		}

		now := ctime.Now().ToMillisecond()
		for remaining > 0 {
			perHeap := remaining
			if stackMax > 0 && perHeap > stackMax {
				perHeap = stackMax
			}
			newItemID := GenItemID()
			newItem := &InventoryItem{
				ItemID:     newItemID,
				ItemCfgID:  itemCfgID,
				Num:        perHeap,
				CreateTime: now,
			}
			comp.items[newItemID] = newItem
			comp.itemIndex[itemCfgID] = append(comp.itemIndex[itemCfgID], newItemID)
			change.UpdateItems = append(change.UpdateItems, newItem)
			remaining -= perHeap
		}
	}

	comp.MarkDirty()
	return change, nil
}

// isExpired 判断道具堆是否已过期（expireTime > 0 且 < 当前毫秒时间戳）
func isExpired(e *InventoryItem) bool {
	if e.ExpireTime <= 0 {
		return false
	}
	return e.ExpireTime < ctime.Now().ToMillisecond()
}

// SubItem 扣除道具：按 ItemID（实例ID）精确扣除指定堆
// checkLocked/checkExpired 控制是否跳过锁定/过期检查：
//
//	UseItem 玩家使用 → (true, true)  两项都检查
//	DiscardItem 玩家丢弃 → (false, true) 只检查锁定（允许删过期物品）
//	系统消耗 → (false, false) 都不检查
func (s *InventorySystem) SubItem(comp *InventoryComponent, itemID int64, num int32, checkLocked, checkExpired bool) (*InventoryChange, error) {
	if itemID <= 0 || num <= 0 {
		return nil, errs.New(config.ErrorCodeParamInvalid).SetDetailf("inventory: invalid param itemID=%d num=%d", itemID, num)
	}

	e, found := comp.items[itemID]
	if !found {
		return nil, errs.New(config.ErrorCodeBagItemNotExist).SetDetailf("inventory: item not exist, itemID=%d", itemID)
	}
	if checkLocked && e.Locked {
		// 锁定堆对玩家等同于不存在（避免暴露锁定状态的堆）
		return nil, errs.New(config.ErrorCodeBagItemNotExist).SetDetailf("inventory: item locked, itemID=%d", itemID)
	}
	if checkExpired && isExpired(e) {
		return nil, errs.New(config.ErrorCodeBagItemExpired).SetDetailf("inventory: item expired, itemID=%d", itemID)
	}
	change := &InventoryChange{UpdateItems: []*InventoryItem{}, DelItemIDs: []int64{}}
	e.Num -= num
	if e.Num <= 0 {
		delete(comp.items, itemID)
		removeItemIndex(comp, e.ItemCfgID, itemID)
		change.DelItemIDs = append(change.DelItemIDs, itemID)
	} else {
		change.UpdateItems = append(change.UpdateItems, e)
	}

	comp.MarkDirty()
	return change, nil
}

// SubByCfgID 按配置ID批量扣除
// skipLocked=true 时跳过 locked 堆（玩家主动消耗场景），按 expireTime 升序优先消耗即将过期的堆；
// skipLocked=false 时忽略锁定（系统消耗场景：兑换、合成、GM 等）。
// 预校验基于实际可扣的堆总量
func (s *InventorySystem) SubByCfgID(comp *InventoryComponent, itemCfgID int32, num int32, skipLocked bool) (*InventoryChange, error) {
	if itemCfgID <= 0 || num <= 0 {
		return nil, errs.New(config.ErrorCodeParamInvalid).SetDetailf("inventory: invalid param itemCfgID=%d num=%d", itemCfgID, num)
	}

	// 过滤出可扣堆，并累计总量做预校验
	availIDs, availTotal := s.getAvailableHeaps(comp, itemCfgID, skipLocked)
	if availTotal <= 0 {
		return nil, errs.New(config.ErrorCodeBagItemNotExist).SetDetailf("inventory: no available heaps for itemCfgID=%d", itemCfgID)
	}
	if availTotal < num {
		return nil, errs.New(config.ErrorCodeBagItemNotEnough).SetDetailf("inventory: not enough, itemCfgID=%d avail=%d need=%d", itemCfgID, availTotal, num)
	}

	// 玩家场景：按 expireTime 升序排（0=永不过期排最后），优先消耗即将过期的
	// 系统场景：原顺序从尾部扣（跳过的堆天然在 availIDs 里已被过滤）
	if skipLocked {
		sort.Slice(availIDs, func(i, j int) bool {
			a := comp.items[availIDs[i]]
			b := comp.items[availIDs[j]]
			// expireTime=0 视为永不过期，排最后
			ea, eb := a.ExpireTime, b.ExpireTime
			if ea == 0 {
				ea = 1<<62 - 1
			}
			if eb == 0 {
				eb = 1<<62 - 1
			}
			return ea < eb
		})
	}

	change := &InventoryChange{UpdateItems: []*InventoryItem{}, DelItemIDs: []int64{}}
	remaining := num
	// 头部依次扣（已按过期时间排好序，或系统场景保持尾部优先：这里也改成从头部开始扣因为 availIDs 顺序可控）
	for _, itemID := range availIDs {
		if remaining <= 0 {
			break
		}
		e := comp.items[itemID]
		if e == nil {
			continue
		}
		canSub := e.Num
		if canSub > remaining {
			canSub = remaining
		}
		e.Num -= canSub
		remaining -= canSub
		if e.Num <= 0 {
			delete(comp.items, itemID)
			removeItemIndex(comp, itemCfgID, itemID)
			change.DelItemIDs = append(change.DelItemIDs, itemID)
		} else {
			change.UpdateItems = append(change.UpdateItems, e)
		}
	}

	comp.MarkDirty()
	return change, nil
}

// getAvailableHeaps 内部辅助：返回指定 cfgID 下可扣的堆 ID 列表及其总量
// skipLocked=true 时过滤 locked 和 expired 堆（玩家场景）；skipLocked=false 时不过滤（系统场景）
// 空列表返回 nil
func (s *InventorySystem) getAvailableHeaps(comp *InventoryComponent, itemCfgID int32, skipLocked bool) ([]int64, int32) {
	ids, ok := comp.itemIndex[itemCfgID]
	if !ok {
		return nil, 0
	}
	var avail []int64
	var total int32
	for _, id := range ids {
		e, exists := comp.items[id]
		if !exists {
			continue
		}
		if skipLocked && (e.Locked || isExpired(e)) {
			continue
		}
		avail = append(avail, id)
		total += e.Num
	}
	return avail, total
}

// BatchAdd 批量添加道具（预校验模式，保证全有或全无）
// 预校验：逐个算完每个 cfgID 需要多少新格子（考虑填满已有堆后剩余量），
// 一次性 checkCapacityFor；全通过才执行。语义与 BatchSubByCfgID 对齐。
func (s *InventorySystem) BatchAdd(comp *InventoryComponent, items map[int32]int32) (*InventoryChange, error) {
	// 预校验：参数合法性 + 总格子需求
	var totalNewSlots int32
	for cfgID, n := range items {
		if cfgID <= 0 || n <= 0 {
			return nil, errs.New(config.ErrorCodeParamInvalid).SetDetailf("inventory: invalid param cfgID=%d n=%d", cfgID, n)
		}
		if !s.ValidateItemID(cfgID) {
			return nil, errs.New(config.ErrorCodeParamInvalid).SetDetailf("inventory: invalid itemCfgID=%d (not in config table)", cfgID)
		}
		cfg, _ := config.GetItemCfg(cfgID)
		stackMax := cfg.StackMax
		remaining := n
		if ids, hasIdx := comp.itemIndex[cfgID]; hasIdx {
			for _, id := range ids {
				if remaining <= 0 {
					break
				}
				existing := comp.items[id]
				if existing == nil {
					continue
				}
				if stackMax > 0 && existing.Num >= stackMax {
					continue
				}
				canFill := remaining
				if stackMax > 0 {
					canFill = stackMax - existing.Num
				}
				if canFill > remaining {
					canFill = remaining
				}
				remaining -= canFill
			}
		}
		if remaining > 0 {
			if stackMax <= 0 {
				totalNewSlots += 1
			} else {
				totalNewSlots += (remaining + stackMax - 1) / stackMax
			}
		}
	}
	if !s.checkCapacityFor(comp, totalNewSlots) {
		return nil, errs.New(config.ErrorCodeBagSlotFull).SetDetailf("inventory: slot full, need %d new slots", totalNewSlots)
	}

	// 全部通过，逐个执行并合并 change
	change := &InventoryChange{UpdateItems: []*InventoryItem{}, DelItemIDs: []int64{}}
	for cfgID, n := range items {
		c, err := s.AddItem(comp, cfgID, n)
		if err != nil {
			return nil, err
		}
		change.UpdateItems = append(change.UpdateItems, c.UpdateItems...)
	}
	return change, nil
}

// SplitItem 物品拆分
// 将 srcItemID 对应堆拆走 splitNum 数量，生成新 ItemID
// 约束：0 < splitNum < 源堆当前数量
// newItem 折叠进 change.UpdateItems；error != nil 时 change 为 nil
func (s *InventorySystem) SplitItem(comp *InventoryComponent, srcItemID int64, splitNum int32) (*InventoryChange, *InventoryItem, error) {
	if srcItemID <= 0 || splitNum <= 0 {
		return nil, nil, errs.New(config.ErrorCodeParamInvalid).SetDetailf("inventory: invalid param srcItemID=%d splitNum=%d", srcItemID, splitNum)
	}
	src, found := comp.items[srcItemID]
	if !found {
		return nil, nil, errs.New(config.ErrorCodeBagItemNotExist).SetDetailf("inventory: item not exist, srcItemID=%d", srcItemID)
	}
	if splitNum >= int32(src.Num) {
		return nil, nil, errs.New(config.ErrorCodeParamInvalid).SetDetailf("inventory: splitNum(%d) >= src.Num(%d)", splitNum, src.Num)
	}
	// 检查容量（新开一堆）
	if !s.checkCapacityFor(comp, 1) {
		return nil, nil, errs.New(config.ErrorCodeBagSlotFull).SetDetail("inventory: slot full for split")
	}

	src.Num -= splitNum
	newItemID := GenItemID()
	newItem := &InventoryItem{
		ItemID:     newItemID,
		ItemCfgID:  src.ItemCfgID,
		Num:        splitNum,
		CreateTime: ctime.Now().ToMillisecond(),
		Locked:     src.Locked,
		ExpireTime: src.ExpireTime,
		ItemType:   src.ItemType,
		Extra:      src.Extra,
	}
	comp.items[newItemID] = newItem
	comp.itemIndex[src.ItemCfgID] = append(comp.itemIndex[src.ItemCfgID], newItemID)

	comp.MarkDirty()
	change := &InventoryChange{
		UpdateItems: []*InventoryItem{src, newItem},
		DelItemIDs:  []int64{},
	}
	return change, newItem, nil
}

// LockItem 锁定/解锁物品实例
func (s *InventorySystem) LockItem(comp *InventoryComponent, itemID int64, locked bool) (*InventoryChange, error) {
	e, found := comp.items[itemID]
	if !found {
		return nil, errs.New(config.ErrorCodeBagItemNotExist).SetDetailf("inventory: item not exist, itemID=%d", itemID)
	}
	e.Locked = locked
	comp.MarkDirty()
	return &InventoryChange{
		UpdateItems: []*InventoryItem{e},
		DelItemIDs:  []int64{},
	}, nil
}

// BatchSubByCfgID 批量按配置ID扣除（多堆自动扣）
// 预校验基于全部堆（含锁定），与系统消耗语义一致
func (s *InventorySystem) BatchSubByCfgID(comp *InventoryComponent, items map[int32]int32) (*InventoryChange, error) {
	// 预校验：所有 ItemCfgID 都存在且可扣总量够
	for cfgID, n := range items {
		if n <= 0 {
			continue
		}
		_, total := s.getAvailableHeaps(comp, cfgID, false) // 系统消耗不 skip locked
		if total <= 0 {
			return nil, errs.New(config.ErrorCodeBagItemNotExist).SetDetailf("inventory: no heaps for itemCfgID=%d", cfgID)
		}
		if total < n {
			return nil, errs.New(config.ErrorCodeBagItemNotEnough).SetDetailf("inventory: not enough for itemCfgID=%d total=%d need=%d", cfgID, total, n)
		}
	}
	// 逐个执行扣除并合并 change
	change := &InventoryChange{UpdateItems: []*InventoryItem{}, DelItemIDs: []int64{}}
	for cfgID, n := range items {
		if n <= 0 {
			continue
		}
		c, err := s.SubByCfgID(comp, cfgID, n, false) // skipLocked=false
		if err != nil {
			return nil, err
		}
		change.UpdateItems = append(change.UpdateItems, c.UpdateItems...)
		change.DelItemIDs = append(change.DelItemIDs, c.DelItemIDs...)
	}
	return change, nil
}

// GetNum 查询指定 ItemCfgID 的总持有量（多堆求和）
func (s *InventorySystem) GetNum(comp *InventoryComponent, itemCfgID int32) int32 {
	ids, ok := comp.itemIndex[itemCfgID]
	if !ok {
		return 0
	}
	var total int32
	for _, id := range ids {
		if e, exists := comp.items[id]; exists {
			total += e.Num
		}
	}
	return total
}

// HasItem 判断是否持有指定 ItemCfgID 的物品（总数量 > 0）
func (s *InventorySystem) HasItem(comp *InventoryComponent, itemCfgID int32) bool {
	return s.GetNum(comp, itemCfgID) > 0
}
