// Package config
package config

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
)

// 和C#定义完全一致
const (
	Magic      uint32 = 0x4746434D
	BinVersion int32  = 1
	// TagInt      byte   = 0
	// TagFloat    byte   = 1
	// TagBool     byte   = 2
	// TagStr      byte   = 3
	// TagIntArr   byte   = 4
	// TagStrArr   byte   = 5
	// TagInt2DArr byte   = 6
	// TagStr2DArr byte   = 7

	TagInt   byte = 1
	TagUint  byte = 2
	TagFloat byte = 3
	TagBool  byte = 4
	TagStr   byte = 5

	TagIntArr  byte = 11
	TagUintArr byte = 12
	TagStrArr  byte = 13

	TagInt2DArr  byte = 21
	TagUint2DArr byte = 22
	TagStr2DArr  byte = 23
)

type binReader struct {
	data []byte
	pos  int
}

func newBinReader(data []byte) *binReader {
	return &binReader{data: data, pos: 0}
}
func (r *binReader) readUint32() (uint32, error) {
	if r.pos+4 > len(r.data) {
		return 0, errors.New("eof")
	}
	val := binary.LittleEndian.Uint32(r.data[r.pos:])
	r.pos += 4
	return val, nil
}
func (r *binReader) readInt32() (int32, error) {
	if r.pos+4 > len(r.data) {
		return 0, errors.New("eof")
	}
	val := int32(binary.LittleEndian.Uint32(r.data[r.pos:]))
	r.pos += 4
	return val, nil
}
func (r *binReader) readFloat32() (float32, error) {
	if r.pos+4 > len(r.data) {
		return 0, errors.New("eof")
	}
	val := math.Float32frombits(binary.LittleEndian.Uint32(r.data[r.pos:]))
	r.pos += 4
	return val, nil
}
func (r *binReader) readByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, errors.New("eof")
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}
func (r *binReader) readBytes() ([]byte, error) {
	l, err := r.readInt32()
	if err != nil {
		return nil, err
	}
	if l < 0 {
		return nil, errors.New("length <0")
	}
	end := r.pos + int(l)
	if end > len(r.data) {
		return nil, errors.New("eof read bytes")
	}
	bs := r.data[r.pos:end]
	r.pos = end
	return bs, nil
}
func (r *binReader) readString() (string, error) {
	bs, err := r.readBytes()
	return string(bs), err
}

// LoadBinTable 加载bin二进制配置，传入文件路径，目标dict的指针 &itemCfgDict，目标结构体类型实例 &ItemCfg{}
// example: config.LoadBinTable("./config/bin/item.bin", &config.ItemDict, &config.ItemCfg{})

func safeConvert(src reflect.Value, dstType reflect.Type) (reflect.Value, error) {
	if src.Type() == dstType {
		return src, nil
	}
	if !src.Type().ConvertibleTo(dstType) {
		return reflect.Value{}, fmt.Errorf("convert failed: %s cannot convert to %s", src.Type(), dstType)
	}
	return src.Convert(dstType), nil
}

// parseField 解析普通单值字段 int/uint/float/bool/string
// 返回 idCandidate：如果当前字段是id，则返回该字段reflect.Value，否则返回零Value
func parseField(r *binReader, tag byte, rawName string, fv reflect.Value) (reflect.Value, error) {
	switch tag {
	case TagInt:
		v, e := r.readInt32()
		if e != nil {
			return reflect.Value{}, e
		}
		convVal, err := safeConvert(reflect.ValueOf(v), fv.Type())
		if err != nil {
			return reflect.Value{}, fmt.Errorf("field %s: %w", rawName, err)
		}
		fv.Set(convVal)
		if strings.ToLower(rawName) == "id" {
			return fv, nil
		}

	case TagUint:
		v, e := r.readUint32()
		if e != nil {
			return reflect.Value{}, e
		}
		convVal, err := safeConvert(reflect.ValueOf(v), fv.Type())
		if err != nil {
			return reflect.Value{}, fmt.Errorf("field %s: %w", rawName, err)
		}
		fv.Set(convVal)
		if strings.ToLower(rawName) == "id" {
			return fv, nil
		}

	case TagFloat:
		v, e := r.readFloat32()
		if e != nil {
			return reflect.Value{}, e
		}
		convVal, err := safeConvert(reflect.ValueOf(v), fv.Type())
		if err != nil {
			return reflect.Value{}, fmt.Errorf("field %s: %w", rawName, err)
		}
		fv.Set(convVal)

	case TagBool:
		b, e := r.readByte()
		if e != nil {
			return reflect.Value{}, e
		}
		convVal, err := safeConvert(reflect.ValueOf(b != 0), fv.Type())
		if err != nil {
			return reflect.Value{}, fmt.Errorf("field %s: %w", rawName, err)
		}
		fv.Set(convVal)

	case TagStr:
		s, e := r.readString()
		if e != nil {
			return reflect.Value{}, e
		}
		convVal, err := safeConvert(reflect.ValueOf(s), fv.Type())
		if err != nil {
			return reflect.Value{}, fmt.Errorf("field %s: %w", rawName, err)
		}
		fv.Set(convVal)

	default:
		return reflect.Value{}, fmt.Errorf("parseField unsupported tag %d for field %s", tag, rawName)
	}
	return reflect.Value{}, nil
}

// parseSliceField 解析一维数组 []int32 / []uint32 / []string / []Code 等
func parseSliceField(r *binReader, tag byte, rawName string, fv reflect.Value) error {
	n, e := r.readInt32()
	if e != nil {
		return e
	}
	if n < 0 {
		return fmt.Errorf("field %s arr length < 0: %d", rawName, n)
	}
	slice := reflect.MakeSlice(fv.Type(), int(n), int(n))

	for i := int32(0); i < n; i++ {
		var srcVal reflect.Value
		switch tag {
		case TagIntArr:
			v, e2 := r.readInt32()
			if e2 != nil {
				return e2
			}
			srcVal = reflect.ValueOf(v)
		case TagUintArr: // 【可选】如果你导出端需要uint数组，可以启用
			v, e2 := r.readUint32()
			if e2 != nil {
				return e2
			}
			srcVal = reflect.ValueOf(v)
		case TagStrArr:
			s, e2 := r.readString()
			if e2 != nil {
				return e2
			}
			srcVal = reflect.ValueOf(s)
		default:
			return fmt.Errorf("parseSliceField unsupported tag %d field=%s", tag, rawName)
		}

		elemType := slice.Index(int(i)).Type()
		convVal, err := safeConvert(srcVal, elemType)
		if err != nil {
			return fmt.Errorf("field %s arr idx %d: %w", rawName, i, err)
		}
		slice.Index(int(i)).Set(convVal)
	}
	fv.Set(slice)
	return nil
}

// parse2DSliceField 解析二维数组 [][]int32 / [][]uint32 / [][]string
func parse2DSliceField(r *binReader, tag byte, rawName string, fv reflect.Value) error {
	nOuter, e := r.readInt32()
	if e != nil {
		return e
	}
	if nOuter < 0 {
		return fmt.Errorf("field %s 2darr outer length < 0: %d", rawName, nOuter)
	}
	outerSlice := reflect.MakeSlice(fv.Type(), int(nOuter), int(nOuter))

	for oi := int32(0); oi < nOuter; oi++ {
		nInner, e2 := r.readInt32()
		if e2 != nil {
			return e2
		}
		if nInner < 0 {
			return fmt.Errorf("field %s 2darr inner[%d] length < 0: %d", rawName, oi, nInner)
		}
		innerSlice := reflect.MakeSlice(outerSlice.Index(int(oi)).Type(), int(nInner), int(nInner))

		for ii := int32(0); ii < nInner; ii++ {
			var srcVal reflect.Value
			switch tag {
			case TagInt2DArr:
				v, e3 := r.readInt32()
				if e3 != nil {
					return e3
				}
				srcVal = reflect.ValueOf(v)
			case TagUint2DArr: //【可选】uint二维数组
				v, e3 := r.readUint32()
				if e3 != nil {
					return e3
				}
				srcVal = reflect.ValueOf(v)
			case TagStr2DArr:
				s, e3 := r.readString()
				if e3 != nil {
					return e3
				}
				srcVal = reflect.ValueOf(s)
			default:
				return fmt.Errorf("parse2DSliceField unsupported tag %d field=%s", tag, rawName)
			}

			elemType := innerSlice.Index(int(ii)).Type()
			convVal, err := safeConvert(srcVal, elemType)
			if err != nil {
				return fmt.Errorf("field %s 2darr outer=%d inner=%d: %w", rawName, oi, ii, err)
			}
			innerSlice.Index(int(ii)).Set(convVal)
		}
		outerSlice.Index(int(oi)).Set(innerSlice)
	}
	fv.Set(outerSlice)
	return nil
}

func LoadBinTable(filePath string, dict interface{}, cfgPrototype interface{}) error {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read bin file err:%w path=%s", err, filePath)
	}
	r := newBinReader(content)

	magic, err := r.readUint32()
	if err != nil || magic != Magic {
		return errors.New("magic mismatch, not mcfg bin file")
	}
	ver, err := r.readInt32()
	if err != nil || ver != BinVersion {
		return fmt.Errorf("bin version not match, want %d got %d", BinVersion, ver)
	}
	rowCount, err := r.readInt32()
	if err != nil {
		return err
	}
	if rowCount < 0 {
		return fmt.Errorf("invalid rowCount: %d", rowCount)
	}
	fieldCount, err := r.readInt32()
	if err != nil {
		return err
	}
	if fieldCount < 0 {
		return fmt.Errorf("invalid fieldCount: %d", fieldCount)
	}

	// 读取字段名
	fieldNames := make([]string, fieldCount)
	for i := int32(0); i < fieldCount; i++ {
		s, e := r.readString()
		if e != nil {
			return e
		}
		fieldNames[i] = s
	}
	// 读取字段tag
	fieldTags := make([]byte, fieldCount)
	for i := int32(0); i < fieldCount; i++ {
		b, e := r.readByte()
		if e != nil {
			return e
		}
		fieldTags[i] = b
	}

	// 反射获取结构体字段索引映射：小写下划线 -> reflect.StructField
	protoVal := reflect.ValueOf(cfgPrototype).Elem()
	protoType := protoVal.Type()
	fieldIndexMap := make(map[string]int)
	for i := 0; i < protoType.NumField(); i++ {
		ft := protoType.Field(i)
		// 注意：C#导出的字段名是下划线，Go结构体字段是大驼峰，反向映射
		// ToPascalCase(原始下划线名字)=ft.Name
		fieldIndexMap[ft.Name] = i
	}

	dictVal := reflect.ValueOf(dict).Elem()
	// 清空旧map
	dictVal.Set(reflect.MakeMap(dictVal.Type()))

	for ri := int32(0); ri < rowCount; ri++ {
		newCfg := reflect.New(protoType)
		elem := newCfg.Elem()
		var idVal reflect.Value

		for fi := int32(0); fi < fieldCount; fi++ {
			rawName := fieldNames[fi]
			tag := fieldTags[fi]
			goFieldName := toPascal(rawName)
			fIdx, ok := fieldIndexMap[goFieldName]
			if !ok {
				return fmt.Errorf("struct missing field:%s", goFieldName)
			}
			fv := elem.Field(fIdx)

			switch tag {
			case TagInt, TagUint, TagFloat, TagBool, TagStr:
				candidate, err := parseField(r, tag, rawName, fv)
				if err != nil {
					return err
				}
				if candidate.IsValid() {
					idVal = candidate
				}
			case TagIntArr, TagUintArr, TagStrArr:
				if err := parseSliceField(r, tag, rawName, fv); err != nil {
					return err
				}
			case TagInt2DArr, TagUint2DArr, TagStr2DArr:
				if err := parse2DSliceField(r, tag, rawName, fv); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unknown field tag %d field=%s", tag, rawName)
			}
		}

		if !idVal.IsValid() {
			return errors.New("cannot find id field for config row")
		}
		dictVal.SetMapIndex(idVal, newCfg)
	}
	if r.pos != len(r.data) {
		return fmt.Errorf("trailing data after %d rows: %d bytes leftover", rowCount, len(r.data)-r.pos)
	}
	return nil
}

func toPascal(s string) string {
	if len(s) == 0 {
		return s
	}
	parts := splitUnderline(s)
	var res []rune
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		runes := []rune(p)
		runes[0] = toUpper(runes[0])
		res = append(res, runes...)
	}
	return string(res)
}
func splitUnderline(s string) []string {
	var ret []string
	start := 0
	for i, r := range s {
		if r == '_' {
			ret = append(ret, s[start:i])
			start = i + 1
		}
	}
	ret = append(ret, s[start:])
	return ret
}
func toUpper(r rune) rune {
	if r >= 'a' && r <= 'z' {
		return r - 32
	}
	return r
}
