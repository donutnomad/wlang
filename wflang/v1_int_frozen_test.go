package wflang_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/donutnomad/wlang/types"
	"github.com/donutnomad/wlang/wflang"
)

// v1 对 int、uint 类型名的行为冻结：手写 JSON 里的 int、uint 类型名、registry 的旧入口都与引入
// 独立 int 之前相同（期望值取自 a925298 的实际输出）。
func v1IntProbes() map[string]string {
	out := map[string]string{}
	reg := wflang.DefaultRegistry()
	_ = reg.BindGoPackage("hp", wflang.PackageSpec{Functions: []wflang.FuncSpec{
		{GoName: "Sum", Impl: func(xs []int) int { return len(xs) }},
	}})
	run := func(name, program string) {
		src := `{"lang":"wflang/v1","program":` + program + `}`
		eng := wflang.NewEngine(wflang.EngineOptions{Registry: reg})
		prog, err := eng.CompileJSON([]byte(src))
		if err != nil {
			out[name] = "compile: " + err.Error()
			return
		}
		v, err := prog.Run(context.Background(), wflang.RunOptions{})
		if err != nil {
			out[name] = "run: " + err.Error()
			return
		}
		raw, err := reg.EncodeJSONValue(v)
		if err != nil {
			out[name] = fmt.Sprintf("encode(%s %T): %v", v.TypeName(), v.Go(), err)
			return
		}
		out[name] = fmt.Sprintf("ok %s %T %s", v.TypeName(), v.Go(), raw)
	}
	run("array-literal-node", `[{"return":{"array":{"elem":"int","items":[]}}}]`)
	run("array-typed-literal", `[{"return":{"literal":{"type":"array<int>","value":[]}}}]`)
	run("zero-array", `[{"return":{"zero":"array<int>"}}]`)
	run("arr-make", `[{"return":{"arr.make":[{"literal":{"type":"string","value":"int"}},{"literal":{"type":"int64","value":"2"}}]}}]`)
	run("host-slice-param", `[{"return":{"Sum":[{"pkg":"hp"},{"zero":"array<int>"}]}}]`)
	dec := func(name, typeName, raw string) {
		v, err := reg.DecodeJSONValue(typeName, json.RawMessage(raw))
		if err != nil {
			out[name] = "err: " + err.Error()
			return
		}
		out[name] = fmt.Sprintf("ok %s %T", v.TypeName(), v.Go())
	}
	dec("decode-int", "int", `1`)
	dec("decode-uint", "uint", `1`)
	dec("decode-array-int", "array<int>", `[1]`)
	enc := func(name string, v types.Value) {
		raw, err := reg.EncodeJSONValue(v)
		if err != nil {
			out[name] = "err: " + err.Error()
			return
		}
		out[name] = "ok " + string(raw)
	}
	enc("encode-uint", types.NewValue("uint", uint(5)))
	enc("encode-int", types.NewValue("int", int(5)))
	enc("encode-array-int", types.NewValue("array<int>", []any{}))
	return out
}

func TestV1IntNamesFrozen(t *testing.T) {
	got := v1IntProbes()
	if os.Getenv("DUMP_PROBES") != "" {
		for _, k := range []string{"array-literal-node", "array-typed-literal", "zero-array", "arr-make", "host-slice-param", "decode-int", "decode-uint", "decode-array-int", "encode-uint", "encode-int", "encode-array-int"} {
			fmt.Printf("%q: %q,\n", k, got[k])
		}
		return
	}
	for k, want := range v1IntExpected {
		if got[k] != want {
			t.Errorf("%s:\n got  %s\n want %s", k, got[k], want)
		}
	}
	if strings.Contains(strings.Join(mapValues(got), ""), "panic") {
		t.Fatal("probe panicked")
	}
}

func mapValues(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

var v1IntExpected = map[string]string{
	"array-literal-node":  "encode(array<int> []interface {}): [E_TYPE] type \"array<int>\" has no JSON descriptor (at /)",
	"array-typed-literal": "encode(array<int> []interface {}): [E_TYPE] type \"array<int>\" has no JSON descriptor (at /)",
	"zero-array":          "encode(array<int> []interface {}): [E_TYPE] type \"array<int>\" has no JSON descriptor (at /)",
	"arr-make":            "run: [E_SYMBOL] type \"int\" not registered (at /program/0/return/arr.make)",
	"host-slice-param":    "run: [E_TYPE] \"Sum\" arg 0: [E_TYPE] cannot pass array<int> as []int (at /program/0/return/Sum)",
	"decode-int":          "err: [E_TYPE] type \"int\" has no JSON descriptor (at /)",
	"decode-uint":         "err: [E_TYPE] type \"uint\" has no JSON descriptor (at /)",
	"decode-array-int":    "err: [E_TYPE] type \"array<int>\" has no JSON descriptor (at /)",
	"encode-uint":         "err: [E_TYPE] type \"uint\" has no JSON descriptor (at /)",
	"encode-int":          "err: [E_TYPE] type \"int\" has no JSON descriptor (at /)",
	"encode-array-int":    "err: [E_TYPE] type \"array<int>\" has no JSON descriptor (at /)",
}
