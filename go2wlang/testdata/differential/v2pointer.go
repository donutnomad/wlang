package differential

// 指针身份的差分用例（P2b）：原生 Go 运行一次，翻译后在解释器里按级别运行。v2 下结果与 Go 相同。

type PtrPair struct {
	A *int
	B *int
}

func PointerNewDistinct() bool {
	p := new(int)
	q := new(int)
	return p == q
}

func PointerAliasSame() bool {
	p := new(int)
	q := p
	return p == q
}

func PointerAliasNotEqualOther() []bool {
	p := new(int)
	q := p
	r := new(int)
	return []bool{p == q, q == r, p != r}
}

func PointerNilCompare() []bool {
	var p *int
	q := new(int)
	return []bool{p == nil, q == nil, q != nil}
}

func PointerNilBothEqual() bool {
	var p *int
	var q *int
	return p == q
}

func PointerInAnyCompare() []bool {
	p := new(int)
	q := new(int)
	var x any = p
	var y any = q
	var z any = p
	return []bool{x == y, x == z}
}

func PointerInSlice() []bool {
	p := new(int)
	q := new(int)
	xs := []*int{p, q, p}
	return []bool{xs[0] == xs[1], xs[0] == xs[2]}
}

func PointerInMap() []bool {
	p := new(int)
	q := new(int)
	m := map[string]*int{"a": p, "b": q, "c": p}
	return []bool{m["a"] == m["b"], m["a"] == m["c"]}
}

func PointerStructFields() []bool {
	p := new(int)
	q := new(int)
	a := PtrPair{A: p, B: q}
	b := PtrPair{A: p, B: q}
	c := PtrPair{A: q, B: p}
	return []bool{a == b, a == c, a.A == b.A}
}

func PointerDerefZero() []int {
	p := new(int)
	q := p
	return []int{*p, *q}
}

func AnyTypedNilIsNotNil() []bool {
	var p *int
	var x any = p
	return []bool{x == nil, x != nil, p == nil}
}

func AnyNilPointersOfDifferentTypes() bool {
	var p *int
	var q *string
	var x any = p
	var y any = q
	return x == y
}

func AnyNilInterfaceIsNil() []bool {
	var x any
	var y any = nil
	return []bool{x == nil, nil == y, x != nil}
}

func SwitchAnyTypedNilCaseNil() string {
	var p *int
	var x any = p
	switch x {
	case nil:
		return "nil"
	default:
		return "typed"
	}
}

func AnyIncomparableComparePanics() bool {
	var x any = []int{1}
	var y any = []int{1}
	return x == y
}

func NilMapOfPointers() []any {
	var m map[string]*int
	p, ok := m["x"]
	return []any{m["x"] == nil, p == nil, ok, len(m)}
}

func AnyTypedNilEqualsNilInterface() []bool {
	var p *int
	var x any = p
	var n any
	var q *int
	var y any = q
	return []bool{x == n, n == x, x == y, n == n}
}

func AnyCompareMixed() []bool {
	var x any = 3
	var y any = 3
	var z any = "3"
	return []bool{x == y, x == z, x == 3}
}
