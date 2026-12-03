package common

// 错误码定义
const (
	CodeSuccess         = 0
	CodeParamError      = 1001 // 参数非法
	CodeAccountExist    = 1002 // 账号已存在
	CodeAccountNotExist = 1003 // 账号不存在
	CodePasswordWrong   = 1004 // 密码错误
	CodePlayerOffline   = 1005 // 玩家不在线
	CodeItemNotEnough   = 1006 // 道具不足
	CodeItemInvalid     = 1007 // 道具ID非法
	CodeDBError         = 1008 // 数据库异常
)

// GetCodeMsg 获取错误码对应的消息
func GetCodeMsg(code int) string {
	switch code {
	case CodeSuccess:
		return "成功"
	case CodeParamError:
		return "参数非法"
	case CodeAccountExist:
		return "账号已存在"
	case CodeAccountNotExist:
		return "账号不存在"
	case CodePasswordWrong:
		return "密码错误"
	case CodePlayerOffline:
		return "玩家不在线"
	case CodeItemNotEnough:
		return "道具不足"
	case CodeItemInvalid:
		return "道具ID非法"
	case CodeDBError:
		return "数据库异常"
	default:
		return "未知错误"
	}
}
