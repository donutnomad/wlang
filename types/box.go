package types

import (
	"reflect"
	"sync"
)

// 接口装箱（wflang/v2，semantics.interface-boxing）。
//
// v2 下 any 槽位（array<any> 的元素、map<K,any> 的值）的载体是 types.Value：存入时保留动态类型名，
// 读出时直接得到原值。v1 的槽位里只有裸 Go 值，类型名在读出时按反射推断。宿主读取容器元素前
// 用 Unbox（或 registry.ExportGo）还原成 v1 形态。

// BoxAny 返回写入 any 槽位的载体。没有动态类型的 nil（null、any、error 的 nil 载体）存裸 nil，
// 与 Go 的 nil 接口一致；类型名为 any 的值只有载体、没有动态类型，存裸载体，由读取方推断；
// 其余存 Value 本身（带类型的 nil 指针、nil slice 也保留类型名）。
func BoxAny(v Value) any {
	if v.val == nil && (v.typ == TNull || v.typ == TAny || v.typ == TError) {
		return nil
	}
	if v.typ == TAny {
		return v.val
	}
	return v
}

// Unbox 递归还原 v1 形态的载体：[]any、map[string]any 里装箱的元素换成它们的载体，
// *Record 的字段值同样拆箱（字段值保留类型名）。容器里没有装箱元素时原样返回同一个载体，
// 保持与宿主共享的别名；有装箱元素时返回拆箱后的拷贝。经引用成环的容器成环处保持原样。
func Unbox(v Value) any {
	out, _ := unboxCarrier(v.val, map[any]bool{})
	return out
}

// UnboxCarrier 是对裸载体的 Unbox。
func UnboxCarrier(carrier any) any {
	out, _ := unboxCarrier(carrier, map[any]bool{})
	return out
}

// UnboxSnapshot 与 Unbox 相同，但含 any 槽位的容器（[]any、map[K]any 及其嵌套）一律返回拷贝，
// 不论里面有没有装箱元素。宿主函数参数用它：宿主对容器参数的修改不回写程序，行为不随内容变化。
func UnboxSnapshot(v Value) any {
	out, _ := unboxCarrier(v.val, map[any]bool{snapshotMode{}: true})
	return out
}

// snapshotMode 是 active 里的哨兵键：存在时 unboxCarrier 总是拷贝含 any 槽位的容器。
type snapshotMode struct{}

type unboxSliceKey struct {
	data uintptr
	len  int
}

type unboxMapKey uintptr

type unboxRecordKey struct{ r *Record }

// unboxCarrier 返回拆箱后的载体与是否发生了改变；active 是当前路径上的祖先，用来在成环时停止递归。
func unboxCarrier(carrier any, active map[any]bool) (any, bool) {
	switch current := carrier.(type) {
	case Value:
		inner, _ := unboxCarrier(current.val, active)
		return inner, true
	case []any:
		if len(current) == 0 {
			return carrier, false
		}
		key := unboxSliceKey{reflect.ValueOf(current).Pointer(), len(current)}
		if active[key] {
			return carrier, false
		}
		active[key] = true
		defer delete(active, key)
		var out []any
		for i, item := range current {
			inner, changed := unboxCarrier(item, active)
			if changed && out == nil {
				out = make([]any, len(current))
				copy(out, current[:i])
			}
			if out != nil {
				out[i] = inner
			}
		}
		if out == nil && active[snapshotMode{}] {
			out = make([]any, len(current))
			copy(out, current)
		}
		if out == nil {
			return carrier, false
		}
		return out, true
	case map[string]any:
		if len(current) == 0 {
			if active[snapshotMode{}] && current != nil {
				return map[string]any{}, true
			}
			return carrier, false
		}
		key := unboxMapKey(reflect.ValueOf(current).Pointer())
		if active[key] {
			return carrier, false
		}
		active[key] = true
		defer delete(active, key)
		var out map[string]any
		for name, item := range current {
			inner, changed := unboxCarrier(item, active)
			if changed && out == nil {
				out = make(map[string]any, len(current))
				for k, v := range current {
					out[k] = v
				}
			}
			if out != nil {
				out[name] = inner
			}
		}
		if out == nil && active[snapshotMode{}] {
			out = make(map[string]any, len(current))
			for k, v := range current {
				out[k] = v
			}
		}
		if out == nil {
			return carrier, false
		}
		return out, true
	case *Record:
		if current == nil {
			return carrier, false
		}
		key := unboxRecordKey{current}
		if active[key] {
			return carrier, false
		}
		active[key] = true
		defer delete(active, key)
		var fields map[string]Value
		for name, field := range current.fields {
			inner, changed := unboxCarrier(field.val, active)
			if changed && fields == nil {
				fields = make(map[string]Value, len(current.fields))
				for k, v := range current.fields {
					fields[k] = v
				}
			}
			if fields != nil {
				fields[name] = Value{typ: field.typ, val: inner}
			}
		}
		if fields == nil {
			return carrier, false
		}
		return &Record{typeName: current.typeName, fields: fields, aliases: current.aliases}, true
	}
	return unboxReflect(carrier, active)
}

var anyHoldCache sync.Map // reflect.Type -> bool

// mayHoldAnySlot 报告类型里是否可能有 any 槽位：元素（或 map 的值）是接口，或是这样的切片、数组、map。
func mayHoldAnySlot(t reflect.Type) bool {
	if cached, ok := anyHoldCache.Load(t); ok {
		return cached.(bool)
	}
	var hold bool
	switch t.Kind() {
	case reflect.Interface:
		hold = true
	case reflect.Slice, reflect.Array, reflect.Map:
		hold = mayHoldAnySlot(t.Elem())
	}
	anyHoldCache.Store(t, hold)
	return hold
}

// unboxReflect 处理 []any、map[string]any 之外的形态：map[K]any（任意键类型）、具名的 []any / map、
// [][]any、map[K][]any 等。结构体、指针不进入（宿主自己的类型）；拷贝保持原来的 Go 类型。
func unboxReflect(carrier any, active map[any]bool) (any, bool) {
	rv := reflect.ValueOf(carrier)
	if !rv.IsValid() || (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Map) || rv.IsNil() ||
		!mayHoldAnySlot(rv.Type()) {
		return carrier, false
	}
	snapshot := active[snapshotMode{}]
	if rv.Len() == 0 {
		if snapshot && rv.Kind() == reflect.Map {
			return reflect.MakeMap(rv.Type()).Interface(), true
		}
		return carrier, false
	}
	var key any
	if rv.Kind() == reflect.Slice {
		key = unboxSliceKey{rv.Pointer(), rv.Len()}
	} else {
		key = unboxMapKey(rv.Pointer())
	}
	if active[key] {
		return carrier, false
	}
	active[key] = true
	defer delete(active, key)
	elemType := rv.Type().Elem()
	convert := func(item reflect.Value) (reflect.Value, bool) {
		inner, changed := unboxCarrier(item.Interface(), active)
		if !changed {
			return item, false
		}
		if inner == nil {
			return reflect.Zero(elemType), true
		}
		return reflect.ValueOf(inner), true
	}
	if rv.Kind() == reflect.Slice {
		var out reflect.Value
		for i := 0; i < rv.Len(); i++ {
			inner, changed := convert(rv.Index(i))
			if (changed || snapshot) && !out.IsValid() {
				out = reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
				reflect.Copy(out, rv)
			}
			if out.IsValid() {
				out.Index(i).Set(inner)
			}
		}
		if !out.IsValid() {
			return carrier, false
		}
		return out.Interface(), true
	}
	var out reflect.Value
	iter := rv.MapRange()
	for iter.Next() {
		inner, changed := convert(iter.Value())
		if (changed || snapshot) && !out.IsValid() {
			out = reflect.MakeMapWithSize(rv.Type(), rv.Len())
			for it := rv.MapRange(); it.Next(); {
				out.SetMapIndex(it.Key(), it.Value())
			}
		}
		if out.IsValid() {
			out.SetMapIndex(iter.Key(), inner)
		}
	}
	if !out.IsValid() {
		return carrier, false
	}
	return out.Interface(), true
}
