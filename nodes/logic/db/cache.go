package db

import (
	"time"

	"github.com/Necolas1024/math-mentor/internal/config"
	"github.com/goburrow/cache"
)

var (
	// uid缓存 key:uid, value:playerId
	uidCache = cache.New(
		cache.WithMaximumSize(-1),
		cache.WithExpireAfterAccess(60*time.Minute),
	)

	// 玩家表缓存 key:playerId, value:*PlayerTable
	playerTableCache = cache.New(
		cache.WithMaximumSize(-1),
		cache.WithExpireAfterAccess(60*time.Minute),
	)

	// 玩家昵称缓存 key:playerName, value:playerId
	playerNameCache = cache.New(
		cache.WithMaximumSize(-1),
		cache.WithExpireAfterAccess(60*time.Minute),
	)

	// studyProfileCache 学情画像缓存 key:uid(int64), value:*StudyProfileTable
	// 配置从 GlobalConstCfg 1001/1002 读取
	studyProfileCache cache.Cache
)

// InitStudyProfileCache 延迟初始化，在 db.Component.Init() 中调用
func InitStudyProfileCache() {
	cfgMaxSize, _ := config.GetGlobalConstCfg(config.GlobalConstStudyProfileCacheLimit)
	cfgExpire, _ := config.GetGlobalConstCfg(config.GlobalConstStudyProfileCacheExpireTime)
	maxSize := cfgMaxSize.DefaultValue
	expireMin := cfgExpire.DefaultValue
	if expireMin <= 0 {
		expireMin = 60
	}
	studyProfileCache = cache.New(
		cache.WithMaximumSize(int(maxSize)),
		cache.WithExpireAfterAccess(time.Duration(expireMin)*time.Minute),
	)
}

// dialogueSessionCache 会话元数据缓存 key:sessionId(string), value:*DialogueTable
// 配置从 GlobalConstCfg 1101/1102 读取
var dialogueSessionCache cache.Cache

// InitDialogueSessionCache 延迟初始化，在 db.Component.Init() 中调用
func InitDialogueSessionCache() {
	cfgMaxSize, _ := config.GetGlobalConstCfg(config.GlobalConstDialogueSessionCacheLimit)
	cfgExpire, _ := config.GetGlobalConstCfg(config.GlobalConstDialogueSessionCacheExpireTime)
	maxSize := cfgMaxSize.DefaultValue
	expireMin := cfgExpire.DefaultValue
	if expireMin <= 0 {
		expireMin = 60
	}
	dialogueSessionCache = cache.New(
		cache.WithMaximumSize(int(maxSize)),
		cache.WithExpireAfterAccess(time.Duration(expireMin)*time.Minute),
	)
}

// mistakeBookStatCache 单用户错题标签统计缓存 key:uid(int64), value:*MistakeBookTagStat
// 配置从 GlobalConstCfg 1201/1202 读取
var mistakeBookStatCache cache.Cache

// InitMistakeBookStatCache 延迟初始化，在 db.Component.Init() 中调用
func InitMistakeBookStatCache() {
	cfgMaxSize, _ := config.GetGlobalConstCfg(config.GlobalConstMistakeBookStatCacheLimit)
	cfgExpire, _ := config.GetGlobalConstCfg(config.GlobalConstMistakeBookStatCacheExpireTime)
	maxSize := cfgMaxSize.DefaultValue
	expireMin := cfgExpire.DefaultValue
	if expireMin <= 0 {
		expireMin = 30
	}
	mistakeBookStatCache = cache.New(
		cache.WithMaximumSize(int(maxSize)),
		cache.WithExpireAfterAccess(time.Duration(expireMin)*time.Minute),
	)
}
