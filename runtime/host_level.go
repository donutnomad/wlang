package runtime

import (
	"context"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/types"
)

// 宿主注册表可以实现下面的可选接口，按语义级别映射宿主函数的参数与结果类型
// （v2 下 Go 的 int、uint 是独立的 int、uint 类型）；没有实现的注册表按 v1 调用。
// *registry.Registry 全部实现。

type levelInvoker interface {
	InvokeAt(ctx context.Context, level capability.Level, op string, recv types.Value,
		args []types.Value, path string) (types.Value, error)
}

type levelCaller interface {
	CallValueAt(ctx context.Context, level capability.Level, fn types.Value,
		args []types.Value, path string) (types.Value, error)
}

type levelMethodBinder interface {
	BindMethodValueAt(ctx context.Context, level capability.Level, recv types.Value, name, path string) (types.Value, error)
}

type levelSymbolResolver interface {
	ResolveSymbolAt(level capability.Level, name, path string) (types.Value, error)
}

func (e *Executor) hostInvoke(op string, recv types.Value, args []types.Value, path string) (types.Value, error) {
	if h, ok := e.registry.(levelInvoker); ok {
		return h.InvokeAt(e.ctx, e.Level(), op, recv, args, path)
	}
	return e.registry.Invoke(e.ctx, op, recv, args, path)
}

func (e *Executor) hostCallValue(fn types.Value, args []types.Value, path string) (types.Value, error) {
	if h, ok := e.registry.(levelCaller); ok {
		return h.CallValueAt(e.ctx, e.Level(), fn, args, path)
	}
	return e.registry.CallValue(e.ctx, fn, args, path)
}

func (e *Executor) hostBindMethodValue(recv types.Value, name, path string) (types.Value, error) {
	if h, ok := e.registry.(levelMethodBinder); ok {
		return h.BindMethodValueAt(e.ctx, e.Level(), recv, name, path)
	}
	return e.registry.BindMethodValue(e.ctx, recv, name, path)
}

func (e *Executor) hostResolveSymbol(name, path string) (types.Value, error) {
	if h, ok := e.registry.(levelSymbolResolver); ok {
		return h.ResolveSymbolAt(e.Level(), name, path)
	}
	return e.registry.ResolveSymbol(name, path)
}
