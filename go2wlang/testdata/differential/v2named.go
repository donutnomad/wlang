package differential

import (
	"fmt"
	"strings"
)

// 本文件是 wflang/v2 具名类型身份（semantics.named-type-identity）的差分用例：具名基础类型与具名
// slice、map 的转换、字面量、常量、零值、运算、比较、断言与容器。每个函数原生 Go 运行一次、翻译后在
// 解释器里按语义级别运行一次；v1 的结果冻结在 go2wlang/levels_test.go 的 v1KnownCases。

type Mode string

type Weight float64

type Flag bool

type Names []string

type Counts map[string]int

const ModeFast Mode = "fast"

const PriorityHigh Priority = 9

type Ticket struct {
	State  Mode
	Pri    Priority
	Labels Names
	Count  Counts
}

func NamedStringLiteralVsUntyped() []bool {
	s := Status("a")
	return []bool{s == "a", s == Status("a"), "a" == s, s != "b"}
}

func NamedStringConcat() []any {
	a := Status("x")
	b := a + "y"
	var x any = b
	_, ok := x.(Status)
	_, isString := x.(string)
	return []any{string(b), ok, isString, len(b)}
}

func NamedIntArithmetic() []any {
	p := Priority(2)
	q := p*3 + 1
	var x any = q
	_, isP := x.(Priority)
	_, isInt := x.(int)
	return []any{int(q), isP, isInt, q > p, q >= 7, -q, q % 4}
}

func NamedIntIncrement() []any {
	p := Priority(1)
	p++
	p += 2
	var x any = p
	_, ok := x.(Priority)
	return []any{int(p), ok}
}

func NamedFloatArithmetic() []any {
	w := Weight(1.5)
	w = w * 2
	var x any = w
	_, ok := x.(Weight)
	return []any{float64(w), w > 2, ok, w / 4}
}

func NamedBoolLogic() []any {
	f := Flag(true)
	g := !f
	var x any = f && g
	_, ok := x.(Flag)
	var y any = f || g
	_, ok2 := y.(bool)
	return []any{bool(g), ok, ok2, f == true}
}

func NamedSliceOps() []any {
	t := Names{"a"}
	t = append(t, "b")
	u := t[0:1]
	var x any = u
	_, ok := x.(Names)
	n := 0
	for range t {
		n++
	}
	last := ""
	for _, name := range t {
		last = name
	}
	return []any{len(t), t[1], len(u), ok, n, last, cap(t) >= 2}
}

func NamedSliceAssign() []any {
	t := Names{"a", "b"}
	t[0] = "z"
	dst := make(Names, 2)
	copied := copy(dst, t)
	var x any = dst
	_, ok := x.(Names)
	return []any{t[0], copied, dst[1], ok}
}

func NamedMapOps() []any {
	m := Counts{"a": 1}
	m["b"] = 2
	m["a"] += 5
	v, ok := m["a"]
	_, missing := m["zz"]
	var x any = m
	_, isCounts := x.(Counts)
	return []any{len(m), m["a"], v, ok, missing, isCounts, m["nope"]}
}

func NamedMapRange() []any {
	m := Counts{"b": 2, "a": 1, "c": 3}
	n := 0
	sum := 0
	for k, v := range m {
		if k != "" {
			n++
		}
		sum += v
	}
	return []any{n, sum}
}

func NamedConversions() []bool {
	s := "abc"
	st := Status(s)
	back := string(st)
	var x any = st
	var y any = back
	_, a := x.(Status)
	_, b := y.(string)
	xs := []string{"a"}
	n := Names(xs)
	var z any = n
	_, c := z.(Names)
	var w any = []string(n)
	_, d := w.([]string)
	other := Mode(st)
	var o any = other
	_, e := o.(Mode)
	return []bool{a, b, c, d, e, other == "abc"}
}

func NamedNumericConversions() []any {
	p := Priority(7)
	f := float64(p)
	w := Weight(p)
	back := Priority(w)
	var x any = w
	_, ok := x.(Weight)
	var y any = back
	_, ok2 := y.(Priority)
	var z any = int64(p)
	_, ok3 := z.(int64)
	return []any{f, float64(w), int(back), ok, ok2, ok3}
}

func NamedConstants() []any {
	s := ModeFast
	var x any = s
	_, ok := x.(Mode)
	var y any = PriorityHigh
	_, ok2 := y.(Priority)
	return []any{ok, ok2, s == "fast", int(PriorityHigh) + 1, PriorityHigh == 9}
}

func NamedZeroValues() []any {
	var s Status
	var p Priority
	var t Names
	var m Counts
	var f Flag
	var x any = s
	_, a := x.(Status)
	var y any = p
	_, b := y.(Priority)
	var z any = t
	_, c := z.(Names)
	return []any{s == "", p == 0, len(t), len(m), bool(f), a, b, c}
}

func NamedStructFields() []any {
	t := Ticket{State: "fast", Pri: 3, Labels: []string{"x"}}
	t.State = "slow"
	t.Pri += 1
	t.Labels = Names{"z", "w"}
	var x any = t.State
	_, ok := x.(Mode)
	var y any = t.Labels
	_, ok2 := y.(Names)
	t.Labels = []string{"q"}
	var z any = t.Labels
	_, ok3 := z.(Names)
	return []any{t.State == "slow", t.Pri, ok, ok2, ok3, len(t.Labels), t.State == ModeFast}
}

func NamedStructZeroAndCompare() []any {
	var a, b Ticket
	a.State = "x"
	b.State = Mode("x")
	return []any{a.State == b.State, a.Pri == b.Pri, a.State == "x", len(a.Labels)}
}

func NamedClosureParams() []any {
	f := func(s Status) Status { return s + "!" }
	r := f("a")
	var x any = r
	_, ok := x.(Status)
	g := func(xs []string) int { return len(xs) }
	h := func(n Names) Names { return n }
	m := h([]string{"p"})
	var y any = m
	_, ok2 := y.(Names)
	return []any{string(r), ok, g(Names{"a", "b"}), ok2}
}

func NamedSwitch() []any {
	s := Status("b")
	r := 0
	switch s {
	case "a":
		r = 1
	case "b":
		r = 2
	}
	p := Priority(5)
	r2 := ""
	switch {
	case p > 4:
		r2 = "big"
	default:
		r2 = "small"
	}
	var x any = s
	r3 := ""
	switch x.(type) {
	case string:
		r3 = "string"
	case Status:
		r3 = "Status"
	}
	return []any{r, r2, r3}
}

func NamedInAnyCompare() []bool {
	var a any = Status("a")
	var b any = Status("a")
	var c any = "a"
	var d any = Mode("a")
	var e any = Priority(1)
	var f any = 1
	return []bool{a == b, a == c, a == d, a == Status("a"), e == f, e == Priority(1), c == "a"}
}

func NamedAssertValues() []any {
	var x any = Status("hello")
	s, ok := x.(Status)
	str, isStr := x.(string)
	var y any = Names{"a"}
	n, ok2 := y.(Names)
	plain, isPlain := y.([]string)
	return []any{string(s), ok, str, isStr, len(n), ok2, len(plain), isPlain}
}

func NamedMapStringKeys() []any {
	m := map[Status]int{"a": 1}
	m["b"] = 2
	v := m[Status("a")]
	k := Status("b")
	return []any{v, len(m), m[k]}
}

func NamedSliceOfNamed() []any {
	xs := []Status{"a", "b"}
	ys := map[string]Status{"k": "v"}
	var x any = xs[0]
	_, ok := x.(Status)
	var y any = ys["k"]
	_, ok2 := y.(Status)
	return []any{len(xs), xs[1] == "b", ok, ok2, ys["k"] == "v"}
}

func NamedNestedNamed() []any {
	t := Ticket{Count: Counts{"a": 1}}
	c := t.Count
	c["b"] = 2
	var x any = t.Count
	_, ok := x.(Counts)
	return []any{len(t.Count), t.Count["b"], ok}
}

func NamedUntypedConstContexts() []bool {
	p := Priority(10)
	s := Status("ok")
	return []bool{p+1 == 11, p == 10, 10 == p, p > 5, s == "ok", "ok" == s, Priority(3)*2 == 6}
}

type Speed string

type Rank int

type Group []string

func (m Speed) IsFast() bool { return m == "fast" }

func (r Rank) Next() Rank { return r + 1 }

func (g Group) Count() int { return len(g) }

func NamedMethodCalls() []any {
	m := Speed("fast")
	p := Rank(4).Next().Next()
	var x any = p
	_, ok := x.(Rank)
	return []any{m.IsFast(), Speed("slow").IsFast(), int(p), ok, Group{"a", "b"}.Count()}
}

func NamedImplicitAssign() []any {
	var t Names = []string{"a"}
	var x any = t
	_, ok := x.(Names)
	var plain []string = Names{"b"}
	var y any = plain
	_, ok2 := y.([]string)
	t = []string{"c", "d"}
	var z any = t
	_, ok3 := z.(Names)
	return []any{len(t), ok, ok2, ok3}
}

func namesHelper() Names { return []string{"h"} }

func plainHelper(xs []string) []string { return xs }

func NamedHelperReturns() []any {
	var x any = namesHelper()
	_, ok := x.(Names)
	var y any = plainHelper(Names{"a"})
	_, ok2 := y.([]string)
	return []any{ok, ok2}
}

func NamedStdlibCalls() []any {
	s := Status("ab")
	return []any{
		strings.ToUpper(string(s)),
		strings.HasPrefix(string(s), "a"),
		fmt.Sprintf("%s-%d-%v", s, Priority(2), Mode("m")),
		strings.Join(Names{"a", "b"}, ","),
		strings.Contains(string(s), "b"),
	}
}

func NamedNilInAny() []bool {
	var t Names
	var m Counts
	var s Status
	var x any = t
	var y any = m
	var z any = s
	return []bool{x == nil, y == nil, z == nil, x != nil}
}

func NamedNilAssign() []bool {
	var t Names = nil
	var u Counts
	u = nil
	var x any = t
	var y any = u
	_, ok := x.(Names)
	_, ok2 := y.(Counts)
	return []bool{x == nil, y == nil, ok, ok2, len(t) == 0, len(u) == 0}
}
