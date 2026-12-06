package differential

import "context"

// 本文件是 wflang/v2 接口装箱（semantics.interface-boxing）的差分用例：`[]any`、`map[string]any`、
// 结构体的 any 字段与 chan any 里的值保留动态类型名，取出后的断言、type switch 与比较都和 Go 一致。
// 每个函数原生 Go 运行一次、翻译后在解释器里按语义级别运行一次；v1 的结果冻结在
// go2wlang/levels_test.go 的 v1KnownCases 与 v1PayloadCases。

type BoxHolder struct {
	V any
	N int
}

func BoxSliceNamedAssert() []bool {
	xs := []any{Status("a"), Tags{"x"}, Priority(3)}
	_, a := xs[0].(Status)
	_, b := xs[0].(string)
	_, c := xs[1].(Tags)
	_, d := xs[1].([]string)
	_, e := xs[2].(Priority)
	_, f := xs[2].(int)
	return []bool{a, b, c, d, e, f}
}

func BoxSliceIntVsInt64() []bool {
	xs := []any{1, int64(1), uint(2), uint64(2)}
	_, a := xs[0].(int)
	_, b := xs[1].(int)
	_, c := xs[1].(int64)
	_, d := xs[2].(uint)
	_, e := xs[3].(uint)
	return []bool{a, b, c, d, e, xs[0] == xs[1], xs[2] == xs[3], xs[0] == 1, xs[1] == int64(1)}
}

func BoxMapValuesAssert() []bool {
	m := map[string]any{"i": 1, "s": Status("a"), "t": Tags{"x"}, "p": []string{"y"}}
	_, a := m["i"].(int)
	_, b := m["i"].(int64)
	_, c := m["s"].(Status)
	_, d := m["s"].(string)
	_, e := m["t"].(Tags)
	_, f := m["p"].([]string)
	_, g := m["p"].(Tags)
	return []bool{a, b, c, d, e, f, g}
}

func BoxMapSetAndRead() []bool {
	m := map[string]any{}
	m["s"] = Status("a")
	m["n"] = int64(2)
	v, ok := m["s"]
	_, isStatus := v.(Status)
	w := m["n"]
	_, isInt64 := w.(int64)
	_, isInt := w.(int)
	return []bool{ok, isStatus, isInt64, isInt}
}

func BoxTypeSwitchSlots() []string {
	xs := []any{Status("a"), "a", 1, int64(1), Tags{"x"}, []string{"x"}, nil, 2.5, true}
	out := []string{}
	for _, x := range xs {
		switch x.(type) {
		case Status:
			out = append(out, "Status")
		case string:
			out = append(out, "string")
		case int:
			out = append(out, "int")
		case int64:
			out = append(out, "int64")
		case Tags:
			out = append(out, "Tags")
		case []string:
			out = append(out, "[]string")
		case nil:
			out = append(out, "nil")
		case float64:
			out = append(out, "float64")
		default:
			out = append(out, "other")
		}
	}
	return out
}

func BoxCompareSlots() []bool {
	xs := []any{Status("a"), "a", Status("a"), Priority(1), 1, nil, nil}
	return []bool{xs[0] == xs[1], xs[0] == xs[2], xs[3] == xs[4], xs[0] == "a", xs[5] == xs[6], xs[5] == nil, xs[4] != nil}
}

func BoxIncomparableSlotsPanic() bool {
	xs := []any{[]int{1}, []int{1}}
	return xs[0] == xs[1]
}

func BoxIncomparableMapValuesPanic() bool {
	m := map[string]any{"a": map[string]int{"k": 1}, "b": map[string]int{"k": 1}}
	return m["a"] == m["b"]
}

func BoxComparableMixedKindsDoNotPanic() bool {
	xs := []any{[]int{1}, 2}
	return xs[0] == xs[1]
}

func BoxStructAnyField() []bool {
	h := BoxHolder{V: Status("a"), N: 1}
	_, a := h.V.(Status)
	h.V = int64(2)
	_, b := h.V.(int64)
	_, c := h.V.(int)
	h.V = Tags{"x"}
	_, d := h.V.(Tags)
	return []bool{a, b, c, d}
}

func BoxAppendAny() []bool {
	xs := []any{}
	xs = append(xs, Status("a"), 1)
	xs = append(xs, Tags{"x"})
	_, a := xs[0].(Status)
	_, b := xs[1].(int)
	_, c := xs[2].(Tags)
	return []bool{a, b, c, len(xs) == 3}
}

func BoxNestedContainers() []bool {
	m := map[string]any{"xs": []any{Status("a"), 1}, "m": map[string]any{"k": Priority(2)}}
	xs, ok1 := m["xs"].([]any)
	_, a := xs[0].(Status)
	_, b := xs[1].(int)
	inner, ok2 := m["m"].(map[string]any)
	_, c := inner["k"].(Priority)
	return []bool{ok1, a, b, ok2, c}
}

func BoxChanAny() []bool {
	ch := make(chan any, 2)
	ch <- Status("a")
	ch <- 1
	v, _ := <-ch
	w, _ := <-ch
	_, a := v.(Status)
	_, b := v.(string)
	_, c := w.(int)
	return []bool{a, b, c}
}

func BoxCopyAndSlice() []bool {
	a := []any{Status("a"), Tags{"x"}, 3}
	b := make([]any, 3)
	copy(b, a)
	c := a[1:]
	_, x := b[0].(Status)
	_, y := c[0].(Tags)
	_, z := c[1].(int)
	return []bool{x, y, z}
}

func BoxPointerInSlot() []bool {
	p := new(int)
	q := new(int)
	xs := []any{p, q}
	got, ok := xs[0].(*int)
	return []bool{ok, got == p, xs[0] == xs[1], xs[0] == xs[0]}
}

func BoxNilInSlot() []bool {
	xs := []any{nil, 0, ""}
	var m map[string]any
	return []bool{xs[0] == nil, xs[1] == nil, xs[2] == nil, m["missing"] == nil}
}

func BoxFuncArgFromSlot() []bool {
	check := func(x any) []bool {
		_, a := x.(Status)
		_, b := x.(string)
		return []bool{a, b}
	}
	xs := []any{Status("a"), "a"}
	r1 := check(xs[0])
	r2 := check(xs[1])
	return []bool{r1[0], r1[1], r2[0], r2[1]}
}

func BoxStructInSlot() []bool {
	xs := []any{Order{ID: "o1"}, Order{ID: "o2"}}
	a, ok1 := xs[0].(Order)
	b, ok2 := xs[1].(Order)
	_, ok3 := xs[0].(*Order)
	return []bool{ok1, a.ID == "o1", ok2, b.ID == "o2", ok3, xs[0] == xs[1], xs[0] == Order{ID: "o1"}}
}

// ---- 载荷：any 槽位里的 JSON 数字与容器 ----

type BoxPayloadIn struct {
	Meta  any            `json:"meta"`
	Items []any          `json:"items"`
	M     map[string]any `json:"m"`
	Count int64          `json:"count"`
}

func PayloadAnyNumberTypes(ctx context.Context, in BoxPayloadIn) []bool {
	meta := in.Meta.(map[string]any)
	_, a := meta["n"].(float64)
	_, b := meta["n"].(int64)
	_, c := in.Items[0].(float64)
	_, d := in.Items[0].(int)
	_, e := in.M["x"].(float64)
	return []bool{a, b, c, d, e}
}

func PayloadAnyContainersAssert(ctx context.Context, in BoxPayloadIn) []bool {
	meta, ok1 := in.Meta.(map[string]any)
	l, ok2 := meta["l"].([]any)
	inner, ok3 := in.M["y"].(map[string]any)
	_, ok4 := in.Items[4].(map[string]any)
	return []bool{ok1, ok2, len(l) == 2, ok3, inner["z"] == 4.0, ok4, in.Items[3] == nil, in.Items[2] == true}
}

func PayloadAnyArithmeticOnSlots(ctx context.Context, in BoxPayloadIn) float64 {
	sum := 0.0
	for _, x := range in.Items {
		if f, ok := x.(float64); ok {
			sum += f
		}
	}
	return sum + in.M["x"].(float64)
}

func PayloadAnySlotWrite(ctx context.Context, in BoxPayloadIn) []bool {
	m := in.M
	m["s"] = Status("a")
	m["n"] = int64(5)
	_, a := m["s"].(Status)
	_, b := m["n"].(int64)
	_, c := m["x"].(float64)
	return []bool{a, b, c}
}
