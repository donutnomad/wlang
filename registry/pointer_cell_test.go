package registry

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/types"
)

// v2 下指向非结构体的指针解码成真实的指针单元；v1 解码成指向的值（冻结）。编码两级相同。
func TestDecodePointerCellByLevel(t *testing.T) {
	r := New()
	if err := r.BindDescriptors(map[string]types.TypeDescriptor{
		"*int64":    {ID: "*int64", LanguageName: "*int64", Kind: types.TypeKindPointer, Elem: "int64"},
		"[]string":  {ID: "[]string", LanguageName: "array<string>", Kind: types.TypeKindSlice, Elem: "string"},
		"*[]string": {ID: "*[]string", LanguageName: "*array<string>", Kind: types.TypeKindPointer, Elem: "[]string"},
	}); err != nil {
		t.Fatal(err)
	}
	v1, err := r.DecodeJSONValue("*int64", json.RawMessage(`3`))
	if err != nil || v1.Go() != int64(3) {
		t.Fatalf("v1 *int64 = %#v, %v", v1.Go(), err)
	}
	v2, err := r.DecodeJSONValueAt(capability.V2, "*int64", json.RawMessage(`3`))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := v2.Go().(*int64)
	if !ok || *p != 3 || v2.TypeName() != "*int64" {
		t.Fatalf("v2 *int64 = %s %#v", v2.TypeName(), v2.Go())
	}
	again, _ := r.DecodeJSONValueAt(capability.V2, "*int64", json.RawMessage(`3`))
	if again.Go().(*int64) == p {
		t.Fatal("two decodes share one cell")
	}
	null, err := r.DecodeJSONValueAt(capability.V2, "*int64", json.RawMessage(`null`))
	if err != nil || null.Go() != nil {
		t.Fatalf("v2 null pointer = %#v, %v", null.Go(), err)
	}
	slice, err := r.DecodeJSONValueAt(capability.V2, "*[]string", json.RawMessage(`["a"]`))
	if err != nil || reflect.TypeOf(slice.Go()).Kind() != reflect.Pointer {
		t.Fatalf("v2 *[]string = %#v, %v", slice.Go(), err)
	}
	for _, v := range []types.Value{v1, v2} {
		raw, err := r.EncodeJSONValue(v)
		if err != nil || string(raw) != "3" {
			t.Fatalf("encode %#v = %s, %v", v.Go(), raw, err)
		}
	}
}
