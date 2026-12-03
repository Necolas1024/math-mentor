package auth

import (
	"github.com/Necolas1024/math-mentor/internal/config"
	cherryGin "github.com/cherry-game/components/gin"
	"github.com/gin-gonic/gin"
)

// ====== 错误响应 helper ======
// 格式对齐 code.RenderResult：{code, message, data}
// message 必须用 GetErrorCodeCfg(errCode).Msg（Excel 里配置的中文友好描述）
// 不能用 errCode.String()——那返回的是常量名（如 ErrorCodeAdminTokenInvalid），不是给客户端看的
func abortWithError(c *gin.Context, errCode config.ErrorCode) {
	msg := config.GetErrorMsg(errCode)
	c.AbortWithStatusJSON(200, gin.H{
		"code":    int32(errCode),
		"message": msg,
		"data":    []string{},
	})
}

// func abortCherryError(c *cherryGin.Context, errCode config.ErrorCode) {

// 	msg := config.GetErrorMsg(errCode)
// 	c.AbortWithStatusJSON(200, gin.H{
// 		"code":    int32(errCode),
// 		"message": msg,
// 		"data":    []string{},
// 	})
// }

// ====== AuthMiddleware：所有 /admin/* 必经 ======
// 返回 gin.HandlerFunc（group.Use() 签名要求）
// 全程用 *gin.Context 原生 API，不做类型断言
func AdminAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := c.GetHeader("X-Admin-Token")
		tok, ok := Decode(raw)
		if !ok || !tok.Validate(GetAppKey()) {
			abortWithError(c, config.ErrorCodeAdminTokenInvalid)
			return
		}
		if IsTokenBlacklisted(tok.Aid, tok.Timestamp) {
			abortWithError(c, config.ErrorCodeAdminTokenInvalid)
			return
		}
		// 存到 gin.Context，后续 cherryGin.Context handler（嵌 gin.Context，共享底层）能取到
		c.Set("adminID", tok.Aid)
		c.Set("adminRole", tok.Role)
		c.Next()
	}
}

// ====== RequirePermission：角色下限校验 ======
// controller handler 开头调，返回 false 时 handler 立即 return
// handler 参数本身是 *cherryGin.Context，所以函数参数也用 cherryGin.Context
// cherryGin.Context 嵌入 *gin.Context → 原生能用 AbortWithStatusJSON
func RequirePermission(c *cherryGin.Context, minRole int32) bool {
	roleVal, ok := c.Get("adminRole")
	if !ok {
		// AuthMiddleware 没执行——编程错误，防御性处理
		abortWithError(c.Context, config.ErrorCodeAdminTokenInvalid)
		c.Abort()
		return false
	}
	role, ok := roleVal.(int32)
	if !ok || role < minRole {
		abortWithError(c.Context, config.ErrorCodeAdminPermissionDenied)
		c.Abort()
		return false
	}
	return true
}
