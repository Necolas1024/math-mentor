package config

import (
	"encoding/binary"
	"fmt"
	"os"
	"testing"
	"unsafe"
)

func TestMain(m *testing.M) {
	// 尝试多个可能的 bin 路径，找第一个存在的
	candidates := []string{
		"../../../../config/bin", // go test ./nodes/game/module/inventory
		"../../../config/bin",    // 从 inventory 目录直接跑 go test
		"../../config/bin",       // 备选

	}
	var loaded bool
	for _, p := range candidates {
		if err := LoadAllBin(p); err == nil {
			fmt.Printf("[TestMain] config loaded from: %s\n", p)
			loaded = true
			break
		}
	}
	if !loaded {
		fmt.Println("[TestMain] WARNING: all bin paths failed, AddItem tests will be invalid")
	}
	os.Exit(m.Run())
}

func TestDiagnoseLoadBinDirect(t *testing.T) {
	path := "../../../config/bin"

	// ===== 路径 A：手动调 ItemTable.Load =====
	ClearItemCfg()
	err := ItemCfgTable.Load(path)
	if err != nil {
		t.Fatalf("ItemCfgTable.Load error: %v", err)
	}
	allA := GetAllItemCfg()
	t.Logf("Path A (ItemTable.Load): %d entries", len(allA))

	// ===== 路径 B：直接调 config.LoadBinTable，传自己的 dict =====
	dictB := make(map[int32]*ItemCfg)
	err = LoadBinTable(path, &dictB, &ItemCfg{})
	if err != nil {
		t.Fatalf("LoadBinTable direct error: %v", err)
	}
	t.Logf("Path B (LoadBinTable direct): %d entries", len(dictB))

	// ===== 路径 C：读完整 hex，自己按 LoadBinTable 逻辑解一遍 =====
	content, _ := os.ReadFile(path)
	t.Logf("Bin content size = %d bytes", len(content))
	t.Logf("Full hex: % x", content)
}

func TestDiagnoseBinDetail(t *testing.T) {
	// 直接反射调 LoadBinTable 内部，把 rowCount/fieldCount 打出来
	for _, name := range []string{"GlobalConst", "Item"} {
		path := "../../../config/bin"
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		t.Logf("=== %s.bin size=%d bytes ===", name, len(content))

		// 手动扫前 20 字节
		t.Logf("first 20 bytes (hex): % x", content[:min(20, len(content))])

		// 按 LoadBinTable 的逻辑手动解 magic/version/rowCount
		if len(content) >= 12 {
			magic := binary.LittleEndian.Uint32(content[0:4])
			ver := *(*int32)(unsafe.Pointer(&content[4]))
			rowCount := *(*int32)(unsafe.Pointer(&content[8]))
			fieldCount := *(*int32)(unsafe.Pointer(&content[12]))
			t.Logf("magic=0x%08X (expect 0x4746434D), version=%d (expect 1), rowCount=%d, fieldCount=%d",
				magic, ver, rowCount, fieldCount)
		}
	}
}

func TestDiagnoseBinContent(t *testing.T) {
	// 1. 看当前 working directory
	wd, _ := os.Getwd()
	t.Logf("CWD = %s", wd)

	// 2. 看 bin 文件实际大小（0 字节 = 空文件）
	for _, name := range []string{"GlobalConst.bin", "Item.bin"} {
		paths := []string{
			"../../../../config/bin/" + name,
			"../../../config/bin/" + name,
			"../../config/bin/" + name,
		}
		for _, p := range paths {
			if info, err := os.Stat(p); err == nil {
				t.Logf("FOUND %s size=%d bytes", p, info.Size())
			}
		}
	}

	// 3. 试 GetItemCfg(1) ~ GetItemCfg(10) —— 也许 bin 里用的是不同 ID 范围？
	for id := int32(1); id <= 20; id++ {
		if _, ok := GetItemCfg(id); ok {
			t.Logf("Item cfg found at ID=%d", id)
		}
	}
	// 4. 试一下 GlobalConst（确认是不是两张表都空）
	if cfg, ok := GetGlobalConstCfg(1); ok {
		t.Logf("GlobalConst(1) found: %+v", cfg)
	} else {
		t.Log("GlobalConst(1) NOT found either — all config tables empty after load!")
	}
}

func TestDiagnoseConfigLoaded(t *testing.T) {
	for _, id := range []int32{1001, 1002, 1003, 1008} {
		cfg, ok := GetItemCfg(id)
		t.Logf("GetItemCfg(%d): ok=%v, cfg=%+v", id, ok, cfg)
	}

}
