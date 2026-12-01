package errors

import "errors"

// 错误码契约：下列错误码与分类是稳定的，宿主（例如 Tenuto 的 Worker）按它们分类失败。
// 新增错误码在 Codes 末尾追加；已有错误码的字符串、分类与下列哨兵错误的含义不变。

// Class 是错误码的分类。
type Class string

const (
	// ClassStatic：解析、编译、静态检查期的错误，程序没有开始执行。
	ClassStatic Class = "static"
	// ClassGoPanic：对应 Go 运行时 panic 的错误（越界、写 nil map、整数除以零、显式 panic、
	// nil 接收者、宿主函数 panic）。
	ClassGoPanic Class = "go-panic"
	// ClassProgramDefect：程序违反自身的类型系统或绑定规则（运算或赋值的类型不符、写只读绑定、
	// 运行期找不到符号）。经过 Go 类型检查的翻译产物出现这类错误，来源是翻译或解释器缺陷。
	// E_TYPE 有两个可区分的子类，见 ErrPayloadDecode 与 ErrTypeAssertion。
	ClassProgramDefect Class = "program-defect"
	// ClassBudget：执行预算或值大小上限耗尽。
	ClassBudget Class = "budget"
	// ClassHost：宿主侧拒绝（能力未授予、宿主错误）。
	ClassHost Class = "host"
	// ClassSession：会话与协程协议错误（lang 冲突、yield token 不符、协程错误）。
	ClassSession Class = "session"
)

// CodeInfo 是错误码清单的一行。
type CodeInfo struct {
	Code  string
	Class Class
}

// Codes 返回稳定的错误码清单。
func Codes() []CodeInfo {
	return []CodeInfo{
		{CodeJSONDecode, ClassStatic},
		{CodeASTShape, ClassStatic},
		{CodeOperatorNotFound, ClassStatic},
		{CodeAmbiguousOverload, ClassStatic},
		{CodeInvalidControlFlow, ClassStatic},
		{CodeRuntime, ClassGoPanic},
		{CodePanic, ClassGoPanic},
		{CodeNilReceiver, ClassGoPanic},
		{CodeType, ClassProgramDefect},
		{CodeReadonlyVar, ClassProgramDefect},
		{CodeSymbol, ClassProgramDefect},
		{CodeBudget, ClassBudget},
		{CodeCapability, ClassHost},
		{CodeHost, ClassHost},
		{CodeLangVersionConflct, ClassSession},
		{CodeYieldTokenMismatch, ClassSession},
		{CodeRoutine, ClassSession},
	}
}

// ClassOf 返回错误码的分类；不在清单里的错误码返回空串。
func ClassOf(code string) Class {
	for _, c := range Codes() {
		if c.Code == code {
			return c.Class
		}
	}
	return ""
}

// E_TYPE 的子类。对应的 LangError 以它们为 Cause，用 errors.Is 判断；错误码与消息不变。
var (
	// ErrPayloadDecode：载荷（JSON）按声明类型解码失败，属于数据错误。
	ErrPayloadDecode = errors.New("payload decode")
	// ErrTypeAssertion：非 comma-ok 类型断言 x.(T) 失败，对应 Go 的 panic。
	ErrTypeAssertion = errors.New("type assertion")
)
