package runtime

import (
	"math"
	"unicode/utf8"

	"github.com/donutnomad/wlang/ast"
	"github.com/donutnomad/wlang/capability"
	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// numConvert 是 {"num.convert": [x, "T"]}：Go 的数值转换 T(x)，只由 wflang/v2 的翻译产生。
//   - 整数 → 整数：按 Go 取低位、按目标类型解释（窄化回绕、符号扩展）。
//   - 整数 → 浮点：就近舍入。浮点 → 浮点：float32 就近舍入。
//   - 浮点 → 整数：向零截断；超出目标范围与 NaN 在 Go 里由实现定义（amd64 得最小负数；arm64 只对 32/64 位目标饱和，
//     窄目标回绕，int8(128.0) 得 -128），
//     这里固定为饱和：NaN 得 0，正向越界得目标最大值，负向越界得目标最小值（无符号为 0）。
//   - 整数 → string：码点对应的 UTF-8；不是合法码点得 "�"。
func numConvert(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 2 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"num.convert expects (value, typeName), got %d args", len(c.Args)).WithPath(c.Path())
	}
	v, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	targetV, err := e.Eval(c.Args[1])
	if err != nil {
		return types.Value{}, err
	}
	target, _ := targetV.Go().(string)
	out, ok := convertNumberAt(e.Level(), v, target)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"num.convert cannot convert %s to %s", v.TypeName(), target).WithPath(c.Path())
	}
	return out, nil
}

// convertNumberAt 按语义级别转换：int、uint 的载体与目标只有 v2 有。
func convertNumberAt(level capability.Level, v types.Value, target string) (types.Value, bool) {
	if level != capability.V2 && (target == types.TInt || target == types.TUint) {
		return types.Value{}, false
	}
	if level == capability.V2 {
		switch x := v.Go().(type) {
		case int:
			return fromSigned(int64(x), target)
		case uint:
			return fromUnsigned(uint64(x), target)
		}
	}
	return convertNumber(v, target)
}

func convertNumber(v types.Value, target string) (types.Value, bool) {
	switch x := v.Go().(type) {
	case int8:
		return fromSigned(int64(x), target)
	case int16:
		return fromSigned(int64(x), target)
	case int32:
		return fromSigned(int64(x), target)
	case int64:
		return fromSigned(x, target)
	case uint8:
		return fromUnsigned(uint64(x), target)
	case uint16:
		return fromUnsigned(uint64(x), target)
	case uint32:
		return fromUnsigned(uint64(x), target)
	case uint64:
		return fromUnsigned(x, target)
	case float32:
		return fromFloat(float64(x), target)
	case float64:
		return fromFloat(x, target)
	}
	return types.Value{}, false
}

func fromSigned(i int64, target string) (types.Value, bool) {
	switch target {
	case types.TFloat32:
		return types.NewValue(target, float32(i)), true
	case types.TFloat64:
		return types.NewValue(target, float64(i)), true
	case types.TString:
		return runeString(i >= 0 && i <= math.MaxInt32, rune(i)), true
	}
	return fromBits(uint64(i), target)
}

func fromUnsigned(u uint64, target string) (types.Value, bool) {
	switch target {
	case types.TFloat32:
		return types.NewValue(target, float32(u)), true
	case types.TFloat64:
		return types.NewValue(target, float64(u)), true
	case types.TString:
		return runeString(u <= math.MaxInt32, rune(u)), true
	}
	return fromBits(u, target)
}

func runeString(inRange bool, r rune) types.Value {
	if !inRange || !utf8.ValidRune(r) {
		r = utf8.RuneError
	}
	return types.NewValue(types.TString, string(r))
}

// fromBits 按 Go 的整数转换取低位并按目标类型解释。
func fromBits(u uint64, target string) (types.Value, bool) {
	switch target {
	case types.TInt8:
		return types.NewValue(target, int8(u)), true
	case types.TInt16:
		return types.NewValue(target, int16(u)), true
	case types.TInt32:
		return types.NewValue(target, int32(u)), true
	case types.TInt64:
		return types.NewValue(target, int64(u)), true
	case types.TInt:
		return types.NewValue(target, int(u)), true
	case types.TUint:
		return types.NewValue(target, uint(u)), true
	case types.TUint8:
		return types.NewValue(target, uint8(u)), true
	case types.TUint16:
		return types.NewValue(target, uint16(u)), true
	case types.TUint32:
		return types.NewValue(target, uint32(u)), true
	case types.TUint64:
		return types.NewValue(target, u), true
	}
	return types.Value{}, false
}

func fromFloat(f float64, target string) (types.Value, bool) {
	switch target {
	case types.TFloat32:
		return types.NewValue(target, float32(f)), true
	case types.TFloat64:
		return types.NewValue(target, f), true
	case types.TInt8:
		return types.NewValue(target, int8(saturateSigned(f, math.MinInt8, math.MaxInt8))), true
	case types.TInt16:
		return types.NewValue(target, int16(saturateSigned(f, math.MinInt16, math.MaxInt16))), true
	case types.TInt32:
		return types.NewValue(target, int32(saturateSigned(f, math.MinInt32, math.MaxInt32))), true
	case types.TInt64:
		return types.NewValue(target, saturateSigned(f, math.MinInt64, math.MaxInt64)), true
	case types.TInt:
		return types.NewValue(target, int(saturateSigned(f, math.MinInt64, math.MaxInt64))), true
	case types.TUint:
		return types.NewValue(target, uint(saturateUnsigned(f, math.MaxUint64))), true
	case types.TUint8:
		return types.NewValue(target, uint8(saturateUnsigned(f, math.MaxUint8))), true
	case types.TUint16:
		return types.NewValue(target, uint16(saturateUnsigned(f, math.MaxUint16))), true
	case types.TUint32:
		return types.NewValue(target, uint32(saturateUnsigned(f, math.MaxUint32))), true
	case types.TUint64:
		return types.NewValue(target, saturateUnsigned(f, math.MaxUint64)), true
	}
	return types.Value{}, false
}

// saturateSigned 向零截断 f；NaN 得 0，越界得 lo 或 hi。比较用 2^k 形式的精确浮点边界。
func saturateSigned(f float64, lo, hi int64) int64 {
	if math.IsNaN(f) {
		return 0
	}
	t := math.Trunc(f)
	if t >= float64(hi)+1 { // hi+1 = 2^(n-1)，可精确表示
		return hi
	}
	if t < float64(lo) { // lo = -2^(n-1)，可精确表示
		return lo
	}
	return int64(t)
}

func saturateUnsigned(f float64, hi uint64) uint64 {
	if math.IsNaN(f) || f <= 0 {
		return 0
	}
	t := math.Trunc(f)
	if t >= float64(hi)+1 { // hi+1 = 2^n
		return hi
	}
	return uint64(t)
}
