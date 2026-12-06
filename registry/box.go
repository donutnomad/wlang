package registry

import (
	"fmt"
	"reflect"
	"sync"

	"github.com/donutnomad/wlang/capability"
	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// 接口装箱（wflang/v2，semantics.interface-boxing）的宿主边界。
//
// v2 的 any 槽位（array<any> 的元素、map<K,any> 的值）里是 types.Value（types.BoxAny）。宿主读取
// 程序结果、闭包输出、record 字段、容器元素时，经 types.Unbox 还原 v1 形态的 Go 值（保持别名，
// 只在有装箱元素时拷贝），或经 ExportGo 按 descriptor 导出成纯 Go 值；不要直接 v.Go() 后断言。
// registry 调用宿主函数时对参数自动拆箱，并在拆箱后断言没有 types.Value 漏给宿主。

// ExportGo 把语言值导出成宿主可直接使用的纯 Go 值：record 按 descriptor 变成 map[string]any
// （键是 JSON 名，值是 Go 载体），slice、map 逐元素导出，装箱值还原成原值，具名类型还原成底层载体，
// 指针单元解引用；数字保持 Go 类型（int64、float64 等），不经 JSON 文本。error 值原样返回，
// null 与 nil 载体得到 nil。没有 descriptor 的类型（宿主自动类型、tuple 等）等于 types.Unbox。
// level 决定类型名解析（v2 的 int、uint）。
func (r *Registry) ExportGo(level capability.Level, v types.Value) (any, error) {
	if v.IsNull() || v.Go() == nil {
		return nil, nil
	}
	if v.IsError() {
		return v.Go(), nil
	}
	id, ok := r.resolveCodecType(level, v.TypeName())
	if !ok {
		return types.Unbox(v), nil
	}
	out, err := r.encodeCarrierByID(level, id, v.Go(), "/", map[any]bool{})
	if err != nil {
		return nil, fmt.Errorf("export %s: %w", v.TypeName(), err)
	}
	return out, nil
}

// unboxArg 拆开宿主参数里装箱的 any 槽位。含 any 槽位的容器（[]any、map[K]any 及其嵌套）一律传快照，
// 宿主对它的修改不回写程序，行为不随容器里有没有装箱元素而变；其余参数原样传。
func unboxArg(v types.Value) types.Value {
	carrier := types.UnboxSnapshot(v)
	if sameUnboxedCarrier(carrier, v.Go()) {
		return v
	}
	return types.NewValue(v.TypeName(), carrier)
}

// sameUnboxedCarrier 报告两个载体是不是同一个：Unbox 没有改动时返回原载体本身。
func sameUnboxedCarrier(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ra, rb := reflect.ValueOf(a), reflect.ValueOf(b)
	if ra.Type() != rb.Type() {
		return false
	}
	switch ra.Kind() {
	case reflect.Slice:
		return ra.Pointer() == rb.Pointer() && ra.Len() == rb.Len()
	case reflect.Map, reflect.Pointer:
		return ra.Pointer() == rb.Pointer()
	}
	return true
}

// boxedLeak 是拆箱之后传给宿主函数的值里仍然出现 types.Value 载体的断言：返回第一处的路径。
// *types.Record 是 record 的载体（字段值本来就是 types.Value，宿主经 Field 与 descriptor 读取），
// 不检查其内部。
func boxedLeak(rv reflect.Value) (string, bool) {
	return findBoxed(rv, "", map[leakKey]bool{}, 0)
}

type leakKey struct {
	ptr uintptr
	len int
}

var (
	languageRecordType    = reflect.TypeOf(types.Record{})
	languageRecordPtrType = reflect.TypeOf((*types.Record)(nil))
	holdCache             sync.Map // reflect.Type -> bool
)

// mayHoldValue 按类型判断一个值里是否可能出现 types.Value，用来跳过 []string、map[string]int 等大容器。
func mayHoldValue(t reflect.Type) bool {
	if t == languageValueType {
		return true
	}
	if t == languageRecordType || t == languageRecordPtrType {
		return false
	}
	if cached, ok := holdCache.Load(t); ok {
		return cached.(bool)
	}
	holdCache.Store(t, false) // 递归类型：先按「不会」处理，避免无限递归
	var hold bool
	switch t.Kind() {
	case reflect.Interface:
		hold = true
	case reflect.Pointer, reflect.Slice, reflect.Array:
		hold = mayHoldValue(t.Elem())
	case reflect.Map:
		hold = mayHoldValue(t.Key()) || mayHoldValue(t.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField() && !hold; i++ {
			hold = mayHoldValue(t.Field(i).Type)
		}
	}
	holdCache.Store(t, hold)
	return hold
}

const maxLeakDepth = 64

func findBoxed(rv reflect.Value, path string, seen map[leakKey]bool, depth int) (string, bool) {
	if !rv.IsValid() || depth > maxLeakDepth || !mayHoldValue(rv.Type()) {
		return "", false
	}
	if rv.Type() == languageValueType {
		if path == "" {
			path = "."
		}
		return path, true
	}
	switch rv.Kind() {
	case reflect.Interface:
		if !rv.IsNil() {
			return findBoxed(rv.Elem(), path, seen, depth+1)
		}
	case reflect.Pointer:
		if rv.IsNil() {
			return "", false
		}
		key := leakKey{ptr: rv.Pointer()}
		if seen[key] {
			return "", false
		}
		seen[key] = true
		return findBoxed(rv.Elem(), path, seen, depth+1)
	case reflect.Slice:
		if rv.IsNil() {
			return "", false
		}
		key := leakKey{ptr: rv.Pointer(), len: rv.Len()}
		if seen[key] {
			return "", false
		}
		seen[key] = true
		fallthrough
	case reflect.Array:
		for i := 0; i < rv.Len(); i++ {
			if p, ok := findBoxed(rv.Index(i), fmt.Sprintf("%s[%d]", path, i), seen, depth+1); ok {
				return p, true
			}
		}
	case reflect.Map:
		if rv.IsNil() {
			return "", false
		}
		key := leakKey{ptr: rv.Pointer()}
		if seen[key] {
			return "", false
		}
		seen[key] = true
		iter := rv.MapRange()
		for iter.Next() {
			elemPath := fmt.Sprintf("%s[%v]", path, iter.Key())
			if p, ok := findBoxed(iter.Value(), elemPath, seen, depth+1); ok {
				return p, true
			}
		}
	case reflect.Struct:
		for i := 0; i < rv.NumField(); i++ {
			// 宿主结构体的未导出字段是宿主私有状态（如 workflow.Context 持有的 scope），不属于语言值通道
			if !rv.Type().Field(i).IsExported() {
				continue
			}
			if p, ok := findBoxed(rv.Field(i), path+"."+rv.Type().Field(i).Name, seen, depth+1); ok {
				return p, true
			}
		}
	}
	return "", false
}

// leakError 是漏断言的错误：拆箱后宿主参数里仍有 types.Value。
func leakError(path string) error {
	return werr.Newf(werr.CodeType,
		"boxed language value reached a host parameter at %s; container elements must be unboxed with types.Unbox", path)
}
