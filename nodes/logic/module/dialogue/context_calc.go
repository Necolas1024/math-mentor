// nodes/logic/module/dialogue/context_calc.go
package dialogue

import (
	"sort"

	"github.com/Necolas1024/math-mentor/internal/pb"
	"github.com/Necolas1024/math-mentor/nodes/logic/db"
)

// BuildAIChatContext 输入会话完整消息列表、配置最大轮数，输出AI可用上下文片段
// 纯计算逻辑，无 DB / 缓存 / 网络 IO
// 调用方（handler）通过 config.GlobalConstDialogueMaxContextRound（1103）读取配置传入 maxRound
func BuildAIChatContext(allMsg []*db.DialogueMsgTable, maxRound int) []*db.DialogueMsgTable {
	if len(allMsg) == 0 || maxRound <= 0 {
		return nil
	}

	// 1. 过滤无效消息：已软删除 + AI调用失败
	filtered := make([]*db.DialogueMsgTable, 0, len(allMsg))
	for _, msg := range allMsg {
		if msg == nil || msg.IsDeleted {
			continue
		}
		if msg.MsgStatus == pb.DialogueMsgStatus_DMS_FAILED {
			continue
		}
		filtered = append(filtered, msg)
	}

	if len(filtered) == 0 {
		return nil
	}

	// 2. 按 msgSeq 升序排序
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].MsgSeq < filtered[j].MsgSeq
	})

	// 3. 按"轮"分组：一轮 = 一条 user 消息 + 紧随其后至下一条 user 前的所有消息（通常为 AI 回答）
	type msgGroup struct {
		msgs []*db.DialogueMsgTable
	}
	var rounds []msgGroup
	current := &msgGroup{}
	for _, msg := range filtered {
		if msg.SenderType == pb.DialogueSenderType_DST_USER {
			// 新一轮开始，把上一轮存入
			if len(current.msgs) > 0 {
				rounds = append(rounds, *current)
			}
			current = &msgGroup{msgs: []*db.DialogueMsgTable{msg}}
		} else {
			// AI 消息，加入当前轮
			current.msgs = append(current.msgs, msg)
		}
	}
	// 最后一轮入栈
	if len(current.msgs) > 0 {
		rounds = append(rounds, *current)
	}

	// 4. 从尾部截取 maxRound 轮，展平返回
	start := 0
	if len(rounds) > maxRound {
		start = len(rounds) - maxRound
	}

	result := make([]*db.DialogueMsgTable, 0)
	for _, r := range rounds[start:] {
		result = append(result, r.msgs...)
	}

	return result
}
