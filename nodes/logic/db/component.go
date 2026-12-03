package db

import (
	cherryUtils "github.com/cherry-game/cherry/extend/utils"
	cherryFacade "github.com/cherry-game/cherry/facade"
	cherryLogger "github.com/cherry-game/cherry/logger"
)

var (
	onLoadFuncList []func() // db初始化时加载函数列表
)

type Component struct {
	cherryFacade.Component
}

func (c *Component) Name() string {
	return "db_game_component"
}

// Init 组件初始化函数：建立 MongoDB 连接
func (c *Component) Init() {
	uri := "mongodb://127.0.0.1:27017"
	database := mongoDatabaseName
	if c.App() != nil {
		if settings := c.App().Settings(); settings != nil {
			uri = settings.GetString("mongo_uri", uri)
			database = settings.GetString("mongo_database", database)
		}
	}
	InitStudyProfileCache()
	InitDialogueSessionCache() // 对话模块缓存
	InitMistakeBookStatCache() // 错题模块缓存
	if err := connectMongoDB(uri, database); err != nil {
		cherryLogger.Warnf("[GameDB] MongoDB connect fail: %v (continue without DB)", err)
	}
}

func (c *Component) OnAfterInit() {
	for _, fn := range onLoadFuncList {
		cherryUtils.Try(fn, func(errString string) {
			cherryLogger.Warnf(errString)
		})
	}
}

func (c *Component) OnStop() {
	disconnectMongoDB()
}

func New() *Component {
	return &Component{}
}

func addOnload(fn func()) {
	onLoadFuncList = append(onLoadFuncList, fn)
}
