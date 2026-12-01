package differential

import "math"

// wflang/v2 的数值转换用例：v1 在翻译期拒绝（syntax.conversion.repr-change）。
// Convert* 在 v2 下与 Go 比较；Saturate* 的结果在 Go 里由实现定义，v2 固定为饱和值，不与 Go 比较。

func ConvertNarrowInt64ToInt8() int8 {
	n := int64(300)
	return int8(n)
}

func ConvertNegativeToUint16() uint16 {
	n := -1
	return uint16(n)
}

func ConvertUintToInt() int {
	u := uint64(1<<63 + 5)
	return int(u)
}

func ConvertIntToFloat32() float32 {
	n := int64(16777217)
	return float32(n)
}

func ConvertFloatNegativeTruncates() int {
	f := -7.9
	return int(f)
}

func ConvertFloat64ToFloat32() float32 {
	f := 0.1
	return float32(f)
}

func ConvertRuneToString() string {
	r := 'é'
	return string(r)
}

func ConvertInvalidCodePointToString() string {
	n := -5
	return string(rune(n))
}

func ConvertByteToString() string {
	b := byte(65)
	return string(b)
}

func ConvertDurationFromFloatMinutes() int64 {
	f := 1.5
	return int64(f * 60)
}

func SaturateNaNToInt() int {
	f := math.NaN()
	return int(f)
}

func SaturateHugeToInt64() int64 {
	f := 1e30
	return int64(f)
}

func SaturateNegativeHugeToInt32() int32 {
	f := -1e30
	return int32(f)
}

func SaturateNegativeToUint8() uint8 {
	f := -3.5
	return uint8(f)
}

func SaturateInfToUint64() uint64 {
	f := math.Inf(1)
	return uint64(f)
}
