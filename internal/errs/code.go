package errs

type ErrCodeType int

const (
	CodeBadRequest      ErrCodeType = 4000
	CodeRawNil          ErrCodeType = 4001
	CodeInvalidGrade    ErrCodeType = 4002
	CodeModulesEmpty    ErrCodeType = 4003
	CodeModuleNameEmpty ErrCodeType = 4004
	CodeModuleDuplicate ErrCodeType = 4005
	CodeInvalidMastery  ErrCodeType = 4006
	CodeModulePainEmpty ErrCodeType = 4007

	CodeUserNotFound ErrCodeType = 5001
)
