package wflang

import "github.com/donutnomad/wlang/runtime"

// SetExecutorHookForTest 安装测试钩子，返回恢复函数。
func SetExecutorHookForTest(hook func(*runtime.Executor)) func() {
	executorHook = hook
	return func() { executorHook = nil }
}
