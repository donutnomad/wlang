package registry

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/types"
)

func intTypeRegistry(t *testing.T) *Registry {
	t.Helper()
	r := New()
	err := r.BindGoPackage("p", PackageSpec{Functions: []FuncSpec{
		{GoName: "Inc", Impl: func(n int) int { return n + 1 }},
		{GoName: "Pair", Impl: func(n int, u uint) (int, uint) { return n, u }},
		{GoName: "Wide", Impl: func(n int64) int64 { return n }},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var pkgP = types.NewValue("__pkg__", struct{ Name string }{"p"})

// 宿主函数的 int、uint 参数与结果在 v2 下是独立的 int、uint 类型，v1 的 int 结果是 int64。
func TestHostFunctionIntMappingByLevel(t *testing.T) {
	r := intTypeRegistry(t)
	ctx := context.Background()
	v1, err := r.Invoke(ctx, "Inc", pkgP, []types.Value{types.NewValue(types.TInt64, int64(1))}, "")
	if err != nil || v1.TypeName() != types.TInt64 || v1.Go() != int64(2) {
		t.Fatalf("v1 Inc = %s %#v %v", v1.TypeName(), v1.Go(), err)
	}
	v2, err := r.InvokeAt(ctx, capability.V2, "Inc", pkgP, []types.Value{types.NewValue(types.TInt, 1)}, "")
	if err != nil || v2.TypeName() != types.TInt || v2.Go() != 2 {
		t.Fatalf("v2 Inc = %s %#v %v", v2.TypeName(), v2.Go(), err)
	}
	pair, err := r.InvokeAt(ctx, capability.V2, "Pair", pkgP, []types.Value{types.NewValue(types.TInt, -1), types.NewValue(types.TUint, uint(7))}, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := pair.TypeName(); got != "tuple<int,uint>" {
		t.Fatalf("v2 Pair type = %s", got)
	}
	wide, err := r.InvokeAt(ctx, capability.V2, "Wide", pkgP, []types.Value{types.NewValue(types.TInt64, int64(5))}, "")
	if err != nil || wide.TypeName() != types.TInt64 {
		t.Fatalf("v2 Wide = %s %v", wide.TypeName(), err)
	}
}

// 类型图可以引用 int、uint：v2 接受并按 int 解码，v1 仍报未定义（冻结）；JSON 编码两级相同。
func TestDescriptorsIntByLevel(t *testing.T) {
	graph := map[string]types.TypeDescriptor{
		"p.Box": {ID: "p.Box", LanguageName: "p.Box", Kind: types.TypeKindRecord, Fields: []types.FieldDescriptor{
			{GoName: "N", JSONName: "n", TypeID: "int"},
			{GoName: "U", JSONName: "u", TypeID: "uint"},
		}},
		"[]int": {ID: "[]int", LanguageName: "array<int>", Kind: types.TypeKindSlice, Elem: "int"},
	}
	if err := New().BindDescriptors(graph); err == nil {
		t.Fatal("v1 must reject descriptors that reference int")
	}
	r := New()
	if err := r.BindDescriptorsAt(capability.V2, graph); err != nil {
		t.Fatal(err)
	}
	v, err := r.DecodeJSONValueAt(capability.V2, "p.Box", json.RawMessage(`{"n":-3,"u":4}`))
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := types.AsRecord(v)
	n, _ := rec.Field("N")
	u, _ := rec.Field("U")
	if n.TypeName() != types.TInt || n.Go() != -3 || u.TypeName() != types.TUint || u.Go() != uint(4) {
		t.Fatalf("decoded N=%s %#v U=%s %#v", n.TypeName(), n.Go(), u.TypeName(), u.Go())
	}
	raw, err := r.EncodeJSONValueAt(capability.V2, v)
	if err != nil || string(raw) != `{"n":-3,"u":4}` {
		t.Fatalf("encode = %s, %v", raw, err)
	}
	zero, err := r.ZeroValueAt(capability.V2, "p.Box", "")
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := types.AsRecord(zero)
	zn, _ := zr.Field("N")
	if zn.TypeName() != types.TInt || zn.Go() != 0 {
		t.Fatalf("zero N = %s %#v", zn.TypeName(), zn.Go())
	}
	if _, err := r.ZeroValue("int", ""); err == nil {
		t.Fatal("v1 has no int zero value")
	}
	if z, err := r.ZeroValueAt(capability.V2, "int", ""); err != nil || z.Go() != 0 {
		t.Fatalf("v2 int zero = %#v, %v", z.Go(), err)
	}
}

// 绑定的 Go 符号（常量）在 v2 下按 int 包装，v1 是 int64。
func TestSymbolIntByLevel(t *testing.T) {
	r := New()
	if err := r.BindSymbol("p.Limit", 10); err != nil {
		t.Fatal(err)
	}
	v1, _ := r.ResolveSymbol("p.Limit", "")
	v2, err := r.ResolveSymbolAt(capability.V2, "p.Limit", "")
	if err != nil || v1.TypeName() != types.TInt64 || v2.TypeName() != types.TInt || v2.Go() != 10 {
		t.Fatalf("v1 %s, v2 %s %#v %v", v1.TypeName(), v2.TypeName(), v2.Go(), err)
	}
}
