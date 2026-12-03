package inventory

import (
	"fmt"
	"os"
	"testing"

	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	"github.com/Necolas1024/math-mentor/internal/errs"
)

// TestMain 尝试加载配置（AddItem 测试需要），失败不影响纯数据测试
func TestMain(m *testing.M) {
	// 尝试多个可能的 bin 路径，找第一个存在的
	candidates := []string{
		"../../../../config/bin", // go test ./nodes/game/module/inventory
		"../../../config/bin",    // 从 inventory 目录直接跑 go test
		"../../config/bin",       // 备选

	}
	var loaded bool
	for _, p := range candidates {
		if err := config.LoadAllBin(p); err == nil {
			fmt.Printf("[TestMain] config loaded from: %s\n", p)
			loaded = true
			break
		}
	}
	if !loaded {
		fmt.Println("[TestMain] WARNING: all bin paths failed, AddItem tests will be invalid")
	}
	os.Exit(m.Run())
}

// newTestComp 创建空的 InventoryComponent，跳过 OnInit 以免触发 config 依赖
func newTestComp() *InventoryComponent {
	return &InventoryComponent{
		BaseComponent: ecs.NewBaseComponent[*InventoryComponent](),
		items:         make(map[int64]*InventoryItem),
		itemIndex:     make(map[int32][]int64),
	}
}

// addHeap 直接往 comp 塞一个堆，绕过 AddItem 的 config 校验
// 返回新建 item 的实例 ID（必须用这个值当 srcItemID！）
func addHeap(comp *InventoryComponent, cfgID int32, num int32, locked bool, expireTime int64) int64 {
	id := GenItemID()
	item := &InventoryItem{
		ItemID:     id,
		ItemCfgID:  cfgID,
		Num:        num,
		Locked:     locked,
		ExpireTime: expireTime,
	}
	comp.items[id] = item
	comp.itemIndex[cfgID] = append(comp.itemIndex[cfgID], id)
	return id
}

// ========== SubByCfgID ==========

func TestSubByCfgID_SkipLocked(t *testing.T) {
	// 场景：3 堆 cfgID=1001，其中 1 堆 locked；skipLocked=true 只扣 unlocked
	comp := newTestComp()
	addHeap(comp, 1001, 5, true, 0)              // 堆A: 5 locked  → 不参与扣减
	addHeap(comp, 1001, 3, false, 1799000000000) // 堆B: 3 unlocked（2027年初，将来）
	addHeap(comp, 1001, 4, false, 1815000000000) // 堆C: 4 unlocked（2027年中）
	// 可用堆总量 = 3 + 4 = 7；请求扣 5

	change, err := Sys.SubByCfgID(comp, 1001, 5, true)
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if change == nil || change.UpdateItems == nil || change.DelItemIDs == nil {
		t.Fatal("change must be non-nil with non-nil slices")
	}

	// 验证：locked 堆原封不动（5 个），unlocked 堆总共 7 扣掉 5 → 剩 2
	// 剩余 = 5 + 2 = 7
	total := Sys.GetNum(comp, 1001)
	if total != 7 {
		t.Fatalf("expected remaining=7 (locked 5 + unlocked 2), got %d", total)
	}
}

func TestSubByCfgID_ExpireTimePriority(t *testing.T) {
	// 3 堆不同过期时间，验证先扣最早过期的；expireTime=0 永不过期排最后
	comp := newTestComp()
	// expireTime 用毫秒时间戳：今天 2026-09 ≈ 1785亿，要设更大
	idEarly := addHeap(comp, 2001, 3, false, 1799000000000) // 2027年初（最早过期，排最前）
	idLate := addHeap(comp, 2001, 5, false, 1815000000000)  // 2027年中（晚过期）
	idNever := addHeap(comp, 2001, 4, false, 0)             // 永不过期（排最后）

	// ====== 第一轮：扣 3 个 → 应该把 early 那堆扣完 ======
	change, err := Sys.SubByCfgID(comp, 2001, 3, true)
	if err != nil {
		t.Fatalf("first deduct failed: %v", err)
	}
	if !contains(change.DelItemIDs, idEarly) {
		t.Fatalf("round1: expected earliest-expire heap id=%d deleted, DelItemIDs=%v", idEarly, change.DelItemIDs)
	}
	// early 扣完了，剩 late(5) + never(4)

	// ====== 第二轮：扣 5 个 → 应该把 late 那堆扣完 ======
	change, err = Sys.SubByCfgID(comp, 2001, 5, true)
	if err != nil {
		t.Fatalf("second deduct failed: %v", err)
	}
	if !contains(change.DelItemIDs, idLate) {
		t.Fatalf("round2: expected later-expire heap id=%d deleted, DelItemIDs=%v", idLate, change.DelItemIDs)
	}

	// ====== 第三轮：扣 4 个 → 只剩 never ======
	change, err = Sys.SubByCfgID(comp, 2001, 4, true)
	if err != nil {
		t.Fatalf("third deduct failed: %v", err)
	}
	if !contains(change.DelItemIDs, idNever) {
		t.Fatalf("round3: expected never-expire heap id=%d deleted last, DelItemIDs=%v", idNever, change.DelItemIDs)
	}

	// 最后应该空了
	if Sys.GetNum(comp, 2001) != 0 {
		t.Fatalf("bag should be empty, got %d", Sys.GetNum(comp, 2001))
	}
}

func TestSubByCfgID_PrecheckOnlyAvailable(t *testing.T) {
	// 总共有 10 个 cfgID=3001，但 8 个 locked → skipLocked=true 时预校验只有 2
	comp := newTestComp()
	addHeap(comp, 3001, 5, true, 0)
	addHeap(comp, 3001, 1, false, 0)
	addHeap(comp, 3001, 3, true, 0)
	addHeap(comp, 3001, 1, false, 0)

	_, err := Sys.SubByCfgID(comp, 3001, 5, true)
	if err == nil {
		t.Fatal("expected error (only 2 available)")
	}
	if !errs.IsCode(err, config.ErrorCodeBagItemNotEnough) {
		t.Fatalf("expected ErrItemNotEnough, got %v", err)
	}
	// 背包没被部分修改
	if Sys.GetNum(comp, 3001) != 10 {
		t.Fatalf("bag mutated after failed deduct, remaining=%d", Sys.GetNum(comp, 3001))
	}
}

func TestSubByCfgID_SkipLockedFalseSkipsNothing(t *testing.T) {
	comp := newTestComp()
	addHeap(comp, 4001, 5, true, 0)
	addHeap(comp, 4001, 3, false, 0)

	_, err := Sys.SubByCfgID(comp, 4001, 6, false)
	if err != nil {
		t.Fatalf("skipLocked=false should consume locked too: %v", err)
	}
	if Sys.GetNum(comp, 4001) != 2 {
		t.Fatalf("expected 2 remaining (8-6), got %d", Sys.GetNum(comp, 4001))
	}
}

func TestSubByCfgID_NotFound(t *testing.T) {
	comp := newTestComp()

	// 空背包
	_, err := Sys.SubByCfgID(comp, 9999, 1, true)
	if !errs.IsCode(err, config.ErrorCodeBagItemNotExist) {
		t.Fatalf("empty bag should return ErrItemNotExist, got %v", err)
	}

	// 只有 locked 堆 → skipLocked=true 时对玩家等同于"没可用的"
	addHeap(comp, 9998, 5, true, 0)
	_, err = Sys.SubByCfgID(comp, 9998, 1, true)
	if !errs.IsCode(err, config.ErrorCodeBagItemNotExist) {
		t.Fatalf("only-locked-heap should be ErrItemNotExist for skipLocked=true, got %v", err)
	}
}

// ========== BatchSubByCfgID ==========

func TestBatchSubByCfgID_SkipLockedFalse(t *testing.T) {
	comp := newTestComp()
	addHeap(comp, 5001, 4, true, 0)
	addHeap(comp, 5001, 2, false, 0)
	addHeap(comp, 5002, 3, false, 0)

	_, err := Sys.BatchSubByCfgID(comp, map[int32]int32{
		5001: 5, // locked+unlocked 共 6 ≥ 5
		5002: 3,
	})
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if Sys.GetNum(comp, 5001) != 1 {
		t.Fatalf("cfgID=5001 remaining=1, got %d", Sys.GetNum(comp, 5001))
	}
	if Sys.GetNum(comp, 5002) != 0 {
		t.Fatalf("cfgID=5002 remaining=0, got %d", Sys.GetNum(comp, 5002))
	}
}

// ========== SplitItem ==========

func TestSplitItem_InheritLockedAndExpire(t *testing.T) {
	comp := newTestComp()
	srcID := addHeap(comp, 6001, 10, true, 1800000000000) // 2027年初，将来时间戳

	_, newItem, err := Sys.SplitItem(comp, srcID, 4)
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if newItem == nil {
		t.Fatal("newItem should not be nil")
	}
	if newItem.Num != 4 {
		t.Fatalf("newItem.Num=4, got %d", newItem.Num)
	}
	if !newItem.Locked {
		t.Fatal("newItem should inherit locked=true")
	}
	if newItem.ExpireTime != 1800000000000 {
		t.Fatalf("newItem.ExpireTime=1790000000000, got %d", newItem.ExpireTime)
	}
	if src := comp.Get(srcID); src.Num != 6 {
		t.Fatalf("src heap should have 6 after split, got %d", src.Num)
	}
}

func TestSplitItem_InvalidCases(t *testing.T) {
	comp := newTestComp()
	srcID := addHeap(comp, 7001, 5, false, 0)

	// splitNum == 源数量 → ErrInvalidParam
	_, _, err := Sys.SplitItem(comp, srcID, 5)
	if !errs.IsCode(err, config.ErrorCodeParamInvalid) {
		t.Fatalf("splitNum == src.Num should be ErrInvalidParam, got %v", err)
	}

	// splitNum > 源数量 → ErrInvalidParam
	_, _, err = Sys.SplitItem(comp, srcID, 6)
	if !errs.IsCode(err, config.ErrorCodeParamInvalid) {
		t.Fatalf("splitNum > src.Num should be ErrInvalidParam, got %v", err)
	}

	// 不存在的 itemID → ErrItemNotExist
	_, _, err = Sys.SplitItem(comp, 9999, 1)
	if !errs.IsCode(err, config.ErrorCodeBagItemNotExist) {
		t.Fatalf("not exist itemID should be ErrItemNotExist, got %v", err)
	}
}

// （文件头部和已通过的测试保持不变，在 TestSplitItem_InvalidCases 之后追加）

// ========== AddItem ==========

func TestAddItem_StackMaxAndNewHeap(t *testing.T) {
	// 1001 生命药水 StackMax=99 → 不触发拆堆，全部堆进 1 堆
	comp := newTestComp()
	change, err := Sys.AddItem(comp, 1001, 50)
	if err != nil {
		t.Fatalf("AddItem 50 into 1001 should succeed: %v", err)
	}
	if comp.SlotCount() != 1 {
		t.Fatalf("StackMax=99, 50 items should use 1 heap, got %d slots", comp.SlotCount())
	}
	if change == nil || len(change.UpdateItems) == 0 {
		t.Fatal("expected change.UpdateItems populated")
	}

	// 再补 60 个 → 50+60=110，但 StackMax=99 → 满 1 堆(99)，剩余 11 开新堆
	_, err = Sys.AddItem(comp, 1001, 60)
	if err != nil {
		t.Fatalf("AddItem another 60 should succeed: %v", err)
	}
	if comp.SlotCount() != 2 {
		t.Fatalf("StackMax=99, 110 items should use 2 heaps, got %d slots", comp.SlotCount())
	}
	heaps := comp.GetByCfgID(1001)
	if len(heaps) != 2 {
		t.Fatalf("expected 2 heaps for 1001, got %d", len(heaps))
	}
	// 第一堆应被填满到 99
	var total int32
	for _, h := range heaps {
		total += h.Num
	}
	if total != 110 {
		t.Fatalf("expected total=110, got %d", total)
	}
}

func TestAddItem_StackMax10NoCap(t *testing.T) {
	// 1008 龙鳞 StackMax=10, Weight=5
	// 加 25 个 → 应该 3 堆 (10+10+5)
	comp := newTestComp()
	_, err := Sys.AddItem(comp, 1008, 25)
	if err != nil {
		t.Fatalf("AddItem 25 of 1008 should succeed: %v", err)
	}
	if comp.SlotCount() != 3 {
		t.Fatalf("StackMax=10, 25 items should use 3 heaps, got %d slots", comp.SlotCount())
	}
}

func TestAddItem_InvalidCfgID(t *testing.T) {
	comp := newTestComp()
	// 9999 不在 Item 配置表里
	change, err := Sys.AddItem(comp, 9999, 10)
	if !errs.IsCode(err, config.ErrorCodeParamInvalid) {
		t.Fatalf("AddItem with invalid cfgID should be ErrInvalidParam, got %v", err)
	}
	if change != nil {
		t.Fatal("change should be nil on failure")
	}
}

func TestAddItem_Batch(t *testing.T) {
	comp := newTestComp()
	change, err := Sys.BatchAdd(comp, map[int32]int32{
		1001: 30,
		1003: 20,
		1006: 50,
	})
	if err != nil {
		t.Fatalf("BatchAdd should succeed: %v", err)
	}
	if comp.SlotCount() != 3 {
		t.Fatalf("3 distinct cfgIDs should create 3 heaps, got %d", comp.SlotCount())
	}
	if Sys.GetNum(comp, 1001) != 30 {
		t.Fatalf("1001 should have 30, got %d", Sys.GetNum(comp, 1001))
	}
	if Sys.GetNum(comp, 1003) != 20 {
		t.Fatalf("1003 should have 20, got %d", Sys.GetNum(comp, 1003))
	}
	if Sys.GetNum(comp, 1006) != 50 {
		t.Fatalf("1006 should have 50, got %d", Sys.GetNum(comp, 1006))
	}
	if change.UpdateItems == nil {
		t.Fatal("change.UpdateItems must never be nil")
	}
	if len(change.UpdateItems) != 3 {
		t.Fatalf("BatchAdd 3 items should produce 3 UpdateItems, got %d", len(change.UpdateItems))
	}
}

func TestAddItem_StackMaxFillExistingHeap(t *testing.T) {
	// 预塞一个 1008 龙鳞堆，5 个（StackMax=10）
	comp := newTestComp()
	addHeap(comp, 1008, 5, false, 0)

	// 再加 8 个 → 先填满现有堆（5→10，+5），剩余 3 开新堆
	_, err := Sys.AddItem(comp, 1008, 8)
	if err != nil {
		t.Fatalf("AddItem 8 should succeed: %v", err)
	}
	if comp.SlotCount() != 2 {
		t.Fatalf("expected 2 heaps (existing filled to 10 + new 3), got %d", comp.SlotCount())
	}
	// 现有堆应该被填满
	heaps := comp.GetByCfgID(1008)
	var maxNum int32
	for _, h := range heaps {
		if h.Num > maxNum {
			maxNum = h.Num
		}
	}
	if maxNum != 10 {
		t.Fatalf("existing heap should be filled to StackMax=10, got max=%d", maxNum)
	}
	total := Sys.GetNum(comp, 1008)
	if total != 13 {
		t.Fatalf("expected total=13 (5+8), got %d", total)
	}
}

func TestAddItem_CapacityLimit(t *testing.T) {
	// StackMax=10 → 加 25 个需要 3 堆；capacity 设成 2 应该 slotFull
	comp := newTestComp()
	comp.SetCapacity(2)

	_, err := Sys.AddItem(comp, 1008, 25)
	if !errs.IsCode(err, config.ErrorCodeBagSlotFull) {
		t.Fatalf("should be ErrSlotFull with capacity=2, got %v", err)
	}
	// 一个都没加进去
	if comp.SlotCount() != 0 {
		t.Fatalf("should have 0 slots after failed AddItem, got %d", comp.SlotCount())
	}

	// 调到 3 → 应该能成功
	comp.SetCapacity(3)
	_, err = Sys.AddItem(comp, 1008, 25)
	if err != nil {
		t.Fatalf("with capacity=3, AddItem 25 should succeed: %v", err)
	}
	if comp.SlotCount() != 3 {
		t.Fatalf("capacity=3 should allow 3 heaps, got %d", comp.SlotCount())
	}
}

// ========== SubItem (单堆精确扣) ==========

func TestSubItem(t *testing.T) {
	comp := newTestComp()
	itemID := addHeap(comp, 8001, 3, false, 0)

	// 扣 2 个 → 更新（玩家场景 checkLocked=true, checkExpired=true）
	change, err := Sys.SubItem(comp, itemID, 2, true, true)
	if err != nil {
		t.Fatalf("unexpected fail: %v", err)
	}
	if len(change.UpdateItems) == 0 {
		t.Fatal("expected UpdateItems non-empty")
	}
	if len(change.DelItemIDs) != 0 {
		t.Fatalf("expected DelItemIDs empty (heap still has 1), got %v", change.DelItemIDs)
	}

	// 再扣 1 个 → 堆清空，删除
	change, err = Sys.SubItem(comp, itemID, 1, true, true)
	if err != nil {
		t.Fatalf("second deduct should be ok: %v", err)
	}
	if len(change.DelItemIDs) != 1 {
		t.Fatalf("expected 1 DelItemID, got %v", change.DelItemIDs)
	}
	if _, exists := comp.items[itemID]; exists {
		t.Fatal("item should be deleted from map")
	}

	// 再扣 → ErrItemNotExist（堆已删除）
	_, err = Sys.SubItem(comp, itemID, 1, true, true)
	if !errs.IsCode(err, config.ErrorCodeBagItemNotExist) {
		t.Fatalf("should be ErrItemNotExist, got %v", err)
	}
}

// ========== 过期道具测试 ==========

func TestSubItem_ExpiredCheck(t *testing.T) {
	comp := newTestComp()
	// expireTime=1 是极早的过去时间戳 → 必然过期
	expiredID := addHeap(comp, 9001, 5, false, 1)

	// checkExpired=true（玩家 UseItem）→ 过期堆不能用
	_, err := Sys.SubItem(comp, expiredID, 1, true, true)
	if !errs.IsCode(err, config.ErrorCodeBagItemExpired) {
		t.Fatalf("checkExpired=true should reject expired heap, got %v", err)
	}

	// checkExpired=false（DiscardItem 丢弃过期物品）→ 允许删除
	change, err := Sys.SubItem(comp, expiredID, 5, false, false)
	if err != nil {
		t.Fatalf("checkExpired=false should allow deleting expired heap: %v", err)
	}
	if len(change.DelItemIDs) != 1 {
		t.Fatalf("expired heap fully consumed should be in DelItemIDs, got %v", change.DelItemIDs)
	}
}

func TestSubItem_LockedCheck(t *testing.T) {
	comp := newTestComp()
	lockedID := addHeap(comp, 9002, 5, true, 0) // locked=true

	// checkLocked=true（玩家 UseItem）→ 锁定堆不能用
	_, err := Sys.SubItem(comp, lockedID, 1, true, false)
	if !errs.IsCode(err, config.ErrorCodeBagItemNotExist) {
		t.Fatalf("checkLocked=true should reject locked heap as ErrItemNotExist, got %v", err)
	}

	// checkLocked=false（系统消耗）→ 可以
	_, err = Sys.SubItem(comp, lockedID, 5, false, false)
	if err != nil {
		t.Fatalf("checkLocked=false should allow consuming locked heap: %v", err)
	}
}

func TestSubByCfgID_ExpiredFiltered(t *testing.T) {
	// SubByCfgID skipLocked=true 时应该同时过滤 expired 堆
	comp := newTestComp()
	addHeap(comp, 9003, 3, false, 1) // 过期堆 → 被过滤
	addHeap(comp, 9003, 2, false, 0) // 永不过期 → 可用
	addHeap(comp, 9003, 4, true, 0)  // 锁定 → 被过滤

	// 可用堆只有那 2 个的 → skipLocked=true 可用总量 = 2
	_, err := Sys.SubByCfgID(comp, 9003, 3, true)
	if !errs.IsCode(err, config.ErrorCodeBagItemNotEnough) {
		t.Fatalf("skipLocked=true should filter expired too, only 2 available, got %v", err)
	}

	// skipLocked=false（系统消耗）→ 全部堆都算上，总量 3+2+4=9 够扣 5
	change, err := Sys.SubByCfgID(comp, 9003, 5, false)
	if err != nil {
		t.Fatalf("skipLocked=false should consume all heaps including expired/locked: %v", err)
	}
	if change == nil {
		t.Fatal("change should not be nil")
	}
}

// ========== helpers ==========

func contains(ids []int64, target int64) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}
