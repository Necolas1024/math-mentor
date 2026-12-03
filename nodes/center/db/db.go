// Package db 数据库组件
package db

import (
	"context"
	"time"

	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const centerDatabaseName = "cherry_server02"

var (
	MongoClient *mongo.Client
	mongoDB     *mongo.Database
)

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
	MongoClient = client
	mongoDB = client.Database(database)
	clog.Infof("[MongoDB-Center] connected: uri=%s, db=%s", uri, database)
	return nil
}

func disconnectMongoDB() {
	if MongoClient != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := MongoClient.Disconnect(ctx); err != nil {
			clog.Warnf("[MongoDB-Center] disconnect err: %v", err)
		}
		MongoClient = nil
		mongoDB = nil
	}
}

func collection(name string) *mongo.Collection {
	if mongoDB == nil {
		panic("[MongoDB-Center] not initialized")
	}
	return mongoDB.Collection(name)
}

func mongoCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 3*time.Second)
}
