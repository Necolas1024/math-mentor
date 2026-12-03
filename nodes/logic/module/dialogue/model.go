// nodes/logic/module/dialogue/model.go
package dialogue

import "github.com/Necolas1024/math-mentor/internal/pb"

// ====== 枚举统一来源 pb 包，此处不再重复定义 ======
// 使用方式：
//   pb.DialogueSessionStatus_SS_NORMAL
//   pb.DialogueSenderType_DST_USER / pb.DialogueSenderType_DST_AI
//   pb.DialogueQuestionType_DQT_KNOWLEDGE / pb.DialogueQuestionType_DQT_EXERCISE
//   pb.DialogueMsgStatus_DMS_SUCCESS / pb.DialogueMsgStatus_DMS_FAILED
// 参考：studyprofile/model.go（枚举直接用 pb 类型，不重复定义 string 别名）

// UserQuestionRaw 用户提交提问原始入参（未经清洗）
// handler 接收 pb.DialogueQuestionSubmitRequest，转换为 UserQuestionRaw 传给业务层
type UserQuestionRaw struct {
	SessionID      string                  `json:"session_id"`       // 会话ID，新建会话传空
	UserContent    string                  `json:"user_content"`     // 用户文字问题
	UserImageUrls  []string                `json:"user_image_urls"`  // 图片OCR提问资源
	QuestionType   pb.DialogueQuestionType `json:"question_type"`    // 问题类型枚举
	RelatedErrorID string                  `json:"related_error_id"` // 关联错题ID
}
