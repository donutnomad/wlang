// Package capability 是 wlang 的语义级别与能力表：go2wlang 能翻译的 Go 语法形态、
// runtime 能执行的类型形态与内建函数、以及值语义特性，按语义级别给出状态。
//
// 语义级别随程序携带：WLang 封套的 lang 字段（"wflang/v1"、"wflang/v2"），
// go2wlang 的 Options.Lang 写入它，runtime 执行时从程序的 lang 读取。
// 每个级别的行为冻结：升级模块版本不改变已有级别的执行结果与翻译输出。
package capability

import (
	"fmt"
	"sort"
)

// Level 是语义级别，取值与 WLang 封套的 lang 字段相同。
type Level string

const (
	// V1 是现有语义，冻结。缺省级别。
	V1 Level = "wflang/v1"
	// V2 是完整 Go 值语义的目标级别。能力表里状态为 Planned 的特性在 V2 下按 V1 行为执行。
	V2 Level = "wflang/v2"
)

// Default 是程序与翻译选项未声明级别时使用的级别。
const Default = V1

// Levels 按版本顺序列出全部已识别的语义级别。
func Levels() []Level { return []Level{V1, V2} }

// ParseLevel 严格解析语义级别：空串与 "wflang/v1" 是 V1，"wflang/v2" 是 V2，其余返回错误。
// go2wlang 用它校验 Options.Lang。
func ParseLevel(lang string) (Level, error) {
	switch Level(lang) {
	case "", V1:
		return V1, nil
	case V2:
		return V2, nil
	}
	return "", fmt.Errorf("unknown semantic level %q (want %q or %q)", lang, V1, V2)
}

// LevelOf 是 runtime 执行程序时使用的级别："wflang/v2" 是 V2，其余（含空串与未识别的
// lang 字符串）是 V1。引入级别之前 runtime 对任何 lang 都按 V1 执行，这一点属于 V1 冻结的行为。
func LevelOf(lang string) Level {
	if Level(lang) == V2 {
		return V2
	}
	return V1
}

// Layer 是特性所属的层。
type Layer string

const (
	// LayerSyntax：go2wlang 能翻译的 Go 语法形态。未在表中列为 Rejected 的语法形态都能翻译，
	// 清单见 go2wlang/SUPPORT.md。
	LayerSyntax Layer = "syntax"
	// LayerType：runtime 能执行的类型形态，以及 go2wlang 类型表（json/plain-v1）接受的跨边界类型。
	LayerType Layer = "type"
	// LayerBuiltin：runtime 的内建运算与函数（JSON 程序里的运算名）。
	LayerBuiltin Layer = "builtin"
	// LayerSemantics：Go 值语义特性。
	LayerSemantics Layer = "semantics"
)

// Status 是特性在某个级别下的状态。
type Status string

const (
	// Supported：翻译或执行，结果与 Go 相同。
	Supported Status = "supported"
	// Rejected：go2wlang 翻译期拒绝，诊断带 file:line 与特性 ID（DiagnosticError.Feature）。
	Rejected Status = "rejected"
	// Differs：接受该写法，结果与 Go 不同；该级别冻结这个结果。
	Differs Status = "differs"
	// Planned：该级别的目标行为尚未实现，当前按 V1 的行为执行（V1 是 Rejected 的继续拒绝，
	// V1 是 Differs 的得到 V1 的结果）。
	Planned Status = "planned"
)

// Feature 是能力表的一行。ID 稳定，删除或改名属于不兼容变更。
type Feature struct {
	ID      string
	Layer   Layer
	Summary string
	V1      Status
	V2      Status
}

// At 返回特性在 level 下的状态；未识别的级别按 V1。
func (f Feature) At(level Level) Status {
	if level == V2 {
		return f.V2
	}
	return f.V1
}

// Effective 返回特性在 level 下实际表现的状态：Planned 按 V1 的状态。
func (f Feature) Effective(level Level) Status {
	s := f.At(level)
	if s == Planned {
		return f.V1
	}
	return s
}

var byID = func() map[string]int {
	m := make(map[string]int, len(table))
	for i, f := range table {
		if _, dup := m[f.ID]; dup {
			panic("capability: duplicate feature " + f.ID)
		}
		m[f.ID] = i
	}
	return m
}()

// Features 返回能力表的副本，按 ID 排序。
func Features() []Feature {
	out := make([]Feature, len(table))
	copy(out, table)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Lookup 按 ID 查找特性。
func Lookup(id string) (Feature, bool) {
	i, ok := byID[id]
	if !ok {
		return Feature{}, false
	}
	return table[i], true
}

// Effective 返回 id 在 level 下实际表现的状态；未登记的 ID 返回空串。
func Effective(level Level, id string) Status {
	f, ok := Lookup(id)
	if !ok {
		return ""
	}
	return f.Effective(level)
}
