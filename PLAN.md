# Go 闭包函数值与 go2wlang 补偿流程翻译实施计划

**Goal:** 让 wlang 能表达并执行 Go 补偿栈模式：闭包函数值、defer closure、函数数组、数组追加、数组下标调用、命名返回值经 defer 改写。

**Architecture:** 在 wlang runtime 增加一等函数值和 Go 风格引用捕获；go2wlang 识别 Go 子集并生成 `fn/call` JSON。示例和一致性测试使用本地 stub workflow/temporal 包。

**Tech Stack:** Go AST/go/types、现有 compiler/runtime/types/go2wlang/cmd/go2wl。

---

## Key Changes

- 新增 wlang 函数值：
  - 类型 helper：`types.FuncType(params, returns)`，用于 `func<(P1,P2)->R>` 这类类型名。
  - AST：`FuncLit`、`FuncCall`。
  - JSON：
    - `{"fn":{"params":[["ctx","workflow.Context"],["reason","FailureReason"]],"returns":["error"],"do":[...]}}`
    - `{"call":{"fn":{"var":"comp"},"args":[{"var":"ctx"},{"var":"reason"}]}}`
  - runtime 闭包捕获当前 lexical scope，变量按 Go 引用捕获语义共享 cell。

- 扩展 `defer`：
  - `ast.Defer` 接受 host call 或 function call。
  - `defer func(){...}()` 翻译为 deferred `call`。
  - defer 执行顺序保持 LIFO，闭包执行时可读写捕获变量。

- 增加命名返回表达能力：
  - JSON：单变量 `{"return":{"named":"err"}}`；多命名结果 `{"return":{"named":["out","err"]}}`，可带 `"expr"` 先求值并逐位赋给结果参数。
  - 语义：函数帧（含顶层 program 与 routine body 的隐式函数帧）返回时先执行 defer，再读取命名结果的最终值；显式 `return out, err` 也在 defer 之前完成赋值。
  - go2wlang 对 `func(...)(out T, err error)` 初始化函数帧根作用域的结果变量，把裸 `return` 与 `return expr...` 统一翻成命名结果列表（显式形式带 `expr`），入口 program、FuncLit 与结果类型列表由同一次结果字段解析生成。

- 增加 array 原生方法：
  - `{"arr.push":[arr, value]}`：原地追加，返回 `null`。
  - `{"arr.get":[arr, index]}`：返回元素。
  - `{"arr.len":[arr]}`：返回 `int64`。
  - 受 `Budget.MaxArrayLength` 约束。

- 扩展 go2wlang：
  - `ast.FuncLit` 作为值翻译为 `fn`。
  - `append(xs, v)` 翻译为 `arr.push(xs, v)` 表达式语句或赋值中的等价语句序列。
  - `len(xs)` 翻译为 `arr.len(xs)`。
  - `xs[i]` 翻译为 `arr.get(xs, i)`。
  - `xs[i](args...)` 翻译为 dynamic `call`。
  - 支持 `for i := len(xs)-1; i >= 0; i--` 反向循环。
  - 保留现有包函数、结构体方法、结构体字面量、导入映射能力。

## Docs And Examples

- 更新 `LANGUAGE.md`：函数值、闭包捕获、dynamic call、defer closure、`return named`、`arr.push/get/len`。
- 更新 `go2wlang/README.md` 和 `go2wlang/SUPPORT.md`：新增支持清单、Go 子集限制、参数传递说明、导入元数据说明。
- 新增 go2wlang 示例：
  - 一个接近用户给出的 OrderWorkflow 补偿流程。
  - 使用本地 stub 的 `workflow.ExecuteActivity(...).Get(...)`、`temporal.NewApplicationError(...)`。
  - 包含外部包函数、结构体方法、结构体字面量、闭包捕获 `input/reserve/failedStep/err`。

## Test Plan

- runtime 单元测试：
  - closure 读取和修改外层变量。
  - closure 存入 `array<func<...>>`，`arr.push` 后 `arr.get` 调用。
  - `defer func(){...}()` 修改 `err`，`return named err` 返回修改后的值。
  - deferred closure LIFO 顺序。
  - `arr.push/get/len` 类型错误、越界、预算错误。

- go2wlang 转换测试：
  - `func(...) (err error)` 命名返回转换。
  - `append(compensations, func(...){...})` 输出 `arr.push`。
  - `compensations[i](ctx, reason)` 输出 `arr.get` + `call`。
  - 反向补偿 loop 输出可执行 `fori`。
  - 包函数和结构体方法归属保持准确。

- 行为一致性测试：
  - Go 原函数用 stub workflow 执行一次。
  - go2wlang 生成 JSON 后通过 wlang runtime 执行一次。
  - 对比 activity 调用顺序、补偿调用顺序、最终 error 类型/消息。

- 验证命令：
  - `env -u GOROOT -u GOTOOLCHAIN go test ./...`

## Assumptions

- Temporal 示例使用本地 stub 类型和函数验证翻译能力。
- 闭包变量按 Go 引用捕获。
- wlang 原生 array 添加方法使用 `arr.push` 原地追加。
- Go 的 `append` 在 go2wlang 中作为输入模式识别，wlang JSON 输出使用 `arr.push`。
- 命名返回使用根作用域变量加 `return named` 语义。

---

# 语义级别 v2 实施设计（P2）

P1（本分支）已落地：`capability` 包的语义级别（`wflang/v1` 缺省、`wflang/v2`）与能力表；go2wlang `Options.Lang` 严格校验并写入封套 `lang`，`translator.level` 是翻译期的分支点；runtime `Executor.level` 在 `RunProgram` 里取自 `capability.LevelOf(p.Lang)`，子 Executor 继承，是运行期的分支点；不经 `RunProgram` 的入口（宿主直接 `Exec`、`Eval`、`InvokeClosure`，wflang `EvalAt`）用 `Executor.SetLevel` 指定；`DiagnosticError.Feature`；错误码契约 `errors.Codes()` 与 E_TYPE 子类 `ErrPayloadDecode`、`ErrTypeAssertion`。P1 的 v2 行为与 v1 相同：能力表里 v2 状态为 `planned` 的特性按 v1 执行。

## 完成判据与隔离规则

- 每一项完成时把能力表里对应特性的 `V2` 从 `Planned` 改成 `Supported`。`go2wlang/levels_test.go` 的 `v1KnownCases` 与 `runtime/levels_test.go` 的 `TestV1FrozenRuntimeResults` 按 `capability.Effective` 取期望：改成 `Supported` 后 v2 必须等于原生 Go，v1 仍必须等于冻结值。
- `go2wlang/testdata/golden/v1/` 不得变化；`TestV1TranslationGolden` 里「v2 与 v1 只差 lang」的断言在第一项落地时改成只对未受影响的用例成立（按特性分组的 v2 golden 另存 `testdata/golden/v2/`）。
- Tenuto 表达式矩阵（`internal/bizprobe/matrix`）在 v2 下零差异；v1 的差异全部仍在台账里。
- 级别分支只出现在三处：go2wlang 读 `t.level`；runtime 读 `e.level`（不接 Executor 的辅助函数显式传 `capability.Level`）；registry 的 codec 由 runtime 传入级别。v1 路径的代码不改动，分支写成 `if level == capability.V2 { 新逻辑 } else { 原逻辑 }`，原逻辑原样保留。
- 新增的 runtime 内建（例如 `num.convert`）只由 v2 翻译产生，v1 程序不含它们，新增不影响 v1；同时加进能力表 `builtin.*`（`TestBuiltinsMatchCapabilityTable` 强制）。

## 各项设计

状态：P2a（第 1、2 项）、P2b（第 3 项）已完成并合入 main；P2c（第 4 项）已完成（分支 `donutnomad/v2-p2c`），其余待做。

### 1. 裸块的块作用域（`semantics.block-scope`）

- **已完成（P2a）。** 实现与设计一致：v2 下裸块生成 `if true` 分支（只针对语句列表里的裸块，`else { ... }` 分支不包裹）。

- 现状：`translate.go` 的 `*ast.BlockStmt` 只在翻译期压一层名字帧，输出的语句展平进外层，块内 `x := 2` 生成 `let x`，运行期写到外层同名变量（`KnownBareBlockShadow` v1 = 2，Go = 1）。Tenuto `lower_typed.go:168-172` 因此给带 init 的 switch 套 `if true`。
- 改法：v2 下 `BlockStmt` 输出 `{"if":{"cond":true,"then":[...]}}`。`IfStmt` 的分支已经 `Scope.Push()`，runtime 不改。
- 文件：`go2wlang/translate.go`（`stmt` 的 `*ast.BlockStmt` 分支）。约 15 行 + 测试 20 行。
- 代价：每个裸块多计一步执行预算，只影响 v2。备选是新增 `block` 语句节点（parse、exec、format、typecheck 各一处，约 80 行），收益只是少一步，不推荐。

### 2. 改变表示的数值转换（`syntax.conversion.repr-change`）

- **已完成（P2a）。** 偏离：设计里拆出的 v2 仍拒绝项命名为 `syntax.conversion.other`（覆盖 `[]byte`、`[]rune`、complex 等全部剩余转换），而不是 `syntax.conversion.bytes`；v1 的诊断仍是 `syntax.conversion.repr-change`。`num.convert` 实现在 `runtime/num_convert.go`。v2 翻译与 v1 不同的用例冻结在 `go2wlang/testdata/golden/v2/`，越界与 NaN 用例在 `TestV2ConversionSaturation` 断言饱和值。

- 现状：`semantics.go` `conversion()` 对 `sameRepresentation` 以外的转换拒绝。
- 改法：v2 下数值之间（整数位宽、有无符号、整数↔浮点）与 `string(rune)` 生成 `{"num.convert":[x, {"literal":{"type":"string","value":"float64"}}]}`。runtime 新增 `num.convert`（`runtime/type_ops.go`），按 Go 规范实现：整数窄化按位截断回绕，浮点→整数向零截断；超出目标类型范围与 NaN 的结果在 Go 里由实现定义，各平台不同：amd64 对 32/64 位目标得到「整数不定值」（最小负数，`CVTTSD2SI`），窄目标先按 32 位转换再截断；arm64 只对 32/64 位目标饱和（NaN 得 0），窄目标在 32 位饱和后截断回绕（`int8(128.0)` 得 −128）；`num.convert` 固定为饱和：NaN 得 0，正向越界得目标类型最大值，负向越界得最小值（无符号目标得 0），先判 NaN 与越界再做 Go 转换，结果与平台无关；整数→浮点就近舍入，`string(rune)` 非法码点得到 U+FFFD。`[]byte(s)`、`string(b)`、`[]rune(s)` 仍拒绝（WLang 没有 byte 切片的专门表示），能力表拆出 `syntax.conversion.bytes` 保持 `Rejected`。
- 文件：`go2wlang/semantics.go`（约 40 行）、`runtime/type_ops.go`（约 120 行）、`runtime/eval.go` 注册、`capability/features.go`。测试：differential 里现有的 `IntToFloat`、`FloatToIntTruncates`、`DurationConversionFromFloat` 在 v2 下按原生比较，另加窄化、负数截断、rune 用例；越界与 NaN 的浮点→整数用例不做原生比较（原生结果随平台变化），单独断言上述饱和值。约 80 行。
- 合计约 250 行。

### 3. 非 struct 指针的指针单元（`semantics.pointer-cell`）

- **已完成（P2b）。** 实现：`runtime/pointer_cell.go` 的 `equalAt`/`equalValuesV2`（类型名以 `*` 开头的值按单元地址比较，结构体指针按共享的 `*types.Record` 地址；结构体值逐字段比较，字段里的指针按地址；带类型的 nil 指针与 nil 相等），`==`、`!=` 与 `match` 走它；`registry.DecodeJSONValueAt(level, ...)`（v2 下指向非结构体的指针解码成新的 Go 指针单元，`DecodeJSONValue` 等于 v1）。偏离设计：
  - `valueMatchesType` 不需要改：v2 的指针单元带 `*T` 类型名，`x.(*int)` 按类型名命中，`x.(int)` 的反射回退看到的是 Go 指针，不再命中。`any` 变量里的指针（断言、与同类指针比较）因此在本批就与 Go 一致；`any` 与 nil 的比较见下一条；容器（`[]any`、`map[string]any`）里取出的指针丢类型名、`any` 中动态类型不可比较时 Go panic 而 v2 按内容比较，这两点属于第 6 项。
  - 额外补了 v2 下 `*基础类型` 的零值（`var p *int` 得 nil 指针）与 `map<K,*基础类型>` 的值类型（含缺失键读出 nil 指针）：v1 在这两处报 E_SYMBOL / E_TYPE（冻结），没有它们 nil 指针与 map 里的指针无法进入差分。
  - 宿主侧：v2 程序的载荷必须用 `DecodeJSONValueAt(capability.V2, ...)` 解码（Tenuto P3 按 Program 的 lang 选择）。
  - 审查后补充（同一分支的后续提交）：
    - 结构体值按类型名与 `Fields()` 逐字段比较（字段的类型名决定比较方式，`*X` 字段按地址），字段别名不参与比较，自环结构体不递归。
    - 静态类型为接口的值与 nil 比较由 go2wlang 翻译成新内建 `iface.nil`：只有没有动态类型的 nil 为 true，装着带类型 nil 的接口不等于 nil；运行期两个 nil 只有类型相同或一侧无类型时相等（nil `*int` 与 nil `*string` 经 any 不相等）。无类型 nil 的判定按类型名：`null`、`any`、`error` 与其他接口名是无类型，`*`、`array<`、`map<`、`chan<`、函数类型名是带类型；P2d 保留具名类型后，具名 slice / map / 指针要按 descriptor 判断种类，届时改 `untypedNil`。
    - 静态类型不可比较的 `==`、`!=`、switch case（与 nil 比较除外）v2 翻译期拒绝，特性 `syntax.compare.incomparable`（合法 Go 不会出现，只在类型检查有错误时到达）。
    - 解引用 v2 下带指针类型名去掉 `*` 的类型名（`*[]string` 解引用后是 `array<string>`）。
    - 零值接入级别：`registry.ZeroValueAt(level, ...)`，runtime 经 `registryZero` 调用；`map<K,*T>` 的零值在 v2 可用。
    - v2 下 `*T` 类型名的值 carrier 不是 Go 指针（宿主用 v1 解码了 v2 载荷）时，比较报 E_TYPE，不静默按内容比较。
  - 复审后补充（分支 `donutnomad/v2-p2b-followup`）：
    - 一侧静态类型为接口、两侧都不是 nil 字面量的比较翻译成新内建 `iface.eq`：无类型 nil 只等于无类型 nil（`var p *int; any(p) == any(nil)` 为 false）。
    - `iface.nil`、`iface.eq` 经注册表 descriptor 识别具名的 slice、map、指针类型（`type Items []string` 的 nil 放进 any 是带类型的 nil）。
    - `match` 的比较错误带 case 的路径；拒绝特性按翻译级别核对（`capability.Effective(level, f) == rejected`）。

- 现状：`ptr.new` 已经返回真实的 Go 指针（`reflect.New`），但 `equalValues`（`runtime/eval.go`）用 `reflect.DeepEqual`，指针按内容比较（GD-5、GD-6）；载荷里的 `*int` 字段解码后不是指针，`ptr.deref` 报 E_TYPE（GD-7）；指针放进 `any` 后被当成指向的值（GD-8）。
- 改法：
  - `equalValues(level, a, b)`：v2 下类型名以 `*` 开头或 carrier 是指针时比较 `reflect.Value.Pointer()`；含指针字段的 record 逐字段比较时同样按地址（替换 DeepEqual 为按级别的递归比较，v1 保留 DeepEqual 调用）。
  - registry codec：v2 下 `*T` 字段（T 非 struct）解码成 `reflect.New(T)` 的指针 carrier，编码时解引用；descriptor 已有 `*` 前缀的 ID，不改格式。codec 入口需要拿到级别：`DecodeJSONValue` 增加 `DecodeJSONValueAt(level, ...)`，旧函数等于 v1。
  - `any` 里的指针：随第 6 项装箱一起处理（装箱后动态类型是 `*int`）。
- 文件：`runtime/eval.go`（约 60 行）、`registry/codec.go`（约 100 行）、`runtime/type_ops.go`（`valueMatchesType` 对 `*T` 约 20 行）。测试约 100 行。合计约 280 行。

### 4. 独立的 int 类型（`semantics.int-type`）

- **已完成（P2c）。** v2 下 `int`、`uint` 是独立的 WLang 类型 `int`、`uint`（`types.TInt`、`types.TUint`），与 `int64`、`uint64` 不同：`any(1) == any(int64(1))` 为 false，`x.(int)` 对 int64 动态值失败，type switch 与 `switch x { case int64(3) }` 区分两者；算术、比较、`num.convert`、常量默认类型、`len`/`cap`/`copy`/`map.len`/`ch.len`/`range` 下标与 `for i := range n` 都给 Go 的类型。`uintptr` 不在范围（WLang 没有对应类型，go2wlang 继续拒绝）。偏离设计：
  - **载体是 Go 的 `int`、`uint`，不是 `int64`、`uint64`。** 这样 `[]any`、`map[string]any` 里的 int 经反射推断（`reflectTypeNameAt`）仍得 `int`，宿主 `int` 参数直接接收，`[]int`、`map[int]V` 的类型化载体与 Go 一致；运算先转 int64 再换回，位宽固定 64 位。这是对 amd64、arm64 的约定：`RunProgram` 在 `strconv.IntSize != 64` 的平台拒绝 v2 程序（E_RUNTIME）。
  - 级别分支：字面量解析 `types.NewLiteralAt`（v1 的 `int`、`uint` 字面量仍报 platform-dependent 错误）；解析器带级别（`compiler.ParseProgramAt`，封套的 `lang` 优先，无封套片段用会话级别）；runtime 的零值、map 键与 chan 元素类型、`ptr.new`、内建返回类型按 `e.Level()`；`wrapGoAt`、`reflectTypeNameAt`；go2wlang 的 `basicLiteralTypeAt`、`goTypeToWlangAt`、`typeNameAt`、`isSerializableBuiltinAt`（v2 的载荷类型表接受 `uint`，v1 仍拒绝）。
  - registry 没有「类型名映射缓存」，按级别分开的是显式的 level 参数：`InvokeAt`、`CallValueAt`、`BindMethodValueAt`、`ResolveSymbolAt`（宿主函数的 `int`、`uint` 参数与结果、函数值类型名、绑定的常量）、`BindDescriptorsAt`（v2 的类型图可以引用内建 `int`、`uint`，v1 仍报未定义）、`ZeroValueAt`、`DecodeJSONValueAt`；旧方法等于 v1。runtime 经可选接口（`runtime/host_level.go`）调用，不实现的注册表按 v1。`EncodeJSONValueAt`、`ValidateValueAt`、`ImportGoValueAt` 带级别：数字的 JSON 形式两级相同，但 v1 对 Go `int`、`uint` 与类型名 `int`、`uint` 仍报原来的错误（v1 冻结），只有 v2 接受。一个 Registry 实例应只服务一个级别：同名具名类型在两个级别的 underlying 不同（`int64` 对 `int`）时 `BindDescriptors` 报冲突。
  - 不带级别的构造已修正：`types.NewNilArray`、`types.NewArray` 等于 v1（类型名 `int` 仍是 `[]any` 载体），v2 经 `NewNilArrayAt`、`NewArrayAt` 得到 `[]int` 载体，解析器、`arrayCarrier`、`ZeroValueAt`、`isBuiltinTypeID` 与 JSON 编解码都按级别分支，v1 输出与 a925298 一致（`wflang/v1_int_frozen_test.go` 冻结）。仍保留的残留：`stdlib` 的 `val.TypeOf` 对 Go `int` 载体报 `int64`（宿主函数，没有级别）；wflang 文本伪代码前端的数字字面量仍是 `int64`；`map[any]V` 不在 WLang 里（键只能是 string 或整数），没有覆盖。
  - 对 Tenuto 的影响（P3 接入 v2 时）：(1) 生成器与解释器按 Program 的 `lang` 调用 `BindDescriptorsAt`、`DecodeJSONValueAt`、`ZeroValueAt`、`InvokeAt` 等带级别的入口，旧入口永远是 v1；(2) 宿主函数签名里的 `int` 在 v2 的类型名是 `int`，`int64` 是 `int64`，两者不再互换，Go 编译期已区分，但 Tenuto 里手写的类型名字符串（`"int64"`）要改；(3) 载荷 DTO 的 `int` 字段在 v2 解码成载体 `int`，类型名 `int`；DTO 的 `uint` 字段 v1 被类型表拒绝、v2 接受；(4) 宿主构造 `types.Value` 或经 `wrap` 传入的 Go `int` 在 v2 变成 `int`（`wflang.wrap(level, v)`），需要 int64 的地方显式用 `int64`；(5) 宿主读取 v2 程序结果时，类型名 `int` 的 Value 载体是 Go `int`（不是 `int64`），`v.Go().(int64)` 断言要改；(6) `any` 槽位里的 JSON 数字仍是 v1 的 `int64`/`uint64` 解码（第 6 项处理）。

- 现状：`basicLiteralType` 把 `int`、`uint` 映射为 `int64`、`uint64`；runtime 没有 `int` 类型（GD-1）。
- 改法：
  - `types`：新增 `TInt = "int"`、`TUint = "uint"`，carrier 是 Go `int64`、`uint64`（位宽固定 64，与 Tenuto 支持的平台一致，结果确定），字面量构造、零值、`NewLiteral`。
  - runtime：算术、比较、下标、`range n`、`arr.make` 等接受整数的地方把 `int`/`uint` 加进整数集合（现有的「任意整数类型」判断集中在 `array_ops.go`、`eval.go` 的 `arithmeticOp`、`compareOp`，约 10 处）；两侧类型名不同的算术仍报 E_TYPE（Go 类型检查已保证不会出现）。
  - go2wlang：v2 下 `basicLiteralType(level, b)` 对 `Int` 返回 `int`、`Uint` 返回 `uint`；descriptor 的 Go `int` 字段在 v2 的类型表里写 `int`（descriptor 格式不变，只是 basic 名不同）。
  - registry：Go 宿主函数的 `int` 参数与结果在 v2 下映射为 `int`（`registry.go` 的反射类型名映射，按级别取）；codec 的 `int` 基础类型。
- 文件：`types/types.go`、`types/literal_constructor.go`（约 60 行）、`runtime/eval.go`、`runtime/array_ops.go`、`runtime/literals.go`（约 150 行）、`go2wlang/semantics.go`、`go2wlang/descriptors.go`（约 50 行）、`registry/registry.go`、`registry/codec.go`（约 80 行）。测试约 150 行。合计约 400 行（与 Tenuto TODO 的「300 行以上」一致）。
- 风险：宿主绑定的类型名映射是全局的，不能按级别区分时，v2 程序调用 v1 宿主签名会报类型不符。做法是映射函数接收级别，registry 内部缓存按级别分开。
- Tenuto 侧：生成器 `compiler/sdkgen/generator.go:172` 把 `WLangProgram.Lang` 写死为 `programpkg.WLangLanguageV1`，go2wlang 调用也不传 `Options.Lang`；P3 引入 `-lang` 时两处一起改，否则 v2 翻译产物仍被标成 v1 执行。

### 5. 具名类型身份保留（`semantics.named-type-identity`）

- **已完成（P2d）。** v2 下具名基础类型与具名 slice、map 的值带 descriptor 的语言类型名（`differential.Status`），载体与底层类型相同。`PayloadNamedStatusCompare` 在 v2 为 `[true,true,true]`（v1 冻结值不动）。语义：
  - 转换、字面量、零值、常量折叠、`const` 声明、`var x T = v`、具名 slice/map 与底层类型之间的隐式赋值都得到具名类型名；无类型常量与具名值运算、比较得到具名类型（`p + 1`、`in.Sv == "s"`）。
  - 运算与比较要求两侧类型名相同，底层类型经 `registry.UnderlyingAt(level, name)`（沿别名链到第一个非别名类型，只缓存命中的结果）查询；类型名不同报原来的 E_TYPE。`len`、`append`、`copy`、`range`、下标、`map` 内建先还原成底层类型，结果按需带回具名类型名。
  - `valueMatches`（`type.assert`、`type.is`、type switch）对具名值只按类型名精确匹配，`Status("a")` 不是 `string`；`type.assert` 不再 retag 成别的具名类型；`v, ok := x.(T)` 失败时 `v` 是 T 的零值。
  - 宿主边界：载体本来就是底层 Go 值，registry 的 `coerce`（ConvertibleTo）已经解包，不需要额外代码；宿主函数返回具名类型时 v2 经 `FuncSpec.ImplV2`/`wrapNamedResult` 按 descriptor 带回类型名。
  - `iface.nil`、`iface.eq` 的 `untypedNil`、`namedNilable` 在 P2b 复审后已经经 descriptor 判断，P2d 不需要再改，补了具名 slice/map 的差分用例（`NamedNilInAny`、`NamedNilAssign`）。
  - 新内建 `type.retag`（只由 v2 翻译产生，v1 下按未知宿主调用处理，runtime 用 `v2OnlyOps` 门控）；能力表 `semantics.named-type-identity` v2 supported，追加 `builtin.type.retag`。
  - P2c 遗留：`zeroByID` 的 `primitiveZero` 按级别门控（v1 不出现 `int`/`uint` 零值）；`val.TypeOf` 经 `FuncSpec.ImplV2` 在 v2 对 Go `int`/`uint` 载体返回 `int`/`uint`。
  - 偏离设计：(1) 没有新增 `registry.Underlying`，而是 `UnderlyingAt(level, name)`；缓存只存正例，所以晚绑定的类型照样可见。(2) 常量折叠不直接生成具名 literal，而是 `type.retag`（`withIdentity`），翻译层只有一处改写。(3) `map[any]V` 不在 WLang 里（键只能是 string 或整数），没有覆盖。(4) 写具名类型的 `array<>`/`map<>` 字段时，`coerceAssign` 在结构体字面量、字段赋值、形参、返回值处隐式加类型名。
  - P2e 已处理：`[]any`、`map[string]any`、`chan any` 里取出的具名值保留类型名（容器装箱，见第 6 项）。
  - 对 Tenuto 的影响（P3 接入 v2 时）：(1) DTO 的具名字段（`Status OrderStatus`、`*OrderStatus`）在 v2 解码后类型名是 descriptor 语言名，与字面量、转换同名，直接比较成立；Tenuto 里按 `string`、`array<string>` 等底层类型名判断载荷值的地方（interpreter 的类型名分支）要改成先查 descriptor 的底层类型。(2) 宿主函数签名的具名参数（`func(Status)`）收到底层载体，`coerce` 已解包；返回具名类型的宿主函数要使用 `ImplV2` 或让 `AutoHostTypeName` 与 descriptor ID 对应，否则结果丢类型名。(3) 宿主构造 `types.Value` 传入具名类型的值需带 descriptor 的语言名。(4) 生成器 `-lang=v2` 的 descriptor 输出必须包含所有被引用的具名类型（`UnderlyingAt` 靠它们查底层类型）。

- **P3 之前必须解决（P2b 复审登记）。** 载荷里的具名基础类型与字面量比较结果与 Go 不同：`type RStatus string`，载荷字段 `Sv RStatus`、`St *RStatus`，`*in.St == RStatus("s")`、`in.Sv == RStatus("s")`、`in.Sv == "s"` 在 Go 都为 true；v1 因 `*in.St` 解引用失败整体报错，v2（P2b 之后）三者都为 false——载荷解码保留具名类型名 `RStatus`，而字面量与转换按底层类型 `string` 打标签，类型名不同即不等。Tenuto 的 DTO 常写 `Status *OrderStatus` 这类可选字段，这是 v2 进入 P3 前的阻断项。差分用例 `PayloadNamedStatusCompare`（`v1PayloadCases`，特性 `semantics.named-type-identity`，带 v2 暂定值），本项完成时它必须等于 Go。

- 现状：具名基础类型与具名 slice/map 的值按底层类型打标签（`Status("a")` 的类型名是 `string`），`any` 里与底层类型相等、互相断言成立（GD-2、GD-3）。
- 改法：
  - go2wlang：v2 下具名基础类型与具名 slice/map 的转换、字面量、零值、descriptor 引用生成带具名类型名的值（新增 `{"type.retag":[x, "pkg.Status"]}` 内建，常量折叠直接生成 `{"literal":{"type":"pkg.Status",...}}`）；descriptor 已经登记具名类型（`kind: basic` 带 underlying），不改格式。
  - runtime：运算与比较按「两侧类型名相同、底层类型可运算」判断，具名类型的底层类型从 registry descriptor 查（新增 `registry.Underlying(typeName)`，缓存）；`valueMatchesType` 在 v2 下只按类型名精确匹配，不再用 `reflectTypeName` 退回底层；`type.assert` 不再 retag 到别的具名类型。
  - 宿主调用边界：具名值传给宿主参数时按底层类型解包（宿主签名是 Go 类型，registry 已有按 descriptor 转换的路径）。
- 文件：`go2wlang/semantics.go`、`translate.go`（约 120 行）、`runtime/eval.go`、`runtime/type_ops.go`、`runtime/literals.go`（约 150 行）、`registry/registry.go`（约 60 行）。测试约 120 行。合计约 450 行。
- 依赖：第 4 项（`type Priority int` 的底层是 `int`）。

### 6. 接口装箱（`semantics.interface-boxing`）

- **已完成（P2e，三个提交：容器存取、codec 与 any 数字、宿主边界）。** 做法与设计一致，细节：
  - 装箱载体：`types.BoxAny(v)`。没有动态类型的 nil（类型名 null、any、error 且载体为 nil）存裸 nil；类型名为 `any` 的值只有载体、没有动态类型，存裸载体；其余存 `types.Value` 本身（带类型的 nil 指针、nil slice 也保留类型名）。`types.NewArrayAt(V2, "any", ...)` 装箱，`NewArray`（v1）保持裸载体。
  - 存取点（runtime 的 `boxesAny(elem)` / `slotValue` / `slotCarrier` / `carrierElement`，只在 v2 且元素或值类型是 `any` 时生效）：写入：数组字面量（`NewArrayAt`）、map 字面量（含 descriptor 路径）、`arr.set`、`arr.push`、`map.set`、`ch.send`、select 的 send；读出：`arr.get`、`foreach`、`map.value`、`map.values`、`map.get`（tuple 元素类型名是动态类型名，载体里没有装箱值）、`ch.recv`、select 的 recv。`arr.slice`、`copy`、`append` 共享或搬运槽位，不需要改。record 的 any 字段本来存 `types.Value`（`Record.SetField`），没有改动。
  - 读取同时接受裸载体：`inferBare` 按 Go 反射类型补类型名（比 v1 多：`[]any` 是 `array<any>`、`map[string]any` 是 `map<string,any>`、元素是基础类型的无名 slice 是 `array<T>`、`*types.Record` 用自己的类型名）；类型名为 `any` 且有载体的值（record 的 any 字段解码结果、宿主构造的值）在 `type.assert`、`type.is`、type switch（`valueMatches`）与比较（`equalAt`）前经 `dynamicValue` 补推断的类型名。
  - 比较：`equalValuesV2` 在动态类型名相同且是 `array<`、`map<`、函数类型时 panic，`equalAt` 转成 E_RUNTIME `runtime error: comparing uncomparable type T`（含两个同类型的 nil slice）；record 逐字段比较时递归触发。具名 slice、map 类型（需要 descriptor）与含 slice 字段的结构体本身不检查（静态不可比较的比较 go2wlang 在翻译期已拒绝，只有经 any 才会到达）。
  - codec：`normalizeJSONAny(level, ...)`：v2 的 any 槽位里 JSON 数字一律 `float64`，v1 保持 `int64`/`uint64`/`float64`；`encodeAnyCarrier` 在 v2 下遇到 `types.Value` 编码其载体（v1 的槽位里没有 Value，保持原样）；JSON 解码不装箱，仍产出裸载体。
  - 宿主边界：`types.Unbox(v)` / `types.UnboxCarrier`：递归还原 `[]any`、`map[string]any` 的元素与 `*types.Record` 的字段值，容器里没有装箱元素时返回同一个载体（保持别名），有装箱元素时返回拷贝，成环处保持原样。`(*registry.Registry).ExportGo(level, v)`：按 descriptor 走 `encodeCarrierByID` 导出纯 Go 值（record 变键为 JSON 名的 `map[string]any`，数字保持 Go 类型），没有 descriptor 的类型等于 `Unbox`，error 原样返回，null 得 nil。`coerceArg` 在 v2 下对宿主参数（含 `out` 的当前值）先 `unboxArg`，`types.Value` 形参原样接收；拆箱后用 `boxedLeak` 反射遍历断言没有 `types.Value` 载体（`*types.Record` 内部与按类型判定不可能含 Value 的值跳过），发现时报 E_TYPE，信息带路径（如 `.V`、`[2]["k"]`）。
  - 偏离设计：(1) `ExportGo` 是 `*Registry` 的方法（要 descriptor），不是包级函数。(2) 增加了 `chan<any>` 的装箱（设计只列了数组、map、record）。(3) 不覆盖非 Record 的宿主 Go 结构体载体（没有 descriptor 的宿主结构体）的 `any` 字段，它们仍按裸载体读写；Tenuto 的 DTO 都有 descriptor。(4) `Unbox` 对 record 返回拷贝（字段值拆箱），宿主 `any` 参数收到的是拆箱后的 record，不是原对象。(5) 不可比较检查不含具名类型。(6) 能力表 v2 列除 `semantics.array-copy` 外没有 `planned`/`differs`；`TestPlannedFallsBackToV1` 改用合成特性验证回退规则。
  - 对 Tenuto 的影响（P3）：(1) 宿主读 v2 程序结果、闭包输出、record 字段、容器元素一律经 `types.Unbox` 或 `registry.ExportGo`，不再 `v.Go()` 后断言 `map[string]any`/`[]any` 的元素类型；`record` 的 any 字段是 `Value{any, 裸载体}`，读取元素前同样 Unbox。(2) 编码 v2 值必须用 `EncodeJSONValueAt(level, ...)`、解码用 `DecodeJSONValueAt(level, ...)`：v1 入口不展开装箱值，v2 的 `int`/`uint` 类型名在 v1 入口没有 descriptor。(3) any 槽位里的 JSON 数字是 `float64`（与 `encoding/json` 一致），Tenuto 里为 v1 的 `int64` 补偿（`GoJSONNumbers` 等）在 v2 下与 Go 解码一致。(4) 宿主函数的参数拆箱是自动的；形参为 `types.Value` 的宿主函数需要自己 `Unbox`；`workflow.Equal`/`TypeAssert*` 补偿在 v2 程序里不会再被生成，读参数时仍要拆箱。(5) 宿主构造 `map<string,any>`/`[]any` 可以继续用裸载体（读取同时接受），需要保留动态类型名时才用 `types.BoxAny`、`types.NewArrayAt(V2, ...)`。
  - **审查修正（P2e 之后追加的四个提交）。** (1) 定长数组经 any 比较误报 panic：定长数组与 slice 的类型名同为 `array<T>`，runtime 只能按类型名判断可比较性。选最简单的做法：go2wlang 在 v2 下拒绝把定长数组装进接口（新增特性 `syntax.array.interface-boxing`，V1 supported、V2 rejected；覆盖赋值、`var` 声明、调用实参含可变参数、显式转换、return、复合字面量元素与 struct 字段、channel 发送、与接口的 `==`；`go2wlang/array_boxing.go`），slice 照常 panic；数组本身和 struct 字段里的数组不受影响；`semantics.array-copy` 的 v2 状态不变（Differs）。未覆盖：translator 不可见的隐式装箱位置（比如经 helper 函数的间接传递）仍按 slice 处理。(2) 具名 slice、map 经 any 比较：`(*Executor).namedIncomparable` 按 descriptor 展开别名判断底层是否 slice、map，`equalAt` 的 v2 路径使用（`v2eq` 比较上下文），Go 同样 panic。同一个具名 slice 类型的两个 nil 经 any 比较也 panic（与 Go 一致，之前 `iface.eq` 测试里按 true 的期望已改）。(3) 宿主参数拆箱的别名不一致：v2 下含 any 槽位的容器参数一律传快照（`types.UnboxSnapshot`），宿主对容器参数的修改不回写程序，与容器里有无装箱元素无关；`Unbox`、`ExportGo` 在没有装箱元素时仍保持别名；v1 不变。(4) `Unbox` 只认 `[]any`、`map[string]any`：新增反射路径处理 `map[K]any`（任意键类型）、`[][]any`、`map[K][]any`、具名 `[]any`，拷贝保持原 Go 类型。

- 现状：`any` 变量本身持有带类型名的 `types.Value`，但 `[]any`、`map[string]any`、record 的 `any` 字段的 carrier 是裸 Go 值，存入时丢掉类型名，取出时按 Go 反射类型重新推断（GD-4；`KnownMapAnyTypedSliceAssertBack` v1 = false）。
- 改法：v2 下 `any` 槽位（数组元素、map 值、record 字段的声明类型是 `any`）的 carrier 是 `types.Value`（装箱），读出时直接得到原值与类型名；比较按「动态类型名相同且值相等」，动态类型不可比较时与 Go 一样 panic（E_RUNTIME）。
  - 存取点：`runtime/literals.go`（数组、map、record 字面量）、`runtime/array_ops.go`（`arr.push`、`arr.set`、`arr.get`、`copy`）、map 内建（`map.set`、`map.value`、`map.get`）、`runtime/scope.go` 的字段赋值，按级别选择装箱或裸 carrier。
  - `equalValues`、`valueMatchesType`、type switch 读装箱的类型名。
- 宿主直接读值的边界（装箱后宿主拿到的 carrier 里会出现 `types.Value`，必须有统一的拆箱口径）：
  - (a) wlang 导出 `types.Unbox(v Value) any`（递归把装箱 carrier 还原成 v1 形态的 Go 值：`[]any`、`map[string]any` 的元素是裸值）与 `registry.ExportGo(level, v Value) (any, error)`（按 descriptor 导出成宿主 Go 类型）。约定：宿主读取程序结果、闭包输出、record 字段、容器元素一律经这两个函数，不再直接 `v.Go()` 后做类型断言；registry 调用宿主函数时对参数自动拆箱。
  - (b) any 槽位的载体规则：v2 下读取 any 槽位同时接受裸载体与装箱载体——装箱载体直接用其类型名；裸载体（宿主构造的值、v1 形态的 `types.NewValue("map<string,any>", map[string]any{...})`、宿主返回值）按 v1 的反射推断补类型名。写入 any 槽位一律装箱。这样宿主不必一次改完所有构造点，混合载体在比较与断言中结果确定（裸载体的推断结果即 v1 的结果）。
  - (c) codec 的 any 数字：v1 把 any 槽位里的 JSON 整数解成 `int64`/`uint64`（`registry/codec.go` 的 `normalizeJSONAny`），与 `encoding/json` 的 `float64` 不同。v2 改为 `float64`，与 Go 一致；代价是 any 槽位里超过 2^53 的整数丢精度，与 Go 解码进 `map[string]any` 相同，需要精确值的字段声明成 `int64` 或字符串（结构体的具体类型字段不受影响）。v1 保持 `int64`/`uint64`。
  - Tenuto 侧受影响点（v2 适配属于本批完成判据）：`RunProgram` 返回值与 tuple 解包（`internal/executor/interpreter/host_api.go`）；`InvokeClosure` 的 query、update、selector 回调输出（`host_update_query.go` 的 `closureOutputMap`、`host_concurrency.go`）；`convert.go` 的 `RecordToMap`/`mustRecordToMap`；`result_types.go` 的 `normalizePayload`；宿主构造 `types.NewValue("map<string,any>", ...)` 与 `[]any` 的各处（SideEffect、Signal、Update 参数注入）；`host_gosemantics.go` 的 `Equal`/`TypeAssert*`（v2 程序不再调用，但读参数仍要拆箱）。
- 文件：`runtime/literals.go`、`array_ops.go`、`eval.go`、`scope.go`、`type_ops.go`（约 300 行）、`registry/codec.go`、`registry/registry.go`（约 250 行，含参数自动拆箱与 `ExportGo`）、`types`（`Unbox` 约 60 行）。wlang 测试约 250 行。合计约 860 行；Tenuto interpreter 适配另计约 300 行（P3 之前做，属于本批的完成判据）。风险最高（所有 `any` 容器路径都要覆盖，遗漏的路径会把装箱值漏给宿主）。
- 依赖：第 4、5 项（装箱保留的类型名要先能区分 `int`/`int64` 与具名类型）、第 3 项（`any` 里的指针）。
- 防漏：在 registry 宿主调用入口加 v2 下的断言（拆箱后参数里仍出现 `types.Value` carrier 时报 E_TYPE 带路径），配合 Tenuto 语料库的 v2 三路径跑一遍。

## 已知问题（v1、v2 相同，未排期）

P2b 审查中发现，与语义级别无关，两个级别行为相同；修复前在这里登记：

- `&local` 作为调用实参之外的值、`new(T)`（T 是本包结构体以外、翻译器接受的形态）在运行期报 `out is only valid as a call argument`：翻译器把取址统一生成 `out` 节点，只在调用实参位置有效。
- 对载荷里指向结构体的指针解引用后读字段（`v := *in.Ref; v.Items`）报 not found：`ptr.deref` 对 `*types.Record` 返回 `types.Record` 结构体值，字段读取找不到路径。
- 复合字面量取址 `&T{...}`、元素取址 `&xs[i]` 翻译期拒绝（`syntax.address-of`）。
- nil slice / nil map 与 nil 比较（`xs == nil`）为 false（Go 为 true）：v1 的 `equalValues` 把 nil carrier 当作 null，但翻译后的零值 slice 是带元素类型的 nil 数组值，不是 nil carrier；Tenuto 用 `workflow.IsNil` 绕开。**v2 已修（分支 `donutnomad/p3-wlang`，特性 `semantics.collection-nil`）**：`equalityV2` 对静态 slice / map（含具名类型）与 nil 的比较生成新内建 `coll.nil`（载体为 nil slice、nil map 时为 true）；v1 冻结不变。
- 载荷类型表里 `map[string]int` 与 `map[Status]int`（`type Status string`）的 descriptor ID 相同（都是 `map[string]int`，P2d 复审登记）：`go2wlang/descriptors.go` 把 ID 写成 `"map[string]" + 元素 ID`，忽略键。**v2 已修（分支 `donutnomad/p3-wlang`）**：v2 的 ID 是 `map[<键 ID>]<元素 ID>`，`map[Status]int` 得到 `map[pkg.Status]int`；v1 的 ID 冻结（已部署 Program 的指纹含它），v1 下两者仍共用一个 ID。回归用例 `TestMapDescriptorIDIncludesKeyAtV2`。
- nil 在赋值、变量声明、return、调用实参、复合字面量元素与字段、map 值处被赋予 slice、map 类型时，v1 译成类型为 null 的值（赋给变量后 `append`、`range`、`len` 报 E_TYPE；Tenuto 用类型化零值改写绕开）。**v2 已修（同分支，同一特性）**：`go2wlang/nil_typing.go` 按上下文类型把这类 nil 译成该类型的零值（`{"zero": "array<T>"}`），其他类型（指针、接口、函数、channel）的 nil 仍是 null 字面量。
- **已修（分支 `donutnomad/v2-p2b-followup`）。** registry 值校验对自环结构体栈溢出，打崩宿主进程：校验（`validateValueByID` / `validateCarrierByID`）按 `*types.Record` 地址记录已校验的结构体，经指针成环的结构体只校验一次；编码（`encodeCarrierByID`）记录当前路径上的祖先，成环时返回 E_TYPE `encode ...: encountered a cycle`（与 `encoding/json` 一致），共享同一指针的无环结构照常编码。两个级别相同；v1 原来是进程崩溃，改为校验通过或编码返回错误，不改变任何能正常结束的程序的结果。复现与回归用例：`go2wlang` 的 `PayloadSelfLoop`（载荷 `*LoopNode`，`n.Next = n` 后赋给结构体字段）与 `registry/cycle_test.go`。

- **已修（分支 `donutnomad/v2-p2c`）。** `[]any`、`map[string]any` 自包含（`xs := []any{1}; xs[0] = xs`，或 map 与 slice 互相包含）时 registry 编码无限递归、耗尽内存：`encodeAnyCarrier` 对 slice（数据地址与长度）、map（地址）也维护当前路径集合，成环返回与结构体成环相同风格的 E_TYPE `encountered a cycle`（`encoding/json` 同样报 cycle）。两个级别相同；v1 原来卡死的程序变为返回错误，其余结果不变。回归用例：`registry/cycle_test.go`。

## 实施顺序与分批

| 批 | 内容 | 估计行数（含测试） | 说明 |
| --- | --- | --- | --- |
| P2a | 1 裸块作用域、2 表示改变的转换 | 约 270 | 只动 go2wlang 与一个新内建，不碰值表示，先验证级别分支与 v2 golden 流程 |
| P2b | 3 指针单元 | 约 280 | 比较与 codec 两处，独立于类型名 |
| P2c | 4 独立 int 类型 | 约 400 | 引入新语言类型，registry 映射按级别分开 |
| P2d（已完成） | 5 具名类型身份 | 约 450 | 依赖 P2c；`any` 之外的具名类型比较与断言先与 Go 一致 |
| P2e（已完成） | 6 接口装箱 | wlang 约 860 + Tenuto 约 300 | 单独成批；拆成「容器存取」「codec 与 any 数字」「宿主边界 Unbox/ExportGo」三个提交。完成判据：wlang 冻结与 golden 不变；Tenuto interpreter 按上文受影响点完成 v2 适配，语料库三路径与表达式矩阵在 v2 下零差异 |

每批合并前：wlang `go test ./...` 通过（v1 冻结与 golden 不变）；用该批的 wlang 替换 Tenuto 依赖，Tenuto v1 门禁结果不变、表达式矩阵 v2 下该批覆盖的格子零差异。P2 全部完成后能力表 v2 列除 `semantics.array-copy`（不在 v2 范围，Tenuto 继续生成期拒绝定长数组）外没有 `planned`/`differs`，Tenuto 才进入 P3（生成器 `-lang=v2`）。
