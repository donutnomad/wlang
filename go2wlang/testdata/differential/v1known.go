package differential

// 本文件是 wflang/v1 冻结的已知差异用例：每个函数原生 Go 运行一次、翻译后在解释器里
// 按语义级别运行一次。v1 的结果与 Go 不同，记录在 go2wlang/levels_test.go 的
// v1KnownCases 里；任何改动若改变 v1 的结果，测试失败。

// Status（具名 string）与 Tags（具名 []string）沿用 stdlib.go、nesting.go 的声明。

type Priority int

type Order struct {
	ID string
}

// ---- GD-1 / TODO「any 中 int 与 int64 不区分」 ----

func KnownAnyInt64EqualsInt() bool {
	var x any = int64(3)
	return x == 3
}

func KnownAnyInt64EqualsAnyInt() bool {
	var x any = int64(3)
	var y any = 3
	return x == y
}

func KnownAnyInt64AssertInt() bool {
	var x any = int64(3)
	_, ok := x.(int)
	return ok
}

// ---- GD-2 / TODO「any 中的具名基础类型按底层值比较」 ----

func KnownAnyNamedStringEqualsString() bool {
	var x any = Status("a")
	return x == "a"
}

func KnownAnyNamedStringAssertString() bool {
	var x any = Status("a")
	_, ok := x.(string)
	return ok
}

func KnownAnyStringAssertNamed() bool {
	var y any = "a"
	_, ok := y.(Status)
	return ok
}

func KnownAnyNamedIntEqualsInt() bool {
	var x any = Priority(2)
	return x == 2
}

// ---- GD-3 具名 slice 放进 any ----

func KnownAnyNamedSliceAssertUnderlying() bool {
	var x any = Tags{"a"}
	_, ok := x.([]string)
	return ok
}

func KnownAnyUnnamedSliceAssertNamed() bool {
	var y any = []string{"a"}
	_, ok := y.(Tags)
	return ok
}

// ---- GD-4 / TODO「类型化的值经 []any、map[string]any 传递后类型名丢失」 ----

func KnownMapAnyTypedSliceAssertBack() bool {
	m := map[string]any{"items": []Order{{ID: "o1"}}}
	_, ok := m["items"].([]Order)
	return ok
}

func KnownMapAnyTypedSliceAssertAnySlice() bool {
	m := map[string]any{"items": []Order{{ID: "o1"}}}
	_, ok := m["items"].([]any)
	return ok
}

func KnownSliceAnyStringSliceAssertBack() bool {
	xs := []any{[]string{"a"}}
	_, ok := xs[0].([]string)
	return ok
}

func KnownMapAnyNamedStringAssertBack() bool {
	m := map[string]any{"s": Status("a")}
	_, ok := m["s"].(Status)
	return ok
}

// ---- GD-5 / TODO「非 struct 指针按内容比较」 ----

func KnownScalarPointersCompareByContent() bool {
	p := new(int)
	q := new(int)
	return p == q
}

// ---- GD-6 指针放进 any 后比较 ----

func KnownAnyScalarPointersCompareByContent() bool {
	var x any = new(int)
	var y any = new(int)
	return x == y
}

// ---- 裸块展平（Tenuto lower_typed 用 if true 包裹的原因） ----

func KnownBareBlockShadow() int {
	x := 1
	{
		x := 2
		_ = x
	}
	return x
}

func KnownBareBlockClosureCapture() int {
	fs := []func() int{}
	for i := 0; i < 2; i++ {
		{
			v := i * 10
			fs = append(fs, func() int { return v })
		}
	}
	return fs[0]() + fs[1]()
}

// ---- GD-7 / GD-8 指向基础类型的指针 ----

func KnownScalarPointerDeref() int {
	p := new(int)
	return *p
}

func KnownAnyScalarPointerAssertPointer() bool {
	var x any = new(int)
	_, ok := x.(*int)
	return ok
}

func KnownAnyScalarPointerEqualsZero() bool {
	var x any = new(int)
	return x == 0
}

func KnownAnyScalarPointerAssertInt() bool {
	var x any = new(int)
	_, ok := x.(int)
	return ok
}

// ---- type switch 上的 int / int64 与具名类型 ----

func KnownTypeSwitchInt64HitsInt() string {
	var x any = int64(3)
	switch x.(type) {
	case int:
		return "int"
	case int64:
		return "int64"
	}
	return "none"
}

func KnownTypeSwitchNamedHitsString() string {
	var x any = Status("a")
	switch x.(type) {
	case string:
		return "string"
	case Status:
		return "Status"
	}
	return "none"
}

// ---- 表示改变的转换 ----

func KnownConvertInt64ToInt32() int32 {
	n := int64(1 << 40)
	return int32(n)
}

func KnownConvertNamedIntToFloat() float64 {
	p := Priority(3)
	return float64(p)
}

func KnownConvertIntToString() string {
	n := 65
	return string(rune(n))
}

// ---- 定长数组的复制语义 ----

func KnownArrayAssignShares() int {
	a := [2]int{1, 2}
	b := a
	b[0] = 9
	return a[0]
}
