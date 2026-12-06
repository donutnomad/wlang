package differential

import "context"

// v2 具名类型身份的载荷用例：入参由 JSON 载荷解码（registry codec），具名字段（含指向具名类型的指针）
// 解码后保留具名类型名，与字面量、常量、转换的结果可以直接比较与运算。

type NamedPayloadIn struct {
	St     *RStatus  `json:"st"`
	Sv     RStatus   `json:"sv"`
	Tags   Names     `json:"tags"`
	Counts Counts    `json:"counts"`
	Pri    Priority  `json:"pri"`
	PriP   *Priority `json:"prip"`
	Mode   Mode      `json:"mode"`
	Items  []Status  `json:"items"`
	Nested NamedHolder
}

type NamedHolder struct {
	S Status    `json:"s"`
	T Names     `json:"t"`
	P *Priority `json:"p"`
}

func PayloadNamedOps(ctx context.Context, in NamedPayloadIn) []any {
	var x any = in.Sv
	_, isStatus := x.(RStatus)
	var y any = in.Tags
	_, isNames := y.(Names)
	var z any = *in.St
	_, derefStatus := z.(RStatus)
	return []any{
		*in.St == "s", in.Sv == RStatus("s"), isStatus, isNames, derefStatus,
		len(in.Tags), in.Tags[1], in.Counts["k"], in.Pri+1 == 4, *in.PriP * 2, in.Mode == ModeFast,
		len(in.Items), in.Items[1] == "y",
	}
}

func PayloadNamedNested(ctx context.Context, in NamedPayloadIn) []any {
	h := in.Nested
	var x any = h.S
	_, ok := x.(Status)
	var y any = h.T
	_, ok2 := y.(Names)
	return []any{h.S == "n", ok, ok2, len(h.T), *h.P + 1, *h.P == 7}
}

func PayloadNamedAssign(ctx context.Context, in NamedPayloadIn) []any {
	h := in
	h.Sv = "t"
	h.Pri = h.Pri * 10
	h.Tags = Names{"z"}
	var x any = h.Sv
	_, ok := x.(RStatus)
	return []any{h.Sv == "t", h.Pri, len(h.Tags), ok, in.Sv == "s", len(in.Tags)}
}
