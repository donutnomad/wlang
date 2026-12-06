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

type levelValidator interface {
	ValidateValueAt(level capability.Level, typeName string, value types.Value, path string) error
}

func (e *Executor) hostValidate(typeName string, value types.Value, path string) error {
	if h, ok := e.registry.(levelValidator); ok {
		return h.ValidateValueAt(e.Level(), typeName, value, path)
	}
	return e.registry.ValidateValue(typeName, value, path)
}

// execValidator 是 scope 里字段赋值校验用的校验器：按执行器当前的语义级别调用注册表。
type execValidator struct{ e *Executor }

func (v execValidator) Descriptor(name string) (types.TypeDescriptor, bool) {
	return v.e.registry.Descriptor(name)
}

func (v execValidator) ValidateValue(typeName string, value types.Value, path string) error {
	return v.e.hostValidate(typeName, value, path)
}

// bindValidator 让 scope 用执行器的注册表与级别校验记录字段赋值；没有注册表时不校验。
func (e *Executor) bindValidator(scope *Scope) {
	if e.registry == nil {
		scope.setValueValidator(nil)
		return
	}
	scope.setValueValidator(execValidator{e})
}

// valueCoercer 是 valueValidator 可以实现的可选接口：赋值前把值转成字段类型（v2 下 slice、map 的
// 具名类型与底层类型之间的隐式赋值，见 coerceAssign）。
type valueCoercer interface {
	CoerceAssign(typeID string, value types.Value) types.Value
}

func (v execValidator) CoerceAssign(typeID string, value types.Value) types.Value {
	return v.e.coerceAssign(v.e.typeLanguageName(typeID), value)
}
