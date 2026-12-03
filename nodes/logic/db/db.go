package db

import (
	"context"
	"fmt"
	"time"

	"github.com/Necolas1024/math-mentor/internal/guid"
	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const mongoDatabaseName = "cherry_server02"

var (
	mongoClient *mongo.Client
	mongoDB     *mongo.Database
)

func GetMongoDB() *mongo.Database {
	return mongoDB
}
func GetClient() *mongo.Client {
	return mongoClient
}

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
	clog.Infof("[MongoDB-Game] connected: uri=%s, db=%s", uri, database)
	return nil
}

func disconnectMongoDB() {
	if mongoClient != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := mongoClient.Disconnect(ctx); err != nil {
			clog.Warnf("[MongoDB-Game] disconnect err: %v", err)
		}
		mongoClient = nil
		mongoDB = nil
	}
}

func collection(name string) *mongo.Collection {
	if mongoDB == nil {
		panic("[MongoDB-Game] not initialized")
	}
	return mongoDB.Collection(name)
}

func mongoCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 3*time.Second)
}

// genSessionId 生成会话唯一ID：d_ + 时间戳 + 随机后缀
func genSessionID(uid int64, ts int64) string {
	return fmt.Sprintf("d_%d_%d", ts, uid)
}

// genDialogueMsgId 生成消息唯一ID：m_ + 时间戳 + 加密安全随机后缀
func genDialogueMsgID(ts int64) string {
	// return fmt . Sprintf ( "m_%d_%d" , ts , rand.Int63 ())
	return fmt.Sprintf("m_%d_%d", ts, guid.Next())
	// var b [8]byte
	// _, _ = rand.Read(b[:])
	// return fmt.Sprintf("m_%d_%x", ts, b)
	// // return fmt.Sprintf("m_%d_%d", ts, int64(b[0])|int64(b[1])<<8|int64(b[2])<<16|int64(b[3])<<24|int64(b[4])<<32|int64(b[5])<<40|int64(b[6])<<48|int64(b[7])<<56)
}
