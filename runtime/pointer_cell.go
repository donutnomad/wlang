package runtime

import (
	"math/big"
	"reflect"
	"strings"

	"github.com/donutnomad/wlang/ast"
	"github.com/donutnomad/wlang/capability"
	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// 本文件是 wflang/v2 的指针单元语义（semantics.pointer-cell）：指针按地址比较。
// v1 的比较（equalValues，reflect.DeepEqual 按内容）保持原样。

// equalAt 按语义级别比较两个值。v2 下遇到不是指针单元的指针 carrier（宿主用 v1 的
// DecodeJSONValue 解码了 v2 程序的载荷）返回 E_TYPE，不静默退回按内容比较。
func equalAt(level capability.Level, a, b types.Value) (eq bool, err error) {
	return v2eq{}.equalAt(level, a, b)
}

// v2eq 是 v2 比较的上下文：named 判断具名类型（经注册表 descriptor 展开别名）的底层是不是
// slice、map、函数，为 nil 时只按类型名本身判断。
type v2eq struct{ named func(name string) bool }

func (q v2eq) incomparable(name string) bool {
	if incomparableTypeName(name) {
		return true
	}
	return q.named != nil && q.named(name)
}

func (q v2eq) equalAt(level capability.Level, a, b types.Value) (eq bool, err error) {
	if level != capability.V2 {
		return equalValues(a, b), nil
	}
	defer func() {
		if r := recover(); r != nil {
			if bad, ok := r.(incomparable); ok {
				// 与 Go 一样：动态类型相同且不可比较的两个 any 比较时 panic。
				eq, err = false, werr.Newf(werr.CodeRuntime,
					"runtime error: comparing uncomparable type %s", bad.typeName)
				return
			}
			bad, ok := r.(nonCellPointer)
			if !ok {
				panic(r)
			}
			eq, err = false, werr.Newf(werr.CodeType,
				"pointer value of type %s carries %T, not a pointer cell; decode wflang/v2 payloads with registry.DecodeJSONValueAt", bad.typeName, bad.carrier)
		}
	}()
	return q.equalValuesV2(dynamicValue(level, a), dynamicValue(level, b)), nil
}

// incomparable 在 equalValuesV2 的递归里报告动态类型相同、但类型不可比较（slice、map、函数）的两个值，
// 由 equalAt 转成 E_RUNTIME。
type incomparable struct{ typeName string }

func incomparableTypeName(name string) bool {
	return strings.HasPrefix(name, "array<") || strings.HasPrefix(name, "map<") || types.IsFuncType(name)
}

// nonCellPointer 在 equalValuesV2 的递归里报告非单元的指针 carrier，由 equalAt 转成错误。
type nonCellPointer struct {
	typeName string
	carrier  any
}

// equalValuesV2 与 equalValues 的差别：
//   - 类型名以 "*" 开头的值是指针：按单元身份比较（carrier 的地址；指向结构体的指针的
//     carrier 是共享的 *types.Record，同样按地址）；nil 指针（含带类型的 nil）与 nil 相等。
//   - 其余值逐层比较，遇到类型名以 "*" 开头的字段或元素同样按地址比较。
func (q v2eq) equalValuesV2(a, b types.Value) bool {
	if nilPointerLike(a) && nilPointerLike(b) {
		// 两个 nil：类型相同，或一侧是没有类型的 nil（静态指针与 nil 字面量比较）时相等；
		// 不同类型的 nil 只能经 any 相遇（nil *int 与 nil *string），与 Go 一样不相等。
		if a.TypeName() == b.TypeName() && q.incomparable(a.TypeName()) {
			panic(incomparable{a.TypeName()})
		}
		return a.TypeName() == b.TypeName() || untypedNil(a) || untypedNil(b)
	}
	if a.TypeName() != b.TypeName() {
		return false
	}
	if q.incomparable(a.TypeName()) {
		panic(incomparable{a.TypeName()})
	}
	switch a.TypeName() {
	case types.TBigInt:
		return a.Go().(*big.Int).Cmp(b.Go().(*big.Int)) == 0
	case types.TBigDecimal:
		return a.Go().(*big.Rat).Cmp(b.Go().(*big.Rat)) == 0
	}
	if isPointerTypeName(a.TypeName()) {
		return sameCell(a.TypeName(), a.Go(), b.Go())
	}
	return q.deepEqualV2(reflect.ValueOf(a.Go()), reflect.ValueOf(b.Go()))
}

func isPointerTypeName(name string) bool { return strings.HasPrefix(name, "*") }

// untypedNil 是没有动态类型的 nil：nil 字面量与 nil 接口（类型名是 null、any、error 或其他
// 接口名）。类型名是指针、slice、map、函数、channel 的 nil 带有动态类型（typed nil）。
// 注意：具名 slice / map / 指针类型（P2d 之后保留具名）需要按 descriptor 判断种类，届时改这里。
func untypedNil(v types.Value) bool {
	return v.Go() == nil && !typedNilKind(v.TypeName())
}

func typedNilKind(name string) bool {
	return strings.HasPrefix(name, "*") || strings.HasPrefix(name, "array<") || strings.HasPrefix(name, "map<") ||
		strings.HasPrefix(name, "chan<") || types.IsFuncType(name)
}

// ifaceNil 是 {"iface.nil": [x]}：静态类型为接口的 x 与 nil 比较（wflang/v2 的翻译产生）。
// 只有没有动态类型的 nil 接口为 true；装着带类型的 nil 指针、slice、map 的接口为 false。
func ifaceNil(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 1 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"iface.nil expects (value), got %d args", len(c.Args)).WithPath(c.Path())
	}
	v, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	return types.NewValue(types.TBoolean, e.untypedNilAt(v)), nil
}

// ifaceEq 是 {"iface.eq": [x, y]}：至少一侧静态类型为接口、两侧都不是 nil 字面量的比较
// （wflang/v2 的翻译产生）。两侧都是无类型 nil 相等；无类型 nil 与其他值（含带类型的 nil）
// 不等；其余按 equalValuesV2。
func ifaceEq(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 2 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"iface.eq expects (x, y), got %d args", len(c.Args)).WithPath(c.Path())
	}
	a, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	b, err := e.Eval(c.Args[1])
	if err != nil {
		return types.Value{}, err
	}
	ua, ub := e.untypedNilAt(a), e.untypedNilAt(b)
	if ua || ub {
		return types.NewValue(types.TBoolean, ua == ub), nil
	}
	eq, err := e.equalAt(a, b)
	if err != nil {
		if le, ok := err.(*werr.LangError); ok {
			return types.Value{}, le.WithPath(c.Path())
		}
		return types.Value{}, err
	}
	return types.NewValue(types.TBoolean, eq), nil
}

// untypedNilAt 与 untypedNil 相同，另外按注册表的 descriptor 识别具名的 slice、map、指针类型
// （type Items []string 的 nil 带有动态类型 Items）。
func (e *Executor) untypedNilAt(v types.Value) bool {
	if !untypedNil(v) {
		return false
	}
	return !e.namedNilable(v.TypeName(), 0)
}

// namedNilable 报告具名类型的底层是不是 slice、map 或指针（经别名展开）。
// 具名类型只来自注册表的 descriptor：没有注册表（e.registry == nil）时不存在具名类型，
// 按「不是 nilable」处理；类型名本身就是指针、slice、map 的情形由调用方先用 typedNilKind 判断。
func (e *Executor) namedNilable(name string, depth int) bool {
	if e.registry == nil || depth > 16 {
		return false
	}
	if typedNilKind(name) {
		return true
	}
	d, ok := e.registry.Descriptor(name)
	if !ok {
		return false
	}
	switch d.Kind {
	case types.TypeKindPointer, types.TypeKindSlice, types.TypeKindMap:
		return true
	case types.TypeKindAlias:
		return e.namedNilable(d.Underlying, depth+1)
	}
	return false
}

// namedIncomparable 报告具名类型的底层是不是 slice、map 或函数（经别名展开）：这样的两个
// 同类型 any 比较时 Go panic。没有注册表时不存在具名类型，按「可比较」处理。
func (e *Executor) namedIncomparable(name string) bool {
	for depth := 0; e.registry != nil && depth <= 16; depth++ {
		if incomparableTypeName(name) {
			return true
		}
		d, ok := e.registry.Descriptor(name)
		if !ok {
			return false
		}
		switch d.Kind {
		case types.TypeKindSlice, types.TypeKindMap:
			return true
		case types.TypeKindAlias:
			name = d.Underlying
			continue
		}
		return false
	}
	return false
}

// equalAt 是 v2 比较的入口：具名 slice、map 的不可比较性按 descriptor 判断。
func (e *Executor) equalAt(a, b types.Value) (bool, error) {
	if e.Level() != capability.V2 {
		return equalValues(a, b), nil
	}
	return v2eq{named: e.namedIncomparable}.equalAt(e.Level(), a, b)
}

// nilPointerLike 是 null、nil carrier 与带类型的 nil 指针。
func nilPointerLike(v types.Value) bool {
	if nullLike(v) {
		return true
	}
	rv := reflect.ValueOf(v.Go())
	return rv.Kind() == reflect.Pointer && rv.IsNil()
}

// sameCell 比较两个指针 carrier 的地址；carrier 不是 Go 指针时报告 nonCellPointer。
func sameCell(typeName string, a, b any) bool {
	ra, rb := reflect.ValueOf(a), reflect.ValueOf(b)
	if !ra.IsValid() || !rb.IsValid() {
		return ra.IsValid() == rb.IsValid()
	}
	for _, v := range []reflect.Value{ra, rb} {
		if v.Kind() != reflect.Pointer {
			panic(nonCellPointer{typeName: typeName, carrier: v.Interface()})
		}
	}
	return ra.Type() == rb.Type() && ra.Pointer() == rb.Pointer()
}

var valueType = reflect.TypeOf(types.Value{})

var recordPtrType = reflect.TypeOf((*types.Record)(nil))

// deepEqualV2 与 reflect.DeepEqual 相同，只是：types.Value 按 equalValuesV2 比较（指针类型名
// 按地址）；*types.Record 是结构体值的 carrier，按 equalRecordsV2 逐字段比较；其余 Go 指针按地址比较。
// 只用 Kind 访问器读取叶子值，不调用 Interface，未导出字段也能比较。
func (q v2eq) deepEqualV2(a, b reflect.Value) bool {
	if !a.IsValid() || !b.IsValid() {
		return a.IsValid() == b.IsValid()
	}
	if a.Type() != b.Type() {
		return false
	}
	if a.Type() == valueType && a.CanInterface() && b.CanInterface() {
		return q.equalValuesV2(a.Interface().(types.Value), b.Interface().(types.Value))
	}
	switch a.Kind() {
	case reflect.Bool:
		return a.Bool() == b.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() == b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return a.Uint() == b.Uint()
	case reflect.Float32, reflect.Float64:
		return a.Float() == b.Float()
	case reflect.Complex64, reflect.Complex128:
		return a.Complex() == b.Complex()
	case reflect.String:
		return a.String() == b.String()
	case reflect.Pointer:
		if a.Type() == recordPtrType {
			if a.IsNil() || b.IsNil() {
				return a.IsNil() == b.IsNil()
			}
			if a.Pointer() == b.Pointer() {
				return true
			}
			return q.equalRecordsV2(recordAt(a), recordAt(b))
		}
		return a.Pointer() == b.Pointer()
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return q.deepEqualV2(a.Elem(), b.Elem())
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			if !q.deepEqualV2(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Array:
		for i := 0; i < a.Len(); i++ {
			if !q.deepEqualV2(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		for i := 0; i < a.Len(); i++ {
			if !q.deepEqualV2(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Map:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		iter := a.MapRange()
		for iter.Next() {
			bv := b.MapIndex(iter.Key())
			if !bv.IsValid() || !q.deepEqualV2(iter.Value(), bv) {
				return false
			}
		}
		return true
	case reflect.Func:
		return a.IsNil() && b.IsNil()
	case reflect.Chan, reflect.UnsafePointer:
		return a.Pointer() == b.Pointer()
	}
	return false
}

// recordAt 取出 *types.Record。经未导出字段到达的值不能 Interface，用 unsafe 之外的办法：
// 先尝试 Interface，失败时复制指针值。
func recordAt(v reflect.Value) *types.Record {
	if v.CanInterface() {
		return v.Interface().(*types.Record)
	}
	return (*types.Record)(v.UnsafePointer())
}

// equalRecordsV2 按 Go 比较两个结构体值：类型名相同，各字段按 equalValuesV2 比较（字段的类型名
// 决定比较方式，*X 字段按地址）。字段别名表（JSON 名）不参与比较，载荷解码与字面量构造的
// 同值结构体相等。指针字段不递归，自环结构体不会无限递归。
func (q v2eq) equalRecordsV2(a, b *types.Record) bool {
	if a.TypeName() != b.TypeName() {
		return false
	}
	fa, fb := a.Fields(), b.Fields()
	if len(fa) != len(fb) {
		return false
	}
	for name, va := range fa {
		vb, ok := fb[name]
		if !ok || !q.equalValuesV2(va, vb) {
			return false
		}
	}
	return true
}

// nilPointerZero 是 v2 下指向基础类型的指针（"*int64" 等）的零值：nil 指针。
func nilPointerZero(level capability.Level, typeName string) (types.Value, bool) {
	if level != capability.V2 || !isPointerTypeName(typeName) {
		return types.Value{}, false
	}
	if _, err := goTypeForNameAt(level, typeName[1:]); err != nil || typeName[1:] == types.TAny {
		return types.Value{}, false
	}
	return types.NewValue(typeName, nil), true
}

// pointerReflectType 是 v2 下 "*基础类型" 的 Go 类型，用于 map 等容器的值类型。
func pointerReflectType(level capability.Level, typeName string) (reflect.Type, bool) {
	if level != capability.V2 || !isPointerTypeName(typeName) || typeName[1:] == types.TAny {
		return nil, false
	}
	elem, err := goTypeForNameAt(level, typeName[1:])
	if err != nil {
		return nil, false
	}
	return reflect.PointerTo(elem), true
}

// levelZeroer 是按语义级别给零值的宿主注册表（*registry.Registry 实现它）。
type levelZeroer interface {
	ZeroValueAt(level capability.Level, typeName, path string) (types.Value, error)
}

// registryZero 按执行级别向注册表要零值；注册表不支持级别时用 ZeroValue（v1）。
func (e *Executor) registryZero(typeName, path string) (types.Value, error) {
	if z, ok := e.registry.(levelZeroer); ok {
		return z.ZeroValueAt(e.Level(), typeName, path)
	}
	return e.registry.ZeroValue(typeName, path)
}

// collNil 是 {"coll.nil": [x]}：静态类型为 slice 或 map 的 x 与 nil 比较（wflang/v2 的翻译产生）。
// 载体是 nil slice、nil map（var xs []T、JSON 缺省或 null 的字段、nil 的类型化零值）时为 true；
// []T{}、make([]T, 0) 与空 map 不是 nil。静态类型保证 x 是 slice 或 map，没有动态类型的 null 同样为 true。
func collNil(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 1 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"coll.nil expects (value), got %d args", len(c.Args)).WithPath(c.Path())
	}
	v, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	return types.NewValue(types.TBoolean, nilCarrier(v.Go())), nil
}

// nilCarrier 报告载体是否为 nil slice 或 nil map（或没有载体）。
func nilCarrier(carrier any) bool {
	if carrier == nil {
		return true
	}
	switch value := reflect.ValueOf(carrier); value.Kind() {
	case reflect.Slice, reflect.Map:
		return value.IsNil()
	}
	return false
}
