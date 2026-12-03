package ecs

// EntityID 实体ID
type EntityID int64

// Entity 实体
// 【重要约束注释】Cherry Actor单协程模型：
// components、children 使用原生map，**无任何并发锁保护**。
// 所有读写当前Entity的components、children，必须限定在该Entity所属Actor的同一个goroutine内串行执行。
// ❌ 严禁跨goroutine并发读写本Entity的components / children，否则map并发读写panic。
type Entity struct {
	id         EntityID
	parent     *Entity                   // 父实体指针。nil 表示根节点。写入受 Actor 单协程约束保护
	components map[ComponentID]Component // 组件集合，key：ComponentID
	children   map[EntityID]*Entity      // 子实体集合，key：EntityID
}

// NewEntity 创建实体
func NewEntity(id EntityID) *Entity {
	return &Entity{
		id:         id,
		components: make(map[ComponentID]Component),
		children:   make(map[EntityID]*Entity),
	}
}

// ID 返回实体ID
func (e *Entity) ID() EntityID {
	return e.id
}

// Parent 返回父实体，根节点返回 nil
func (e *Entity) Parent() *Entity {
	return e.parent
}

// AddComponent 添加组件
// 同一个实体下，同类型组件仅允许存在一份；添加成功返回true，重复添加返回false
// 挂载成功自动调用组件 OnInit 生命周期
func (e *Entity) AddComponent(comp Component) bool {
	cid := comp.ID()
	if cid == 0 {
		panic("ecs AddComponent: component id is zero, check BaseComponent embed")
	}
	if _, exists := e.components[cid]; exists {
		return false
	}
	// 注入 parent：若组件实现了 componentParentSetter（即嵌入了 BaseComponent），
	// 在 OnInit 前完成注入，确保组件在整个生命周期内可访问所属 Entity
	if setter, ok := comp.(componentParentSetter); ok {
		setter.setParent(e)
	}
	e.components[cid] = comp
	comp.OnInit()
	return true
}

// GetComponentByID 根据ComponentID获取原始组件接口
func (e *Entity) GetComponentByID(cid ComponentID) (Component, bool) {
	comp, ok := e.components[cid]
	return comp, ok
}

// RemoveComponentByID 根据ComponentID删除组件
// 先从实体摘除，再调用 OnDestroy（防止回调内重入删除导致递归）
func (e *Entity) RemoveComponentByID(cid ComponentID) {
	comp, ok := e.components[cid]
	if !ok {
		return
	}
	delete(e.components, cid)
	comp.OnDestroy()
}

// HasComponentByID 判断实体是否存在对应ComponentID的组件
func (e *Entity) HasComponentByID(cid ComponentID) bool {
	_, ok := e.components[cid]
	return ok
}

// ========== 泛型T系列接口 ==========

// HasComponentT 泛型判断是否存在组件，无需传入cid
func (e *Entity) HasComponentT[T Component]() bool {
	cid := GetComponentID[T]()
	return e.HasComponentByID(cid)
}

// GetComponentT 泛型获取组件，无需传入cid
// 调用示例：invComp, ok := e.GetComponentT[*inventory.InventoryComponent]()
func (e *Entity) GetComponentT[T Component]() (T, bool) {
	cid := GetComponentID[T]()
	raw, ok := e.GetComponentByID(cid)
	if !ok {
		var empty T
		return empty, false
	}
	val, ok := raw.(T)
	return val, ok
}

// MustGetComponentT 泛型获取组件，不存在直接panic
func (e *Entity) MustGetComponentT[T Component]() T {
	comp, ok := e.GetComponentT[T]()
	if !ok {
		panic("ecs MustGetComponentT: component not found")
	}
	return comp
}

// RemoveComponentT 泛型删除组件，无需传入cid
func (e *Entity) RemoveComponentT[T Component]() {
	cid := GetComponentID[T]()
	e.RemoveComponentByID(cid)
}

// ========== 子实体children操作（裸map，无锁） ==========

// AddChild 添加子实体，自动 reparent：若 child 已挂在其他父节点下，先从旧父节点 children 摘除
// 【约束】仅允许在本Entity所属Actor协程调用
// 以下情况直接 panic：
//  - child 为 nil
//  - child 就是 e 自身（自环）
//  - e 已经是 child 的后代节点（把祖先加为子节点，形成环）
//  - e.children 里已存在同 ID 但不是 child 本身的实体（ID 冲突）
func (e *Entity) AddChild(child *Entity) {
	if child == nil {
		panic("ecs AddChild: child is nil")
	}
	if child == e {
		panic("ecs AddChild: cannot add entity as child of itself")
	}
	// 已在本节点直接子节点 → 幂等返回
	if existing, ok := e.children[child.id]; ok {
		if existing == child {
			return
		}
		panic("ecs AddChild: duplicate child id, another entity with same id exists")
	}
	// 环检测：e 已经是 child 的后代（把祖先加为子节点）
	for p := e.parent; p != nil; p = p.parent {
		if p == child {
			panic("ecs AddChild: cannot add ancestor as child, would create cycle")
		}
	}
	// 自动 reparent：从旧父节点 children 摘除
	if child.parent != nil && child.parent != e {
		delete(child.parent.children, child.id)
	}
	child.parent = e
	e.children[child.id] = child
}

// RemoveChild 根据实体ID删除子实体，级联销毁该子实体整棵子树
// 【约束】仅允许在本Entity所属Actor协程调用
func (e *Entity) RemoveChild(childID EntityID) bool {
	child, ok := e.children[childID]
	if !ok {
		return false
	}
	delete(e.children, childID)
	child.Destroy()
	return true
}

// Destroy 递归销毁实体：先递归销毁所有子实体，再摘除并销毁自身所有组件，最后清空 parent
// 【约束】仅允许在本Entity所属Actor协程调用
func (e *Entity) Destroy() {
	for _, child := range e.children {
		child.Destroy()
	}
	e.children = make(map[EntityID]*Entity)
	for cid, comp := range e.components {
		delete(e.components, cid)
		comp.OnDestroy()
	}
	e.parent = nil
}

// GetChildByID 根据实体ID获取子实体
// 【约束】仅允许在本Entity所属Actor协程调用
func (e *Entity) GetChildByID(childID EntityID) (*Entity, bool) {
	child, ok := e.children[childID]
	return child, ok
}

// RangeChildren 遍历所有子实体
// 【约束】仅允许在本Entity所属Actor协程调用
// 【注意】Go map遍历顺序随机，业务逻辑不可依赖遍历顺序
func (e *Entity) RangeChildren(fn func(child *Entity) bool) {
	for _, child := range e.children {
		if !fn(child) {
			break
		}
	}
}
