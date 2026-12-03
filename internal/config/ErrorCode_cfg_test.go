package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestErrorCode_LoadBin 验证 ErrorCode.bin 能正常加载且条目数正确
func TestErrorCode_LoadBin(t *testing.T) {
	binPath := findErrorCodeBin(t)
	ClearErrorCodeCfg()

	err := ErrorCodeCfgTable.Load(binPath)
	if err != nil {
		t.Fatalf("ErrorCodeCfgTable.Load 失败: %v", err)
	}

	all := GetAllErrorCodeCfg()
	expectedCount := 19 // 用户提供的数据共19条
	if len(all) != expectedCount {
		t.Fatalf("期望加载 %d 条，实际加载 %d 条", expectedCount, len(all))
	}
	t.Logf("ErrorCode 配置加载成功，共 %d 条", len(all))
}

// TestErrorCode_AllEntries 逐条验证所有配置数据的正确性
func TestErrorCode_AllEntries(t *testing.T) {
	binPath := findErrorCodeBin(t)
	ErrorCodeCfgTable.Load(binPath)

	// 期望值来自用户提供的配置表数据
	type expect struct {
		id       ErrorCode
		constant string
		msg      string
		grpcCode uint32
	}
	expects := []expect{
		{0, "Success", "success", 0},
		{10001, "PlayerNotExist", "玩家不存在", 5},
		{10002, "PasswordErr", "密码错误", 16},
		{10003, "PlayerAlreadyExist", "账号已注册", 6},
		{10004, "TokenInvalid", "token无效", 16},
		{20001, "BagItemNotExist", "物品不存在", 5},
		{20002, "BagItemNotEnough", "物品数量不足", 5},
		{30001, "RankDataEmpty", "排行榜暂无数据", 5},
		{40001, "ParamInvalid", "参数非法", 3},
		{40002, "DBFail", "数据库操作失败", 13},
		{50001, "CodeBadRequest", "参数非法", 3},
		{50002, "CodeRawNil", "问卷数据不能为空", 3},
		{50003, "CodeInvalidGrade", "年级参数非法", 3},
		{50004, "CodeModulesEmpty", "至少填写一个知识模块", 3},
		{50005, "CodeModuleNameEmpty", "模块名称不能为空", 3},
		{50006, "CodeModuleDuplicate", "存在重复知识模块", 3},
		{50007, "CodeInvalidMastery", "模块掌握程度非法", 3},
		{50008, "CodeModulePainEmpty", "模块痛点不能为空", 3},
		{50009, "CodeUserNotFound", "用户不存在", 5},
	}

	for _, e := range expects {
		cfg, ok := GetErrorCodeCfg(e.id)
		if !ok {
			t.Errorf("GetErrorCodeCfg(%d) 未找到", e.id)
			continue
		}
		if cfg.ID != int32(e.id) {
			t.Errorf("ID mismatch: 期望 %d, 实际 %d", e.id, cfg.ID)
		}
		if cfg.ConstantName != e.constant {
			t.Errorf("ID=%d ConstantName 不匹配: 期望 %q, 实际 %q", e.id, e.constant, cfg.ConstantName)
		}
		if cfg.Msg != e.msg {
			t.Errorf("ID=%d Msg 不匹配: 期望 %q, 实际 %q", e.id, e.msg, cfg.Msg)
		}
		if cfg.GrpcCode != e.grpcCode {
			t.Errorf("ID=%d GrpcCode 不匹配: 期望 %d, 实际 %d", e.id, e.grpcCode, cfg.GrpcCode)
		}
	}
}

// TestErrorCode_NotFound 查询不存在的 ID 应返回 false
func TestErrorCode_NotFound(t *testing.T) {
	binPath := findErrorCodeBin(t)
	ErrorCodeCfgTable.Load(binPath)

	_, ok := GetErrorCodeCfg(ErrorCode(99999))
	if ok {
		t.Error("期望 ID=99999 不存在，却返回了 true")
	}
}

// TestErrorCode_ReturnCopy 验证 GetErrorCodeCfg 返回的是值拷贝，修改返回值不影响原始数据
func TestErrorCode_ReturnCopy(t *testing.T) {
	binPath := findErrorCodeBin(t)
	ErrorCodeCfgTable.Load(binPath)

	original, _ := GetErrorCodeCfg(ErrorCodePlayerNotExist)
	modified := original
	modified.Msg = "被修改了"

	// 再取一次，应该还是原值
	again, _ := GetErrorCodeCfg(ErrorCodePlayerNotExist)
	if again.Msg != "玩家不存在" {
		t.Errorf("GetErrorCodeCfg 未返回副本：修改外部值影响了原始数据！")
	}
}

// TestErrorCode_GetAllReturnsCopy 验证 GetAllErrorCodeCfg 返回的 map 也是副本
func TestErrorCode_GetAllReturnsCopy(t *testing.T) {
	binPath := findErrorCodeBin(t)
	ErrorCodeCfgTable.Load(binPath)

	all1 := GetAllErrorCodeCfg()
	// 修改 map 中一项
	all1[ErrorCodeSuccess] = ErrorCodeCfg{ID: 0, ConstantName: "Hacked", Msg: "hacked", GrpcCode: 999}

	all2 := GetAllErrorCodeCfg()
	if all2[ErrorCodeSuccess].ConstantName != "Success" {
		t.Error("GetAllErrorCodeCfg 未返回副本：修改外部 map 影响了原始数据！")
	}
}

// TestErrorCode_ClearAndReload 验证 ClearErrorCodeCfg 清空后重新加载
func TestErrorCode_ClearAndReload(t *testing.T) {
	binPath := findErrorCodeBin(t)
	ErrorCodeCfgTable.Load(binPath)
	if len(GetAllErrorCodeCfg()) == 0 {
		t.Fatal("加载后不应为空")
	}

	ClearErrorCodeCfg()
	if len(GetAllErrorCodeCfg()) != 0 {
		t.Error("ClearErrorCodeCfg 后应该为空")
	}

	// 重新加载应该正常
	err := ErrorCodeCfgTable.Load(binPath)
	if err != nil {
		t.Fatalf("重新加载失败: %v", err)
	}
	if len(GetAllErrorCodeCfg()) != 19 {
		t.Errorf("重新加载后条目数应为19，实际为 %d", len(GetAllErrorCodeCfg()))
	}
}

// TestErrorCode_EnumMatchesConfig 验证 ErrorCode 枚举值与配置表 ID 一致
func TestErrorCode_EnumMatchesConfig(t *testing.T) {
	binPath := findErrorCodeBin(t)
	ErrorCodeCfgTable.Load(binPath)

	// ErrorCodeNameMap 列出的枚举值应该每个都能查到配置
	for enumID, enumName := range ErrorCodeNameMap {
		cfg, ok := GetErrorCodeCfg(enumID)
		if !ok {
			t.Errorf("枚举值 %d (%s) 在配置表中不存在", enumID, enumName)
			continue
		}
		// 配置中的 ConstantName 应该与枚举名一致
		if "ErrorCode"+cfg.ConstantName != enumName {
			t.Errorf("枚举 ID=%d: ConstantName=%q 与枚举名 %q 不一致", enumID, cfg.ConstantName, enumName)
		}
	}
}

// TestErrorCode_StringMethod 验证 ErrorCode.String() 方法
func TestErrorCode_StringMethod(t *testing.T) {
	tests := []struct {
		code     ErrorCode
		expected string
	}{
		{ErrorCodeSuccess, "ErrorCodeSuccess"},
		{ErrorCodePlayerNotExist, "ErrorCodePlayerNotExist"},
		{ErrorCodeDBFail, "ErrorCodeDBFail"},
		{ErrorCodeUserNotFound, "ErrorCodeUserNotFound"},
		// 未知枚举值
		{ErrorCode(99999), "99999"},
	}
	for _, tt := range tests {
		got := tt.code.String()
		if got != tt.expected {
			t.Errorf("ErrorCode(%d).String() = %q, 期望 %q", tt.code, got, tt.expected)
		}
	}
}

// findErrorCodeBin 在多个可能路径中定位 ErrorCode.bin
func findErrorCodeBin(t *testing.T) string {
	t.Helper()

	candidates := []string{
		"../../../config/bin/ErrorCode.bin", // 从 internal/config/ 下跑
		"../../config/bin/ErrorCode.bin",
		"../config/bin/ErrorCode.bin",
		filepath.Join(".", "config", "bin", "ErrorCode.bin"),
		filepath.Join("d:", string(os.PathSeparator), "Necolas", "GoLang", "GoServer",
			"math-mentor", "config", "bin", "ErrorCode.bin"),
	}

	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	t.Fatal("找不到 ErrorCode.bin，请确认 bin 文件存在于 config/bin/ 目录下")
	return "" // unreachable
}
