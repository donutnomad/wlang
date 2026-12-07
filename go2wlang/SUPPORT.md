# go2wlang 支持矩阵

本文档记录 Go 到 wlang 翻译器当前支持的能力以及后续计划。翻译器面向调用已注册 Go 宿主包的规则函数和编排函数。

## 入口点

已支持：

- `TranslateFile(src, Options{FuncName: "Rule"})`
- `TranslateFilePath(path, Options{FuncName: "Rule"})`
- `TranslateFileDetailed(src, Options{FuncName: "Rule"})`
- `TranslateFilePathDetailed(path, Options{FuncName: "Rule"})`
- CLI JSON 输出：`go run ./cmd/go2wl -func Rule ./rule.go`
- CLI 伪代码输出：`go run ./cmd/go2wl -func Rule -pseudo ./rule.go`
- CLI 清单输出：`go run ./cmd/go2wl -func Rule -manifest rule.imports.json ./rule.go`
- CLI 嵌入式导入映射：`go run ./cmd/go2wl -func Rule -embed-import-map ./rule.go`
- 每次翻译一个具名顶层函数。

当前范围外：

- 整包翻译。
- 整仓库翻译。
- 单次调用翻译多个函数。
- 将方法作为入口点翻译。

## 导入和包选择器

已支持：

- 显式导入别名：`import pol "example.com/app/policy"`。
- 路径末段与包名匹配的普通导入。
- 包源码可访问时，声明包名与路径末段不同的导入。
- 当前模块中的项目内导入。
- 来自 `go.work` 的工作区导入。
- 本地 `replace` 导入。
- vendor 导入。
- 通过 `GOMODCACHE` 查询本地模块缓存。
- 导入包源码缺失时回退到导入路径末段。
- 当 Go 类型信息能解析文件时，区分包选择器和接收者选择器。
- 函数作用域内局部变量遮蔽导入别名。
- 导入清单：包根名称到导入路径。
- 感知 build tag 的包名发现。
- 用于选择器解析的块级作用域变量跟踪。

当前范围外：

- 使用 `golang.org/x/tools/go/packages` 加载完整模块图。
- 翻译期间下载远程模块。
- 与 `go list` 一致的版本选择语义。
- 点导入。
- 将空白导入作为可调用包。

## 语句

已支持：

- `var x = expr`
- `var x T`
- `var a, b = f()`（一次调用，解构结果）
- `x := expr`
- `x = expr`
- `x += expr`, `x -= expr`, `x *= expr`, `x /= expr`, `x %= expr`
- `x++`、`x--`（变量、字段与元素）
- `a, b := call()`
- `a, b = call()`：已存在的变量（包括 `:=` 复用的变量）被更新，不在内层块里另建同名变量
- `a, b = x, y`、`a, b := x, y`、`a, b = b, a`：先按顺序求值左侧下标与全部右值，再依次赋值
- `const` 声明（使用处折叠成字面量）
- `_ = expr`
- `return expr`
- `return a, b`（翻成 tuple 返回）
- `return`（无返回值函数字面量；命名结果函数中的裸 return）
- 命名返回值函数，例如 `func Rule(...) (err error)`
- 多命名结果，例如 `func Rule(...) (out Out, err error)`、同组命名 `(a, b int64)`、空白 `_` 结果槽位
- 显式 `return out, err`：先求值并赋给命名结果参数，再执行 defer，最后读取最终结果
- `if cond { ... }`
- 裸块 `{ ... }`：v1 展平进外层（块内 `:=` 写到外层同名变量，冻结）；`wflang/v2` 生成 `if true` 分支，块内变量只在块内可见，与 Go 相同
- `if cond { ... } else { ... }`
- `if cond { ... } else if cond { ... }`
- `if init; cond { ... }`：init 声明的变量只在该 `if` 内可见，遮蔽同名外层变量
- 表达式 `switch` 和条件 `switch`：tag 只求值一次；`break` 退出 `switch`
- 类型 switch，生成 `type.is` / `type.assert`
- 三段式循环 `for i := from; cond; post { ... }`：每轮求值 `cond`，`post` 可以是任意简单语句，循环体对 `i` 的写入带入下一轮，闭包捕获每轮自己的 `i`
- range 循环：`for i := range xs`（`i` 是下标）、`for i, item := range xs`、`for _, item := range xs`、`for range xs`；长度在开始时固定，元素在每轮开始时读取
- `for i := range n`（`n` 为任意整数类型，`i` 与 `n` 同类型）
- `for k, v := range m`：按 key 升序遍历；遍历中删除的未访问 key 被跳过
- `break`、`continue`，包括带标签的形式和 `switch`/`select` 内的 `break`
- `panic(expr)`
- `defer pkg.Call(args...)`
- `defer receiver.Call(args...)`
- `defer func(){ ... }()`
- `go pkg.Call(args...)`
- `go func(){ ... }()`
- `go func(arg T){ ... }(value)`
- channel 发送语句：`ch <- value`
- 包含发送、接收和 default case 的 `select`。

翻译期拒绝（诊断带源码位置与写法名称）：

- `goto`、`fallthrough`。
- 省略 init 或 condition 的 `for`（`for {}`、`for cond {}`）；init 不是 `i := from`。
- `range` 遍历 string、channel、函数、指针；`for k, v = range`（用 `=`）。
- `defer` 非调用表达式。
- 读写包级变量（常量在使用处折叠）。
- `recover`、`min`、`max`、`clear`、`print` 等未列出的内建函数。

## 表达式

已支持：

- 标识符
- 选择器路径，例如 `user.Name`
- 字符串字面量
- 整数字面量
- 浮点数字面量
- 布尔字面量
- `nil`
- 常量表达式（字面量、具名常量、`iota`、`time.Hour` 等包常量、常量运算）按 Go 推定的类型折叠成字面量，例如 `var x int32 = 5` 生成 `int32` 字面量
- 一元 `!`
- 一元 `-`（零值取自操作数类型）、`+`、`^`
- 指针解引用 `*ptr`
- 二元 `+`、`-`、`*`、`/`、`%`（整数溢出按位宽回绕，除法向零截断，同 Go）
- 比较运算 `>`、`>=`、`<`、`<=`、`==`、`!=`
- 布尔运算 `&&`、`||`
- 括号表达式
- 接收表达式：`<-ch`
- slice/array 索引表达式：`xs[i]` 生成 `arr.get(xs, i)`。
- map 单值索引表达式：`dict[k]` 生成 `map.value(dict, k)`。
- map 双值索引表达式：`v, ok := dict[k]` 生成 `map.get(dict, k)`。
- 切片表达式：`xs[a:b]` 生成 `arr.slice(xs, a, b)`。
- 取址输出参数：`&ident` 生成 `out`。
- 取址输出参数：`&selector` 生成带路径的 `out`。
- 类型断言：`x.(T)` 生成 `type.assert`。
- 双值类型断言：`v, ok := x.(T)` 生成 `type.assert.ok`。
- 泛型函数实例化调用会去掉类型实参并翻译普通调用。
- 导入包函数值：`pkg.Func` 生成 `symbol`。
- 当前包顶层函数值：`Helper` 生成 `symbol`（宿主绑定的符号，`TranslateHelpers` 下同样如此）。
- receiver 方法值：`receiver.Method` 生成 `method`。
- 函数字面量作为值。
- 函数变量调用：`fn(args...)`。
- 不改变 WLang 表示的转换原样传值：`int`↔`int64`、`time.Duration`↔`int64`、具名字符串类型↔`string`、转成接口类型（`wflang/v2` 下程序自己声明的具名类型保留类型名，见「具名类型身份」）。其余转换（`float64(n)`、`int(f)`、`string(b)`、`[]byte(s)` 等）翻译期拒绝。
- `wflang/v2`：整数与浮点之间（含具名基础类型，如 `float64(n)`、`int(f)`、`int32(i64)`、`uint8(n)`、`float32(x)`、`float64(prio)`）与整数到 `string`（`string(r)`、`string(b)`）的转换生成 `num.convert`，结果与 Go 相同；浮点转整数越界或 NaN 时 Go 的结果由实现定义，`num.convert` 固定为饱和（NaN 得 0，正向越界得目标最大值，负向越界得最小值，无符号目标得 0）。`string` 与 `[]byte`、`[]rune` 互转等仍拒绝，特性 ID 为 `syntax.conversion.other`（v1 的同一写法仍是 `syntax.conversion.repr-change`）。

翻译期拒绝：

- string 的下标与切片 `s[i]`、`s[a:b]`。
- 完整切片表达式 `xs[a:b:c]`。
- 计算值上的字段访问与赋值：`xs[i].F`、`f().F`、`x.(T).F`（先赋给局部变量）。
- descriptor 结构体的提升字段（嵌入字段本身在类型表里已被拒绝）。
- 移位与位运算 `<<`、`>>`、`&`、`|`、`^`、`&^`（常量运算除外）。
- 表达式里的 `append`；只支持语句 `xs = append(xs, v...)`。
- `new(T)`，当 `T` 是本包声明的结构体。
- `&index` 和复杂取址表达式。
- 泛型类型声明和泛型方法声明。
- 反射结果的静态类型建模。

## 调用

已支持：

- 包函数调用：`demo.Score(user, total)`
- 接收者方法调用：`svc.Run(input)`
- 当前包函数调用：`BuildFailureReason(step, err)`
- 函数值调用：`compensations[i](ctx, reason)`
- 静态函数符号动态调用：`Helper(x)` 在类型信息可用时生成 `call` + `symbol`。
- 链式 receiver 调用：`future.Get(ctx, &out)` 生成嵌套 receiver call。
- 作为表达式使用的调用。
- 作为语句使用的调用。
- `defer` 使用的调用。
- `go` 使用的调用。
- 来自调用的元组解构：`v, err := demo.Load(id)`。

已支持的内建函数：

- `make([]T, n)`、`make([]T, n, c)`（生成 `arr.make`，容量与 Go 相同）
- `make(chan T)`
- `make(chan T, n)`
- `close(ch)`
- `panic(v)`
- `int64(v)`
- `len(xs)` 生成 `arr.len(xs)`；map 生成 `map.len`，string 返回字节数
- `append(xs, v...)` 在 `xs = append(xs, v...)` 中生成 `arr.push(xs, v)`；`append(xs, ys...)` 逐个追加
- `delete(dict, k)` 生成 `map.del(dict, k)`
- `cap(ch)` 生成 `ch.cap(ch)`，`cap(xs)` 生成 `arr.cap(xs)`
- `new(T)` 生成 `ptr.new("T")`
- `copy(dst, src)` 生成 `copy(dst, src)`
- `complex`、`real`、`imag` 生成同名内建调用

翻译期拒绝：

- 可变参数展开：`fn(xs...)`（`append(xs, ys...)` 除外）。
- 点导入的函数调用。
- 标准库函数中 wlang 没有绑定的（见下一节），以及标准库函数作为值（`f := strings.ToUpper`）、标准库包级变量。
- 设置了 `Options.HostPackages` 时：不在列表里的非标准库包的函数调用与方法调用，以及未绑定的标准库包里的类型的局部变量（`var b strings.Builder`）。

## 标准库函数

`stdlib.RegisterCore`（`wflang.DefaultRegistry` 使用它）以导入路径为包名绑定下列 Go 标准库函数，实现就是 Go 函数本身，结果、边界行为与错误文本与构建宿主的 Go 工具链相同。翻译器按导入路径生成调用（`import s "strings"` 里的 `s.ToUpper(x)` 生成 `{"ToUpper":[{"pkg":"strings"},…]}`），其余标准库函数在翻译期拒绝，诊断列出该包已绑定的函数。清单在 `stdlib/gostd.go`，`stdlib.GoFunction`、`stdlib.GoFunctions`、`stdlib.GoPackages` 查询它。

| 包 | 函数 |
| --- | --- |
| `strings` | `Contains` `Count` `EqualFold` `Fields` `HasPrefix` `HasSuffix` `Index` `Join` `LastIndex` `Repeat` `Replace` `ReplaceAll` `Split` `ToLower` `ToUpper` `Trim` `TrimLeft` `TrimPrefix` `TrimRight` `TrimSpace` `TrimSuffix` |
| `strconv` | `Atoi` `FormatBool` `FormatFloat` `FormatInt` `Itoa` `ParseBool` `ParseFloat` `ParseInt` |
| `fmt` | `Sprintf` `Sprint` `Sprintln` `Errorf` |
| `math` | `Abs` `Ceil` `Floor` `Inf` `IsInf` `IsNaN` `Max` `Min` `Mod` `NaN` `Round` `Sqrt` `Trunc` |

- `strings.Split`、`strings.Fields` 返回 `array<string>`。多返回值（`strconv.Atoi` 的 `(int, error)`）是 tuple，错误值的 `Error()` 与 Go 相同。
- `math` 的常量（`math.MaxInt64`、`math.Pi`）是 Go 常量，在使用处折叠。
- `fmt`：格式串必须是常量；支持 `%v %d %b %o %x %X %s %t %e %E %f %F %g %G`，`Errorf` 另有 `%w`；标志 `+ - 空格 0`，`#` 只配 `%x %X %o %b`；宽度与精度写数字。操作数只能是布尔、整数、浮点、字符串（具名类型须没有方法）与 `error`，翻译器按 Go 规则核对动词与操作数类别和个数。拒绝的理由：Go `int` 在 WLang 里是 `int64`，打印类型名的输出（`%T`、`%!d(string=x)` 这类错配输出）会不同；带 `String`/`Error`/`Format` 方法的类型、复合类型与 `any` 的格式化依赖 Go 类型。
- 不绑定：`strconv.Quote` 与 `%q`（输出随 Go 版本的 Unicode 表变化）、`math.Pow` 等非精确舍入函数（arm64 上可能编译成 FMA，与 amd64 结果不同）。`ToUpper`、`ToLower`、`EqualFold` 也依赖 Unicode 表，只有新 Unicode 版本新增的大小写字符会在升级 Go 后变化。

## 同包函数（`Options.TranslateHelpers`）

开启后，入口函数直接或间接调用的当前包函数与值接收者方法被翻译进同一个程序：每个函数在程序开头绑定到变量 `__wlang_func_<Name>`（方法为 `__wlang_method_<Type>_<Name>`，接收者是第一个参数），调用点调用该变量。函数在入口函数体执行前全部绑定，闭包按名字在调用时解析，所以互相调用与递归都成立。

- 支持：同文件与包内其他文件的函数（`Options.Dir` 加载整个包，`Options.Overlay` 可以替换包里其他文件的内容）、多返回值与命名返回值、`defer`、递归、函数参数、标准库调用、包级常量、值接收者方法（`m.Add(1)`，接收者按值传入）。
- 每个函数在自己的作用域里翻译：只看见参数、局部变量、常量与其他同包函数。具名标量类型的参数与结果（`time.Duration`、`type Status string`）用其标量类型声明（`wflang/v2` 下程序自己声明的具名类型用具名类型名声明，`time.Duration` 这类宿主与标准库类型仍用标量类型）。
- 翻译期拒绝：泛型函数、泛型类型的方法、可变参数函数、指针接收者方法、指针上的方法调用、嵌入字段提升的方法、经当前包接口类型的方法调用、读写包级变量。
- 函数值（不在调用位置的 `Helper`）仍生成宿主 `symbol`。

## 宿主包（`Options.HostPackages`）

非 nil 时，列表里的导入路径是宿主绑定的包：只有这些包（与已绑定的标准库函数）的函数与方法可以调用，其他包的函数调用、方法调用以及未绑定的标准库类型的局部变量在翻译期拒绝。nil 不做限制。

## 复合字面量

已支持：

- 省略键的数组和切片字面量：`[]int64{1, 2}`。
- 带键数组元素：`[]int64{2: 99}`。
- 含键值元素的 map 字面量：`map[string]int64{"a": 1}`。
- 包限定结构体字面量：`api.Args{Name: "aaa"}`。
- 当前包结构体字面量：`Args{Name: "aaa"}`。
- 无键结构体字面量：`Args{"aaa"}`，字段名来自 Go 类型信息。
- 省略类型的元素字面量：`[]Point{{X: 1}}`、`map[string]Point{"a": {X: 1}}`，类型来自 Go 类型信息。
- 当前包结构体字面量作为调用参数：`a.Book(ctx, Args{Name: "aaa"})`。
- 具名 slice/array/map 类型的字面量：`Tags{"a"}`（`type Tags []string`）、`Ledger{"x": {1, 2}}`，按底层类型生成，值可赋给该具名类型（`wflang/v2` 下具名 slice、map 的字面量带具名类型名）。
- 省略类型的 slice/array/map 元素字面量：`map[string]Amounts{"x": {1, 2}}`。
- 使用 `Options.LocalPackageName` 控制当前包结构体字面量的生成类型前缀。

当前范围外：

- 复合字面量内部嵌套当前范围外的表达式。

## 类型表（`Result.Types`）

程序能接触到的每个数据类型都有 descriptor，嵌套深度不限：

- 根是入口函数与每个同包函数里所有表达式、声明标识符和类型表达式的 Go 类型，包括宿主调用的参数与结果、只出现在复合字面量里的类型、闭包参数与结果、转换、类型断言和泛型宿主函数的类型实参。函数、元组与 channel 类型只取其中携带的数据类型。
- 根是数据形状（指针、slice、array、map 套在数据叶子外）且含程序具名类型时登记：当前包或既非标准库、也不在 `HostPackages` 里的包（契约包、DTO 包）声明的具名 struct、基础类型、slice、array、map。宿主包与标准库类型由宿主绑定，不作为根；作为程序类型的字段时随字段登记。
- 从根出发沿结构体字段、指针/slice/array 元素、map 键值和具名类型的底层类型走到不动点。递归类型（`type Node struct{ Kids []Node; Parent *Node }`）与互相递归的类型按 ID 互相引用；运行时允许经由指针、slice、map 的环，直接自包含的环在登记时拒绝。
- 类型表是以 ID 为键的 map，JSON 按键排序输出，同一源码的翻译结果逐字节相同。
- 同一元素类型的 slice 与定长 array 共用 WLang 名 `array<T>`，按名查找解析到 slice。

翻译期按 `file:line` 拒绝、带根类型内的路径（`[]` 是元素，`[key]` 是 map 键）：

- channel：`Courier.Hops[].Queue (chan int): channels cannot cross workflow boundaries`。
- 函数：`functions cannot cross workflow boundaries`。
- 有方法的接口：`interfaces with methods cannot cross workflow boundaries`。
- 匿名结构体类型、嵌入字段、未导出字段、`complex`/`uintptr` 等 json/plain-v1 之外的基础类型、非字符串底层的 map 键、自定义 JSON 编解码、重复的 JSON 字段名、`json` tag 的其他选项。
- 泛型类型实例化：`generic type instantiations are not supported`。

## Channel 和并发

已支持：

- `make(chan T)`
- `make(chan T, n)`
- `ch <- value`
- `<-ch`
- `close(ch)`
- `go pkg.Call(args...)`
- `go func(){ ... }()`
- `go func(arg T){...}(value)`
- `select` 接收 case。
- `select` 发送 case。
- `select` default case。

当前范围外：

- 翻译输出中的定向 channel 类型区分。
- select case 中的复杂接收目标。

## 输出形状

已支持：

- 默认 JSON 封套：

```json
{
  "lang": "wflang/v1",
  "imports": ["demo"],
  "program": []
}
```

- 通过 `wflang.FormatPseudoCode` 格式化伪代码。
- 详细结果：

```go
type Result struct {
	JSON     []byte
	Imports  map[string]string
	FuncName string
	Source   string
	Types    map[string]wltypes.TypeDescriptor
	Entry    EntrySignature
}
```

- 可选的嵌入式导入映射：

```json
{
  "lang": "wflang/v1",
  "imports": ["demo"],
  "importMap": {
    "demo": "example.com/demo"
  },
  "program": []
}
```

## 选项语义

已支持：

- `FuncName`：选择要翻译的顶层函数。
- `PackageAliases`：在源导入缺失或由调用方合成时，提供包根名称到导入路径的映射。
- `Lang`：语义级别 `wflang/v1`（缺省）或 `wflang/v2`，写入封套的 `lang`，见「语义级别与能力表」。
- `Imports`：覆盖 JSON 封套中的导入包根列表。
- `Filename`：设置诊断信息使用的源文件名。
- `Dir`：设置用于导入解析和类型感知解析的目录。
- `EmbedImportMap`：将 `importMap` 写入生成的 JSON。
- `LocalPackageName`：控制当前包结构体字面量类型名，例如 `policy.Args`。
- `Overlay`：包里其他文件的替换内容（绝对路径 → 内容）。
- `TranslateHelpers`：把被调用的同包函数翻译进程序，见「同包函数」。
- `HostPackages`：宿主绑定的非标准库包，见「宿主包」。

元数据存储选择：

- JSON 和依赖元数据分开存储时，使用 `Result.Imports`。
- 单个 JSON 文档需要包含依赖元数据时，使用 `EmbedImportMap`。
- 使用 CLI `-manifest` 将依赖元数据写入单独文件。
- 使用 CLI `-embed-import-map` 将依赖元数据包含在 JSON 输出中。

## 与 Go 的语义一致性

`go2wlang/differential_test.go` 对 `go2wlang/testdata/differential/` 里登记的每个函数做差分测试：原生运行 Go 函数，再以 `TranslateHelpers`、空 `HostPackages` 翻译成 WLang 在解释器里运行，比较 JSON 规范化后的结果（失败只比较是否失败）；标注为拒绝的用例要求翻译期诊断带上写法名称与源码位置。`stdlib.go` 覆盖每个已绑定的标准库函数（空串、负数、解析错误、Unicode、各 `fmt` 动词与标志），`helpers.go` 与 `helpers_other.go` 覆盖同包函数的各种形态。新增翻译能力时同时加用例。

运行期语义与 Go 一致的要点：

- 结构体（record）是值：赋值、传参、存入容器时复制。
- 切片共享底层数组：`ys := xs` 与 `xs[a:b]` 之后的元素写入互相可见，`append` 在容量足够时复用底层数组。
- `var xs []T`、`var m map[K]V` 是 nil，JSON 编码为 `null`；写 nil map 是运行时错误。
- map 遍历按 key 升序（Go 不规定顺序，确定的顺序是重放所需）。

## 具名类型身份（`wflang/v2`）

v2 下程序自己声明的具名基础类型与具名 slice、map（`type Status string`、`type Priority int`、`type Tags []string`、`type Ledger map[string]int`；当前包或既非标准库、也不在 `HostPackages` 里的包声明、有 descriptor 的类型）保留具名身份，值带具名类型名（descriptor 的语言类型名），`any(Status("a")) == "a"` 为 false，`x.(string)` 对 `Status` 值失败，type switch 区分两者。`time.Duration` 等宿主与标准库的具名类型没有 descriptor，仍按底层类型表示；具名 struct 本来就带类型名；具名数组（`type Grid [3]int`）、具名指针与具名函数类型不在范围，行为不变。翻译规则：

- 常量（`const Active Status = "a"`、无类型常量在具名上下文里：`s == "a"`、`p + 1`）折成 `{"type.retag":[字面量, "类型名"]}`，得到具名值。
- 转换 `T(x)`：`x` 与 `T` 的底层类型相同（`Status(s)`、`string(st)`、`Tags(xs)`、`[]string(tags)`、`Mode(st)`）只换类型名，生成 `type.retag`；数值之间（`float64(p)`、`Priority(f)`）先 `num.convert` 到底层类型，目标是具名类型时再 `type.retag`。
- 零值 `var s Status` 生成 `{"zero":"类型名"}`；`x++`、`-x` 等用的常量 0、1 带具名类型名；`make(Tags, n)` 与 `Tags{...}`、`Ledger{...}` 字面量带具名类型名。
- 隐式赋值：`var t Tags = []string{"a"}`、`t = []string{"b"}`、`var plain []string = tags` 在 slice、map 的具名类型与底层类型之间按目标类型打标签；`var t Tags = nil` 是 `Tags` 的零值。形参、返回值、结构体字段与数组元素由 runtime 在存入时按声明类型打标签。基础类型之间没有隐式转换。
- 闭包形参与结果、`type.assert` 的目标类型、type switch 的 case 类型用具名类型名。

runtime 按「两侧类型名相同、底层可运算」做算术与比较（`registry.UnderlyingAt` 沿 alias descriptor 查底层类型，带缓存），具名 slice、map 的 `len`、下标、`range`、`append`、切片、`copy`、`delete` 与 map 读写按底层类型执行，`append`、切片的结果保持具名类型。接口里装箱的具名值经 `[]any`、`map[string]any` 取出时丢类型名，属于接口装箱（`semantics.interface-boxing`，未实现）。

## 语义级别与能力表

`Options.Lang` 是语义级别：`wflang/v1`（缺省）或 `wflang/v2`，写入封套的 `lang`，runtime 执行时按程序的 `lang` 选择语义（`capability.LevelOf`），其他值在翻译期返回错误。每个级别的翻译输出与执行结果冻结：`go2wlang/testdata/golden/v1/` 保存 v1 翻译输出，`go2wlang/levels_test.go` 与 `runtime/levels_test.go` 保存 v1 在值语义敏感处的结果。

`capability` 包导出同一份能力表：go2wlang 拒绝的语法形态、runtime 能执行的类型形态与内建函数、值语义特性，每行有稳定的特性 ID 和各级别的状态：

- `supported`：翻译或执行，结果与 Go 相同。
- `rejected`：翻译期拒绝，`DiagnosticError` 带 `file:line` 与 `Feature`（特性 ID）。
- `differs`：接受，结果与 Go 不同，该级别冻结这个结果。
- `planned`：该级别的目标行为尚未实现，按 v1 的行为执行（v1 拒绝的继续拒绝）。

本节的表由 `go test ./go2wlang -run TestSupportCapabilityTable -update-support` 从能力表生成，测试核对两者一致。

<!-- capability-table:begin（由 go test ./go2wlang -run TestSupportCapabilityTable -update-support 生成） -->
### 语法形态（go2wlang；未列出的已支持形态见上文各节）

| ID | v1 | v2 | 说明 |
| --- | --- | --- | --- |
| `syntax.address-of` | rejected | rejected | 调用实参之外的取址与复杂取址：p := &a、&xs[i]、&T{...} |
| `syntax.append.expr` | rejected | rejected | 表达式里的 append：ys := append(xs, v)、f(append(xs, v)) |
| `syntax.append.form` | rejected | rejected | append 语句的目标与第一个实参不同，或没有追加的值 |
| `syntax.array.interface-boxing` | supported | rejected | 把定长数组装进接口（赋值、传参、return、转换、复合字面量元素、与接口比较）。定长数组与 slice 的类型名同为 array<T>，装箱后无法区分「可比较的数组」与「比较时 panic 的 slice」，v2 拒绝；V1 不受影响 |
| `syntax.assign.count` | rejected | rejected | 左右个数不对应且右侧不是单个调用的赋值 |
| `syntax.assign.op` | rejected | rejected | 位运算复合赋值 <<= >>= &= \|= ^= &^=，以及多目标的复合赋值 |
| `syntax.assign.target` | rejected | rejected | 无法表示的赋值目标（自增、赋值左侧是复杂表达式） |
| `syntax.builtin.clear` | rejected | rejected | 内建函数 clear |
| `syntax.builtin.max` | rejected | rejected | 内建函数 max（非常量实参） |
| `syntax.builtin.min` | rejected | rejected | 内建函数 min（非常量实参） |
| `syntax.builtin.print` | rejected | rejected | 内建函数 print |
| `syntax.builtin.println` | rejected | rejected | 内建函数 println |
| `syntax.builtin.recover` | rejected | rejected | 内建函数 recover |
| `syntax.call.form` | rejected | rejected | 被调用者不是选择器、标识符或函数值 |
| `syntax.call.spread` | rejected | rejected | 可变参数展开 f(xs...)（append(xs, ys...) 除外） |
| `syntax.compare.incomparable` | differs | rejected | 静态类型不可比较（slice、map、函数、含它们的结构体）的 ==、!=、switch case（与 nil 比较除外）。Go 类型检查已拒绝；v1 照常翻译、按内容比较，v2 翻译期拒绝 |
| `syntax.composite.array-key` | rejected | rejected | 数组字面量的键不是整数常量 |
| `syntax.composite.implied-type` | rejected | rejected | 此处无法推定类型的省略类型复合字面量 |
| `syntax.composite.local-struct` | rejected | rejected | 当前包结构体字面量缺少包名（未设置 Options.LocalPackageName 且无类型信息） |
| `syntax.composite.type` | rejected | rejected | 复合字面量的类型或元素类型无法表示 |
| `syntax.computed-lvalue` | rejected | rejected | 计算值上的字段或元素赋值：xs[i].F = v、f().F = v |
| `syntax.computed-selector` | rejected | rejected | 计算值上的字段访问：xs[i].F、f().F、x.(T).F |
| `syntax.conversion.other` | rejected | rejected | v2 仍拒绝的转换：string 与 []byte、[]rune 互转，complex 等。v1 的这些拒绝归入 syntax.conversion.repr-change |
| `syntax.conversion.repr-change` | rejected | supported | 改变数值表示的转换：float64(n)、int(f)、int32(v)、string(n)。V2 由 num.convert 按 Go 转换（浮点越界与 NaN 饱和）；[]byte(s) 等见 syntax.conversion.other |
| `syntax.dot-import` | rejected | rejected | 点导入的函数调用 |
| `syntax.expression` | rejected | rejected | 其他未支持的表达式 |
| `syntax.fallthrough` | rejected | rejected | fallthrough |
| `syntax.fmt.format` | rejected | rejected | fmt 格式串：非常量、未支持的动词或标志、动词与操作数个数不符 |
| `syntax.fmt.operand` | rejected | rejected | fmt 操作数的类型不在支持范围（复合类型、any、带方法的类型） |
| `syntax.for.form` | rejected | rejected | 省略 init 或 condition 的 for，init 不是 i := from |
| `syntax.funclit.param-type` | rejected | rejected | 函数字面量的参数类型无法表示（含可变参数 func(xs ...int)） |
| `syntax.funclit.result-type` | rejected | rejected | 函数字面量的结果类型无法表示 |
| `syntax.funclit.unnamed-param` | rejected | rejected | 函数字面量的匿名参数 |
| `syntax.goto` | rejected | rejected | goto |
| `syntax.helper.generic` | rejected | rejected | 泛型函数与泛型类型的方法 |
| `syntax.helper.interface-method` | rejected | rejected | 经当前包接口类型的方法调用 |
| `syntax.helper.no-body` | rejected | rejected | 同包函数没有 Go 函数体 |
| `syntax.helper.pointer-receiver` | rejected | rejected | 指针接收者方法与指针上的方法调用 |
| `syntax.helper.variadic` | rejected | rejected | 可变参数的同包函数 |
| `syntax.host-package` | rejected | rejected | 设置 Options.HostPackages 时，列表外的包的函数、方法与类型 |
| `syntax.literal` | rejected | rejected | 字符与虚数字面量（未被常量折叠时） |
| `syntax.local-decl` | rejected | rejected | 函数内的 type 声明 |
| `syntax.make.form` | rejected | rejected | make 的其他形态：make([]T) 以外的长度形式、无法表示的 channel 元素类型 |
| `syntax.new.local-struct` | rejected | rejected | new(T)，T 是本包声明的结构体 |
| `syntax.new.type` | rejected | rejected | new(T) 的 T 无法表示 |
| `syntax.operator.bitwise` | rejected | rejected | 移位与位运算 << >> & \| ^ &^（常量运算除外） |
| `syntax.operator.unary` | rejected | rejected | 其他一元运算 |
| `syntax.package-var` | rejected | rejected | 读写包级变量（含标准库包级变量） |
| `syntax.promoted-field` | rejected | rejected | 嵌入结构体的提升字段 |
| `syntax.promoted-method` | rejected | rejected | 嵌入类型的提升方法 |
| `syntax.range.assign` | rejected | rejected | for k, v = range（用 =） |
| `syntax.range.kind` | rejected | rejected | range 遍历 string、channel、函数、指针 |
| `syntax.select.form` | rejected | rejected | select 的复杂接收目标与其他 case 形态 |
| `syntax.shape` | rejected | rejected | 翻译器的形态检查：合法 Go 源码只在类型信息缺失时触发（参数个数、语句结构等） |
| `syntax.slice.full` | rejected | rejected | 完整切片表达式 xs[a:b:c] |
| `syntax.statement` | rejected | rejected | 其他未支持的语句 |
| `syntax.stdlib.func-value` | rejected | rejected | 标准库函数作为值 |
| `syntax.stdlib.unbound` | rejected | rejected | WLang 未绑定的标准库函数 |
| `syntax.string.index` | rejected | rejected | string 的下标 s[i] |
| `syntax.string.slice` | rejected | rejected | string 的切片 s[a:b] |
| `syntax.type-assert.target` | rejected | rejected | 类型断言的目标类型无法表示 |
| `syntax.type-switch.case-type` | rejected | rejected | type switch 的 case 类型无法表示 |
| `syntax.var.value-count` | rejected | rejected | var 声明的名字与值个数不对应（var a, b = x, y, z） |

### 类型形态（runtime 能执行的类型；go2wlang 类型表拒绝的跨边界类型）

| ID | v1 | v2 | 说明 |
| --- | --- | --- | --- |
| `type.any` | supported | supported | 标量类型 any |
| `type.array` | supported | supported | array<T>：slice 与定长数组共用 |
| `type.bigDecimal` | supported | supported | 标量类型 bigDecimal |
| `type.bigInt` | supported | supported | 标量类型 bigInt |
| `type.boolean` | supported | supported | 标量类型 boolean |
| `type.boundary.anonymous-struct` | rejected | rejected | 匿名结构体类型 |
| `type.boundary.basic` | rejected | rejected | json/plain-v1 之外的基础类型（complex、uintptr 等） |
| `type.boundary.chan` | rejected | rejected | channel 跨边界 |
| `type.boundary.custom-codec` | rejected | rejected | 实现 MarshalJSON / UnmarshalJSON 的类型 |
| `type.boundary.duplicate-json-name` | rejected | rejected | 重复的 JSON 字段名 |
| `type.boundary.embedded-field` | rejected | rejected | 嵌入字段 |
| `type.boundary.func` | rejected | rejected | 函数跨边界 |
| `type.boundary.generic` | rejected | rejected | 泛型类型实例化 |
| `type.boundary.json-tag` | rejected | rejected | json tag 的 omitempty 以外的选项 |
| `type.boundary.map-key` | rejected | rejected | 非字符串底层的 map 键 |
| `type.boundary.method-interface` | rejected | rejected | 有方法的接口 |
| `type.boundary.unexported-field` | rejected | rejected | 未导出字段 |
| `type.chan` | supported | supported | chan<T> |
| `type.error` | supported | supported | 标量类型 error |
| `type.float32` | supported | supported | 标量类型 float32 |
| `type.float64` | supported | supported | 标量类型 float64 |
| `type.func` | supported | supported | func<(P)->R>：函数值与闭包 |
| `type.int16` | supported | supported | 标量类型 int16 |
| `type.int32` | supported | supported | 标量类型 int32 |
| `type.int64` | supported | supported | 标量类型 int64 |
| `type.int8` | supported | supported | 标量类型 int8 |
| `type.map` | supported | supported | map<K,V> |
| `type.null` | supported | supported | 标量类型 null |
| `type.pointer` | supported | supported | 指针：ptr.new 与宿主指针 |
| `type.record` | supported | supported | record：登记的结构体（descriptor 或宿主绑定） |
| `type.string` | supported | supported | 标量类型 string |
| `type.tuple` | supported | supported | tuple：多返回值 |
| `type.uint16` | supported | supported | 标量类型 uint16 |
| `type.uint32` | supported | supported | 标量类型 uint32 |
| `type.uint64` | supported | supported | 标量类型 uint64 |
| `type.uint8` | supported | supported | 标量类型 uint8 |

### 内建运算与函数（runtime）

| ID | v1 | v2 | 说明 |
| --- | --- | --- | --- |
| `builtin.!` | supported | supported | 内建 ! |
| `builtin.!=` | supported | supported | 内建 != |
| `builtin.%` | supported | supported | 内建 % |
| `builtin.*` | supported | supported | 内建 * |
| `builtin.+` | supported | supported | 内建 + |
| `builtin.-` | supported | supported | 内建 - |
| `builtin./` | supported | supported | 内建 / |
| `builtin.<` | supported | supported | 内建 < |
| `builtin.<=` | supported | supported | 内建 <= |
| `builtin.==` | supported | supported | 内建 == |
| `builtin.>` | supported | supported | 内建 > |
| `builtin.>=` | supported | supported | 内建 >= |
| `builtin.and` | supported | supported | 内建 and |
| `builtin.arr.cap` | supported | supported | 内建 arr.cap |
| `builtin.arr.get` | supported | supported | 内建 arr.get |
| `builtin.arr.len` | supported | supported | 内建 arr.len |
| `builtin.arr.make` | supported | supported | 内建 arr.make |
| `builtin.arr.push` | supported | supported | 内建 arr.push |
| `builtin.arr.set` | supported | supported | 内建 arr.set |
| `builtin.arr.slice` | supported | supported | 内建 arr.slice |
| `builtin.await` | supported | supported | 内建 await |
| `builtin.bit.not` | supported | supported | 内建 bit.not |
| `builtin.ch.cap` | supported | supported | 内建 ch.cap |
| `builtin.ch.close` | supported | supported | 内建 ch.close |
| `builtin.ch.len` | supported | supported | 内建 ch.len |
| `builtin.ch.recv` | supported | supported | 内建 ch.recv |
| `builtin.ch.send` | supported | supported | 内建 ch.send |
| `builtin.coll.nil` | supported | supported | 内建 coll.nil：静态类型为 slice、map 的值与 nil 比较，载体为 nil 即 true（v2 翻译产生） |
| `builtin.complex` | supported | supported | 内建 complex |
| `builtin.contains` | supported | supported | 内建 contains |
| `builtin.copy` | supported | supported | 内建 copy |
| `builtin.endsWith` | supported | supported | 内建 endsWith |
| `builtin.iface.eq` | supported | supported | 内建 iface.eq：至少一侧静态类型为接口的比较，带类型的 nil 与无类型的 nil 不等（v2 翻译产生） |
| `builtin.iface.nil` | supported | supported | 内建 iface.nil：静态类型为接口的值与 nil 比较，只有没有动态类型的 nil 为 true（v2 翻译产生） |
| `builtin.imag` | supported | supported | 内建 imag |
| `builtin.m.del` | supported | supported | 内建 m.del |
| `builtin.m.get` | supported | supported | 内建 m.get |
| `builtin.m.has` | supported | supported | 内建 m.has |
| `builtin.m.keys` | supported | supported | 内建 m.keys |
| `builtin.m.len` | supported | supported | 内建 m.len |
| `builtin.m.set` | supported | supported | 内建 m.set |
| `builtin.m.value` | supported | supported | 内建 m.value |
| `builtin.m.values` | supported | supported | 内建 m.values |
| `builtin.map.del` | supported | supported | 内建 map.del |
| `builtin.map.get` | supported | supported | 内建 map.get |
| `builtin.map.has` | supported | supported | 内建 map.has |
| `builtin.map.keys` | supported | supported | 内建 map.keys |
| `builtin.map.len` | supported | supported | 内建 map.len |
| `builtin.map.set` | supported | supported | 内建 map.set |
| `builtin.map.value` | supported | supported | 内建 map.value |
| `builtin.map.values` | supported | supported | 内建 map.values |
| `builtin.num.convert` | supported | supported | 内建 num.convert：Go 数值转换（v2 翻译产生） |
| `builtin.or` | supported | supported | 内建 or |
| `builtin.ptr.deref` | supported | supported | 内建 ptr.deref |
| `builtin.ptr.new` | supported | supported | 内建 ptr.new |
| `builtin.real` | supported | supported | 内建 real |
| `builtin.startsWith` | supported | supported | 内建 startsWith |
| `builtin.type.assert` | supported | supported | 内建 type.assert |
| `builtin.type.assert.ok` | supported | supported | 内建 type.assert.ok |
| `builtin.type.is` | supported | supported | 内建 type.is |
| `builtin.type.retag` | rejected | supported | 内建 type.retag：换类型名不换载体，具名类型的转换、常量与隐式赋值（v2 翻译产生；v1 下不存在，同名调用按宿主调用处理） |

### 值语义

| ID | v1 | v2 | 说明 |
| --- | --- | --- | --- |
| `semantics.array-copy` | differs | differs | 定长数组的值语义：赋值与传参复制。V1 数组与 slice 同为 array<T>，赋值后共享元素；V2 同样（另见 syntax.array.interface-boxing：定长数组装进接口在 V2 被拒绝） |
| `semantics.block-scope` | differs | supported | 裸块 { ... } 的块作用域：块内 := 遮蔽外层变量。V1 把裸块展平，块内 := 写到外层变量 |
| `semantics.collection-nil` | differs | supported | slice、map 与 nil：xs == nil 载体为 nil 时为 true，nil 在赋值、变量声明、return、实参与复合字面量处取得 slice、map 类型（能 append、range）。V1 的 xs == nil 恒为 false，nil 译成类型为 null 的值（赋给变量后 append 报 E_TYPE）；Tenuto 的 v1 生成器改写成 workflow.IsNil 与类型化零值 |
| `semantics.int-type` | differs | supported | 独立的 int、uint 类型：Go int 与 int64、uint 与 uint64 是不同类型（GD-1）。V1 把 int、uint 表示为 int64、uint64，any 中两者相等、互相断言成立；V2 的 int、uint 是独立类型（位宽固定 64，amd64 与 arm64） |
| `semantics.interface-boxing` | differs | supported | 接口装箱：any 携带动态类型名，经 []any、map[string]any 传递后仍能断言回原类型（GD-4）。V1 容器里只保留值，断言回原类型不成立 |
| `semantics.named-type-identity` | differs | supported | 具名类型身份：any(Status("a")) == "a" 为 false，x.(string) 不成立（GD-2、GD-3）。V1 按底层类型表示，any 中两者相等；V2 的具名基础类型与具名 slice、map 的值带具名类型名 |
| `semantics.pointer-cell` | differs | supported | 非 struct 指针的指针单元：*int、*Status、*[]T 按地址比较（GD-5、GD-6）。V1 按指向的内容比较 |
<!-- capability-table:end -->

## 诊断

已支持：

- 当前范围外语法会返回 `DiagnosticError`。
- 诊断信息包含源码位置和 AST 节点类型。
- `DiagnosticError.Feature` 是能力表里被拒绝的特性 ID，不出现在错误文本里。

## 推荐的 Go 翻译风格

使用这种形态：

```go
func Rule(ctx context.Context, svc Service, user policy.User) policy.Decision {
	normalized := policy.Normalize(user)
	result, err := svc.Book(ctx, api.Args{Name: normalized.Name})
	if err != nil {
		panic(err)
	}
	return result
}
```

把复杂行为保留在已注册的宿主包中，并从被翻译函数调用它。
