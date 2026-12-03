package ecs

import (
	"hash/fnv"
	"reflect"
	"sync"
)

// Component 组件基础接口
type Component interface {
	ID() ComponentID
	OnInit()
	OnDestroy()
}

// ComponentID 组件类型ID
type ComponentID int64

// GenComponentID 通过组件名称生成FNV-1a哈希ID
func GenComponentID(componentName string) ComponentID {
	h := fnv.New64a()
	_, _ = h.Write([]byte(componentName))
	return ComponentID(h.Sum64())
}

// typeMeta 组件类型元数据，每个泛型T独立一份
type typeMeta[T Component] struct {
	once sync.Once
	cid  ComponentID
	name string
}

var metaCache sync.Map

// getMeta 获取对应T的typeMeta，使用(*typeMeta[T])(nil)作为map key
func getMeta[T Component]() *typeMeta[T] {
	key := (*typeMeta[T])(nil)

	if raw, ok := metaCache.Load(key); ok {
		return raw.(*typeMeta[T])
	}

	newMeta := &typeMeta[T]{}
	actual, loaded := metaCache.LoadOrStore(key, newMeta)
	if loaded {
		return actual.(*typeMeta[T])
	}
	return newMeta
}

// GetComponentID 获取组件类型ID
// 每个组件类型【仅首次】执行一次反射，后续直接读取预存cid
func GetComponentID[T Component]() ComponentID {
	meta := getMeta[T]()
	meta.once.Do(func() {
		typ := reflect.TypeOf((*T)(nil)).Elem()
		if typ.Kind() != reflect.Ptr {
			panic("ecs GetComponentID: T must be pointer type, e.g. *InventoryComponent")
		}
		structTyp := typ.Elem()
		if structTyp.Kind() != reflect.Struct {
			panic("ecs GetComponentID: T must be pointer to named struct")
		}
		name := structTyp.Name()
		if name == "" {
			panic("ecs GetComponentID: require named struct, anonymous struct not support")
		}
		fullName := structTyp.PkgPath() + "." + name
		meta.name = fullName
		meta.cid = GenComponentID(fullName)
	})
	return meta.cid
}

// componentParentSetter 未导出接口，供 Entity.AddComponent 注入 parent
// 业务组件无需关心此接口，嵌入 BaseComponent 即可自动满足
type componentParentSetter interface {
	setParent(e *Entity)
}

// BaseComponent 基础组件，业务组件嵌入
type BaseComponent struct {
	cid    ComponentID
	parent *Entity // 所属实体指针。写入受 Entity 所属 Actor 单协程约束保护，无需额外锁
}

// NewBaseComponent 泛型构造BaseComponent，自动生成cid
func NewBaseComponent[T Component]() BaseComponent {
	return BaseComponent{
		cid: GetComponentID[T](),
	}
}

// ID 返回组件类型ID
func (b *BaseComponent) ID() ComponentID {
	return b.cid
}

// Parent 返回挂载本组件的实体
func (b *BaseComponent) Parent() *Entity {
	return b.parent
}

// setParent 供 Entity.AddComponent 内部注入父实体
func (b *BaseComponent) setParent(e *Entity) {
	b.parent = e
}
