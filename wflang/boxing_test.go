package wflang_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/donutnomad/wlang/types"
	"github.com/donutnomad/wlang/wflang"
)

// v2 接口装箱（semantics.interface-boxing）的 runtime 行为，以及每条新路径在 v1 下的冻结结果。
// v1 的期望值是 P2e 之前的 main 上实测的结果；设置 WLANG_PROBE=1 会打印每个用例的实测结果。

func runBox(t *testing.T, lang, body string, vars map[string]any) string {
	t.Helper()
	reg := wflang.DefaultRegistry()
	src := `{"lang":"` + lang + `","types":` + namedTypesJSON + `,"program":` + body + `}`
	prog, err := wflang.NewEngine(wflang.EngineOptions{Registry: reg}).CompileJSON([]byte(src))
	if err != nil {
		return "COMPILE " + firstLine(err.Error())
	}
	v, err := prog.Run(context.Background(), wflang.RunOptions{Vars: vars})
	if err != nil {
		return "ERR " + firstLine(err.Error())
	}
	render := func(v types.Value) string {
		if v.TypeName() == types.TBoolean {
			return v.TypeName() + " " + strings.ToLower(strings.TrimSpace(fmt.Sprint(v.Go())))
		}
		raw, err := reg.EncodeJSONValueAt(prog.Level(), v)
		if err != nil {
			return v.TypeName() + " encode-error"
		}
		return v.TypeName() + " " + string(raw)
	}
	var renderAll func(v types.Value) string
	renderAll = func(v types.Value) string {
		if items, ok := types.UnpackTuple(v); ok {
			parts := make([]string, len(items))
			for i, item := range items {
				parts[i] = renderAll(item)
			}
			return "(" + strings.Join(parts, "; ") + ")"
		}
		return render(v)
	}
	return renderAll(v)
}

func tlit(typ, value string) string { return namedLit(typ, value) }

// anyArr 是 array<any> 字面量。
func anyArr(items ...string) string {
	return `{"array":{"elem":"any","items":[` + strings.Join(items, ",") + `]}}`
}

func anyMap(entries ...string) string {
	return `{"map":{"type":["string","any"],"entries":[` + strings.Join(entries, ",") + `]}}`
}

func varOf(name string) string { return `{"var":"` + name + `"}` }

// assertOK 是 x 的动态类型是否为 target（type.is）。
func assertOK(x, target string) string {
	return `{"type.is":[` + x + `,` + tlit("string", target) + `]}`
}

func TestInterfaceBoxingContainers(t *testing.T) {
	statusZero := `{"zero":"p.Status"}`
	names := `{"zero":"p.Names"}`
	cases := []struct {
		name   string
		body   string
		vars   map[string]any
		v1, v2 string
	}{
		{
			name: "array 元素保留具名类型名",
			body: `[{"let":{"xs":` + anyArr(statusZero) + `}},{"return":` + assertOK(`{"arr.get":[`+varOf("xs")+`,`+tlit("int64", "0")+`]}`, "p.Status") + `}]`,
			v1:   `boolean false`, v2: `boolean true`,
		},
		{
			name: "array 元素保留 slice 类型名",
			body: `[{"let":{"xs":` + anyArr(names) + `}},{"return":` + assertOK(`{"arr.get":[`+varOf("xs")+`,`+tlit("int64", "0")+`]}`, "p.Names") + `}]`,
			v1:   `boolean false`, v2: `boolean true`,
		},
		{
			name: "arr.set 与 arr.push 装箱",
			body: `[{"let":{"xs":` + anyArr(tlit("int64", "1")) + `}},` +
				`{"arr.set":[` + varOf("xs") + `,` + tlit("int64", "0") + `,` + statusZero + `]},` +
				`{"arr.push":[` + varOf("xs") + `,` + statusZero + `]},` +
				`{"return":{"tuple":[` + assertOK(`{"arr.get":[`+varOf("xs")+`,`+tlit("int64", "0")+`]}`, "p.Status") + `,` +
				assertOK(`{"arr.get":[`+varOf("xs")+`,`+tlit("int64", "1")+`]}`, "string") + `]}}]`,
			v1: `(boolean false; boolean true)`, v2: `(boolean true; boolean false)`,
		},
		{
			name: "map.set、map.value 与 map.get 的动态类型",
			body: `[{"let":{"m":` + anyMap() + `}},{"map.set":[` + varOf("m") + `,` + tlit("string", "k") + `,` + statusZero + `]},` +
				`{"return":{"tuple":[` + assertOK(`{"map.value":[`+varOf("m")+`,`+tlit("string", "k")+`]}`, "p.Status") + `,` +
				`{"map.get":[` + varOf("m") + `,` + tlit("string", "k") + `]}]}}]`,
			v1: `(boolean false; (any ""; boolean true))`, v2: `(boolean true; (p.Status ""; boolean true))`,
		},
		{
			name: "map 字面量的 any 值保留类型名",
			body: `[{"let":{"m":` + anyMap(`[`+tlit("string", "k")+`,`+statusZero+`]`) + `}},` +
				`{"return":` + assertOK(`{"map.value":[`+varOf("m")+`,`+tlit("string", "k")+`]}`, "p.Status") + `}]`,
			v1: `boolean false`, v2: `boolean true`,
		},
		{
			name: "map.values 与 foreach 读 any 槽位",
			body: `[{"let":{"xs":` + anyArr(statusZero, tlit("int64", "3")) + `}},{"let":{"out":` + anyArr() + `}},` +
				`{"foreach":{"target":` + varOf("xs") + `,"as":"x","do":[{"arr.push":[` + varOf("out") + `,` +
				`{"type.is":[` + varOf("x") + `,` + tlit("string", "p.Status") + `]}]}]}},` +
				`{"return":` + varOf("out") + `}]`,
			v1: `array<any> [false,false]`, v2: `array<any> [true,false]`,
		},
		{
			name: "不可比较的动态类型相同时比较 panic",
			body: `[{"let":{"xs":` + anyArr(`{"array":{"elem":"int64","items":[`+tlit("int64", "1")+`]}}`,
				`{"array":{"elem":"int64","items":[`+tlit("int64", "1")+`]}}`) + `}},` +
				`{"return":{"==":[{"arr.get":[` + varOf("xs") + `,` + tlit("int64", "0") + `]},{"arr.get":[` + varOf("xs") + `,` + tlit("int64", "1") + `]}]}}]`,
			v1: `boolean true`, v2: `ERR [E_RUNTIME] runtime error: comparing uncomparable type array<int64> (at /program/1/return/==)`,
		},
		{
			name: "any 槽位里的值按动态类型名与值比较",
			body: `[{"let":{"xs":` + anyArr(tlit("int64", "1"), tlit("int32", "1"), tlit("int64", "1")) + `}},` +
				`{"return":{"tuple":[` +
				`{"==":[{"arr.get":[` + varOf("xs") + `,` + tlit("int64", "0") + `]},{"arr.get":[` + varOf("xs") + `,` + tlit("int64", "2") + `]}]},` +
				`{"==":[{"arr.get":[` + varOf("xs") + `,` + tlit("int64", "0") + `]},{"arr.get":[` + varOf("xs") + `,` + tlit("int64", "1") + `]}]}]}}]`,
			v1: `(boolean true; boolean false)`, v2: `(boolean true; boolean false)`,
		},
		{
			name: "宿主构造的裸载体按反射推断类型名",
			body: `[{"return":{"tuple":[` +
				assertOK(`{"arr.get":[`+varOf("h")+`,`+tlit("int64", "0")+`]}`, "int64") + `,` +
				assertOK(`{"arr.get":[`+varOf("h")+`,`+tlit("int64", "1")+`]}`, "string") + `,` +
				assertOK(`{"arr.get":[`+varOf("h")+`,`+tlit("int64", "2")+`]}`, "map<string,any>") + `,` +
				`{"==":[{"arr.get":[` + varOf("h") + `,` + tlit("int64", "0") + `]},` + tlit("int64", "7") + `]}]}}]`,
			vars: map[string]any{"h": types.NewValue("array<any>", []any{int64(7), "s", map[string]any{"a": int64(1)}})},
			v1:   `(boolean true; boolean true; boolean false; boolean false)`, v2: `(boolean true; boolean true; boolean true; boolean true)`,
		},
		{
			name: "装箱与裸载体混在一个容器里",
			body: `[{"let":{"h2":` + varOf("h") + `}},{"arr.push":[` + varOf("h2") + `,` + statusZero + `]},{"return":{"tuple":[` +
				assertOK(`{"arr.get":[`+varOf("h2")+`,`+tlit("int64", "0")+`]}`, "int64") + `,` +
				assertOK(`{"arr.get":[`+varOf("h2")+`,`+tlit("int64", "1")+`]}`, "p.Status") + `]}}]`,
			vars: map[string]any{"h": types.NewValue("array<any>", []any{int64(7)})},
			v1:   `(boolean true; boolean false)`, v2: `(boolean true; boolean true)`,
		},
		{
			name: "chan any 的 send、recv 与 select 保留动态类型",
			body: `[{"let":{"ch":{"chan":["any",` + tlit("int64", "2") + `]}}},` +
				`{"expr":{"ch.send":[` + varOf("ch") + `,` + statusZero + `]}},` +
				`{"expr":{"ch.send":[` + varOf("ch") + `,` + statusZero + `]}},` +
				`{"let":{"r":{"ch.recv":[` + varOf("ch") + `]}}},` +
				`{"select":[{"case":{"recv":[` + varOf("ch") + `],"bind":["v","_"],"do":[` +
				`{"return":{"tuple":[{"var":"r"},` + assertOK(varOf("v"), "p.Status") + `]}}]}}]}]`,
			v1: `((any ""; boolean true); boolean false)`, v2: `((p.Status ""; boolean true); boolean true)`,
		},
		{
			name: "nil 放进 any 槽位仍是没有类型的 nil",
			body: `[{"let":{"xs":` + anyArr(`{"literal":{"type":"null","value":null}}`) + `}},` +
				`{"return":{"iface.nil":[{"arr.get":[` + varOf("xs") + `,` + tlit("int64", "0") + `]}]}}]`,
			v1: `boolean true`, v2: `boolean true`,
		},
	}
	probe := os.Getenv("WLANG_PROBE") != ""
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for lang, want := range map[string]string{"wflang/v1": tc.v1, "wflang/v2": tc.v2} {
				got := runBox(t, lang, tc.body, cloneVars(tc.vars))
				if probe {
					t.Logf("PROBE %s | %s | %s", tc.name, lang, got)
					continue
				}
				if got != want {
					t.Errorf("%s: got %s, want %s", lang, got, want)
				}
			}
		})
	}
}

func cloneVars(vars map[string]any) map[string]any {
	if vars == nil {
		return nil
	}
	out := make(map[string]any, len(vars))
	for k, v := range vars {
		if tv, ok := v.(types.Value); ok {
			if items, ok := tv.Go().([]any); ok {
				v = types.NewValue(tv.TypeName(), append([]any(nil), items...))
			}
		}
		out[k] = v
	}
	return out
}
