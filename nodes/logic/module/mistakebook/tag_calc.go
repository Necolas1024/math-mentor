// nodes/logic/module/mistakebook/tag_calc.go
package mistakebook

import (
	"github.com/Necolas1024/math-mentor/internal/pb"
)

// ======== 纯规则标签计算层（tag_calc）=======
//
// MVP：基于关键词匹配的规则打标，输出固定 5 类标签中的若干个。
// 设计为纯规则组件，后续可替换为 AI 模型调用而不影响 handler 业务流程。
// 严禁在此处 import db 包，保持纯函数语义。

type ruleTag struct {
	tag      pb.MistakeBookTag
	keywords []string // 全小写匹配
}

// ruleSet 5 类固定标签对应的关键词规则
var ruleSet = []ruleTag{
	{tag: pb.MistakeBookTag_MBT_CONCEPT_UNCLEAR, keywords: []string{"概念", "不理解", "没懂", "搞不懂", "原理", "定义", "什么是", "为什么"}},
	{tag: pb.MistakeBookTag_MBT_WRONG_FORMULA, keywords: []string{"公式", "定理", "记混", "记错", "推导", "展开公式", "因式分解"}},
	{tag: pb.MistakeBookTag_MBT_MISREAD, keywords: []string{"看错", "理解错", "漏看", "题意", "没看清", "忽略了", "以为"}},
	{tag: pb.MistakeBookTag_MBT_CALCULATION, keywords: []string{"计算", "算错", "符号", "正负", "约分", "通分", "化简", "解方程"}},
	{tag: pb.MistakeBookTag_MBT_MODEL_UNKNOWN, keywords: []string{"不会做", "没思路", "不知道怎么做", "题型", "套路", "方法", "无从下手"}},
}

// BuildMistakeTags 规则打标：根据题目内容 / 用户答案 / 错题分析文本匹配标签
// 输入为空则返回 nil；命中多个规则时可能返回多个标签
func BuildMistakeTags(questionContent, userAnswer, analysis string) []pb.MistakeBookTag {
	text := toLowerAll(questionContent, userAnswer, analysis)
	if text == "" {
		return nil
	}
	matched := make([]pb.MistakeBookTag, 0, 3)
	for _, rule := range ruleSet {
		for _, kw := range rule.keywords {
			if contains(text, kw) {
				matched = append(matched, rule.tag)
				break // 同一规则命中一个关键词即可
			}
		}
	}
	return matched
}

// toLowerAll 拼接多段文本并转小写
func toLowerAll(parts ...string) string {
	out := ""
	for _, p := range parts {
		out += p + " "
	}
	return toLower(out)
}

// toLower / contains —— 避免引入 strings 包（后续如需复杂匹配可替换）
func toLower(s string) string {
	b := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
}

func contains(text, kw string) bool {
	if kw == "" {
		return false
	}
	n, m := len(text), len(kw)
	for i := 0; i+m <= n; i++ {
		if text[i:i+m] == kw {
			return true
		}
	}
	return false
}
