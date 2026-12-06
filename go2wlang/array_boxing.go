package go2wlang

import (
	"go/ast"
	"go/token"
	gotypes "go/types"

	"github.com/donutnomad/wlang/capability"
)

// rejectArrayBoxing 在 wflang/v2 下拒绝把定长数组装进接口。
//
// 定长数组 [N]T 与 slice 的语言类型名同为 array<T>（semantics.array-copy），runtime 的
// 「相同动态类型且不可比较则 panic」只能按类型名判断，两个定长数组经 any 比较时会被当成 slice
// 报 E_RUNTIME，而 Go 里它们可比较。装箱点翻译期可见静态类型，所以在这里拒绝。
// 只覆盖显式可见的装箱位置：赋值、var 声明、调用实参、显式转换、return、复合字面量元素、
// channel 发送、与接口的 ==。
func (t *translator) rejectArrayBoxing(root ast.Node) error {
	if t.level != capability.V2 || t.info == nil || root == nil {
		return nil
	}
	// sigs 与节点栈同步：每进入一个节点压一项，离开时弹出，函数节点的项是它的签名。
	var sigs []*gotypes.Signature
	var found error
	check := func(e ast.Expr, target gotypes.Type) {
		if found != nil || e == nil || target == nil || !gotypes.IsInterface(target) {
			return
		}
		src := t.info.TypeOf(e)
		if src == nil || gotypes.IsInterface(src) {
			return
		}
		if _, ok := underOf(src).(*gotypes.Array); ok {
			found = t.unsupported("syntax.array.interface-boxing", e,
				"fixed-size array "+src.String()+" converted to an interface",
				"use a slice, or keep the array inside a struct field")
		}
	}
	enclosing := func() *gotypes.Signature {
		for i := len(sigs) - 1; i >= 0; i-- {
			if sigs[i] != nil {
				return sigs[i]
			}
		}
		return nil
	}
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil {
			sigs = sigs[:len(sigs)-1]
			return true
		}
		if found != nil {
			return false
		}
		var sig *gotypes.Signature
		switch x := n.(type) {
		case *ast.FuncDecl:
			if obj, ok := t.info.Defs[x.Name].(*gotypes.Func); ok {
				sig, _ = obj.Type().(*gotypes.Signature)
			}
		case *ast.FuncLit:
			sig, _ = t.info.TypeOf(x).(*gotypes.Signature)
		case *ast.AssignStmt:
			if len(x.Lhs) == len(x.Rhs) {
				for i := range x.Rhs {
					if x.Tok == token.ASSIGN || x.Tok == token.DEFINE {
						check(x.Rhs[i], t.info.TypeOf(x.Lhs[i]))
					}
				}
			}
		case *ast.ValueSpec:
			if x.Type != nil && len(x.Names) == len(x.Values) {
				for _, v := range x.Values {
					check(v, t.info.TypeOf(x.Type))
				}
			}
		case *ast.CallExpr:
			if tv, ok := t.info.Types[x.Fun]; ok && tv.IsType() {
				if len(x.Args) == 1 {
					check(x.Args[0], tv.Type)
				}
				break
			}
			sig, _ := underOf(t.info.TypeOf(x.Fun)).(*gotypes.Signature)
			if sig == nil || x.Ellipsis.IsValid() {
				break
			}
			for i, arg := range x.Args {
				params := sig.Params()
				switch {
				case i < params.Len()-1 || (i < params.Len() && !sig.Variadic()):
					check(arg, params.At(i).Type())
				case sig.Variadic() && params.Len() > 0:
					if s, ok := params.At(params.Len() - 1).Type().(*gotypes.Slice); ok {
						check(arg, s.Elem())
					}
				}
			}
		case *ast.ReturnStmt:
			if cur := enclosing(); cur != nil {
				res := cur.Results()
				if res.Len() == len(x.Results) {
					for i, r := range x.Results {
						check(r, res.At(i).Type())
					}
				}
			}
		case *ast.CompositeLit:
			switch u := underOf(t.info.TypeOf(x)).(type) {
			case *gotypes.Slice:
				t.checkElems(x, u.Elem(), u.Elem(), check)
			case *gotypes.Array:
				t.checkElems(x, u.Elem(), u.Elem(), check)
			case *gotypes.Map:
				t.checkElems(x, u.Key(), u.Elem(), check)
			case *gotypes.Struct:
				for i, el := range x.Elts {
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						if id, ok := kv.Key.(*ast.Ident); ok {
							for j := 0; j < u.NumFields(); j++ {
								if u.Field(j).Name() == id.Name {
									check(kv.Value, u.Field(j).Type())
								}
							}
						}
					} else if i < u.NumFields() {
						check(el, u.Field(i).Type())
					}
				}
			}
		case *ast.SendStmt:
			if ch, ok := underOf(t.info.TypeOf(x.Chan)).(*gotypes.Chan); ok {
				check(x.Value, ch.Elem())
			}
		case *ast.BinaryExpr:
			if x.Op == token.EQL || x.Op == token.NEQ {
				check(x.X, t.info.TypeOf(x.Y))
				check(x.Y, t.info.TypeOf(x.X))
			}
		}
		sigs = append(sigs, sig)
		return true
	})
	return found
}

// checkElems 检查复合字面量的元素（map 时 key 与 value 分别按各自类型）。
func (t *translator) checkElems(x *ast.CompositeLit, key, elem gotypes.Type, check func(ast.Expr, gotypes.Type)) {
	for _, el := range x.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			if _, isMap := underOf(t.info.TypeOf(x)).(*gotypes.Map); isMap {
				check(kv.Key, key)
			}
			check(kv.Value, elem)
			continue
		}
		check(el, elem)
	}
}

// underOf 返回类型的底层类型；类型信息缺失（nil）时返回 nil。
func underOf(typ gotypes.Type) gotypes.Type {
	if typ == nil {
		return nil
	}
	return gotypes.Unalias(typ).Underlying()
}
