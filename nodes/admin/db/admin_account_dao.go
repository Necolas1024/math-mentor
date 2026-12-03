package db

import (
	"errors"
	"time"

	clog "github.com/cherry-game/cherry/logger"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/Necolas1024/math-mentor/internal/guid"
	adminAuth "github.com/Necolas1024/math-mentor/nodes/admin/auth"
)

// ====== collection 常量 ======
// admin_account：管理员账号表（admin 节点独占写，无其他节点使用）
const adminAccountCollectionName = "admin_account"

// ====== 内部 MongoDB 反序列化 struct ======
// bson tag 严格对应数据库字段
type adminAccountDoc struct {
	AdminId        uint64    `bson:"admin_id"`
	AccountName    string    `bson:"account_name"`  // 唯一索引
	PasswordHash   string    `bson:"password_hash"` // bcrypt 哈希
	Role           int32     `bson:"role"`          // AdminRole 枚举值
	Disabled       bool      `bson:"disabled"`
	FailedLoginCnt int32     `bson:"failed_login_cnt"` // 连续失败次数（防爆破）
	LockUntil      int64     `bson:"lock_until"`       // 锁定截止毫秒时间戳（0=未锁定）
	LastLoginTime  int64     `bson:"last_login_time"`
	CreatedAt      int64     `bson:"created_at"`
	UpdatedAt      time.Time `bson:"updated_at"`
}

// ====== 对外 Go struct（给 controller / auth 包用）======
// 不带 bson tag，纯业务层
type AdminAccountTable struct {
	AdminId        uint64
	AccountName    string
	Role           int32
	Disabled       bool
	FailedLoginCnt int32
	LockUntil      int64
	LastLoginTime  int64
	CreatedAt      int64
}

// ====== DAO 方法 ======

// GetByAccountName 登录时按 accountName 查（唯一索引）
func GetAdminAccountByName(accountName string) (*AdminAccountTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	var doc adminAccountDoc
	err := collection(adminAccountCollectionName).FindOne(ctx,
		bson.M{"account_name": accountName},
	).Decode(&doc)

	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil // 账号不存在 → 返回 nil, nil，让上层返回 62001
		}
		clog.Warnf("[AdminDB] GetAdminAccountByName err: %v", err)
		return nil, err
	}
	return doc.ToTable(), nil
}

// GetByID 按 adminId 查（账号管理接口用）
func GetAdminAccountByID(adminId uint64) (*AdminAccountTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	var doc adminAccountDoc
	err := collection(adminAccountCollectionName).FindOne(ctx,
		bson.M{"admin_id": adminId},
	).Decode(&doc)

	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, nil
		}
		clog.Warnf("[AdminDB] GetAdminAccountByID err: %v", err)
		return nil, err
	}
	return doc.ToTable(), nil
}

// CreateAdminAccount 新建管理员账号
// accountName 唯一约束由 Mongo 索引保证，重复时返回 mongo DuplicateKey 错误
func CreateAdminAccount(accountName, passwordHash string, role int32) (*AdminAccountTable, error) {
	if mongoClient == nil {
		return nil, nil
	}
	now := time.Now()
	doc := adminAccountDoc{
		AdminId:        guid.Next(),
		AccountName:    accountName,
		PasswordHash:   passwordHash,
		Role:           role,
		Disabled:       false,
		FailedLoginCnt: 0,
		LockUntil:      0,
		CreatedAt:      now.UnixMilli(),
		UpdatedAt:      now,
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	_, err := collection(adminAccountCollectionName).InsertOne(ctx, bson.M{
		"admin_id":         doc.AdminId,
		"account_name":     doc.AccountName,
		"password_hash":    doc.PasswordHash,
		"role":             doc.Role,
		"disabled":         doc.Disabled,
		"failed_login_cnt": 0,
		"lock_until":       0,
		"created_at":       doc.CreatedAt,
		"updated_at":       now,
	})
	if err != nil {
		clog.Warnf("[AdminDB] CreateAdminAccount err: %v", err)
		return nil, err
	}
	return doc.ToTable(), nil
}

// UpdateLoginOnSuccess 登录成功后：重置 FailedLoginCnt + LockUntil + 更新 LastLoginTime
func UpdateLoginOnSuccess(adminId uint64) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	_, err := collection(adminAccountCollectionName).UpdateOne(ctx,
		bson.M{"admin_id": adminId},
		bson.M{
			"$set": bson.M{
				"failed_login_cnt": 0,
				"lock_until":       0,
				"last_login_time":  time.Now().UnixMilli(),
				"updated_at":       time.Now(),
			},
		},
	)
	return err
}

// UpdateLoginOnFail 登录失败：FailedLoginCnt++，达阈值设 LockUntil
func UpdateLoginOnFail(adminId uint64, lockThreshold, lockDurationMin int32) error {
	if mongoClient == nil {
		return nil
	}
	now := time.Now()
	filter := bson.M{"admin_id": adminId}
	update := bson.M{
		"$inc": bson.M{"failed_login_cnt": 1},
		"$set": bson.M{"updated_at": now},
	}
	// 先 update +1
	ctx, cancel := mongoCtx()
	_, err := collection(adminAccountCollectionName).UpdateOne(ctx, filter, update)
	cancel()
	if err != nil {
		return err
	}

	// 查当前计数，达阈值则设锁定
	ctx2, cancel2 := mongoCtx()
	defer cancel2()
	var doc adminAccountDoc
	if err := collection(adminAccountCollectionName).FindOne(ctx2, filter).Decode(&doc); err != nil {
		return err
	}
	if doc.FailedLoginCnt >= lockThreshold {
		lockUntil := now.Add(time.Duration(lockDurationMin) * time.Minute).UnixMilli()
		_, err = collection(adminAccountCollectionName).UpdateOne(ctx2, filter, bson.M{
			"$set": bson.M{"lock_until": lockUntil},
		})
	}
	return err
}

// UpdateRole 变更角色（含可选 reason 字段，审计用）
func UpdateRole(adminId uint64, newRole int32) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	_, err := collection(adminAccountCollectionName).UpdateOne(ctx,
		bson.M{"admin_id": adminId},
		bson.M{
			"$set": bson.M{
				"role":       newRole,
				"updated_at": time.Now(),
			},
		},
	)
	return err
}

// UpdateDisabled 禁用/启用
func UpdateDisabled(adminId uint64, disabled bool) error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()
	_, err := collection(adminAccountCollectionName).UpdateOne(ctx,
		bson.M{"admin_id": adminId},
		bson.M{
			"$set": bson.M{
				"disabled":   disabled,
				"updated_at": time.Now(),
			},
		},
	)
	return err
}

// ====== adminAccountDoc → AdminAccountTable 转换 ======
func (d *adminAccountDoc) ToTable() *AdminAccountTable {
	return &AdminAccountTable{
		AdminId:        d.AdminId,
		AccountName:    d.AccountName,
		Role:           d.Role,
		Disabled:       d.Disabled,
		FailedLoginCnt: d.FailedLoginCnt,
		LockUntil:      d.LockUntil,
		LastLoginTime:  d.LastLoginTime,
		CreatedAt:      d.CreatedAt,
	}
}

// 给 Init() 用：确保唯一索引存在（重复执行幂等）
func EnsureAdminAccountIndexes() error {
	if mongoClient == nil {
		return nil
	}
	ctx, cancel := mongoCtx()
	defer cancel()

	// account_name 唯一索引（登录 + 创建新账号防重复）
	_, err := collection(adminAccountCollectionName).Indexes().CreateOne(ctx,
		mongo.IndexModel{
			Keys:    bson.D{{Key: "account_name", Value: 1}},
			Options: options.Index().SetUnique(true),
		},
	)
	if err != nil {
		clog.Warnf("[AdminDB] EnsureAdminAccountIndexes err: %v", err)
	}
	return err
}

// 引用 adminAuth 包（确保 import 有被使用，编译过）
var _ = adminAuth.AdminRoleSuper
