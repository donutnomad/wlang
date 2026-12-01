package differential

import "context"

// 载荷路径的 v1 冻结用例：入参由 JSON 载荷解码（registry codec），对应 Tenuto go-subset.md 的
// GD-6、GD-7、GD-8。函数带一个入参，不进 differentialCases。

type Bag struct {
	Items []string `json:"items"`
}

type PayloadIn struct {
	Count   *int      `json:"count"`
	Other   *int      `json:"other"`
	Ref     *Bag      `json:"ref"`
	Ref2    *Bag      `json:"ref2"`
	Missing *int      `json:"missing"`
	H       RefHolder `json:"h"`
	Plain   Plain     `json:"plain"`
	SP      *[]string `json:"sp"`
	RI      RItems    `json:"ri"`
	RP      RIntPtr   `json:"rp"`
	St      *RStatus  `json:"st"`
	Sv      RStatus   `json:"sv"`
}

type RefHolder struct {
	P *Bag `json:"p"`
}

type Plain struct {
	N int `json:"n"`
}

type RItems []string

type RIntPtr *int

type RStatus string

type Holder struct {
	P *int
}

func PayloadDerefCount(ctx context.Context, in PayloadIn) int {
	return *in.Count
}

func PayloadPointerInAnyEqualsValue(ctx context.Context, in PayloadIn) bool {
	var x any = in.Count
	return x == 3
}

func PayloadPointerInAnyAssertPointer(ctx context.Context, in PayloadIn) bool {
	var x any = in.Count
	_, ok := x.(*int)
	return ok
}

func PayloadPointerInAnyAssertInt(ctx context.Context, in PayloadIn) bool {
	var x any = in.Count
	_, ok := x.(int)
	return ok
}

func PayloadStructsWithPointerFieldsCompare(ctx context.Context, in PayloadIn) bool {
	a := Holder{P: in.Count}
	b := Holder{P: in.Other}
	return a == b
}

func PayloadAnyStructPointersWithSliceCompare(ctx context.Context, in PayloadIn) bool {
	var x any = in.Ref
	var y any = in.Ref2
	return x == y
}

func PayloadStructPointerAliasWrite(ctx context.Context, in PayloadIn) []string {
	p := in.Ref
	q := p
	q.Items = []string{"b"}
	return p.Items
}

func PayloadStructPointersCompare(ctx context.Context, in PayloadIn) []bool {
	p := in.Ref
	return []bool{in.Ref == in.Ref2, in.Ref == p}
}

func PayloadScalarPointersCompare(ctx context.Context, in PayloadIn) []bool {
	p := in.Count
	return []bool{in.Count == in.Other, in.Count == p, *in.Count == *in.Other}
}

func PayloadNilPointer(ctx context.Context, in PayloadIn) []bool {
	return []bool{in.Count == nil, in.Missing == nil}
}

func PayloadStructWithStructPointerField(ctx context.Context, in PayloadIn) []bool {
	a := RefHolder{P: in.Ref}
	b := RefHolder{P: in.H.P}
	c := RefHolder{P: in.Ref}
	return []bool{a == b, a == c}
}

func PayloadDecodedStructEqualsLiteral(ctx context.Context, in PayloadIn) bool {
	return in.Plain == Plain{N: 3}
}

func PayloadSlicePointerDeref(ctx context.Context, in PayloadIn) []any {
	xs := *in.SP
	n := 0
	for _, x := range *in.SP {
		n += len(x)
	}
	return []any{len(*in.SP), xs[1], n}
}

func PayloadNamedNilInAny(ctx context.Context, in PayloadIn) []bool {
	var x any = in.RI
	var y any = in.RP
	return []bool{x == nil, y == nil, in.RI == nil}
}

func PayloadNamedStatusCompare(ctx context.Context, in PayloadIn) []bool {
	return []bool{*in.St == RStatus("s"), in.Sv == RStatus("s"), in.Sv == "s"}
}

type LoopNode struct {
	Name string    `json:"name"`
	Next *LoopNode `json:"next"`
}

type LoopIn struct {
	Node *LoopNode `json:"node"`
}

func PayloadSelfLoop(ctx context.Context, in LoopIn) string {
	n := in.Node
	n.Next = n
	b := LoopBox{}
	b.N = n
	c := LoopBox{N: b.N.Next}
	return c.N.Next.Next.Name
}

type LoopBox struct {
	N *LoopNode
}
