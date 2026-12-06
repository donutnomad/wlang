package go2wlang

import (
	"go/ast"
	gotypes "go/types"

	"github.com/donutnomad/wlang/capability"
)

// 本文件是 wflang/v2 的具名类型身份（semantics.named-type-identity）：程序自己声明的具名基础类型与
// 具名 slice、map（type Status string、type Tags []string）的转换、字面量、常量、零值与隐式赋值
// 生成带具名类型名的值，runtime 据此区分 Status 与 string。v1 不进入本文件的任何路径。
//
// 保留具名身份的类型必须有 descriptor（t.descriptorNames）：descriptor 由程序里出现的、本包或非宿主
// 非标准库包声明的具名类型生成；time.Duration 这类宿主、标准库的具名类型没有 descriptor，仍按底层类型表示。

// namedIdentity 返回 typ 的语言类型名，当 v2 保留 typ 的具名身份时。
func (t *translator) namedIdentity(typ gotypes.Type) (string, bool) {
	if t.level != capability.V2 || t.info == nil || typ == nil {
		return "", false
	}
	named, ok := gotypes.Unalias(typ).(*gotypes.Named)
	if !ok {
		return "", false
	}
	switch under := named.Underlying().(type) {
	case *gotypes.Basic:
		if basicLiteralTypeAt(t.level, under) == "" || under.Info()&gotypes.IsUntyped != 0 {
			return "", false
		}
	case *gotypes.Slice, *gotypes.Map:
	default:
		return "", false
	}
	name := t.languageTypeName(named)
	if name == "" || !t.descriptorNames[name] {
		return "", false
	}
	return name, true
}

// namedIdentityOf 是表达式（或类型表达式）e 的具名身份。
func (t *translator) namedIdentityOf(e ast.Expr) (string, bool) {
	if t.level != capability.V2 || t.info == nil {
		return "", false
	}
	return t.namedIdentity(t.info.TypeOf(e))
}

// retagNode 是 {"type.retag": [node, name]}：值不变，类型名换成 name。
func retagNode(node any, name string) any {
	return map[string]any{"type.retag": []any{node, lit("string", name)}}
}

// withIdentity 给 node 带上 typ 的具名类型名（typ 保留具名身份时）。
func (t *translator) withIdentity(node any, typ gotypes.Type) any {
	if name, ok := t.namedIdentity(typ); ok {
		return retagNode(node, name)
	}
	return node
}

// plainTypeName 是去掉具名身份后值的类型名：基础类型是 WLang 标量名，slice、map 是 array<T>、map<K,V>。
func (t *translator) plainTypeName(typ gotypes.Type) string {
	switch under := gotypes.Unalias(typ).Underlying().(type) {
	case *gotypes.Basic:
		return basicLiteralTypeAt(t.level, under)
	case *gotypes.Slice, *gotypes.Map:
		return t.languageTypeName(under)
	}
	return ""
}

// valueTypeName 是 typ 的值在 runtime 里带的类型名：保留具名身份的类型是具名类型名，否则是 plainTypeName。
func (t *translator) valueTypeName(typ gotypes.Type) string {
	if name, ok := t.namedIdentity(typ); ok {
		return name
	}
	return t.plainTypeName(typ)
}

// namedConversion 翻译涉及具名身份的转换 T(x)。handled 为 false 时由通用的转换翻译处理。
//   - 底层类型相同（string 与 Status、Status 与 Other、[]string 与 Tags）：只换类型名，type.retag。
//   - 数值之间（float64 与 Priority）：num.convert 到目标的底层类型，目标是具名类型时再 type.retag。
func (t *translator) namedConversion(call *ast.CallExpr, target gotypes.Type) (node any, handled bool, err error) {
	if t.level != capability.V2 || len(call.Args) != 1 || gotypes.IsInterface(target) {
		return nil, false, nil
	}
	arg := call.Args[0]
	source := t.info.TypeOf(arg)
	if source == nil || source == gotypes.Typ[gotypes.Invalid] {
		return nil, false, nil
	}
	_, targetNamed := t.namedIdentity(target)
	_, sourceNamed := t.namedIdentity(source)
	if !targetNamed && !sourceNamed {
		return nil, false, nil
	}
	srcPlain, tgtPlain := t.plainTypeName(source), t.plainTypeName(target)
	if srcPlain == "" || tgtPlain == "" {
		return nil, false, nil
	}
	x, err := t.expr(arg)
	if err != nil {
		return nil, true, err
	}
	final := t.valueTypeName(target)
	if srcPlain == tgtPlain {
		if t.valueTypeName(source) == final {
			return x, true, nil
		}
		return retagNode(x, final), true, nil
	}
	to, ok := numericConversionTarget(t.level, source, target)
	if !ok {
		return nil, false, nil
	}
	out := any(map[string]any{"num.convert": []any{x, lit("string", to)}})
	if final != to {
		out = retagNode(out, final)
	}
	return out, true, nil
}

// typedConstant 是常量 value（"1"、"0"）在 e 的类型下的字面量：具名类型带具名类型名。
func (t *translator) typedConstant(e ast.Expr, value string) any {
	typ := t.scalarType(e)
	if typ == "" {
		typ = t.defaultIntType()
	}
	literal := lit(typ, value)
	if name, ok := t.namedIdentityOf(e); ok {
		return retagNode(literal, name)
	}
	return literal
}

// declaredType 是 var 声明显式写出的类型（没有写类型时为 nil）。
func (t *translator) declaredType(vs *ast.ValueSpec) gotypes.Type {
	if vs.Type == nil || t.info == nil {
		return nil
	}
	return t.info.TypeOf(vs.Type)
}

// exprAs 翻译 e，并按 Go 的可赋值性转成 dst：slice、map 的具名类型与其底层类型（或同一个底层类型的
// 另一个类型）之间可以隐式赋值，值带上 dst 的类型名（[]string 的值赋给 Names 类型的变量）。
// 基础类型之间没有隐式转换，无类型常量在 constantLiteral 里已经带上具名类型。
func (t *translator) exprAs(e ast.Expr, dst gotypes.Type) (any, error) {
	node, err := t.expr(e)
	if err != nil || t.level != capability.V2 || t.info == nil || dst == nil {
		return node, err
	}
	src := t.info.TypeOf(e)
	if src == nil || gotypes.IsInterface(dst) || gotypes.Identical(src, dst) {
		return node, nil
	}
	if t.isNilExpr(e) {
		// var t Names = nil：具名 slice、map 的 nil 带具名类型名（装进 any 后不等于 nil）。
		if name, ok := t.namedIdentity(dst); ok {
			return zeroNode(name), nil
		}
		return node, nil
	}
	su, du := gotypes.Unalias(src).Underlying(), gotypes.Unalias(dst).Underlying()
	_, sliceDst := du.(*gotypes.Slice)
	_, mapDst := du.(*gotypes.Map)
	if !(sliceDst || mapDst) || !gotypes.Identical(su, du) {
		return node, nil
	}
	name := t.valueTypeName(dst)
	if name == "" || t.valueTypeName(src) == name {
		return node, nil
	}
	return retagNode(node, name), nil
}
