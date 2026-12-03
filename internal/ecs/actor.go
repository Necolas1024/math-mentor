// Package ecs
package ecs

import (
	cproto "github.com/cherry-game/cherry/net/proto"
)

// IEntityActor 拥有 ECS Entity 的 Actor 接口
// 由 player actor 实现，供各业务模块（inventory/hero/mail...）的 handler 调用
// 接口定义在 ecs 包，所有业务模块共同依赖，避免循环导入
// 方法集与 pomelo.ActorBase 对齐，actorPlayer 通过嵌入 pomelo.ActorBase 自动满足
type IEntityActor interface {
	Response(session *cproto.Session, v interface{})
	ResponseCode(session *cproto.Session, code int32)
	Push(session *cproto.Session, route string, v interface{})
	Entity() *Entity
}
