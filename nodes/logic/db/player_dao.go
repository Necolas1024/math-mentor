package db

import (
	"errors"
	"time"

	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const playerCollectionName = "players"

type playerDoc struct {
	PID            int32     `bson:"pid"`
	OpenId         string    `bson:"open_id"`
	UID            int64     `bson:"uid"`
	ServerId       int32     `bson:"server_id"`
	MergedServerId int32     `bson:"merged_server_id"`
	PlayerID       uint64    `bson:"player_id"`
	Name           string    `bson:"name"`
	Gender         int32     `bson:"gender"`
	Level          int32     `bson:"level"`
	Exp            int64     `bson:"exp"`
	CreateTime     int64     `bson:"create_time"`
	UpdateAt       time.Time `bson:"update_at"`
}

func LoadPlayerFromDB(playerId uint64) (*PlayerTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	var doc playerDoc
	err := collection(playerCollectionName).FindOne(ctx, bson.M{"player_id": playerId}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return &PlayerTable{
		PID: doc.PID, OpenId: doc.OpenId, UID: doc.UID,
		ServerId: doc.ServerId, MergedServerId: doc.MergedServerId,
		PlayerID: doc.PlayerID, Name: doc.Name, Gender: doc.Gender,
		Level: doc.Level, Exp: doc.Exp, CreateTime: doc.CreateTime,
	}, nil
}

func LoadPlayerByUIDFromDB(uid int64) (*PlayerTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	var doc playerDoc
	err := collection(playerCollectionName).FindOne(ctx, bson.M{"uid": uid}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return &PlayerTable{
		PID: doc.PID, OpenId: doc.OpenId, UID: doc.UID,
		ServerId: doc.ServerId, MergedServerId: doc.MergedServerId,
		PlayerID: doc.PlayerID, Name: doc.Name, Gender: doc.Gender,
		Level: doc.Level, Exp: doc.Exp, CreateTime: doc.CreateTime,
	}, nil
}

func LoadPlayerByNameFromDB(name string) (*PlayerTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	var doc playerDoc
	err := collection(playerCollectionName).FindOne(ctx, bson.M{"name": name}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		return nil, err
	}
	return &PlayerTable{
		PID: doc.PID, OpenId: doc.OpenId, UID: doc.UID,
		ServerId: doc.ServerId, MergedServerId: doc.MergedServerId,
		PlayerID: doc.PlayerID, Name: doc.Name, Gender: doc.Gender,
		Level: doc.Level, Exp: doc.Exp, CreateTime: doc.CreateTime,
	}, nil
}

func ensurePlayerIndexes() {
	if mongoClient == nil {
		return
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	col := collection(playerCollectionName)
	models := []mongo.IndexModel{
		{Keys: bson.D{{Key: "uid", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "name", Value: 1}}, Options: options.Index().SetUnique(true)},
	}
	if _, err := col.Indexes().CreateMany(ctx, models); err != nil {
		clog.Warnf("[ensurePlayerIndexes] err=%v", err)
	}
}

func init() {
	addOnload(ensurePlayerIndexes)
}

func SavePlayerToDB(pt *PlayerTable) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	filter := bson.M{"player_id": pt.PlayerID}
	update := bson.M{"$set": bson.M{
		"pid": pt.PID, "open_id": pt.OpenId, "uid": pt.UID,
		"server_id": pt.ServerId, "merged_server_id": pt.MergedServerId,
		"name": pt.Name, "gender": pt.Gender, "level": pt.Level,
		"exp": pt.Exp, "create_time": pt.CreateTime, "update_at": time.Now(),
	}}
	_, err := collection(playerCollectionName).UpdateOne(ctx, filter, update, options.Update().SetUpsert(true))
	if err != nil {
		clog.Errorf("[SavePlayerToDB] playerId=%d err=%v", pt.PlayerID, err)
	}
	return err
}
