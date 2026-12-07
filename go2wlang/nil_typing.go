package go2wlang

import (
	"go/ast"
	gotypes "go/types"

	"github.com/donutnomad/wlang/capability"
)

// typedNil 是 wflang/v2 下 slice、map 类型的 nil 的翻译：nil 在赋值与变量声明的右侧、return、调用实参、
// 复合字面量的元素与字段、map 的值等位置被赋予 slice 或 map 类型时，翻译成该类型的零值（带元素类型名的
// nil 载体，与 var xs []T 相同，len 为 0，能 append、range，coll.nil 为 true）。通用翻译把 nil 译成
// 类型为 null 的值，赋给变量后变量的类型成了 null，append 与 range 报 E_TYPE。v1 不改（输出冻结）。
// 其他类型（指针、接口、函数、channel）的 nil 保持 null 字面量。
func (t *translator) typedNil(id *ast.Ident) (any, bool) {
	if t.level != capability.V2 || t.info == nil {
		return nil, false
	}
	target, ok := t.nilTargets()[id]
	if !ok || !isSliceOrMap(target) {
		return nil, false
	}
	name := t.valueTypeName(target)
	if name == "" {
		return nil, false
	}
	return zeroNode(name), true
}

// nilTargets 返回包里每个 nil 标识符被赋予的类型；只计算一次。
func (t *translator) nilTargets() map[*ast.Ident]gotypes.Type {
	if t.nilTypes != nil {
		return t.nilTypes
	}
	t.nilTypes = map[*ast.Ident]gotypes.Type{}
	for _, file := range t.files {
		var stack []ast.Node
		ast.Inspect(file, func(node ast.Node) bool {
			if node == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if id, ok := node.(*ast.Ident); ok && id.Name == "nil" && t.isNilExpr(id) && len(stack) > 0 {
				if target := t.nilContextType(id, stack); target != nil {
					t.nilTypes[id] = target
				}
			}
			stack = append(stack, node)
			return true
		})
	}
	return t.nilTypes
}

// nilContextType 返回 nil 在所处位置被赋予的类型：赋值与变量声明的左侧、return 对应的结果、实参对应的形参、
// 复合字面量的元素、字段或 map 值。其他位置返回 nil。stack 是 x 的祖先，最内层在末尾。
func (t *translator) nilContextType(x ast.Expr, stack []ast.Node) gotypes.Type {
	// 括号不改变 nil 的上下文：(nil) 与 nil 取同一个目标类型。
	for len(stack) > 0 {
		paren, ok := stack[len(stack)-1].(*ast.ParenExpr)
		if !ok {
			break
		}
		x, stack = paren, stack[:len(stack)-1]
	}
	if len(stack) == 0 {
		return nil
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.AssignStmt:
		if len(p.Lhs) == len(p.Rhs) {
			for i, rhs := range p.Rhs {
				if rhs == x {
					return t.info.TypeOf(p.Lhs[i])
				}
			}
		}
	case *ast.ValueSpec:
		if len(p.Names) == len(p.Values) {
			for i, value := range p.Values {
				if value == x {
					return t.info.TypeOf(p.Names[i])
				}
			}
		}
	case *ast.ReturnStmt:
		results := t.enclosingResults(stack)
		if results != nil && results.Len() == len(p.Results) {
			for i, result := range p.Results {
				if result == x {
					return results.At(i).Type()
				}
			}
		}
	case *ast.CallExpr:
		signature, ok := t.info.TypeOf(p.Fun).(*gotypes.Signature)
		if !ok {
			return nil
		}
		params := signature.Params()
		for i, arg := range p.Args {
			if arg != x {
				continue
			}
			if signature.Variadic() && i >= params.Len()-1 {
				last := params.At(params.Len() - 1).Type()
				if p.Ellipsis.IsValid() {
					return last
				}
				if slice, ok := last.Underlying().(*gotypes.Slice); ok {
					return slice.Elem()
				}
				return nil
			}
			if i < params.Len() {
				return params.At(i).Type()
			}
		}
	case *ast.CompositeLit:
		// 按位置的 struct 字面量按 x 在元素列表里的下标取字段。
		for i, elt := range p.Elts {
			if elt == x {
				return nilCompositeElem(t.info.TypeOf(p), "", i)
			}
		}
	case *ast.KeyValueExpr:
		if p.Value != x || len(stack) < 2 {
			return nil
		}
		lit, ok := stack[len(stack)-2].(*ast.CompositeLit)
		if !ok {
			return nil
		}
		field := ""
		if key, ok := p.Key.(*ast.Ident); ok {
			field = key.Name
		}
		return nilCompositeElem(t.info.TypeOf(lit), field, -1)
	}
	return nil
}

// enclosingResults 返回 return 所在函数（最内层的函数字面量或声明）的结果列表。
func (t *translator) enclosingResults(stack []ast.Node) *gotypes.Tuple {
	for i := len(stack) - 1; i >= 0; i-- {
		switch fn := stack[i].(type) {
		case *ast.FuncLit:
			if signature, ok := t.info.TypeOf(fn).(*gotypes.Signature); ok {
				return signature.Results()
			}
			return nil
		case *ast.FuncDecl:
			if object := t.info.Defs[fn.Name]; object != nil {
				if signature, ok := object.Type().(*gotypes.Signature); ok {
					return signature.Results()
				}
			}
			return nil
		}
	}
	return nil
}

// nilCompositeElem 返回复合字面量类型 typ 里元素的类型：slice、数组与 map 是元素类型，struct 是名为 field 的字段类型（field 为空时按位置 index）。
func nilCompositeElem(typ gotypes.Type, field string, index int) gotypes.Type {
	if typ == nil {
		return nil
	}
	switch current := typ.Underlying().(type) {
	case *gotypes.Slice:
		return current.Elem()
	case *gotypes.Array:
		return current.Elem()
	case *gotypes.Map:
		return current.Elem()
	case *gotypes.Struct:
		if field == "" && index >= 0 && index < current.NumFields() {
			return current.Field(index).Type()
		}
		for i := 0; i < current.NumFields(); i++ {
			if field != "" && current.Field(i).Name() == field {
				return current.Field(i).Type()
			}
		}
	case *gotypes.Pointer:
		return nilCompositeElem(current.Elem(), field, index)
	}
	return nil
}
