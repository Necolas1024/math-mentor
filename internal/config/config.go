package config

import (
	"fmt"

	grpcCodes "google.golang.org/grpc/codes"
)

type GrpcCode grpcCodes.Code

// const (
// 	GrpcGrpcCodeOK             = grpcCodes.OK
// 	GrpcGrpcCodeCanceled       = grpcCodes.Canceled
// 	GrpcCodeUnknown            = grpcCodes.Unknown
// 	GrpcCodeInvalidArgument    = grpcCodes.InvalidArgument
// 	GrpcCodeDeadlineExceeded   = grpcCodes.DeadlineExceeded
// 	GrpcCodeNotFound           = grpcCodes.NotFound
// 	GrpcCodeAlreadyExists      = grpcCodes.AlreadyExists
// 	GrpcCodePermissionDenied   = grpcCodes.PermissionDenied
// 	GrpcCodeResourceExhausted  = grpcCodes.ResourceExhausted
// 	GrpcCodeFailedPrecondition = grpcCodes.FailedPrecondition
// 	GrpcCodeAborted            = grpcCodes.Aborted
// 	GrpcCodeOutOfRange         = grpcCodes.OutOfRange
// 	GrpcCodeUnimplemented      = grpcCodes.Unimplemented
// 	GrpcCodeInternal           = grpcCodes.Internal
// 	GrpcCodeUnavailable        = grpcCodes.Unavailable
// 	GrpcCodeDataLoss           = grpcCodes.DataLoss
// )

func ValidateCfg() error {
	if err := validateErrorCodeCfg(); err != nil {
		return err
	}
	if err := validateGlobalConstCfg(); err != nil {
		return err
	}
	return nil
}

// validateGlobalConstCfg 校验 GlobalConst 配置数据合法性：
//  1. ConstantName 不能重复
//  2. MinValue <= MaxValue（区间有效）
//  3. DefaultValue 必须在 [MinValue, MaxValue] 范围内
func validateGlobalConstCfg() error {
	seenNames := make(map[string]int32, len(globalConstDict))
	for id, cfg := range globalConstDict {
		if prevID, dup := seenNames[cfg.ConstantName]; dup {
			return fmt.Errorf("GlobalConst 配置校验失败: ConstantName=%q 重复, 分别出现在 ID=%d 和 ID=%d",
				cfg.ConstantName, prevID, id)
		}
		seenNames[cfg.ConstantName] = id

		if cfg.MinValue > cfg.MaxValue {
			return fmt.Errorf("GlobalConst 配置校验失败: ID=%d ConstantName=%q 的 MinValue=%d > MaxValue=%d, 区间无效",
				id, cfg.ConstantName, cfg.MinValue, cfg.MaxValue)
		}

		if cfg.DefaultValue < cfg.MinValue || cfg.DefaultValue > cfg.MaxValue {
			return fmt.Errorf("GlobalConst 配置校验失败: ID=%d ConstantName=%q 的 DefaultValue=%d 不在有效范围 [%d, %d]",
				id, cfg.ConstantName, cfg.DefaultValue, cfg.MinValue, cfg.MaxValue)
		}
	}
	return nil
}

// ValidateErrorCodeCfg 校验 ErrorCode 配置数据合法性：
//  1. ConstantName 不能重复
//  2. GrpcCode 必须在 [0, 16] 范围内（gRPC codes 有效区间）
func validateErrorCodeCfg() error {
	const minGrpcCode uint32 = 0
	const maxGrpcCode uint32 = 16

	seenNames := make(map[string]int32, len(errorCodeDict))
	for id, cfg := range errorCodeDict {
		if prevID, dup := seenNames[cfg.ConstantName]; dup {
			return fmt.Errorf("ErrorCode 配置校验失败: ConstantName=%q 重复, 分别出现在 ID=%d 和 ID=%d",
				cfg.ConstantName, prevID, id)
		}
		seenNames[cfg.ConstantName] = id

		if cfg.GrpcCode < minGrpcCode || cfg.GrpcCode > maxGrpcCode {
			return fmt.Errorf("ErrorCode 配置校验失败: ID=%d ConstantName=%q 的 GrpcCode=%d 不在有效范围 [%d, %d]",
				id, cfg.ConstantName, cfg.GrpcCode, minGrpcCode, maxGrpcCode)
		}
	}
	return nil
}

func GetErrorMsg(errCode ErrorCode) string {

	if cfg, ok := GetErrorCodeCfg(errCode); ok {
		return cfg.Msg
	}
	return ""
}
