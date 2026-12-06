package registry

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/types"
)

type leakyHolder struct{ V any }

func boxBoundaryRegistry(t *testing.T) *Registry {
	t.Helper()
	r := anyBoxRegistry(t)
	err := r.BindGoPackage("p", PackageSpec{Functions: []FuncSpec{
		{GoName: "Elems", Impl: func(xs []any) []any { return xs }},
		{GoName: "Entry", Impl: func(m map[string]any) any { return m["k"] }},
		{GoName: "MutSlice", Impl: func(xs []any) int { xs[0] = int64(99); return len(xs) }},
		{GoName: "MutMap", Impl: func(m map[string]any) int { m["k"] = int64(99); m["new"] = int64(1); return len(m) }},
		{GoName: "Raw", Impl: func(x any) any { return x }},
		{GoName: "Hold", Impl: func(h leakyHolder) any { return h.V }},
		{GoName: "Lang", Impl: func(v types.Value) string { return v.TypeName() }},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func invokeP(r *Registry, level capability.Level, op string, arg types.Value) (types.Value, error) {
	return r.InvokeAt(context.Background(), level, op, pkgP, []types.Value{arg}, "")
}

func boxedElems() types.Value {
	return types.NewValue("array<any>", []any{
		types.NewValue("p.Status", "a"),
		types.NewValue("map<string,any>", map[string]any{"k": types.NewValue(types.TInt64, int64(3))}),
	})
}

// v2 下宿主函数收到的参数自动拆箱：[]any、map[string]any 的元素是裸值。
func TestHostArgsAreUnboxedAtV2(t *testing.T) {
	r := boxBoundaryRegistry(t)
	got, err := invokeP(r, capability.V2, "Elems", boxedElems())
	if err != nil {
		t.Fatal(err)
	}
	// 宿主返回的是裸载体，结果里没有装箱值。
	if want := []any{"a", map[string]any{"k": int64(3)}}; !reflect.DeepEqual(got.Go(), want) {
		t.Fatalf("Elems = %#v, want %#v", got.Go(), want)
	}
	m := types.NewValue("map<string,any>", map[string]any{"k": types.NewValue(types.TInt64, int64(3))})
	if got, err := invokeP(r, capability.V2, "Entry", m); err != nil || got.Go() != int64(3) {
		t.Fatalf("Entry = %#v %v", got.Go(), err)
	}
	if got, err := invokeP(r, capability.V2, "Raw", boxedElems()); err != nil || !reflect.DeepEqual(got.Go(), []any{"a", map[string]any{"k": int64(3)}}) {
		t.Fatalf("Raw = %#v %v", got.Go(), err)
	}
	// 宿主参数声明为 types.Value 时原样接收。
	if got, err := invokeP(r, capability.V2, "Lang", boxedElems()); err != nil || got.Go() != "array<any>" {
		t.Fatalf("Lang = %#v %v", got.Go(), err)
	}
}

// record 的 any 字段里装箱的容器传给宿主的 any 参数：宿主拿到拆箱后的 record。
func TestHostArgRecordFieldsAreUnboxedAtV2(t *testing.T) {
	r := boxBoundaryRegistry(t)
	doc := types.NewRecord("p.Doc", map[string]types.Value{
		"Meta":  types.NewValue(types.TAny, []any{types.NewValue(types.TInt64, int64(1))}),
		"Count": types.NewValue(types.TInt64, int64(2)),
	})
	got, err := invokeP(r, capability.V2, "Raw", doc)
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := got.Go().(*types.Record)
	if !ok {
		t.Fatalf("Raw returned %T", got.Go())
	}
	if meta, _ := rec.Field("Meta"); !reflect.DeepEqual(meta.Go(), []any{int64(1)}) {
		t.Fatalf("record field still boxed: %#v", meta.Go())
	}
}

// 防漏断言：拆箱之后参数里仍有 types.Value 时 v2 报 E_TYPE 带路径；v1 不检查（冻结）。
func TestBoxedLeakAssertionAtV2(t *testing.T) {
	r := boxBoundaryRegistry(t)
	leaky := types.NewValue("p.Holder", leakyHolder{V: types.NewValue(types.TInt64, int64(1))})
	_, err := invokeP(r, capability.V2, "Hold", leaky)
	if err == nil || !strings.Contains(err.Error(), "boxed language value reached a host parameter at .V") {
		t.Fatalf("v2 err = %v", err)
	}
	if _, err := invokeP(r, capability.V1, "Hold", leaky); err != nil {
		t.Fatalf("v1 must not assert: %v", err)
	}
}

// ExportGo 按 descriptor 导出纯 Go 值：record 变成 map，装箱的 any 还原，数字保持 Go 类型。
func TestExportGo(t *testing.T) {
	r := boxBoundaryRegistry(t)
	doc := types.NewRecord("p.Doc", map[string]types.Value{
		"Meta": types.NewValue(types.TAny, []any{
			types.NewValue("p.Status", "a"), types.NewValue(types.TInt64, int64(1)),
			types.NewValue("map<string,any>", map[string]any{"k": types.NewValue(types.TBoolean, true)}),
		}),
		"Count": types.NewValue(types.TInt64, int64(2)),
	})
	got, err := r.ExportGo(capability.V2, doc)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"meta":  []any{"a", int64(1), map[string]any{"k": true}},
		"count": int64(2),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExportGo = %#v, want %#v", got, want)
	}
	if got, err := r.ExportGo(capability.V2, boxedElems()); err != nil ||
		!reflect.DeepEqual(got, []any{"a", map[string]any{"k": int64(3)}}) {
		t.Fatalf("ExportGo array = %#v %v", got, err)
	}
	// 没有 descriptor 的类型等于 Unbox；null 与 error 的处理。
	tuple := types.NewTuple(types.NewValue(types.TInt64, int64(1)))
	if got, err := r.ExportGo(capability.V2, tuple); err != nil || !reflect.DeepEqual(got, []any{int64(1)}) {
		t.Fatalf("ExportGo tuple = %#v %v", got, err)
	}
	null, _ := types.NewNull()
	if got, err := r.ExportGo(capability.V2, null); err != nil || got != nil {
		t.Fatalf("ExportGo null = %#v %v", got, err)
	}
}

type privateState struct {
	scope any // 未导出：宿主私有状态，持有 types.Value 也不算泄漏
	Pub   any
}

func TestBoxedLeakSkipsUnexportedFields(t *testing.T) {
	boxed := types.NewValue(types.TInt, int64(1))
	if p, ok := boxedLeak(reflect.ValueOf(&privateState{scope: boxed})); ok {
		t.Fatalf("未导出字段不应报泄漏: %s", p)
	}
	if _, ok := boxedLeak(reflect.ValueOf(&privateState{Pub: boxed})); !ok {
		t.Fatal("导出字段里的装箱值应报泄漏")
	}
}

// v2 宿主参数是快照：宿主对含 any 槽位的容器参数的修改不回写程序，不论容器里有没有装箱元素。
func TestHostArgContainersAreSnapshotsAtV2(t *testing.T) {
	r := boxBoundaryRegistry(t)
	for _, boxed := range []bool{true, false} {
		elem := any(int64(1))
		if boxed {
			elem = types.NewValue(types.TInt64, int64(1))
		}
		xs := []any{elem, elem}
		if _, err := invokeP(r, capability.V2, "MutSlice", types.NewValue("array<any>", xs)); err != nil {
			t.Fatal(err)
		}
		if xs[0] != elem {
			t.Fatalf("boxed=%v: slice param written back: %#v", boxed, xs)
		}
		m := map[string]any{"k": elem}
		if _, err := invokeP(r, capability.V2, "MutMap", types.NewValue("map<string,any>", m)); err != nil {
			t.Fatal(err)
		}
		if len(m) != 1 || m["k"] != elem {
			t.Fatalf("boxed=%v: map param written back: %#v", boxed, m)
		}
		empty := map[string]any{}
		if _, err := invokeP(r, capability.V2, "MutMap", types.NewValue("map<string,any>", empty)); err != nil {
			t.Fatal(err)
		}
		if len(empty) != 0 {
			t.Fatalf("boxed=%v: empty map param written back: %#v", boxed, empty)
		}
	}
	// v1 不变：宿主参数是原载体，修改回写（冻结）。
	xs := []any{int64(1)}
	if _, err := invokeP(r, capability.V1, "MutSlice", types.NewValue("array<any>", xs)); err != nil {
		t.Fatal(err)
	}
	if xs[0] != int64(99) {
		t.Fatalf("v1 slice param must stay aliased: %#v", xs)
	}
}

// map<K,any> 的非 string 键、嵌套容器、具名 []any 形态，v2 传宿主前同样拆箱。
func TestHostArgOtherAnyShapesAreUnboxedAtV2(t *testing.T) {
	r := boxBoundaryRegistry(t)
	one := types.NewValue(types.TInt64, int64(1))
	got, err := invokeP(r, capability.V2, "Raw", types.NewValue("map<int64,any>", map[int64]any{7: one}))
	if err != nil || !reflect.DeepEqual(got.Go(), map[int64]any{7: int64(1)}) {
		t.Fatalf("map[int64]any = %#v %v", got.Go(), err)
	}
	got, err = invokeP(r, capability.V2, "Raw", types.NewValue("array<array<any>>", [][]any{{one}}))
	if err != nil || !reflect.DeepEqual(got.Go(), [][]any{{int64(1)}}) {
		t.Fatalf("[][]any = %#v %v", got.Go(), err)
	}
}
