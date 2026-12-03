package auth

import (
	"encoding/json"
	"fmt"

	"github.com/Necolas1024/math-mentor/internal/config"
	cherryCrypto "github.com/cherry-game/cherry/extend/crypto"
	cherryTime "github.com/cherry-game/cherry/extend/time"
)

// ====== appKey 包级变量（admin.go Run() 启动时注入，middleware 通过 GetAppKey 读取）======
// 💡 adminAppKey 在 admin.go 的 Run() 里是局部变量，middleware.go 是另一个包/文件，访问不到局部变量
//
//	因此 auth 包暴露包级变量 + Init/Get 接口，admin.go 调 InitAppKey，middleware 调 GetAppKey
var appKey string

func InitAppKey(key string) { appKey = key }
func GetAppKey() string     { return appKey }

// ====== AdminToken ======
// 管理员令牌：与玩家 token.Token 完全独立的结构体与签名密钥
// 格式字符串用 "timestamp" 对齐玩家 token 字段命名，避免双体系对比时困惑
const adminTokenHashFormat = "aid:%d,role:%d,timestamp:%d"

type AdminToken struct {
	Aid       uint64 `json:"aid"`       // 管理员ID
	Role      int32  `json:"role"`      // AdminRole 枚举
	Timestamp int64  `json:"timestamp"` // 签发毫秒时间戳
	Hash      string `json:"hash"`
}

// NewAdminToken 签发新 Token
func NewAdminToken(aid uint64, role int32, key string) *AdminToken {
	tok := &AdminToken{
		Aid:       aid,
		Role:      role,
		Timestamp: cherryTime.Now().ToMillisecond(),
	}
	tok.Sign(key)
	return tok
}

func (t *AdminToken) BuildHash(key string) string {
	value := fmt.Sprintf(adminTokenHashFormat, t.Aid, t.Role, t.Timestamp)
	return cherryCrypto.MD5(value + key)
}

func (t *AdminToken) Sign(key string) { t.Hash = t.BuildHash(key) }

// IsExpire 判断是否过期，复用 internal/config 的 GlobalConstAdminTokenExpireMin
func (t *AdminToken) IsExpire() bool {
	expireMs := int64(config.GlobalConstAdminTokenExpireMin) * 60 * 1000
	return t.Timestamp+expireMs < cherryTime.Now().ToMillisecond()
}

func (t *AdminToken) Validate(key string) bool {
	if t.IsExpire() {
		return false
	}
	return t.BuildHash(key) == t.Hash
}

// ToBase64 将 Token JSON 序列化后 base64 编码（与玩家 token 同风格）
func (t *AdminToken) ToBase64() string {
	bytes, _ := json.Marshal(t)
	return cherryCrypto.Base64Encode(string(bytes))
}

// Decode 从 base64 字符串解析 Token
func Decode(raw string) (*AdminToken, bool) {
	if raw == "" {
		return nil, false
	}
	bytes, err := cherryCrypto.Base64DecodeBytes(raw)
	if err != nil {
		return nil, false
	}
	tok := &AdminToken{}
	if err := json.Unmarshal(bytes, tok); err != nil {
		return nil, false
	}
	return tok, true
}
