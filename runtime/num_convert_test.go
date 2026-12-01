package runtime

import (
	"math"
	"testing"

	"github.com/donutnomad/wlang/types"
)

func TestNumConvert(t *testing.T) {
	nan := math.NaN()
	cases := []struct {
		in     types.Value
		target string
		want   any
	}{
		// 整数窄化与符号：与 Go 相同。
		{types.NewValue(types.TInt64, int64(1<<40+5)), types.TInt32, int32(5)},
		{types.NewValue(types.TInt64, int64(-1)), types.TUint8, uint8(255)},
		{types.NewValue(types.TInt8, int8(-1)), types.TUint64, uint64(math.MaxUint64)},
		{types.NewValue(types.TUint64, uint64(math.MaxUint64)), types.TInt64, int64(-1)},
		{types.NewValue(types.TUint8, uint8(200)), types.TInt8, int8(-56)},
		// 整数 → 浮点。
		{types.NewValue(types.TInt64, int64(3)), types.TFloat64, float64(3)},
		{types.NewValue(types.TInt64, int64(1<<53+1)), types.TFloat64, float64(1 << 53)},
		{types.NewValue(types.TInt64, int64(16777217)), types.TFloat32, float32(16777216)},
		{types.NewValue(types.TUint64, uint64(math.MaxUint64)), types.TFloat64, float64(1 << 64)},
		// 浮点 → 浮点。
		{types.NewValue(types.TFloat64, 0.1), types.TFloat32, float32(0.1)},
		{types.NewValue(types.TFloat32, float32(1.5)), types.TFloat64, float64(1.5)},
		// 浮点 → 整数：向零截断。
		{types.NewValue(types.TFloat64, 2.9), types.TInt64, int64(2)},
		{types.NewValue(types.TFloat64, -2.9), types.TInt64, int64(-2)},
		{types.NewValue(types.TFloat64, 255.9), types.TUint8, uint8(255)},
		{types.NewValue(types.TFloat64, -0.5), types.TUint32, uint32(0)},
		// 浮点 → 整数：越界与 NaN 饱和（Go 里由实现定义，这里固定）。
		{types.NewValue(types.TFloat64, nan), types.TInt64, int64(0)},
		{types.NewValue(types.TFloat64, nan), types.TUint8, uint8(0)},
		{types.NewValue(types.TFloat64, 1e19), types.TInt64, int64(math.MaxInt64)},
		{types.NewValue(types.TFloat64, 9223372036854775808.0), types.TInt64, int64(math.MaxInt64)},
		{types.NewValue(types.TFloat64, -1e19), types.TInt64, int64(math.MinInt64)},
		{types.NewValue(types.TFloat64, -9223372036854775808.0), types.TInt64, int64(math.MinInt64)},
		{types.NewValue(types.TFloat64, math.Inf(1)), types.TInt32, int32(math.MaxInt32)},
		{types.NewValue(types.TFloat64, math.Inf(-1)), types.TInt8, int8(math.MinInt8)},
		{types.NewValue(types.TFloat64, 300.0), types.TUint8, uint8(255)},
		{types.NewValue(types.TFloat64, -300.0), types.TUint8, uint8(0)},
		{types.NewValue(types.TFloat64, 1e20), types.TUint64, uint64(math.MaxUint64)},
		{types.NewValue(types.TFloat64, 18446744073709549568.0), types.TUint64, uint64(18446744073709549568)},
		// 每个目标类型的精确饱和边界：2^(n-1)、-2^(n-1)-1 与无符号的 2^n 越界，边界内的值原样截断。
		{types.NewValue(types.TFloat64, 128.0), types.TInt8, int8(127)},
		{types.NewValue(types.TFloat64, 127.0), types.TInt8, int8(127)},
		{types.NewValue(types.TFloat64, -128.0), types.TInt8, int8(-128)},
		{types.NewValue(types.TFloat64, -129.0), types.TInt8, int8(-128)},
		{types.NewValue(types.TFloat64, 32768.0), types.TInt16, int16(32767)},
		{types.NewValue(types.TFloat64, 32767.0), types.TInt16, int16(32767)},
		{types.NewValue(types.TFloat64, -32769.0), types.TInt16, int16(-32768)},
		{types.NewValue(types.TFloat64, -32768.0), types.TInt16, int16(-32768)},
		{types.NewValue(types.TFloat64, 2147483648.0), types.TInt32, int32(math.MaxInt32)},
		{types.NewValue(types.TFloat64, 2147483647.0), types.TInt32, int32(math.MaxInt32)},
		{types.NewValue(types.TFloat64, -2147483649.0), types.TInt32, int32(math.MinInt32)},
		{types.NewValue(types.TFloat64, -2147483648.0), types.TInt32, int32(math.MinInt32)},
		{types.NewValue(types.TFloat64, 256.0), types.TUint8, uint8(255)},
		{types.NewValue(types.TFloat64, 255.0), types.TUint8, uint8(255)},
		{types.NewValue(types.TFloat64, 65536.0), types.TUint16, uint16(65535)},
		{types.NewValue(types.TFloat64, 65535.0), types.TUint16, uint16(65535)},
		{types.NewValue(types.TFloat64, 4294967296.0), types.TUint32, uint32(math.MaxUint32)},
		{types.NewValue(types.TFloat64, 4294967295.0), types.TUint32, uint32(math.MaxUint32)},
		{types.NewValue(types.TFloat64, 9223372036854775808.0), types.TInt64, int64(math.MaxInt64)},
		{types.NewValue(types.TFloat64, 9223372036854774784.0), types.TInt64, int64(9223372036854774784)},
		{types.NewValue(types.TFloat64, -9223372036854777856.0), types.TInt64, int64(math.MinInt64)},
		{types.NewValue(types.TFloat64, 18446744073709551616.0), types.TUint64, uint64(math.MaxUint64)},
		{types.NewValue(types.TFloat32, float32(128)), types.TInt8, int8(127)},
		// 整数 → string：码点；非法码点得 U+FFFD。
		{types.NewValue(types.TInt64, int64(65)), types.TString, "A"},
		{types.NewValue(types.TInt32, int32(0x4e16)), types.TString, "世"},
		{types.NewValue(types.TInt64, int64(-1)), types.TString, "�"},
		{types.NewValue(types.TInt64, int64(0xD800)), types.TString, "�"},
		{types.NewValue(types.TInt64, int64(1<<40)), types.TString, "�"},
		{types.NewValue(types.TUint64, uint64(math.MaxUint64)), types.TString, "�"},
	}
	for _, tc := range cases {
		got, ok := convertNumber(tc.in, tc.target)
		if !ok {
			t.Errorf("%s(%v): not converted", tc.target, tc.in.Go())
			continue
		}
		if got.TypeName() != tc.target || got.Go() != tc.want {
			t.Errorf("%s(%s %v) = %s %v, want %v", tc.target, tc.in.TypeName(), tc.in.Go(), got.TypeName(), got.Go(), tc.want)
		}
	}
	for _, bad := range []struct {
		in     types.Value
		target string
	}{
		{types.NewValue(types.TFloat64, 1.0), types.TString},
		{types.NewValue(types.TString, "1"), types.TInt64},
		{types.NewValue(types.TInt64, int64(1)), types.TBoolean},
	} {
		if _, ok := convertNumber(bad.in, bad.target); ok {
			t.Errorf("%s(%s) accepted", bad.target, bad.in.TypeName())
		}
	}
}

func TestNumConvertBuiltin(t *testing.T) {
	v, _, err := runAtLevel(t, "wflang/v2", `[{"return":{"num.convert":[{"literal":{"type":"int64","value":"7"}},{"literal":{"type":"string","value":"float64"}}]}}]`)
	if err != nil || v.TypeName() != types.TFloat64 || v.Go() != float64(7) {
		t.Fatalf("got %s %v, %v", v.TypeName(), v.Go(), err)
	}
	if _, _, err := runAtLevel(t, "wflang/v2", `[{"return":{"num.convert":[{"literal":{"type":"string","value":"x"}},{"literal":{"type":"string","value":"int64"}}]}}]`); err == nil {
		t.Fatal("string to int64 accepted")
	}
}
