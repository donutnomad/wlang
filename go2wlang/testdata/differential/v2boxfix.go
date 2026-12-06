package differential

// P2e 审查修正：any 里的动态类型比较（定长数组、具名 slice 与 map）。

type FixNames []string

type FixDict map[string]int

// 具名 slice 装进 any 后比较：Go panic（动态类型不可比较）。
func BoxNamedSliceInAnyComparePanics() bool {
	xs := []any{FixNames{"a"}, FixNames{"a"}}
	return xs[0] == xs[1]
}

// 具名 map 同理。
func BoxNamedMapInAnyComparePanics() bool {
	xs := []any{FixDict{"a": 1}, FixDict{"a": 1}}
	return xs[0] == xs[1]
}

// 不同的具名类型经 any 比较：动态类型不同，结果 false，不 panic。
func BoxNamedSliceVsOtherType() bool {
	xs := []any{FixNames{"a"}, []string{"a"}}
	return xs[0] == xs[1]
}
