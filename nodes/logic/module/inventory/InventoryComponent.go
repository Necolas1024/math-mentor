// Package inventory
package inventory

import (
	"sync/atomic"

	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/Necolas1024/math-mentor/internal/ecs"
	clog "github.com/cherry-game/cherry/logger"
)

// nextItemID ItemID 全局分配器（自增）
// ItemID 是物品实例唯一标识，与 ItemCfgID（配置表 ID）是不同概念
var nextItemID int64

// GenItemID 生成下一个物品实例ID
func GenItemID() int64 {
	return atomic.AddInt64(&nextItemID, 1)
}

// InventoryItem 背包中单个物品实例
// 与 proto.InventoryItem 字段一一对应
type InventoryItem struct {
	ItemID     int64  // 实例唯一标识（背包内唯一）
	ItemCfgID  int32  // 配置表ID
	Num        int32  // 当前堆数量
	CreateTime int64  // 创建时间毫秒
	Locked     bool   // 是否锁定（锁定状态下 UseItemByCfg 自动跳过）
	ExpireTime int64  // 过期时间毫秒，0=永不过期
	ItemType   int32  // 冗余缓存：配置表 ItemType，省查询；以 ItemCfg 为准
	Extra      []byte // 动态扩展字段（装备词条、宝石镶嵌等），空 []byte 表示无扩展
}

// InventoryComponent 背包组件 - 纯数据容器
// 挂载到玩家 Entity，业务逻辑由 InventorySystem 操作
// items 以 ItemID（实例唯一ID）为 key 存储；同一 ItemCfgID 可能存在多条记录（多堆堆叠）
type InventoryComponent struct {
	ecs.BaseComponent

	// items key=ItemID（实例唯一ID）
	// 同一 ItemCfgID 可能有多条记录（多堆堆叠，每堆有 StackMax 上限）
	items map[int64]*InventoryItem
	// itemIndex 按 ItemCfgID 索引：key=ItemCfgID → []ItemID
	// 加速 AddItem 找可填满的堆、GetNum 查总数量等
	itemIndex map[int32][]int64
	// capacity 背包容量上限（可持有的 ItemID 总数，即格子数）
	// GlobalConstCfg ID=1；<=0 表示无限制
	capacity int32
	// dirty 脏标记：为 true 时表示有变更需要落库
	dirty bool
}

// NewInventoryComponent 创建背包组件
func NewInventoryComponent() *InventoryComponent {
	return &InventoryComponent{
		BaseComponent: ecs.NewBaseComponent[*InventoryComponent](),
		items:         make(map[int64]*InventoryItem),
		itemIndex:     make(map[int32][]int64),
	}
}

// OnInit 组件生命周期：挂载到实体时触发
// 自动从 GlobalConstCfg ID=1 读取背包容量上限
func (c *InventoryComponent) OnInit() {
	cfg, ok := config.GetGlobalConstCfg(config.GlobalConstInventoryCapacityLimit)
	if !ok {
		clog.Warnf("[InventoryComponent] GlobalConstCfg ID=1 not found, capacity=0 (unlimited)")
		return
	}
	c.capacity = cfg.DefaultValue
	if parent := c.Parent(); parent != nil {
		clog.Infof("[InventoryComponent] entity=%d capacity=%d", parent.ID(), c.capacity)
	} else {
		clog.Infof("[InventoryComponent] capacity=%d", c.capacity)
	}
}

// OnDestroy 组件生命周期：从实体移除时触发
func (c *InventoryComponent) OnDestroy() {
	// 销毁清理逻辑，释放资源
}

// === 数据访问器（纯数据，无业务判断） ===

// Items 返回原始物品 map（key=ItemID），仅供 System 内部操作
func (c *InventoryComponent) Items() map[int64]*InventoryItem {
	return c.items
}

// ItemIndex 返回按 ItemCfgID 索引的 ItemID 列表，仅供 System 内部操作
func (c *InventoryComponent) ItemIndex() map[int32][]int64 {
	return c.itemIndex
}

// Capacity 返回背包容量上限
func (c *InventoryComponent) Capacity() int32 {
	return c.capacity
}

// SetCapacity 设置容量（GM/运营热更时使用）
func (c *InventoryComponent) SetCapacity(v int32) {
	c.capacity = v
	c.MarkDirty()
}

// IsDirty / MarkDirty / ClearDirty 脏标记管理
func (c *InventoryComponent) IsDirty() bool { return c.dirty }
func (c *InventoryComponent) MarkDirty()    { c.dirty = true }
func (c *InventoryComponent) ClearDirty()   { c.dirty = false }

// SlotCount 返回当前占用的格子数（ItemID 条数）
func (c *InventoryComponent) SlotCount() int { return len(c.items) }

// TotalCount 返回所有物品总数量（Num 累加）
func (c *InventoryComponent) TotalCount() int64 {
	var total int64
	for _, it := range c.items {
		total += int64(it.Num)
	}
	return total
}

// Get 返回指定 ItemID 的物品实例，不存在返回 nil
func (c *InventoryComponent) Get(itemID int64) *InventoryItem {
	return c.items[itemID]
}

// GetByCfgID 返回指定 ItemCfgID 的所有物品实例（可能多条=多堆）
func (c *InventoryComponent) GetByCfgID(itemCfgID int32) []*InventoryItem {
	ids, ok := c.itemIndex[itemCfgID]
	if !ok {
		return nil
	}
	result := make([]*InventoryItem, 0, len(ids))
	for _, id := range ids {
		if it, exists := c.items[id]; exists {
			result = append(result, it)
		}
	}
	return result
}
