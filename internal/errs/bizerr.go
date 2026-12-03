// Package errs 业务错误码定义及构造器
package errs

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync/atomic"

	"github.com/Necolas1024/math-mentor/internal/config"
	grpcCodes "google.golang.org/grpc/codes"
	grpcStatus "google.golang.org/grpc/status"
)

// ErrCodeType 业务错误码
// type ErrCodeType int

// BizError 业务错误
// 【重要约束】本对象为一次性构造，原地修改，禁止保存*BizError到变量/全局/结构体字段；
// 使用模式： errs.New(code).SetDetail("xxx").SetCause(err) 直接return，不要留存中间实例
type BizError struct {
	Code     config.ErrorCode `json:"code"`
	Msg      string           `json:"msg"`      // 返回给客户端对外展示文案
	Detail   string           `json:"detail"`   // 仅服务端日志，不传给客户端，内部排查信息
	Cause    error            `json:"-"`        // 原始底层错误
	Location string           `json:"location"` // New()调用处 文件:行号，仅开发调试
	GrpcCode grpcCodes.Code   `json:"-"`        // gRPC协议标准状态码
}

func (e *BizError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil {
		return fmt.Sprintf("[%d]%s | loc:%s detail:%s, cause:%v", e.Code, e.Msg, e.Location, e.Detail, e.Cause)
	}
	return fmt.Sprintf("[%d]%s | loc:%s detail:%s", e.Code, e.Msg, e.Location, e.Detail)
}

// Unwrap 支持 errors.Is / errors.As 透传底层cause
func (e *BizError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

var enableLocation uint32 = 1

// ToggleLocation 生产环境关闭调用栈采集，消除runtime.Caller开销
func ToggleLocation(enable bool) {
	if enable {
		atomic.StoreUint32(&enableLocation, 1)
	} else {
		atomic.StoreUint32(&enableLocation, 0)
	}
}

func getMsgMeta(code config.ErrorCode) (msg string, grpcCode grpcCodes.Code) {
	meta, ok := config.GetErrorCodeCfg(code)
	if !ok {
		return "未知业务错误", grpcCodes.Internal
	}
	return meta.Msg, grpcCodes.Code(meta.GrpcCode)
}

// getCallerLocation skip=2 捕获调用 errs.New() 的业务代码行
func getCallerLocation(skip int) string {
	if atomic.LoadUint32(&enableLocation) == 0 {
		return ""
	}
	_, file, line, ok := runtime.Caller(skip)
	if !ok {
		return "unknown:0"
	}
	return fmt.Sprintf("%s:%d", filepath.Base(file), line)
}

// New 构造BizError；仅传业务码；自动填充Msg、GrpcCode；捕获调用行Location
// 注意：返回对象原地修改，禁止保存中间变量，链式后直接return error
func New(code config.ErrorCode) *BizError {
	loc := getCallerLocation(2)
	msg, grpcCode := getMsgMeta(code)
	return &BizError{
		Code:     code,
		Msg:      msg,
		GrpcCode: grpcCode,
		Location: loc,
	}
}

// SetDetail 设置服务端内部日志详情，原地修改，返回自身用于链式
// 内容仅服务端日志，不会下发给客户端
func (e *BizError) SetDetail(detail string) *BizError {
	e.Detail = detail
	return e
}

// SetDetailf 格式化版本设置内部日志详情
func (e *BizError) SetDetailf(format string, args ...interface{}) *BizError {
	e.Detail = fmt.Sprintf(format, args...)
	return e
}

// SetCause 设置底层原始error，原地修改，返回自身链式
func (e *BizError) SetCause(cause error) *BizError {
	e.Cause = cause
	return e
}

// AsBiz 从error取出*BizError
func AsBiz(err error) *BizError {
	var be *BizError
	if errors.As(err, &be) {
		return be
	}
	return nil
}

// IsCode 判断error是否为指定业务错误码
func IsCode(err error, code config.ErrorCode) bool {
	be := AsBiz(err)
	if be == nil {
		return false
	}
	return be.Code == code
}

// ToGRPCStatus 将BizError转换gRPC status，注意业务biz_code需要在外部用WithDetails塞入proto detail
func ToGRPCStatus(err error) *grpcStatus.Status {
	be := AsBiz(err)
	if be == nil {
		return grpcStatus.New(grpcCodes.Internal, "服务繁忙，请稍后重试")
	}
	return grpcStatus.New(be.GrpcCode, be.Msg)
}

// func init() {
// 	checkAllCodeHasMeta()
// }

// func allBizCodes() []ErrCodeType {
// 	return []ErrCodeType{
// 		CodeBadRequest,
// 		CodeRawNil,
// 		CodeInvalidGrade,
// 		CodeModulesEmpty,
// 		CodeModuleNameEmpty,
// 		CodeModuleDuplicate,
// 		CodeInvalidMastery,
// 		CodeModulePainEmpty,
// 		CodeUserNotFound,
// 	}
// }

// func checkAllCodeHasMeta() {
// 	for _, c := range allBizCodes() {
// 		if _, ok := codeMsgMeta[c]; !ok {
// 			panic(fmt.Sprintf("err code %d missing msg meta mapping", c))
// 		}
// 	}
// }
