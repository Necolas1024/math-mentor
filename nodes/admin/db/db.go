package db

import (
	"context"
	"time"

	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ====== MongoDB 常量与全局变量 ======
// admin 节点复用同一个库 cherry_server02（与 logic/center 一致）
// 但保持独立 mongo 连接变量，避免与其他节点 db 组件冲突

const mongoDatabaseName = "cherry_server02"

var (
	mongoClient *mongo.Client
	mongoDB     *mongo.Database
)

// ====== 对外访问接口 ======
// admin DAO 层通过这两个函数获取 mongo 对象
// admin 节点**不导出**具体集合对象，统一由各 DAO 文件的 collection(name) 私有封装

func GetMongoDB() *mongo.Database { return mongoDB }
func GetClient() *mongo.Client    { return mongoClient }

// ====== 连接管理 ======

func connectMongoDB(uri, database string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		return err
	}
	if err := client.Ping(ctx, nil); err != nil {
		return err
	}

	mongoClient = client
	mongoDB = client.Database(database)
	clog.Infof("[MongoDB-Admin] connected: uri=%s, db=%s", uri, database)
	return nil
}

func disconnectMongoDB() {
	if mongoClient != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := mongoClient.Disconnect(ctx); err != nil {
			clog.Warnf("[MongoDB-Admin] disconnect err: %v", err)
		}
		mongoClient = nil
		mongoDB = nil
	}
}

// collection 获取集合引用，带未初始化 panic 保护
func collection(name string) *mongo.Collection {
	if mongoDB == nil {
		panic("[MongoDB-Admin] not initialized")
	}
	return mongoDB.Collection(name)
}

// mongoCtx 快速获取 3 秒超时上下文（DAO 层通用）
func mongoCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 3*time.Second)
}
