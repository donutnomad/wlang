package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/donutnomad/wlang/ast"
	"github.com/donutnomad/wlang/compiler"
	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/registry"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/types"
)

func TestEqualValuesV2PointerCells(t *testing.T) {
	one, two := int64(1), int64(1)
	p := types.NewValue("*int64", &one)
	pAlias := types.NewValue("*int64", &one)
	q := types.NewValue("*int64", &two)
	null, _ := types.NewNull()
	typedNil := types.NewValue("*int64", (*int64)(nil))
	untypedNil := types.NewValue("*int64", nil)

	rec := func(name string, fields map[string]types.Value) types.Value { return types.NewRecord(name, fields) }
	holderPP := rec("p.Holder", map[string]types.Value{"P": p})
	holderPP2 := rec("p.Holder", map[string]types.Value{"P": pAlias})
	holderPQ := rec("p.Holder", map[string]types.Value{"P": q})
	bagA := rec("p.Bag", map[string]types.Value{"N": types.NewValue(types.TInt64, int64(1))})
	bagB := rec("p.Bag", map[string]types.Value{"N": types.NewValue(types.TInt64, int64(1))})
	ptrA := types.NewValue("*p.Bag", bagA.Go())
	ptrA2 := types.NewValue("*p.Bag", bagA.Go())
	ptrB := types.NewValue("*p.Bag", bagB.Go())

	cases := []struct {
		name   string
		a, b   types.Value
		v1, v2 bool
	}{
		{"same cell", p, pAlias, true, true},
		{"distinct cells, same content", p, q, true, false},
		// 静态指针类型与 nil 比较；any 里的带类型 nil 与 nil 比较由 go2wlang 翻译成 iface.nil。
		{"typed nil pointer equals null", typedNil, null, false, true},
		{"nil pointers of different types", untypedNil, types.NewValue("*string", nil), true, false},
		{"nil pointer equals nil pointer", untypedNil, typedNil, false, true},
		{"nil pointer vs cell", untypedNil, p, false, false},
		{"struct values holding the same cell", holderPP, holderPP2, true, true},
		{"struct values holding distinct cells", holderPP, holderPQ, true, false},
		{"struct values compare by content", bagA, bagB, true, true},
		{"struct pointers to one record", ptrA, ptrA2, true, true},
		{"struct pointers to equal records", ptrA, ptrB, true, false},
	}
	for _, tc := range cases {
		if got, _ := equalAt(capability.V1, tc.a, tc.b); got != tc.v1 {
			t.Errorf("%s: v1 = %v, want %v", tc.name, got, tc.v1)
		}
		if got, _ := equalAt(capability.V2, tc.a, tc.b); got != tc.v2 {
			t.Errorf("%s: v2 = %v, want %v", tc.name, got, tc.v2)
		}
	}
}

func TestNilPointerZeroOnlyAtV2(t *testing.T) {
	if _, ok := nilPointerZero(capability.V1, "*int64"); ok {
		t.Fatal("v1 got a *int64 zero")
	}
	v, ok := nilPointerZero(capability.V2, "*int64")
	if !ok || v.TypeName() != "*int64" || v.Go() != nil {
		t.Fatalf("v2 zero = %v %v", v, ok)
	}
	if _, ok := nilPointerZero(capability.V2, "*p.Bag"); ok {
		t.Fatal("struct pointer zero must come from the registry")
	}
}

// 结构体值里指向结构体的指针字段按地址比较；字段别名不参与 v2 比较；自环结构体比较不递归。
func TestEqualValuesV2RecordFields(t *testing.T) {
	bag := func() types.Value {
		return types.NewRecord("p.Bag", map[string]types.Value{"N": types.NewValue(types.TInt64, int64(1))})
	}
	b1, b2 := bag(), bag()
	holder := func(p types.Value) types.Value {
		return types.NewRecord("p.Holder", map[string]types.Value{"P": types.NewValue("*p.Bag", p.Go())})
	}
	if mustEqualAt(t, capability.V2, holder(b1), holder(b2)) {
		t.Fatal("v2: holders of distinct struct pointers are equal")
	}
	if !mustEqualAt(t, capability.V2, holder(b1), holder(b1)) {
		t.Fatal("v2: holders of one struct pointer differ")
	}
	if !mustEqualAt(t, capability.V1, holder(b1), holder(b2)) {
		t.Fatal("v1 frozen result changed")
	}

	plain := types.NewRecord("p.Plain", map[string]types.Value{"N": types.NewValue(types.TInt64, int64(3))})
	aliased := types.NewRecordWithAliases("p.Plain", map[string]types.Value{"N": types.NewValue(types.TInt64, int64(3))}, map[string]string{"n": "N"})
	if !mustEqualAt(t, capability.V2, plain, aliased) {
		t.Fatal("v2: field aliases take part in comparison")
	}

	loop := func() types.Value {
		node := types.NewRecord("p.Node", map[string]types.Value{"Next": types.NewValue("*p.Node", nil)})
		rec := node.Go().(*types.Record)
		rec.SetField("Next", types.NewValue("*p.Node", rec))
		return node
	}
	l1, l2 := loop(), loop()
	if mustEqualAt(t, capability.V2, l1, l2) {
		t.Fatal("v2: distinct self-referencing records are equal")
	}
	if !mustEqualAt(t, capability.V2, l1, l1) {
		t.Fatal("v2: a self-referencing record differs from itself")
	}
}

func mustEqualAt(t *testing.T, level capability.Level, a, b types.Value) bool {
	t.Helper()
	eq, err := equalAt(level, a, b)
	if err != nil {
		t.Fatalf("equalAt: %v", err)
	}
	return eq
}

// v2 下指针类型名的值 carrier 不是 Go 指针（宿主用 v1 解码了 v2 载荷）时报 E_TYPE，
// 不静默按内容比较；v1 照旧按内容比较。
func TestV2NonCellPointerIsAnError(t *testing.T) {
	a := types.NewValue("*int64", int64(3))
	b := types.NewValue("*int64", int64(3))
	if eq, err := equalAt(capability.V1, a, b); err != nil || !eq {
		t.Fatalf("v1 = %v, %v", eq, err)
	}
	_, err := equalAt(capability.V2, a, b)
	var le *werr.LangError
	if !errors.As(err, &le) || le.Code != werr.CodeType || !strings.Contains(le.Message, "DecodeJSONValueAt") {
		t.Fatalf("v2 err = %v", err)
	}
	holder := func(v types.Value) types.Value {
		return types.NewRecord("p.Holder", map[string]types.Value{"P": v})
	}
	if _, err := equalAt(capability.V2, holder(a), holder(b)); err == nil {
		t.Fatal("v2: non-cell pointer inside a struct compared silently")
	}
}

// match 的比较错误带 case 的路径。
func TestV2MatchComparisonErrorHasPath(t *testing.T) {
	scope := NewScope()
	scope.LetReadOnly("p", types.NewValue("*int64", int64(3)))
	prog, err := compiler.ParseProgram([]byte(`{"lang":"wflang/v2","program":[{"match":{"value":{"var":"p"},"cases":[{"when":{"var":"p"},"do":[{"return":{"literal":{"type":"int64","value":"1"}}}]}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewExecutor(context.Background(), scope, nil, nil, Budget{}).RunProgram(prog)
	var le *werr.LangError
	if !errors.As(err, &le) || le.Code != werr.CodeType || !strings.Contains(le.Path, "when") {
		t.Fatalf("err = %v (path %q)", err, func() string {
			if le != nil {
				return le.Path
			}
			return ""
		}())
	}
}

// iface.eq 的直接表测试：无类型 nil 只等于无类型 nil；带类型的 nil（指针、slice、具名 slice）
// 与无类型 nil 不等，类型不同的 nil 之间不等。
func TestIfaceEqTable(t *testing.T) {
	reg := registry.New()
	if err := reg.BindDescriptors(map[string]types.TypeDescriptor{
		"p.Items":  {ID: "p.Items", LanguageName: "p.Items", Kind: types.TypeKindAlias, Underlying: "[]string"},
		"[]string": {ID: "[]string", LanguageName: "array<string>", Kind: types.TypeKindSlice, Elem: "string"},
	}); err != nil {
		t.Fatal(err)
	}
	null, _ := types.NewNull()
	untyped := types.NewValue(types.TAny, nil)
	nilIntPtr := types.NewValue("*int64", nil)
	nilStrPtr := types.NewValue("*string", nil)
	nilSlice := types.NewNilArray(types.TString)
	namedNil := types.NewValue("p.Items", nil)
	one := types.NewValue(types.TInt64, int64(1))
	cases := []struct {
		name string
		a, b types.Value
		want bool
	}{
		{"untyped nil vs untyped nil", untyped, null, true},
		{"typed nil vs untyped nil", nilIntPtr, untyped, false},
		{"untyped nil vs typed nil", null, nilIntPtr, false},
		{"same typed nil", nilIntPtr, types.NewValue("*int64", nil), true},
		{"different typed nils", nilIntPtr, nilStrPtr, false},
		{"nil slice vs untyped nil", nilSlice, untyped, false},
		{"named nil slice vs untyped nil", namedNil, untyped, false},
		{"named nil slice vs nil slice", namedNil, nilSlice, false},
		{"untyped nil vs value", untyped, one, false},
		{"equal values", one, types.NewValue(types.TInt64, int64(1)), true},
	}
	// 同一个具名 slice 类型的两个 nil 经 any 比较：Go panic（动态类型不可比较），与 nil 值无关。
	t.Run("named nil slice vs same panics", func(t *testing.T) {
		scope := NewScope()
		scope.LetReadOnly("a", namedNil)
		scope.LetReadOnly("b", types.NewValue("p.Items", nil))
		e := NewExecutor(context.Background(), scope, reg, nil, Budget{})
		e.SetLevel(capability.V2)
		_, err := ifaceEq(e, &ast.Call{Op: "iface.eq", Args: []ast.Node{&ast.Var{Name: "a"}, &ast.Var{Name: "b"}}})
		if err == nil || !strings.Contains(err.Error(), "comparing uncomparable type p.Items") {
			t.Fatalf("err = %v", err)
		}
	})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scope := NewScope()
			scope.LetReadOnly("a", tc.a)
			scope.LetReadOnly("b", tc.b)
			e := NewExecutor(context.Background(), scope, reg, nil, Budget{})
			e.SetLevel(capability.V2)
			got, err := ifaceEq(e, &ast.Call{Op: "iface.eq", Args: []ast.Node{&ast.Var{Name: "a"}, &ast.Var{Name: "b"}}})
			if err != nil || got.Go() != tc.want {
				t.Fatalf("iface.eq = %#v, %v; want %v", got.Go(), err, tc.want)
			}
		})
	}
}
