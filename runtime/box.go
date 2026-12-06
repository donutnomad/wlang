package runtime

import (
	"reflect"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/types"
)

// 接口装箱（wflang/v2，semantics.interface-boxing）的 runtime 部分。
//
// any 槽位指语言类型是 any 的容器位置：array<any> 的元素、map<K,any> 的值。v2 下写入一律装箱
// （types.BoxAny），读取同时接受装箱载体与裸载体：装箱载体直接给出原值与动态类型名，裸载体
// （宿主构造的值、JSON 解码的 any、v1 形态的载体）按 Go 反射类型推断类型名。
// v1 下槽位里是裸载体，读写保持原样。

// boxesAny 报告向元素或值类型为 elem 的容器写入时是否装箱。
func (e *Executor) boxesAny(elem string) bool {
	return elem == types.TAny && e.Level() == capability.V2
}

// slotValue 是从元素（值）类型为 elem 的容器槽位读出的 Value：v2 的 any 槽位还原动态类型，
// 其余按声明类型打标签。
func (e *Executor) slotValue(elem string, raw any) types.Value {
	if !e.boxesAny(elem) {
		return types.NewValue(elem, raw)
	}
	return unboxSlot(e.Level(), raw)
}

// unboxSlot 读取 v2 的 any 槽位。
func unboxSlot(level capability.Level, raw any) types.Value {
	switch x := raw.(type) {
	case nil:
		return types.NewValue(types.TAny, nil)
	case types.Value:
		if x.TypeName() == types.TAny && x.Go() != nil {
			return inferBare(level, x.Go())
		}
		return x
	}
	return inferBare(level, raw)
}

// inferBare 给裸载体补动态类型名：与 v1 的反射推断一致，另外 []any、map[string]any 与元素是
// 基础类型的 slice 用语言的 array<T>、map<string,any> 写法，记录用自己的类型名。
func inferBare(level capability.Level, raw any) types.Value {
	if raw == nil {
		return types.NewValue(types.TAny, nil)
	}
	switch x := raw.(type) {
	case *types.Record:
		if x != nil {
			return types.NewValue(x.TypeName(), raw)
		}
	case []any:
		return types.NewValue(types.ArrayType(types.TAny), raw)
	case map[string]any:
		return types.NewValue(types.MapType(types.TString, types.TAny), raw)
	}
	rt := reflect.TypeOf(raw)
	if rt.Kind() == reflect.Slice && rt.Name() == "" {
		if name := reflectTypeNameAt(level, rt.Elem()); rt.Elem().Name() == rt.Elem().Kind().String() {
			return types.NewValue(types.ArrayType(name), raw)
		}
	}
	return types.NewValue(reflectTypeNameAt(level, rt), raw)
}

// slotCarrier 是写入元素（值）类型为 elem、Go 载体元素类型为 t 的容器槽位的 reflect 值。
func (e *Executor) slotCarrier(elem string, v types.Value, t reflect.Type) (reflect.Value, error) {
	if !e.boxesAny(elem) {
		return coerceToReflect(v, t)
	}
	boxed := types.BoxAny(v)
	if boxed == nil {
		return reflect.Zero(t), nil
	}
	return reflect.ValueOf(boxed), nil
}

// dynamicValue 给只有载体、没有动态类型的值（类型名为 any：宿主构造的值、JSON 解码出的 any）补上
// 推断的类型名；其余原样返回。只在 v2 使用。
func dynamicValue(level capability.Level, v types.Value) types.Value {
	if level == capability.V2 && v.TypeName() == types.TAny && v.Go() != nil {
		return inferBare(level, v.Go())
	}
	return v
}
