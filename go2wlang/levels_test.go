package go2wlang_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/go2wlang"
	"github.com/donutnomad/wlang/go2wlang/testdata/differential"
	wltypes "github.com/donutnomad/wlang/types"
	"github.com/donutnomad/wlang/wflang"
)

// 本文件按语义级别分组：v1 冻结的已知差异、翻译输出 golden、能力表与翻译器拒绝点及
// SUPPORT.md 的一致性。
//
// 更新：go test ./go2wlang -run TestV1TranslationGolden -update-golden（只写有变化或新增的 golden）；
// go test ./go2wlang -run TestSupportCapabilityTable -update-support（重新生成 SUPPORT.md 的能力表）。

var (
	updateGolden  = flag.Bool("update-golden", false, "write changed or new v1 translation goldens (never deletes)")
	updateSupport = flag.Bool("update-support", false, "regenerate the SUPPORT.md capability table")
)

// v1KnownCase 是一个值语义敏感的用例。feature 是能力表里的特性 ID：该特性在某级别的实际
// 状态（capability.Effective）是 Supported 时，解释器结果必须等于原生 Go；否则必须等于 v1。
// v1 与 Go 不同的用例（特性 v1 状态为 Differs）同时断言 v1 ≠ Go，保证台账不会悄悄失效。
type v1KnownCase struct {
	fn      any
	feature string
	// v1 是 wflang/v1 的冻结结果（outcome.String()）。
	v1 string
	// reject 非空时，v1 在翻译期拒绝，诊断含这段文字。
	reject string
	// row 是 Tenuto docs/develop/go-subset.md 差异表或 TODO.md 的对应项，便于对账。
	row string
}

var v1KnownCases = []v1KnownCase{
	{fn: differential.KnownAnyInt64EqualsInt, feature: "semantics.int-type", v1: "true", row: "GD-1"},
	{fn: differential.KnownAnyInt64EqualsAnyInt, feature: "semantics.int-type", v1: "true", row: "GD-1"},
	{fn: differential.KnownAnyInt64AssertInt, feature: "semantics.int-type", v1: "true", row: "GD-1"},
	{fn: differential.KnownTypeSwitchInt64HitsInt, feature: "semantics.int-type", v1: `"int"`, row: "GD-1"},
	{fn: differential.KnownAnyNamedStringEqualsString, feature: "semantics.named-type-identity", v1: "true", row: "GD-2"},
	{fn: differential.KnownAnyNamedStringAssertString, feature: "semantics.named-type-identity", v1: "true", row: "GD-2"},
	{fn: differential.KnownAnyStringAssertNamed, feature: "semantics.named-type-identity", v1: "false", row: "GD-2（Go 一致；Tenuto 擦除具名类型后才不同）"},
	{fn: differential.KnownAnyNamedIntEqualsInt, feature: "semantics.named-type-identity", v1: "true", row: "GD-2"},
	{fn: differential.KnownTypeSwitchNamedHitsString, feature: "semantics.named-type-identity", v1: `"string"`, row: "GD-2"},
	{fn: differential.KnownAnyNamedSliceAssertUnderlying, feature: "semantics.named-type-identity", v1: "true", row: "GD-3"},
	{fn: differential.KnownAnyUnnamedSliceAssertNamed, feature: "semantics.named-type-identity", v1: "false", row: "GD-3（Go 一致；Tenuto 擦除具名类型后才不同）"},
	{fn: differential.KnownMapAnyTypedSliceAssertBack, feature: "semantics.interface-boxing", v1: "false", row: "GD-4"},
	{fn: differential.KnownMapAnyTypedSliceAssertAnySlice, feature: "semantics.interface-boxing", v1: "false", row: "GD-4（Go 一致）"},
	{fn: differential.KnownSliceAnyStringSliceAssertBack, feature: "semantics.interface-boxing", v1: "false", row: "GD-4"},
	{fn: differential.KnownMapAnyNamedStringAssertBack, feature: "semantics.interface-boxing", v1: "false", row: "GD-4"},
	{fn: differential.KnownScalarPointersCompareByContent, feature: "semantics.pointer-cell", v1: "true", row: "GD-5"},
	{fn: differential.KnownAnyScalarPointersCompareByContent, feature: "semantics.pointer-cell", v1: "true", row: "GD-6"},
	{fn: differential.KnownScalarPointerDeref, feature: "semantics.pointer-cell", v1: "0", row: "GD-7（ptr.new 的指针 Go 一致；载荷里的指针见 Tenuto 台账）"},
	{fn: differential.KnownAnyScalarPointerAssertPointer, feature: "semantics.pointer-cell", v1: "true", row: "GD-8（Go 一致；容器与载荷路径见 Tenuto 台账）"},
	{fn: differential.KnownAnyScalarPointerEqualsZero, feature: "semantics.pointer-cell", v1: "false", row: "GD-8（Go 一致）"},
	{fn: differential.KnownAnyScalarPointerAssertInt, feature: "semantics.pointer-cell", v1: "false", row: "GD-8（Go 一致）"},
	// P2c：独立的 int、uint（v2int.go）。
	{fn: differential.IntAnyEqualsInt64Any, feature: "semantics.int-type", v1: `true`, row: "P2c"},
	{fn: differential.IntAnyEqualsIntAny, feature: "semantics.int-type", v1: `true`, row: "P2c（Go 一致）"},
	{fn: differential.Int64AnyEqualsInt64Any, feature: "semantics.int-type", v1: `true`, row: "P2c（Go 一致）"},
	{fn: differential.UintAnyEqualsUint64Any, feature: "semantics.int-type", v1: `true`, row: "P2c"},
	{fn: differential.UintAnyEqualsUintAny, feature: "semantics.int-type", v1: `true`, row: "P2c（Go 一致）"},
	{fn: differential.IntAnyEqualsUintAny, feature: "semantics.int-type", v1: `false`, row: "P2c（Go 一致）"},
	{fn: differential.IntAnyAgainstConstant, feature: "semantics.int-type", v1: `[true,true,false]`, row: "P2c"},
	{fn: differential.AssertIntFromInt, feature: "semantics.int-type", v1: `[42,true]`, row: "P2c（Go 一致）"},
	{fn: differential.AssertInt64FromInt, feature: "semantics.int-type", v1: `true`, row: "P2c"},
	{fn: differential.AssertIntFromInt64, feature: "semantics.int-type", v1: `true`, row: "P2c"},
	{fn: differential.AssertUintFromUint, feature: "semantics.int-type", v1: `failure`, row: "P2c"},
	{fn: differential.AssertUint64FromUint, feature: "semantics.int-type", v1: `true`, row: "P2c"},
	{fn: differential.AssertUintFromUint64, feature: "semantics.int-type", v1: `false`, row: "P2c（Go 一致）"},
	{fn: differential.TypeSwitchIntKinds, feature: "semantics.int-type", v1: `["int64","int64","uint64","uint64","other"]`, row: "P2c"},
	{fn: differential.SwitchAnyInt64CaseOnInt, feature: "semantics.int-type", v1: `"int64"`, row: "P2c"},
	{fn: differential.SwitchAnyInt64CaseOnInt64, feature: "semantics.int-type", v1: `"int"`, row: "P2c"},
	{fn: differential.ArithmeticStaysInt, feature: "semantics.int-type", v1: `[true,true]`, row: "P2c"},
	{fn: differential.ArithmeticStaysUint, feature: "semantics.int-type", v1: `[false,3]`, row: "P2c"},
	{fn: differential.LenIsInt, feature: "semantics.int-type", v1: `[true,true]`, row: "P2c"},
	{fn: differential.CapIsInt, feature: "semantics.int-type", v1: `true`, row: "P2c（Go 一致）"},
	{fn: differential.MapLenIsInt, feature: "semantics.int-type", v1: `true`, row: "P2c（Go 一致）"},
	{fn: differential.StringLenIsInt, feature: "semantics.int-type", v1: `true`, row: "P2c（Go 一致）"},
	{fn: differential.CopyReturnsInt, feature: "semantics.int-type", v1: `true`, row: "P2c（Go 一致）"},
	{fn: differential.ConstDefaultTypes, feature: "semantics.int-type", v1: `["int","float64","int32","string"]`, row: "P2c（Go 一致）"},
	{fn: differential.TypedConstantIsInt, feature: "semantics.int-type", v1: `true`, row: "P2c（Go 一致）"},
	{fn: differential.RangeIndexIsInt, feature: "semantics.int-type", v1: `[true,true,true,true]`, row: "P2c（Go 一致）"},
	{fn: differential.ForLoopVarIsInt, feature: "semantics.int-type", v1: `[true,true]`, row: "P2c（Go 一致）"},
	{fn: differential.IntOverflowWraps, feature: "semantics.int-type", v1: `-9223372036854775808`, row: "P2c（Go 一致）"},
	{fn: differential.UintUnderflowWraps, feature: "semantics.int-type", v1: `18446744073709551615`, row: "P2c（Go 一致）"},
	{fn: differential.IntDivisionAndModulo, feature: "semantics.int-type", v1: `[-3,-1]`, row: "P2c（Go 一致）"},
	{fn: differential.IntCompare, feature: "semantics.int-type", v1: `[true,false,true,false]`, row: "P2c（Go 一致）"},
	{fn: differential.ConvertInt64ToIntKeepsValue, feature: "semantics.int-type", v1: `[-5,true]`, row: "P2c（Go 一致）"},
	{fn: differential.ConvertIntToInt64IsInt64, feature: "semantics.int-type", v1: `[true,true]`, row: "P2c"},
	{fn: differential.SliceOfIntElementType, feature: "semantics.int-type", v1: `[true,true]`, row: "P2c"},
	{fn: differential.MapOfIntKeysAndValues, feature: "semantics.int-type", v1: `[30,true]`, row: "P2c（Go 一致）"},
	{fn: differential.StructIntFieldIsInt, feature: "semantics.int-type", v1: "[true]", row: "P2c（Go 一致）"},
	{fn: differential.StructIntFieldZero, feature: "semantics.int-type", v1: "[0,true]", row: "P2c（Go 一致）"},
	{fn: differential.ClosureIntParamsAndResult, feature: "semantics.int-type", v1: `[5,true]`, row: "P2c（Go 一致）"},
	{fn: differential.ZeroValuesAreTyped, feature: "semantics.int-type", v1: `[true,false]`, row: "P2c"},
	{fn: differential.NewIntPointerIsInt, feature: "semantics.int-type", v1: `[0,true]`, row: "P2c（Go 一致）"},
	{fn: differential.IntPointerCompareTypes, feature: "semantics.int-type", v1: `false`, row: "P2c"},
	{fn: differential.LoopAccumulatesInt, feature: "semantics.int-type", v1: `10`, row: "P2c（Go 一致）"},
	// P3：slice、map 与 nil（v2nil.go）。v1 值是 P3 之前的 main 上实测的冻结结果。
	{fn: differential.NilSliceEqualsNil, feature: "semantics.collection-nil", v1: `[false,true,false,false]`, row: "TODO「wlang 上游」xs == nil"},
	{fn: differential.NilOnLeftOfComparison, feature: "semantics.collection-nil", v1: `failure`, row: "TODO「wlang 上游」xs == nil"},
	{fn: differential.NilMapEqualsNil, feature: "semantics.collection-nil", v1: `[false,true,false]`, row: "TODO「wlang 上游」xs == nil"},
	{fn: differential.NilNamedCollectionsEqualNil, feature: "semantics.collection-nil", v1: `[false,false,false,false]`, row: "TODO「wlang 上游」xs == nil"},
	{fn: differential.NilFieldEqualsNil, feature: "semantics.collection-nil", v1: `[false,false,false,false]`, row: "TODO「wlang 上游」xs == nil"},
	{fn: differential.NilAssignedSliceAppends, feature: "semantics.collection-nil", v1: `failure`, row: "类型化 nil"},
	{fn: differential.NilAssignedMapReads, feature: "semantics.collection-nil", v1: `failure`, row: "类型化 nil"},
	{fn: differential.NilReturnedCollections, feature: "semantics.collection-nil", v1: `failure`, row: "类型化 nil"},
	{fn: differential.NilArguments, feature: "semantics.collection-nil", v1: `[true,false,true,false]`, row: "类型化 nil（Go 一致）"},
	{fn: differential.NilInCompositeLiterals, feature: "semantics.collection-nil", v1: `failure`, row: "类型化 nil"},
	{fn: differential.NilAssignedInClosure, feature: "semantics.collection-nil", v1: `failure`, row: "类型化 nil"},
	{fn: differential.NilInPositionalStruct, feature: "semantics.collection-nil", v1: `failure`, row: "类型化 nil"},
	{fn: differential.NilInParentheses, feature: "semantics.collection-nil", v1: `failure`, row: "类型化 nil"},
	{fn: differential.NilAnyKeepsTypedNil, feature: "semantics.collection-nil", v1: `[false,true,false]`, row: "xs == nil"},
	// P2d：具名类型身份（v2named.go）。v1 值是 P2d 之前的 main 上实测的冻结结果。
	{fn: differential.NamedStringLiteralVsUntyped, feature: "semantics.named-type-identity", v1: `[true,true,true,true]`, row: "P2d（Go 一致）"},
	{fn: differential.NamedStringConcat, feature: "semantics.named-type-identity", v1: `["xy",false,true,2]`, row: "P2d"},
	{fn: differential.NamedIntArithmetic, feature: "semantics.named-type-identity", v1: `[7,false,true,true,true,-7,3]`, row: "P2d"},
	{fn: differential.NamedIntIncrement, feature: "semantics.named-type-identity", v1: `[4,false]`, row: "P2d"},
	{fn: differential.NamedFloatArithmetic, feature: "semantics.named-type-identity", v1: `[3,true,false,0.75]`, row: "P2d"},
	{fn: differential.NamedBoolLogic, feature: "semantics.named-type-identity", v1: `[false,false,true,true]`, row: "P2d"},
	{fn: differential.NamedSliceOps, feature: "semantics.named-type-identity", v1: `[2,"b",1,false,2,"b",true]`, row: "P2d"},
	{fn: differential.NamedSliceAssign, feature: "semantics.named-type-identity", v1: `["z",2,"b",false]`, row: "P2d"},
	{fn: differential.NamedMapOps, feature: "semantics.named-type-identity", v1: `[2,6,6,true,false,false,0]`, row: "P2d"},
	{fn: differential.NamedMapRange, feature: "semantics.named-type-identity", v1: `[3,6]`, row: "P2d（Go 一致）"},
	{fn: differential.NamedConversions, feature: "syntax.conversion.repr-change", reject: "conversion from []string to", row: "P2d：v1 拒绝 []string 到具名 slice 的转换"},
	{fn: differential.NamedNumericConversions, feature: "syntax.conversion.repr-change", reject: "to float64 is not supported", row: "P2d：v1 拒绝具名整数到浮点的转换"},
	{fn: differential.NamedConstants, feature: "semantics.named-type-identity", v1: `[false,false,true,10,true]`, row: "P2d"},
	{fn: differential.NamedZeroValues, feature: "semantics.named-type-identity", v1: `failure`, row: "P2d：v1 具名 slice 的零值不能 len（E_TYPE）"},
	{fn: differential.NamedStructFields, feature: "semantics.named-type-identity", v1: `[true,4,false,false,false,1,false]`, row: "P2d"},
	{fn: differential.NamedStructZeroAndCompare, feature: "semantics.named-type-identity", v1: `failure`, row: "P2d：同 NamedZeroValues"},
	{fn: differential.NamedClosureParams, feature: "semantics.named-type-identity", v1: `failure`, row: "P2d：v1 的具名 slice 形参拒绝底层类型的实参（E_TYPE）"},
	{fn: differential.NamedSwitch, feature: "semantics.named-type-identity", v1: `[2,"big","string"]`, row: "P2d"},
	{fn: differential.NamedInAnyCompare, feature: "semantics.named-type-identity", v1: `[true,true,true,true,true,true,true]`, row: "P2d"},
	{fn: differential.NamedAssertValues, feature: "semantics.named-type-identity", v1: `failure`, row: "P2d：同 NamedZeroValues"},
	{fn: differential.NamedMapStringKeys, feature: "semantics.named-type-identity", v1: `[1,2,2]`, row: "P2d（Go 一致）"},
	{fn: differential.NamedSliceOfNamed, feature: "semantics.named-type-identity", v1: `failure`, row: "P2d：v1 []Status 的元素类型名是 string（E_TYPE）"},
	{fn: differential.NamedNestedNamed, feature: "semantics.named-type-identity", v1: `[2,2,false]`, row: "P2d"},
	{fn: differential.NamedUntypedConstContexts, feature: "semantics.named-type-identity", v1: `[true,true,true,true,true,true,true]`, row: "P2d（Go 一致）"},
	{fn: differential.NamedMethodCalls, feature: "semantics.named-type-identity", v1: `failure`, row: "P2d：同 NamedClosureParams"},
	{fn: differential.NamedImplicitAssign, feature: "semantics.named-type-identity", v1: `[2,false,true,false]`, row: "P2d"},
	{fn: differential.NamedHelperReturns, feature: "semantics.named-type-identity", v1: `failure`, row: "P2d：v1 的函数返回值拒绝底层类型（E_TYPE）"},
	{fn: differential.NamedStdlibCalls, feature: "semantics.named-type-identity", v1: `["AB",true,"ab-2-m","a,b",true]`, row: "P2d（Go 一致）"},
	{fn: differential.NamedNilInAny, feature: "semantics.named-type-identity", v1: `[false,false,false,true]`, row: "P2d（Go 一致）"},
	{fn: differential.NamedNilAssign, feature: "semantics.named-type-identity", v1: `failure`, row: "P2d：v1 的 var t Names = nil 是 null，不能 len（E_TYPE）"},
	// P2b：指针身份（v2pointer.go）。
	{fn: differential.PointerNewDistinct, feature: "semantics.pointer-cell", v1: "true", row: "P2b"},
	{fn: differential.PointerAliasSame, feature: "semantics.pointer-cell", v1: "true", row: "P2b（Go 一致）"},
	{fn: differential.PointerAliasNotEqualOther, feature: "semantics.pointer-cell", v1: "[true,true,false]", row: "P2b"},
	{fn: differential.PointerNilCompare, feature: "semantics.pointer-cell", v1: "failure", row: "P2b：v1 没有 *int64 的零值（E_SYMBOL）"},
	{fn: differential.PointerNilBothEqual, feature: "semantics.pointer-cell", v1: "failure", row: "P2b：同上"},
	{fn: differential.PointerInAnyCompare, feature: "semantics.pointer-cell", v1: "[true,true]", row: "P2b"},
	{fn: differential.PointerInSlice, feature: "semantics.pointer-cell", v1: "[true,true]", row: "P2b"},
	{fn: differential.PointerInMap, feature: "semantics.pointer-cell", v1: "failure", row: "P2b：v1 不支持 map<string,*int64>（E_TYPE）"},
	{fn: differential.PointerStructFields, feature: "semantics.pointer-cell", v1: "[true,true,true]", row: "P2b"},
	{fn: differential.PointerDerefZero, feature: "semantics.pointer-cell", v1: "[0,0]", row: "P2b（Go 一致）"},
	{fn: differential.NilMapOfPointers, feature: "semantics.pointer-cell", v1: "failure", row: "P2b nil map[string]*int 的读取：v1 E_TYPE bad value type"},
	{fn: differential.AnyTypedNilEqualsNilInterface, feature: "semantics.pointer-cell", v1: "failure", row: "P2b 复审：any 之间带类型 nil 与 nil 接口：v1 没有 *int64 的零值"},
	{fn: differential.AnyCompareMixed, feature: "semantics.pointer-cell", v1: "[true,false,true]", row: "P2b 复审：any 之间的一般比较（Go 一致）"},
	{fn: differential.AnyTypedNilIsNotNil, feature: "semantics.pointer-cell", v1: "failure", row: "P2b any 里的带类型 nil：v1 没有 *int64 的零值"},
	{fn: differential.AnyNilPointersOfDifferentTypes, feature: "semantics.pointer-cell", v1: "failure", row: "P2b any 里不同类型的 nil 指针：同上"},
	{fn: differential.AnyNilInterfaceIsNil, feature: "semantics.pointer-cell", v1: "failure", row: "P2b nil 接口：v1 编译期拒绝 nil == y（E_NIL_RECEIVER）"},
	{fn: differential.SwitchAnyTypedNilCaseNil, feature: "semantics.pointer-cell", v1: "failure", row: "P2b switch any 的 case nil：v1 没有 *int64 的零值"},
	{fn: differential.AnyIncomparableComparePanics, feature: "semantics.interface-boxing", v1: "true", row: "P2e：any 中动态类型不可比较时 Go panic，v1/v2 按内容比较"},
	// P2e：接口装箱（v2box.go）。v1 的值待在 P2e 之前的 main 上实测。
	{fn: differential.BoxSliceNamedAssert, feature: "semantics.interface-boxing", v1: `[false,true,false,false,false,true]`, row: "P2e"},
	{fn: differential.BoxSliceIntVsInt64, feature: "semantics.interface-boxing", v1: `[true,true,true,false,false,true,true,false,false]`, row: "P2e"},
	{fn: differential.BoxMapValuesAssert, feature: "semantics.interface-boxing", v1: `[true,true,false,true,false,false,false]`, row: "P2e"},
	{fn: differential.BoxMapSetAndRead, feature: "semantics.interface-boxing", v1: `[true,false,true,true]`, row: "P2e"},
	{fn: differential.BoxTypeSwitchSlots, feature: "semantics.interface-boxing", v1: `["string","string","int","int","other","other","nil","float64","other"]`, row: "P2e"},
	{fn: differential.BoxCompareSlots, feature: "semantics.interface-boxing", v1: `[true,true,true,false,true,true,true]`, row: "P2e"},
	{fn: differential.BoxIncomparableSlotsPanic, feature: "semantics.interface-boxing", v1: "true", row: "P2e"},
	{fn: differential.BoxIncomparableMapValuesPanic, feature: "semantics.interface-boxing", v1: "true", row: "P2e"},
	{fn: differential.BoxComparableMixedKindsDoNotPanic, feature: "semantics.interface-boxing", v1: "false", row: "P2e（Go 一致）"},
	{fn: differential.BoxStructAnyField, feature: "semantics.interface-boxing", v1: `[false,true,true,false]`, row: "P2e"},
	{fn: differential.BoxAppendAny, feature: "semantics.interface-boxing", v1: `[false,true,false,true]`, row: "P2e"},
	{fn: differential.BoxNestedContainers, feature: "semantics.interface-boxing", v1: "failure", row: "P2e"},
	{fn: differential.BoxChanAny, feature: "semantics.interface-boxing", v1: `[false,true,true]`, row: "P2e"},
	{fn: differential.BoxCopyAndSlice, feature: "semantics.interface-boxing", v1: `[false,false,true]`, row: "P2e"},
	{fn: differential.BoxFixedArrayInAnyCompare, feature: "syntax.array.interface-boxing", v1: "true", reject: "fixed-size array [2]int converted to an interface", row: "P2e 审查（Go 一致）：定长数组装进 any，v2 拒绝（与 slice 同名 array<T>，无法区分可比较性）"},
	{fn: differential.BoxNamedSliceInAnyComparePanics, feature: "semantics.interface-boxing", v1: "true", row: "P2e 审查"},
	{fn: differential.BoxNamedMapInAnyComparePanics, feature: "semantics.interface-boxing", v1: "true", row: "P2e 审查"},
	{fn: differential.BoxNamedSliceVsOtherType, feature: "semantics.interface-boxing", v1: "true", row: "P2e 审查"},
	{fn: differential.BoxPointerInSlot, feature: "semantics.interface-boxing", v1: `[true,true,true,true]`, row: "P2e"},
	{fn: differential.BoxNilInSlot, feature: "semantics.interface-boxing", v1: `[true,false,false,true]`, row: "P2e（Go 一致）"},
	{fn: differential.BoxFuncArgFromSlot, feature: "semantics.interface-boxing", v1: `[false,true,false,true]`, row: "P2e"},
	{fn: differential.BoxStructInSlot, feature: "semantics.interface-boxing", v1: "failure", row: "P2e"},
	{fn: differential.KnownBareBlockShadow, feature: "semantics.block-scope", v1: "2", row: "lower_typed.go 裸块 if true 包裹"},
	{fn: differential.KnownBareBlockClosureCapture, feature: "semantics.block-scope", v1: "10", row: "裸块（Go 一致）"},
	{fn: differential.KnownArrayAssignShares, feature: "semantics.array-copy", v1: "9", row: "go-subset 定长数组生成期拒绝"},
	{fn: differential.KnownConvertInt64ToInt32, feature: "syntax.conversion.repr-change", reject: "conversion from int64 to int32 is not supported", row: "go-subset 生成期拒绝：改变数值表示的转换"},
	{fn: differential.KnownConvertNamedIntToFloat, feature: "syntax.conversion.repr-change", reject: "to float64 is not supported", row: "同上"},
	{fn: differential.KnownConvertIntToString, feature: "syntax.conversion.repr-change", reject: "conversion from rune to string is not supported", row: "同上"},
	// differential 里已有的表示改变的转换拒绝用例，按级别再核对一次特性 ID。
	{fn: differential.IntToFloat, feature: "syntax.conversion.repr-change", reject: "conversion from int to float64 is not supported", row: "同上"},
	{fn: differential.FloatToIntTruncates, feature: "syntax.conversion.repr-change", reject: "conversion from float64 to int is not supported", row: "同上"},
	{fn: differential.DurationConversionFromFloat, feature: "syntax.conversion.repr-change", reject: "conversion from float64 to time.Duration is not supported", row: "同上"},
	// v2 新接受的数值转换（P2a），v2 与 Go 比较。
	{fn: differential.ConvertNarrowInt64ToInt8, feature: "syntax.conversion.repr-change", reject: "conversion from int64 to int8 is not supported", row: "P2a"},
	{fn: differential.ConvertNegativeToUint16, feature: "syntax.conversion.repr-change", reject: "conversion from int to uint16 is not supported", row: "P2a"},
	{fn: differential.ConvertUintToInt, feature: "syntax.conversion.repr-change", reject: "conversion from uint64 to int is not supported", row: "P2a"},
	{fn: differential.ConvertIntToFloat32, feature: "syntax.conversion.repr-change", reject: "conversion from int64 to float32 is not supported", row: "P2a"},
	{fn: differential.ConvertFloatNegativeTruncates, feature: "syntax.conversion.repr-change", reject: "conversion from float64 to int is not supported", row: "P2a"},
	{fn: differential.ConvertFloat64ToFloat32, feature: "syntax.conversion.repr-change", reject: "conversion from float64 to float32 is not supported", row: "P2a"},
	{fn: differential.ConvertRuneToString, feature: "syntax.conversion.repr-change", reject: "conversion from rune to string is not supported", row: "P2a"},
	{fn: differential.ConvertInvalidCodePointToString, feature: "syntax.conversion.repr-change", reject: "conversion from rune to string is not supported", row: "P2a"},
	{fn: differential.ConvertByteToString, feature: "syntax.conversion.repr-change", reject: "conversion from byte to string is not supported", row: "P2a"},
	{fn: differential.ConvertFloatProductToInt64, feature: "syntax.conversion.repr-change", reject: "conversion from float64 to int64 is not supported", row: "P2a"},
}

// v2SaturationCases 是浮点越界与 NaN 转整数：Go 里由实现定义（amd64 得最小负数，arm64 只对 32/64 位目标饱和、窄目标回绕），
// v2 的 num.convert 固定为饱和，不与原生比较；v1 在翻译期拒绝。
var v2SaturationCases = []struct {
	fn any
	v2 string
}{
	{differential.SaturateNaNToInt, "0"},
	{differential.SaturateHugeToInt64, "9223372036854775807"},
	{differential.SaturateNegativeHugeToInt32, "-2147483648"},
	{differential.SaturateNegativeToUint8, "0"},
	{differential.SaturateInfToUint64, "18446744073709551615"},
}

// v2IntOnlyCases 是 v1 在翻译期拒绝（int 与浮点、无符号之间的转换，uint 载荷字段）、v2 与原生 Go 比较的 P2c 用例。
var v2IntOnlyCases = []any{
	differential.ConvertToIntFromFloat,
	differential.ConvertNegativeIntToUint,
	differential.ConvertUintToInt64,
	differential.ConvertIntToUint64Uint,
	differential.ConvertIntToFloat,
	differential.ConvertInt8ToInt,
	differential.StructUintFieldIsUint,
	differential.StructUintFieldZero,
}

func TestV2IntOnlyCases(t *testing.T) {
	for _, fn := range v2IntOnlyCases {
		name := funcName(fn)
		t.Run(name, func(t *testing.T) {
			filename := funcFile(fn)
			src, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			opts := differentialOptions(name, filename)
			if _, err := go2wlang.TranslateFileDetailed(src, opts); err == nil {
				t.Fatal("v1 must reject this case")
			}
			opts.Lang = string(capability.V2)
			result, err := go2wlang.TranslateFileDetailed(src, opts)
			if err != nil {
				t.Fatalf("v2 translation rejected: %v", err)
			}
			if want, got := runNative(fn), runTranslated(result.JSON); want.String() != got.String() {
				t.Fatalf("v2 %s %s, native %s\n%s", got, got.detail, want, result.JSON)
			}
		})
	}
}

func TestV2ConversionSaturation(t *testing.T) {
	for _, tc := range v2SaturationCases {
		name := funcName(tc.fn)
		t.Run(name, func(t *testing.T) {
			filename := funcFile(tc.fn)
			src, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			opts := differentialOptions(name, filename)
			if _, err := go2wlang.TranslateFileDetailed(src, opts); diagFeature(err) != "syntax.conversion.repr-change" {
				t.Fatalf("v1: want repr-change rejection, got %v", err)
			}
			opts.Lang = string(capability.V2)
			res, err := go2wlang.TranslateFileDetailed(src, opts)
			if err != nil {
				t.Fatal(err)
			}
			if got := runTranslated(res.JSON); got.String() != tc.v2 {
				t.Fatalf("v2: got %s %s, want %s", got, got.detail, tc.v2)
			}
		})
	}
}

// v2 仍拒绝的转换带 syntax.conversion.other；v1 的同一写法仍是 repr-change。
func TestV2OtherConversionsStillRejected(t *testing.T) {
	for _, fn := range []any{differential.StringBytes, differential.StringRunes} {
		name := funcName(fn)
		filename := funcFile(fn)
		src, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		opts := differentialOptions(name, filename)
		if _, err := go2wlang.TranslateFileDetailed(src, opts); diagFeature(err) != "syntax.conversion.repr-change" {
			t.Fatalf("%s v1: %v", name, err)
		}
		opts.Lang = string(capability.V2)
		if _, err := go2wlang.TranslateFileDetailed(src, opts); diagFeature(err) != "syntax.conversion.other" {
			t.Fatalf("%s v2: %v", name, err)
		}
	}
}

func TestV1FrozenKnownDifferences(t *testing.T) {
	for _, level := range capability.Levels() {
		t.Run(string(level), func(t *testing.T) {
			for _, tc := range v1KnownCases {
				name := funcName(tc.fn)
				t.Run(name, func(t *testing.T) {
					feature, ok := capability.Lookup(tc.feature)
					if !ok {
						t.Fatalf("feature %s is not in the capability table", tc.feature)
					}
					filename := funcFile(tc.fn)
					src, err := os.ReadFile(filename)
					if err != nil {
						t.Fatal(err)
					}
					native := runNative(tc.fn)
					opts := differentialOptions(name, filename)
					opts.Lang = string(level)
					result, err := go2wlang.TranslateFileDetailed(src, opts)
					status := feature.Effective(level)
					if tc.reject != "" && status == capability.Rejected {
						if err == nil || !strings.Contains(err.Error(), tc.reject) {
							t.Fatalf("want rejection %q, got %v", tc.reject, err)
						}
						var diag *go2wlang.DiagnosticError
						if !errors.As(err, &diag) || diag.Feature != tc.feature {
							t.Fatalf("diagnostic feature = %q, want %s", diagFeature(err), tc.feature)
						}
						return
					}
					if err != nil {
						t.Fatalf("translation rejected: %v", err)
					}
					got := runTranslated(result.JSON)
					want := tc.v1
					if status == capability.Supported {
						want = native.String()
					}
					if got.String() != want {
						t.Fatalf("%s at %s: got %s %s, want %s (native %s)\n%s", tc.row, level, got, got.detail, want, native, result.JSON)
					}
					// 行说明里写「Go 一致」的用例 v1 与 Go 相同，其余用例 v1 与 Go 不同。
					if level == capability.V1 && (tc.v1 == native.String()) != strings.Contains(tc.row, "Go 一致") {
						t.Fatalf("%s: v1 %s vs native %s disagrees with the row note", tc.row, tc.v1, native)
					}
				})
			}
		})
	}
}

func diagFeature(err error) string {
	var diag *go2wlang.DiagnosticError
	if errors.As(err, &diag) {
		return diag.Feature
	}
	return ""
}

// assertRegisteredFeature requires a translation rejection at level to carry
// a feature ID that the capability table rejects at that level.
func assertRegisteredFeature(t *testing.T, level capability.Level, err error) {
	t.Helper()
	var diag *go2wlang.DiagnosticError
	if !errors.As(err, &diag) {
		t.Fatalf("rejection %v is not a DiagnosticError", err)
	}
	if _, ok := capability.Lookup(diag.Feature); !ok || capability.Effective(level, diag.Feature) != capability.Rejected {
		t.Fatalf("rejection %v at %s carries feature %q, not rejected at this level", err, level, diag.Feature)
	}
}

func TestUnknownLevelIsRejected(t *testing.T) {
	_, err := go2wlang.TranslateFileDetailed([]byte("package p\nfunc F() int { return 1 }\n"), go2wlang.Options{FuncName: "F", Lang: "wflang/v3"})
	if err == nil || !strings.Contains(err.Error(), "unknown semantic level") {
		t.Fatalf("err = %v", err)
	}
}

// goldenCases are the translated functions whose v1 output is frozen byte for
// byte: every accepted differential case and every accepted v1 known case.
func goldenCases() []any {
	var fns []any
	seen := map[string]bool{}
	add := func(fn any) {
		if name := funcName(fn); !seen[name] {
			seen[name] = true
			fns = append(fns, fn)
		}
	}
	for _, tc := range differentialCases {
		if tc.reject == "" {
			add(tc.fn)
		}
	}
	for _, tc := range v1KnownCases {
		if tc.reject == "" {
			add(tc.fn)
		}
	}
	return fns
}

const (
	goldenDir   = "testdata/golden/v1"
	goldenV2Dir = "testdata/golden/v2"
)

// TestV1TranslationGolden 冻结 v1 的翻译输出：任何字节变化都会让已部署程序的内容版本变化，
// 必须显式 -update-golden 并在提交说明里写原因。v2 的翻译与 v1 只差 lang 时不另存；不同的
// （v2 已支持的特性改变了翻译，或 v1 拒绝而 v2 接受）冻结在 testdata/golden/v2。
func TestV1TranslationGolden(t *testing.T) {
	expected := map[string]bool{}
	expectedV2 := map[string]bool{}
	for _, fn := range goldenCases() {
		name := funcName(fn)
		expected[name+".json"] = true
		t.Run(name, func(t *testing.T) {
			filename := funcFile(fn)
			src, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			opts := differentialOptions(name, filename)
			v1, err := go2wlang.TranslateFileDetailed(src, opts)
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, filepath.Join(goldenDir, name+".json"), append(bytes.TrimRight(v1.JSON, "\n"), '\n'))
			opts.Lang = string(capability.V2)
			v2, err := go2wlang.TranslateFileDetailed(src, opts)
			if err != nil {
				t.Fatal(err)
			}
			// v2 与 v1 只差 lang 时不存 v2 golden；不同（v2 已支持的特性改变了翻译）时冻结在 golden/v2。
			v2Path := filepath.Join(goldenV2Dir, name+".json")
			if bytes.Equal(v2.JSON, bytes.Replace(v1.JSON, []byte(`"wflang/v1"`), []byte(`"wflang/v2"`), 1)) {
				if _, err := os.Stat(v2Path); err == nil {
					t.Fatalf("%s: v2 translation equals v1 again; delete %s", name, v2Path)
				}
				return
			}
			expectedV2[name+".json"] = true
			checkGolden(t, v2Path, append(bytes.TrimRight(v2.JSON, "\n"), '\n'))
		})
	}
	// v1 拒绝、v2 接受的用例只有 v2 golden。
	var v2Only []any
	for _, tc := range v1KnownCases {
		if tc.reject != "" && capability.Effective(capability.V2, tc.feature) == capability.Supported {
			v2Only = append(v2Only, tc.fn)
		}
	}
	for _, tc := range v2SaturationCases {
		v2Only = append(v2Only, tc.fn)
	}
	v2Only = append(v2Only, v2IntOnlyCases...)
	for _, fn := range v2Only {
		name := funcName(fn)
		expectedV2[name+".json"] = true
		t.Run("v2/"+name, func(t *testing.T) {
			filename := funcFile(fn)
			src, err := os.ReadFile(filename)
			if err != nil {
				t.Fatal(err)
			}
			opts := differentialOptions(name, filename)
			opts.Lang = string(capability.V2)
			v2, err := go2wlang.TranslateFileDetailed(src, opts)
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, filepath.Join(goldenV2Dir, name+".json"), append(bytes.TrimRight(v2.JSON, "\n"), '\n'))
		})
	}
	for name := range resultGoldenNames() {
		expected[name] = true
	}
	checkNoStaleGoldens(t, goldenDir, expected)
	if !t.Failed() {
		checkNoStaleGoldens(t, goldenV2Dir, expectedV2)
	}
}

// checkGolden 比较 got 与 golden 文件；-update-golden 时只写有变化或新增的文件并记录差异。
func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	want, err := os.ReadFile(path)
	if err == nil && bytes.Equal(got, want) {
		return
	}
	if !*updateGolden {
		if err != nil {
			t.Fatalf("%v (run go test ./go2wlang -run TestV1TranslationGolden -update-golden)", err)
		}
		t.Fatalf("v1 translation golden %s changed\n got: %s\nwant: %s", path, got, want)
	}
	if err != nil {
		t.Logf("new golden %s", path)
	} else {
		t.Logf("golden %s changed\n old: %s\n new: %s", path, want, got)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, got, 0o644); err != nil {
		t.Fatal(err)
	}
}

// checkNoStaleGoldens 要求 golden 目录里的每个文件都有对应用例；-update-golden 不删除文件，
// 去掉用例时手工删除它的 golden。
func checkNoStaleGoldens(t *testing.T, dir string, expected map[string]bool) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !expected[e.Name()] {
			t.Errorf("golden %s has no test case; delete it by hand if the case was removed", filepath.Join(dir, e.Name()))
		}
	}
}

// featureLiterals 收集 go2wlang 源码里传给 unsupported / unsupportedAt 的特性 ID 字面量。
func featureLiterals(t *testing.T) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || (sel.Sel.Name != "unsupported" && sel.Sel.Name != "unsupportedAt") || len(call.Args) == 0 {
					return true
				}
				switch arg := call.Args[0].(type) {
				case *ast.BasicLit:
					id, _ := strconv.Unquote(arg.Value)
					out[id] = true
				case *ast.BinaryExpr:
					// "syntax.builtin."+builtin.Name()
					lit, _ := arg.X.(*ast.BasicLit)
					if lit == nil {
						t.Errorf("%s: feature argument is not a literal", fset.Position(arg.Pos()))
						return true
					}
					prefix, _ := strconv.Unquote(lit.Value)
					out[prefix+"*"] = true
				default:
					t.Errorf("%s: feature argument is not a literal", fset.Position(arg.Pos()))
				}
				return true
			})
		}
	}
	return out
}

// 翻译器的每个拒绝点都带能力表里登记为 v1 拒绝的特性 ID；能力表里每个 v1 拒绝的
// syntax / type.boundary 特性都有对应的拒绝点。
func TestRejectionPointsMatchCapabilityTable(t *testing.T) {
	used := featureLiterals(t)
	for id := range used {
		if strings.HasSuffix(id, "*") {
			continue
		}
		if f, ok := capability.Lookup(id); !ok || (f.V1 != capability.Rejected && f.V2 != capability.Rejected) {
			t.Errorf("rejection point uses %q, which is not rejected at any level", id)
		}
	}
	if !used["syntax.builtin.*"] {
		t.Fatal("builtin rejection point not found")
	}
	// 翻译器不支持的 Go 内建函数各有一行 syntax.builtin.<名字>。
	handled := go2wlang.SupportedBuiltins
	for _, name := range types.Universe.Names() {
		if _, ok := types.Universe.Lookup(name).(*types.Builtin); !ok || handled[name] {
			continue
		}
		if _, ok := capability.Lookup("syntax.builtin." + name); !ok {
			t.Errorf("Go builtin %s has no syntax.builtin.%s capability", name, name)
		}
	}
	for id := range v2OnlyBuiltinFeatures {
		f, ok := capability.Lookup(id)
		if !ok || f.V1 != capability.Rejected || f.V2 != capability.Supported {
			t.Errorf("v2-only builtin %s must be V1=rejected, V2=supported in the capability table, got %+v", id, f)
		}
	}
	for _, f := range capability.Features() {
		if (f.V1 != capability.Rejected && f.V2 != capability.Rejected) || used[f.ID] {
			continue
		}
		if strings.HasPrefix(f.ID, "syntax.builtin.") {
			continue
		}
		// v2-only 内建：v1 下 runtime 不提供（v2OnlyOps 使同名调用返回 E_OPERATOR_NOT_FOUND），
		// 不是翻译期的拒绝点，只豁免这份白名单。
		if v2OnlyBuiltinFeatures[f.ID] {
			continue
		}
		t.Errorf("capability %s is rejected but no rejection point uses it", f.ID)
	}
}

// v2OnlyBuiltinFeatures 是不由翻译器拒绝点使用、V1 为 rejected 的 builtin.* 能力。
var v2OnlyBuiltinFeatures = map[string]bool{"builtin.type.retag": true}

const (
	supportFile  = "SUPPORT.md"
	tableBegin   = "<!-- capability-table:begin（由 go test ./go2wlang -run TestSupportCapabilityTable -update-support 生成） -->"
	tableEnd     = "<!-- capability-table:end -->"
	layerHeading = "### "
)

// capabilityTableMarkdown 由能力表生成 SUPPORT.md 的「能力表」一节。
func capabilityTableMarkdown() string {
	var b strings.Builder
	layers := []struct {
		layer capability.Layer
		title string
	}{
		{capability.LayerSyntax, "语法形态（go2wlang；未列出的已支持形态见上文各节）"},
		{capability.LayerType, "类型形态（runtime 能执行的类型；go2wlang 类型表拒绝的跨边界类型）"},
		{capability.LayerBuiltin, "内建运算与函数（runtime）"},
		{capability.LayerSemantics, "值语义"},
	}
	for _, l := range layers {
		fmt.Fprintf(&b, "\n%s%s\n\n| ID | v1 | v2 | 说明 |\n| --- | --- | --- | --- |\n", layerHeading, l.title)
		var rows []capability.Feature
		for _, f := range capability.Features() {
			if f.Layer == l.layer {
				rows = append(rows, f)
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
		for _, f := range rows {
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", f.ID, f.V1, f.V2, strings.ReplaceAll(f.Summary, "|", "\\|"))
		}
	}
	return b.String()
}

func TestSupportCapabilityTable(t *testing.T) {
	raw, err := os.ReadFile(supportFile)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	begin := strings.Index(doc, tableBegin)
	end := strings.Index(doc, tableEnd)
	if begin < 0 || end < begin {
		t.Fatalf("%s lacks the capability table markers", supportFile)
	}
	want := capabilityTableMarkdown()
	got := doc[begin+len(tableBegin) : end]
	if got == want {
		return
	}
	if !*updateSupport {
		t.Fatalf("%s capability table is stale; run go test ./go2wlang -run TestSupportCapabilityTable -update-support", supportFile)
	}
	doc = doc[:begin+len(tableBegin)] + want + doc[end:]
	if err := os.WriteFile(supportFile, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// resultGoldenCase 冻结一次翻译的完整 Result（JSON、Imports、Entry、Types）：带结构体入参的
// 入口、宿主包与导入别名、PackageAliases。
type resultGoldenCase struct {
	name string
	path string
	opts go2wlang.Options
}

var levelAppFlows = filepath.Join("testdata", "levelapp", "flows")

func resultGoldenCases() []resultGoldenCase {
	flows, _ := filepath.Abs(filepath.Join(levelAppFlows, "flows.go"))
	alias, _ := filepath.Abs(filepath.Join(levelAppFlows, "alias.go.txt"))
	host := []string{"example.com/levelapp/svc"}
	return []resultGoldenCase{
		{name: "TypedFlow", path: flows, opts: go2wlang.Options{FuncName: "TypedFlow", Filename: flows, Dir: filepath.Dir(flows),
			TranslateHelpers: true, HostPackages: host, EmbedImportMap: true}},
		{name: "MapFlow", path: flows, opts: go2wlang.Options{FuncName: "MapFlow", Filename: flows, Dir: filepath.Dir(flows),
			TranslateHelpers: true, HostPackages: host}},
		{name: "AliasFlow", path: alias, opts: go2wlang.Options{FuncName: "AliasFlow", Filename: "alias.go",
			PackageAliases: map[string]string{"ext": "example.com/missing/ext"}, EmbedImportMap: true}},
	}
}

// resultGoldenNames 是 resultGoldenCases 的 golden 文件名。
func resultGoldenNames() map[string]bool {
	out := map[string]bool{}
	for _, tc := range resultGoldenCases() {
		out[tc.name+".result.json"] = true
	}
	return out
}

func TestV1ResultGolden(t *testing.T) {
	for _, tc := range resultGoldenCases() {
		t.Run(tc.name, func(t *testing.T) {
			src, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			res, err := go2wlang.TranslateFileDetailed(src, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.MarshalIndent(struct {
				Program  json.RawMessage
				Imports  map[string]string
				FuncName string
				Entry    go2wlang.EntrySignature
				Types    any
			}{res.JSON, res.Imports, res.FuncName, res.Entry, res.Types}, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			checkGolden(t, filepath.Join(goldenDir, tc.name+".result.json"), append(got, '\n'))
		})
	}
}

// v1PayloadCase 是入参经 JSON 载荷解码（registry codec）的冻结用例，对应 Tenuto
// go-subset.md 的 GD-6、GD-7、GD-8。row 里写「Go 一致」的用例 v1 与 Go 相同。
type v1PayloadCase struct {
	fn      any
	feature string
	v1      string
	// v2Pending 是特性在 v2 尚未支持、但 v2 结果已与 v1 不同（受其他已完成特性影响）时的 v2 结果。
	v2Pending string
	row       string
	// payload 为空时用 v1Payload。
	payload string
}

const namedPayload = `{"st":"s","sv":"s","tags":["a","b"],"counts":{"k":4},"pri":3,"prip":5,"mode":"fast","items":["x","y"],"Nested":{"s":"n","t":["q"],"p":7}}`

const boxPayloadJSON = `{"meta":{"n":7,"s":"x","l":[1,2.5]},"items":[1,"a",true,null,{"k":2}],"m":{"x":3,"y":{"z":4}},"count":9}`

const v1Payload = `{"count":3,"other":3,"ref":{"items":["a"]},"ref2":{"items":["a"]},"h":{"p":{"items":["a"]}},"plain":{"n":3},"sp":["x","yz"],"ri":null,"rp":null,"st":"s","sv":"s"}`

var v1PayloadCases = []v1PayloadCase{
	{fn: differential.PayloadDerefCount, feature: "semantics.pointer-cell", v1: "failure", row: "GD-7：E_TYPE ptr.deref expects pointer"},
	{fn: differential.PayloadPointerInAnyEqualsValue, feature: "semantics.pointer-cell", v1: "false", row: "GD-8（Go 一致）"},
	{fn: differential.PayloadPointerInAnyAssertPointer, feature: "semantics.pointer-cell", v1: "true", row: "GD-8（Go 一致）"},
	{fn: differential.PayloadPointerInAnyAssertInt, feature: "semantics.pointer-cell", v1: "true", row: "GD-8"},
	{fn: differential.PayloadStructsWithPointerFieldsCompare, feature: "semantics.pointer-cell", v1: "true", row: "GD-6：含指针字段的结构体按内容比较"},
	{fn: differential.PayloadAnyStructPointersWithSliceCompare, feature: "semantics.pointer-cell", v1: "true", row: "GD-6：纯 wlang 按内容比较为 true；Tenuto 的 workflow.Equal 在这里 panic"},
	// P2b：载荷里的指针单元。
	{fn: differential.PayloadStructPointerAliasWrite, feature: "semantics.pointer-cell", v1: `["b"]`, row: "P2b 结构体指针别名写入（Go 一致）"},
	{fn: differential.PayloadStructPointersCompare, feature: "semantics.pointer-cell", v1: "[true,true]", row: "P2b 结构体指针按内容比较"},
	{fn: differential.PayloadScalarPointersCompare, feature: "semantics.pointer-cell", v1: "failure", row: "P2b 基础类型指针：v1 解引用失败"},
	{fn: differential.PayloadStructWithStructPointerField, feature: "semantics.pointer-cell", v1: "[true,true]", row: "P2b 结构体里的结构体指针字段（GD-6）"},
	{fn: differential.PayloadDecodedStructEqualsLiteral, feature: "semantics.pointer-cell", v1: "true", row: "P2b 载荷解码的结构体与字面量相等，字段别名不参与比较（Go 一致）"},
	{fn: differential.PayloadSlicePointerDeref, feature: "semantics.pointer-cell", v1: "failure", row: "P2b *[]T 解引用后 len、下标、range：v1 E_TYPE ptr.deref expects pointer"},
	{fn: differential.PayloadNamedNilInAny, feature: "semantics.pointer-cell", v1: "[true,true,true]", row: "P2b 复审：具名 slice / 指针类型的 nil 放进 any"},
	{fn: differential.PayloadNamedStatusCompare, feature: "semantics.named-type-identity", v1: "failure", row: "P2d：载荷里的具名基础类型（含 *Status 解引用）与字面量比较；v1 解引用失败"},
	{fn: differential.PayloadNamedOps, feature: "semantics.named-type-identity", v1: "failure", row: "P2d：载荷里的具名字段与指向具名类型的指针", payload: namedPayload},
	{fn: differential.PayloadNamedNested, feature: "semantics.named-type-identity", v1: "failure", row: "P2d：嵌套结构体里的具名字段", payload: namedPayload},
	{fn: differential.PayloadNamedAssign, feature: "semantics.named-type-identity", v1: "failure", row: "P2d：载荷字段赋值", payload: namedPayload},
	{fn: differential.PayloadSelfLoop, feature: "semantics.pointer-cell", v1: `"a"`, row: "自环结构体赋值经 registry 校验（Go 一致；修复前校验无限递归、栈溢出打崩进程）", payload: `{"node":{"name":"a"}}`},
	{fn: differential.PayloadNilPointer, feature: "semantics.pointer-cell", v1: "[false,true]", row: "P2b nil 指针（Go 一致）"},
	// P2e：any 槽位里的 JSON 数字与容器（v2box.go）。
	{fn: differential.PayloadAnyNumberTypes, feature: "semantics.interface-boxing", v1: "failure", row: "P2e：any 槽位的 JSON 数字（v1 int64，v2 float64）", payload: boxPayloadJSON},
	{fn: differential.PayloadAnyContainersAssert, feature: "semantics.interface-boxing", v1: "failure", row: "P2e", payload: boxPayloadJSON},
	{fn: differential.PayloadAnyArithmeticOnSlots, feature: "semantics.interface-boxing", v1: "failure", row: "P2e", payload: boxPayloadJSON},
	{fn: differential.PayloadAnySlotWrite, feature: "semantics.interface-boxing", v1: `[false,true,false]`, row: "P2e", payload: boxPayloadJSON},
}

func TestV1FrozenPayloadResults(t *testing.T) {
	for _, level := range capability.Levels() {
		t.Run(string(level), func(t *testing.T) {
			for _, tc := range v1PayloadCases {
				name := funcName(tc.fn)
				t.Run(name, func(t *testing.T) {
					filename := funcFile(tc.fn)
					src, err := os.ReadFile(filename)
					if err != nil {
						t.Fatal(err)
					}
					opts := differentialOptions(name, filename)
					opts.Lang = string(level)
					res, err := go2wlang.TranslateFileDetailed(src, opts)
					if err != nil {
						t.Fatal(err)
					}
					payload := v1Payload
					if tc.payload != "" {
						payload = tc.payload
					}
					native := runNativePayload(tc.fn, payload)
					got := runTranslatedPayload(t, level, res, payload)
					want := tc.v1
					if capability.Effective(level, tc.feature) == capability.Supported {
						want = native.String()
					} else if level != capability.V1 && tc.v2Pending != "" {
						want = tc.v2Pending
					}
					if got.String() != want {
						t.Fatalf("%s at %s: got %s %s, want %s (native %s)", tc.row, level, got, got.detail, want, native)
					}
					if level == capability.V1 && (tc.v1 == native.String()) != strings.Contains(tc.row, "Go 一致") {
						t.Fatalf("%s: v1 %s vs native %s disagrees with the row note", tc.row, tc.v1, native)
					}
				})
			}
		})
	}
}

func runNativePayload(fn any, payload string) (out outcome) {
	defer func() {
		if r := recover(); r != nil {
			out = outcome{failed: true, detail: fmt.Sprint(r)}
		}
	}()
	in := reflect.New(reflect.TypeOf(fn).In(1))
	if err := json.Unmarshal([]byte(payload), in.Interface()); err != nil {
		return outcome{failed: true, detail: err.Error()}
	}
	result := reflect.ValueOf(fn).Call([]reflect.Value{reflect.ValueOf(context.Background()), in.Elem()})[0].Interface()
	raw, _ := json.Marshal(result)
	return outcome{value: normalJSON(raw)}
}

// runTranslatedPayload 按程序的语义级别解码载荷（宿主的职责：v2 程序的载荷用 DecodeJSONValueAt(V2)）。
func runTranslatedPayload(t *testing.T, level capability.Level, res *go2wlang.Result, payload string) (out outcome) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			out = outcome{value: fmt.Sprintf("interpreter crash: %v", r)}
		}
	}()
	reg := wflang.DefaultRegistry()
	prog, err := wflang.NewEngine(wflang.EngineOptions{Registry: reg}).CompileJSON(res.JSON)
	if err != nil {
		return outcome{failed: true, detail: "compile: " + err.Error()}
	}
	in, err := reg.DecodeJSONValueAt(level, res.Entry.Input, json.RawMessage(payload))
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	value, err := prog.Run(context.Background(), wflang.RunOptions{Vars: map[string]any{res.Entry.InputVar: in}})
	if err != nil {
		return outcome{failed: true, detail: err.Error()}
	}
	// 宿主读程序结果：v2 的 any 槽位装箱，经 types.Unbox 还原成 v1 形态的 Go 值（接口装箱的宿主边界）。
	raw, _ := json.Marshal(wltypes.Unbox(value))
	return outcome{value: normalJSON(raw)}
}

// v2 拒绝 Go 编译不过的常量转换（溢出），不在运行期回绕；合法的常量转换在翻译期折叠。
func TestV2RejectsOverflowingConstantConversion(t *testing.T) {
	src := []byte("package p\nfunc Bad() int8 {\n\tconst n int64 = 300\n\treturn int8(n)\n}\nfunc Good() int8 {\n\tconst n int64 = 100\n\treturn int8(n)\n}\n")
	for _, level := range capability.Levels() {
		_, err := go2wlang.TranslateFileDetailed(src, go2wlang.Options{FuncName: "Bad", Lang: string(level)})
		if err == nil {
			t.Fatalf("%s: overflowing constant conversion accepted", level)
		}
		if level == capability.V2 && !strings.Contains(err.Error(), "does not type-check") {
			t.Fatalf("v2: %v", err)
		}
		res, err := go2wlang.TranslateFileDetailed(src, go2wlang.Options{FuncName: "Good", Lang: string(level)})
		if err != nil {
			t.Fatalf("%s: valid constant conversion rejected: %v", level, err)
		}
		if got := runTranslated(res.JSON); got.String() != "100" {
			t.Fatalf("%s: got %s %s", level, got, got.detail)
		}
	}
}

// v2 拒绝静态类型不可比较的比较（只在类型检查有错误时可能出现）；v1 照常翻译（冻结）。
func TestV2RejectsIncomparableComparison(t *testing.T) {
	src := []byte("package p\nfunc F() bool {\n\txs := []int{1}\n\tys := []int{1}\n\treturn xs == ys\n}\nfunc G() bool {\n\tvar xs []int\n\treturn xs == nil\n}\n")
	if _, err := go2wlang.TranslateFileDetailed(src, go2wlang.Options{FuncName: "F"}); err != nil {
		t.Fatalf("v1: %v", err)
	}
	_, err := go2wlang.TranslateFileDetailed(src, go2wlang.Options{FuncName: "F", Lang: string(capability.V2)})
	if diagFeature(err) != "syntax.compare.incomparable" || !strings.Contains(err.Error(), ".go:5:") && !strings.Contains(err.Error(), "input.go:5") {
		t.Fatalf("v2: %v (%s)", err, diagFeature(err))
	}
	if _, err := go2wlang.TranslateFileDetailed(src, go2wlang.Options{FuncName: "G", Lang: string(capability.V2)}); err != nil {
		t.Fatalf("v2 comparison with nil rejected: %v", err)
	}
}

// v2 拒绝把定长数组装进接口（各个装箱位置）；v1 不变；数组本身、struct 字段里的数组、slice 不受影响。
func TestV2RejectsFixedArrayBoxing(t *testing.T) {
	const feature = "syntax.array.interface-boxing"
	cases := []struct {
		name   string
		body   string
		reject bool
	}{
		{"assign", "var x any\n\tx = [2]int{1, 2}\n\t_ = x\n\treturn 0", true},
		{"var decl", "var x any = [2]int{1, 2}\n\t_ = x\n\treturn 0", true},
		{"call arg", "sink([2]int{1, 2})\n\treturn 0", true},
		{"variadic arg", "sink2(1, [2]int{1, 2})\n\treturn 0", true},
		{"conversion", "x := any([2]int{1, 2})\n\t_ = x\n\treturn 0", true},
		{"composite elem", "xs := []any{[2]int{1, 2}}\n\treturn len(xs)", true},
		{"map value", "m := map[string]any{\"a\": [2]int{1, 2}}\n\treturn len(m)", true},
		{"struct field", "h := holder{V: [2]int{1, 2}}\n\t_ = h\n\treturn 0", true},
		{"compare with any", "var x any\n\treturn len([]bool{x == [2]int{1, 2}})", true},
		{"func lit return", "f := func() any { return [2]int{1, 2} }\n\t_ = f\n\treturn 0", true},
		{"builtins are fine", "xs := make([]int, 0, 2)\n\txs = append(xs, 1)\n\tp := new(int)\n\tm := map[string]int{}\n\tdelete(m, \"a\")\n\treturn len(xs) + *p", false},
		{"unresolved import call", "missing.Do(1)\n\treturn 0", false},
		{"slice is fine", "xs := []any{[]int{1, 2}}\n\treturn len(xs)", false},
		{"array alone is fine", "a := [2]int{1, 2}\n\tb := [2]int{1, 2}\n\tif a == b {\n\t\treturn 1\n\t}\n\treturn 0", false},
		{"array in struct is fine", "h := plain{V: [2]int{1, 2}}\n\treturn h.V[0]", false},
	}
	for _, tc := range cases {
		src := []byte("package p\nimport \"example.com/nothere/missing\"\ntype holder struct{ V any }\ntype plain struct{ V [2]int }\n" +
			"func sink(x any) {}\nfunc sink2(n int, xs ...any) {}\nfunc F() int {\n\t" + tc.body + "\n}\n")
		if _, err := go2wlang.TranslateFileDetailed(src, go2wlang.Options{FuncName: "F"}); err != nil && diagFeature(err) == feature {
			t.Errorf("%s: v1 must not reject: %v", tc.name, err)
		}
		_, err := go2wlang.TranslateFileDetailed(src, go2wlang.Options{FuncName: "F", Lang: string(capability.V2)})
		if got := diagFeature(err) == feature; got != tc.reject {
			t.Errorf("%s: v2 rejected=%v, want %v (err %v)", tc.name, got, tc.reject, err)
		}
	}
}
