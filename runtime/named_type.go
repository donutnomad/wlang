package runtime

import (
	"reflect"
	"strings"

	"github.com/donutnomad/wlang/ast"
	"github.com/donutnomad/wlang/capability"
	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// 本文件是 wflang/v2 的具名类型身份（semantics.named-type-identity）。
//
// 具名基础类型与具名 slice、map（type Status string、type Tags []string）的值带具名类型名
// （Value.TypeName 是 descriptor 的语言名，例如 "orders.Status"），载体与底层类型相同。运算、比较
// 与容器内建先把具名值还原成底层类型的值（stripNamed）再按底层类型计算，结果再带回具名类型名。
// 底层类型经注册表 descriptor 查询（registry.UnderlyingAt，带缓存）。
// v1 的路径不经过本文件：每个入口先判断 e.Level() == capability.V2。

// 内建 type.retag：{"type.retag": [x, "T"]}，只由 wflang/v2 的翻译产生。
var v2OnlyOps = map[string]bool{"type.retag": true}

// builtin 返回 op 对应的内建处理函数。只属于 v2 的内建（v2OnlyOps）在 v1 下不存在：
// v1 程序里的同名调用仍然按宿主调用处理，行为与引入前相同。
func (e *Executor) builtin(op string) (opHandler, bool) {
	handler, ok := builtinOps[op]
	if ok && v2OnlyOps[op] && e.Level() != capability.V2 {
		return nil, false
	}
	return handler, ok
}

// underlyingResolver 是宿主注册表可以实现的可选接口：按语义级别查询具名类型的底层类型名
// （*registry.Registry 实现它）。不实现的注册表没有具名类型身份。
type underlyingResolver interface {
	UnderlyingAt(level capability.Level, typeName string) (string, bool)
}

// mayBeNamed 报告类型名有没有可能是 descriptor 登记的具名类型：内建类型名与
// array<>、map<>、*T、func<>、chan<>、tuple<> 这些组合类型名本身不是具名类型。
func mayBeNamed(name string) bool {
	switch name {
	case "", types.TString, types.TBoolean, types.TInt, types.TUint,
		types.TInt8, types.TInt16, types.TInt32, types.TInt64,
		types.TUint8, types.TUint16, types.TUint32, types.TUint64,
		types.TFloat32, types.TFloat64, types.TBigInt, types.TBigDecimal,
		types.TNull, types.TError, types.TAny, types.TOut:
		return false
	}
	return !isCompositeTypeName(name) && !strings.HasPrefix(name, "tuple<") && !strings.HasPrefix(name, "*") &&
		!strings.HasPrefix(name, "__")
}

// isCompositeTypeName 是 array<T>、map<K,V> 形式的类型名（具名 slice、map 的底层类型）。
func isCompositeTypeName(name string) bool {
	return strings.HasPrefix(name, "array<") || strings.HasPrefix(name, "map<") ||
		strings.HasPrefix(name, "chan<") || types.IsFuncType(name)
}

// underlyingOf 返回具名类型 name 的底层类型名。v2 之外、没有注册表或 name 不是具名类型时返回 false。
func (e *Executor) underlyingOf(name string) (string, bool) {
	if e.Level() != capability.V2 || e.registry == nil || !mayBeNamed(name) {
		return "", false
	}
	r, ok := e.registry.(underlyingResolver)
	if !ok {
		return "", false
	}
	return r.UnderlyingAt(e.Level(), name)
}

// stripNamed 把具名类型的值还原成底层类型的值（同一个载体）；其他值原样返回。
func (e *Executor) stripNamed(v types.Value) types.Value {
	if under, ok := e.underlyingOf(v.TypeName()); ok {
		return types.NewValue(under, v.Go())
	}
	return v
}

// arrayCarrier 与 arrayCarrier（包级函数）相同，v2 下先还原具名 slice。
func (e *Executor) arrayCarrier(v types.Value) (reflect.Value, string, bool) {
	return arrayCarrier(e.Level(), e.stripNamed(v))
}

// stripOperands 还原运算的操作数。Go 要求两侧类型相同：有具名操作数时，所有操作数的类型名必须一致，
// 返回还原后的操作数与具名类型名（没有具名操作数时 name 为空）。类型名不一致时 name 是 mismatch。
func (e *Executor) stripOperands(vals []types.Value) (stripped []types.Value, name string, mismatch bool) {
	for i, v := range vals {
		under, ok := e.underlyingOf(v.TypeName())
		if !ok {
			continue
		}
		if stripped == nil {
			stripped = append([]types.Value(nil), vals...)
		}
		stripped[i] = types.NewValue(under, v.Go())
		name = v.TypeName()
	}
	if stripped == nil {
		return vals, "", false
	}
	for _, v := range vals {
		if v.TypeName() != name {
			return vals, "", true
		}
	}
	return stripped, name, false
}

// typeRetag 是 {"type.retag": [x, "T"]}：v2 的翻译对具名类型的转换、常量与零值以外的隐式转换产生，
// 把 x 的类型名换成 T（载体不变）。T 是具名类型时，x 必须是同一个底层类型的值；T 是内建类型或
// array<>、map<> 时，x 的底层类型必须与 T 相同。载体与底层类型不符时报 E_TYPE。
func typeRetag(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 2 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"type.retag expects (value, typeName), got %d args", len(c.Args)).WithPath(c.Path())
	}
	v, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	targetV, err := e.Eval(c.Args[1])
	if err != nil {
		return types.Value{}, err
	}
	target, ok := targetV.Go().(string)
	if !ok || target == "" {
		return types.Value{}, werr.New(werr.CodeType, "type.retag type name must be string").WithPath(c.Args[1].Path())
	}
	if v.TypeName() == target {
		return v, nil
	}
	have, want := e.underlyingName(v.TypeName()), e.underlyingName(target)
	if have != want && !(v.IsNull() || v.Go() == nil) {
		return types.Value{}, werr.Newf(werr.CodeType,
			"type.retag cannot change %s to %s", v.TypeName(), target).WithPath(c.Path())
	}
	return types.NewValue(target, v.Go()), nil
}

// underlyingName 是类型名的底层类型名：具名类型返回 descriptor 的底层类型，其余原样返回。
func (e *Executor) underlyingName(name string) string {
	if under, ok := e.underlyingOf(name); ok {
		return under
	}
	return name
}

// coerceAssign 是 Go 的可赋值性里随类型名变化的部分（v2）：slice、map 的具名类型与其底层类型
// （或同一个底层类型的另一个类型）之间可以隐式赋值，值带上目标类型名，例如 []string 的值存进
// Tags 类型的结构体字段、实参传给 Tags 类型的形参。基础类型之间没有隐式转换，原样返回。
func (e *Executor) coerceAssign(want string, v types.Value) types.Value {
	if e.Level() != capability.V2 || want == "" || want == types.TAny || v.TypeName() == want {
		return v
	}
	have := e.underlyingName(v.TypeName())
	target := e.underlyingName(want)
	if have == target && (strings.HasPrefix(have, "array<") || strings.HasPrefix(have, "map<")) {
		return types.NewValue(want, v.Go())
	}
	return v
}

// typeLanguageName 是 descriptor ID（或语言名）对应的语言类型名。
func (e *Executor) typeLanguageName(id string) string {
	if e.registry != nil && (mayBeNamed(id) || strings.Contains(id, "/")) {
		if d, ok := e.registry.Descriptor(id); ok && d.LanguageName != "" {
			return d.LanguageName
		}
	}
	return id
}

// valueMatches 是 type.assert、type.is 的类型匹配：v2 下具名类型的值只按类型名精确匹配，
// 不退回按载体的反射类型推断（Status("a") 不是 string）。
func (e *Executor) valueMatches(v types.Value, target string) bool {
	if e.Level() == capability.V2 {
		v = dynamicValue(e.Level(), v)
		if v.TypeName() == target {
			return true
		}
		if _, named := e.underlyingOf(v.TypeName()); named {
			return false
		}
	}
	return valueMatchesType(e.Level(), v, target)
}

// zeroAsserted 是 v, ok := x.(T) 失败时 v 的值：T 的零值。
func (e *Executor) zeroAsserted(target string) types.Value {
	if e.Level() == capability.V2 && e.registry != nil {
		if z, err := e.registryZero(target, ""); err == nil {
			return z
		}
	}
	return zeroAssertedValue(e.Level(), target)
}
