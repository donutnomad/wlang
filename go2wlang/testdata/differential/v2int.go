package differential

// 独立 int、uint 类型的差分用例（P2c）：原生 Go 运行一次，翻译后在解释器里按级别运行。
// v2 下结果与 Go 相同；v1 把 int 表示为 int64、uint 表示为 uint64，any 里两者不区分。
// map[any]V 不在 WLang 里（map 键只能是 string 或整数），不在这里覆盖。

type IntBox struct {
	N int
}

// UintBox 的 uint 字段在 v1 的载荷类型表之外（type.boundary.basic），只有 v2 接受。
type UintBox struct {
	N int
	U uint
}

// ---- any 中 int / int64 / uint / uint64 的比较 ----

func IntAnyEqualsInt64Any() bool {
	var a any = 1
	var b any = int64(1)
	return a == b
}

func IntAnyEqualsIntAny() bool {
	var a any = 1
	var b any = 1
	return a == b
}

func Int64AnyEqualsInt64Any() bool {
	var a any = int64(7)
	var b any = int64(7)
	return a == b
}

func UintAnyEqualsUint64Any() bool {
	var a any = uint(1)
	var b any = uint64(1)
	return a == b
}

func UintAnyEqualsUintAny() bool {
	var a any = uint(1)
	var b any = uint(1)
	return a == b
}

func IntAnyEqualsUintAny() bool {
	var a any = 1
	var b any = uint(1)
	return a == b
}

func IntAnyAgainstConstant() []bool {
	var a any = 3
	return []bool{a == 3, a == int64(3), a == int32(3)}
}

// ---- 类型断言 ----

func AssertIntFromInt() []any {
	var a any = 41
	n, ok := a.(int)
	return []any{n + 1, ok}
}

func AssertInt64FromInt() bool {
	var a any = 3
	_, ok := a.(int64)
	return ok
}

func AssertIntFromInt64() bool {
	var a any = int64(3)
	_, ok := a.(int)
	return ok
}

func AssertUintFromUint() []any {
	var a any = uint(9)
	n, ok := a.(uint)
	return []any{n * 2, ok}
}

func AssertUint64FromUint() bool {
	var a any = uint(9)
	_, ok := a.(uint64)
	return ok
}

func AssertUintFromUint64() bool {
	var a any = uint64(9)
	_, ok := a.(uint)
	return ok
}

// ---- type switch 与 switch ----

func kindOf(x any) string {
	switch x.(type) {
	case int64:
		return "int64"
	case int:
		return "int"
	case uint64:
		return "uint64"
	case uint:
		return "uint"
	}
	return "other"
}

func TypeSwitchIntKinds() []string {
	return []string{kindOf(1), kindOf(int64(1)), kindOf(uint(1)), kindOf(uint64(1)), kindOf(int32(1))}
}

func SwitchAnyInt64CaseOnInt() string {
	var x any = 3
	switch x {
	case int64(3):
		return "int64"
	case 3:
		return "int"
	}
	return "none"
}

func SwitchAnyInt64CaseOnInt64() string {
	var x any = int64(3)
	switch x {
	case 3:
		return "int"
	case int64(3):
		return "int64"
	}
	return "none"
}

// ---- 算术、内建与常量的结果类型 ----

func ArithmeticStaysInt() []bool {
	x := 2
	y := x*3 + 1
	var a any = y
	_, isInt := a.(int)
	_, isInt64 := a.(int64)
	return []bool{isInt, isInt64}
}

func ArithmeticStaysUint() []any {
	var u uint = 7
	v := u % 4
	var a any = v
	_, isUint := a.(uint)
	return []any{isUint, v}
}

func LenIsInt() []bool {
	var a any = len([]string{"a", "b"})
	_, isInt := a.(int)
	_, isInt64 := a.(int64)
	return []bool{isInt, isInt64}
}

func CapIsInt() bool {
	var a any = cap(make([]int, 2, 5))
	_, ok := a.(int)
	return ok
}

func MapLenIsInt() bool {
	var a any = len(map[string]int{"a": 1})
	_, ok := a.(int)
	return ok
}

func StringLenIsInt() bool {
	var a any = len("héllo")
	n, ok := a.(int)
	return ok && n == 6
}

func CopyReturnsInt() bool {
	dst := make([]int, 2)
	var a any = copy(dst, []int{1, 2, 3})
	n, ok := a.(int)
	return ok && n == 2
}

func ConstDefaultTypes() []string {
	var i any = 5
	var f any = 5.0
	var r any = 'a'
	var s any = "x"
	out := make([]string, 0, 4)
	for _, v := range []any{i, f, r, s} {
		switch v.(type) {
		case int:
			out = append(out, "int")
		case int32:
			out = append(out, "int32")
		case float64:
			out = append(out, "float64")
		case string:
			out = append(out, "string")
		default:
			out = append(out, "other")
		}
	}
	return out
}

func TypedConstantIsInt() bool {
	const n = 1 << 20
	var a any = n
	_, ok := a.(int)
	return ok
}

func RangeIndexIsInt() []bool {
	xs := []string{"a", "b"}
	out := []bool{}
	for i := range xs {
		var a any = i
		_, ok := a.(int)
		out = append(out, ok)
	}
	for i := range 2 {
		var a any = i
		_, ok := a.(int)
		out = append(out, ok)
	}
	return out
}

func ForLoopVarIsInt() []bool {
	out := []bool{}
	for i := 0; i < 2; i++ {
		var a any = i
		_, ok := a.(int)
		out = append(out, ok)
	}
	return out
}

func IntOverflowWraps() int {
	x := 9223372036854775807
	x++
	return x
}

func UintUnderflowWraps() uint {
	var u uint = 0
	u--
	return u
}

func IntDivisionAndModulo() []int {
	a, b := -7, 2
	return []int{a / b, a % b}
}

func IntCompare() []bool {
	a, b := -1, 1
	var u, w uint = 1, 2
	return []bool{a < b, a >= b, u < w, u == w}
}

// ---- 转换 ----

func ConvertInt64ToIntKeepsValue() []any {
	x := int64(-5)
	n := int(x)
	var a any = n
	_, ok := a.(int)
	return []any{n, ok}
}

func ConvertIntToInt64IsInt64() []bool {
	n := 5
	m := int64(n)
	var a any = m
	_, isInt64 := a.(int64)
	_, isInt := a.(int)
	return []bool{isInt64, isInt}
}

// ---- 容器、结构体、闭包 ----

func SliceOfIntElementType() []bool {
	xs := []int{1, 2}
	var a any = xs[0]
	_, isInt := a.(int)
	_, isInt64 := a.(int64)
	return []bool{isInt, isInt64}
}

func MapOfIntKeysAndValues() []any {
	m := map[int]int{1: 10, 2: 20}
	m[3] = m[1] + m[2]
	var k any = len(m)
	_, ok := k.(int)
	return []any{m[3], ok}
}

func StructIntFieldIsInt() []bool {
	b := IntBox{N: 4}
	var n any = b.N
	_, nInt := n.(int)
	return []bool{nInt}
}

func StructIntFieldZero() []any {
	var b IntBox
	var n any = b.N
	_, ok := n.(int)
	return []any{b.N, ok}
}

func ClosureIntParamsAndResult() []any {
	add := func(a, b int) int { return a + b }
	var r any = add(2, 3)
	_, ok := r.(int)
	return []any{r, ok}
}

func ZeroValuesAreTyped() []bool {
	var i int
	var u uint
	var ia any = i
	var ua any = u
	_, isInt := ia.(int)
	_, isUint := ua.(uint)
	return []bool{isInt, isUint}
}

func NewIntPointerIsInt() []any {
	p := new(int)
	var a any = *p
	_, ok := a.(int)
	return []any{*p, ok}
}

func IntPointerCompareTypes() bool {
	p := new(int)
	var a any = p
	_, isIntPtr := a.(*int)
	_, isInt64Ptr := a.(*int64)
	return isIntPtr && !isInt64Ptr
}

func LoopAccumulatesInt() int {
	total := 0
	for i := 0; i < 5; i++ {
		total += i
	}
	return total
}

// ---- v1 拒绝（转换、uint 载荷字段）、v2 与 Go 比较 ----

func StructUintFieldIsUint() []bool {
	b := UintBox{N: 4, U: 5}
	var n any = b.N
	var u any = b.U
	_, nInt := n.(int)
	_, uUint := u.(uint)
	return []bool{nInt, uUint}
}

func StructUintFieldZero() []any {
	var b UintBox
	var u any = b.U
	_, ok := u.(uint)
	return []any{b.N, b.U, ok}
}

func ConvertToIntFromFloat() []any {
	f := 3.9
	n := int(f)
	var a any = n
	_, ok := a.(int)
	return []any{n, ok}
}

func ConvertNegativeIntToUint() uint {
	n := -1
	return uint(n)
}

func ConvertUintToInt64() int64 {
	var u uint = 1<<63 + 3
	return int64(u)
}

func ConvertIntToUint64Uint() []bool {
	n := 3
	a := uint64(n)
	b := uint(n)
	var x any = a
	var y any = b
	return []bool{x == y, a == uint64(b)}
}

func ConvertIntToFloat() float64 {
	n := 3
	return float64(n) / 2
}

func ConvertInt8ToInt() int {
	x := int8(-128)
	return int(x)
}
