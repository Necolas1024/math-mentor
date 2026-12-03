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
	return "db_center_component"
}

// Init 组件初始化函数：建立 MongoDB 连接
func (c *Component) Init() {
	uri := "mongodb://127.0.0.1:27017"
	database := centerDatabaseName
	if c.App() != nil {

		if settings := c.App().Settings(); settings != nil {
			uri = settings.GetString("mongo_uri", uri)
			database = settings.GetString("mongo_database", database)
		}

		// if nodeInfo := c.App().Node(); nodeInfo != nil {
		// 	if settings := nodeInfo.Settings(); settings != nil {
		// 		if v, ok := settings["mongo_uri"]; ok {
		// 			uri, _ = v.(string)
		// 		}
		// 		if v, ok := settings["mongo_database"]; ok {
		// 			database, _ = v.(string)
		// 		}
		// 	}
		// }
	}
	if err := connectMongoDB(uri, database); err != nil {
		cherryLogger.Warnf("[CenterDB] MongoDB connect fail: %v (continue without DB)", err)
	}
}

func (c *Component) OnAfterInit() {
	addOnload(loadDevAccount)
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
