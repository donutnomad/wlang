package differential

// 本文件是 wflang/v2 的 slice、map 与 nil（semantics.collection-nil）差分用例：xs == nil 的比较，
// 以及 nil 在赋值、变量声明、return、实参、复合字面量元素与字段处被赋予 slice、map 类型。
// v1 的结果冻结在 go2wlang/levels_test.go 的 v1KnownCases。

type NilHolder struct {
	Items []int
	Attrs map[string]int
}

func NilSliceEqualsNil() []bool {
	var xs []int
	empty := []int{}
	made := make([]int, 0)
	return []bool{xs == nil, xs != nil, empty == nil, made == nil}
}

func NilOnLeftOfComparison() []bool {
	var xs []int
	var m map[string]int
	empty := []int{}
	return []bool{nil == xs, nil != xs, nil == empty, nil == m, nil != m}
}

func NilMapEqualsNil() []bool {
	var m map[string]int
	empty := map[string]int{}
	return []bool{m == nil, m != nil, empty == nil}
}

func NilNamedCollectionsEqualNil() []bool {
	var names Names
	var counts Counts
	return []bool{names == nil, counts == nil, Names{} == nil, Counts{} == nil}
}

func NilFieldEqualsNil() []bool {
	h := NilHolder{}
	g := NilHolder{Items: []int{1}, Attrs: map[string]int{}}
	return []bool{h.Items == nil, h.Attrs == nil, g.Items == nil, g.Attrs == nil}
}

func NilAssignedSliceAppends() []any {
	var xs []int = nil
	xs = append(xs, 1)
	var ys []int
	ys = nil
	ys = append(ys, 2, 3)
	return []any{len(xs), len(ys), xs == nil, ys == nil}
}

func NilAssignedMapReads() []any {
	var m map[string]int = nil
	n, ok := m["k"]
	return []any{len(m), n, ok, m == nil}
}

func nilSlice() []int { return nil }

func nilMap() map[string]int { return nil }

func NilReturnedCollections() []any {
	xs := nilSlice()
	m := nilMap()
	xs = append(xs, 4)
	return []any{len(xs), len(m), xs == nil, m == nil}
}

func isNilSlice(xs []int) bool { return xs == nil }

func isNilMap(m map[string]int) bool { return m == nil }

func NilArguments() []bool {
	return []bool{isNilSlice(nil), isNilSlice([]int{}), isNilMap(nil), isNilMap(map[string]int{})}
}

func NilInCompositeLiterals() []any {
	byKey := map[string][]int{"k": nil}
	nested := [][]int{nil, {1}}
	h := NilHolder{Items: nil, Attrs: nil}
	rows := []NilHolder{{Items: nil}}
	row := rows[0]
	return []any{len(byKey["k"]), byKey["k"] == nil, nested[0] == nil, nested[1] == nil, h.Items == nil, h.Attrs == nil, row.Items == nil}
}

func NilAssignedInClosure() []any {
	build := func() []int { return nil }
	xs := build()
	xs = append(xs, 5)
	return []any{len(xs), xs == nil}
}

func NilAnyKeepsTypedNil() []bool {
	var xs []int
	var a any = xs
	var b any
	return []bool{a == nil, b == nil, xs == nil}
}

func NilInPositionalStruct() []any {
	h := NilHolder{nil, nil}
	items := h.Items
	items = append(items, 1)
	return []any{len(items), h.Items == nil, h.Attrs == nil, items == nil}
}

func NilInParentheses() []any {
	var xs []int
	xs = (nil)
	xs = append(xs, 4)
	var m map[string]int = (nil)
	return []any{len(xs), xs == nil, len(m), m == nil}
}
