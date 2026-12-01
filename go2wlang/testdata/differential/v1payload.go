package differential

import "context"

// 载荷路径的 v1 冻结用例：入参由 JSON 载荷解码（registry codec），对应 Tenuto go-subset.md 的
// GD-6、GD-7、GD-8。函数带一个入参，不进 differentialCases。

type Bag struct {
	Items []string `json:"items"`
}

type PayloadIn struct {
	Count *int `json:"count"`
	Other *int `json:"other"`
	Ref   *Bag `json:"ref"`
	Ref2  *Bag `json:"ref2"`
}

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
