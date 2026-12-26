package logx

import (
	"context"
	"log/slog"
	"reflect"
)

// TraceHandlerOption 配置 TraceHandler。
type TraceHandlerOption func(*traceHandlerConfig)

type traceHandlerConfig struct {
	key string
}

// WithTraceKey 自定义注入的 trace 字段名（默认 "trace_id"，与
// tracing/traceid 的 ctx 键值约定一致）。
func WithTraceKey(key string) TraceHandlerOption {
	return func(c *traceHandlerConfig) { c.key = key }
}

// TraceHandler 给任意 slog.Handler 包一层：Handle 时从 ctx 提取 trace_id
// （经 ExtractTrace——SetTraceExtractor 注册的提取器，如 tracing/traceid）
// 注入为结构化字段（#12）。
//
// 边界（与消费方实测实现一致）：
//   - ctx 里没有 trace_id 时不注入（后台任务日志保持原样，不加 trace_id=""）；
//   - 记录或本 handler 经 WithAttrs 带入的字段里已有同名键时不重复注入
//     （#104：此前只查 Record——经 handler.With(...) 挂的属性进了 inner，
//     不在 Record 里，trace_id 被二次注入，输出重复键且取值依解析器而定；
//     #129：WithGroup 派生的子 handler 同样继承该判定，With+WithGroup
//     标准链不再重复注入）；
//   - WithAttrs/WithGroup 转发给 inner 并返回**包装后**的 handler——否则
//     logger.With(...) 之后 trace 注入会断。
//
// 用法（裸 slog 项目接 trace 串联）：
//
//	logger := slog.New(logx.TraceHandler(slog.NewJSONHandler(os.Stdout, nil)))
func TraceHandler(inner slog.Handler, opts ...TraceHandlerOption) slog.Handler {
	if isNilHandler(inner) {
		panic("logx: TraceHandler called with nil handler")
	}
	cfg := &traceHandlerConfig{key: TraceIDFieldKey}
	for _, opt := range opts {
		opt(cfg)
	}
	return &traceHandler{inner: inner, key: cfg.key}
}

// isNilHandler 报告 h 是否为 nil：既覆盖空接口，也覆盖「接口非 nil、动态
// 类型为 nil 指针」的 typed nil（如 (*slog.JSONHandler)(nil)）——后者 == nil
// 为 false，但首次打日志会在 nil receiver 上解引用 panic（远处才炸）。
// 与 isNilLogger 同一守卫口径（#330）：构造期必须提前拒绝。
func isNilHandler(h slog.Handler) bool {
	if h == nil {
		return true
	}
	v := reflect.ValueOf(h)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

type traceHandler struct {
	inner slog.Handler
	key   string
	// withKeys 是经本 handler WithAttrs 转发给 inner 的键集合（#104）：
	// 这些属性不在 Record 里，Handle 的「已有同名字段不重复注入」必须
	// 连同它们一起判定。nil 表示没有带入过属性（零值可用，避免每次
	// WithAttrs 白建 map）。
	withKeys map[string]struct{}
}

func (h *traceHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *traceHandler) Handle(ctx context.Context, r slog.Record) error {
	traceID := ExtractTrace(ctx)
	if traceID != "" && !hasKey(r, h.key) && !h.hasWithKey(h.key) {
		r.AddAttrs(slog.String(h.key, traceID))
	}
	return h.inner.Handle(ctx, r)
}

// hasWithKey 判定键是否已由 WithAttrs 带入 inner（#104）。
func (h *traceHandler) hasWithKey(key string) bool {
	_, ok := h.withKeys[key]
	return ok
}

// WithAttrs/WithGroup 转发 inner 并保持包装——否则派生 handler 丢失注入
// 能力；带入的键记入 withKeys 供 Handle 去重（#104），WithGroup 则原样
// 继承父集合（#129，组不新增键）。
// #330/#328：WithAttrs 带入的 slog.Group 组内键递归收集（与 hasKey 的组
// 递归对偶）——stdlib 在 WithAttrs 时刻即把组展平为 "req.trace_id"，组内
// trace 键也属「WithAttrs 带入的字段」，此前只记顶层键导致判重失守、同
// 一记录出现两个 trace_id。
func (h *traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	child := &traceHandler{inner: h.inner.WithAttrs(attrs), key: h.key}
	if len(h.withKeys) > 0 || len(attrs) > 0 {
		child.withKeys = make(map[string]struct{}, len(h.withKeys)+len(attrs))
		for k := range h.withKeys {
			child.withKeys[k] = struct{}{}
		}
		collectWithKeys(child.withKeys, attrs)
	}
	return child
}

// collectWithKeys 递归收集属性键（含 slog.Group 组内子键，#328），口径与
// hasKey 的记录侧递归一致。
func collectWithKeys(dst map[string]struct{}, attrs []slog.Attr) {
	for _, a := range attrs {
		dst[a.Key] = struct{}{}
		if a.Value.Kind() == slog.KindGroup {
			collectWithKeys(dst, a.Value.Group())
		}
	}
}

func (h *traceHandler) WithGroup(name string) slog.Handler {
	// withKeys 随链继承（#129）：「With(键).WithGroup(组)」是 slog 最常见的
	// 链式写法，此前子 handler 丢掉 withKeys（#104 的修复只落在 WithAttrs），
	// Handle 判重断链——ctx 提取值被二次注入且落进组，一条 JSON 记录出现
	// 两个 trace_id（显式值在顶层、ctx 值在组里，Loki/ES 对同名键取值依
	// 解析器而定）。组不新增键，共享父集合即可：withKeys 构造后只读，
	// 唯一写入方 WithAttrs 恒新建 map，共享无竞态。
	return &traceHandler{inner: h.inner.WithGroup(name), key: h.key, withKeys: h.withKeys}
}

// hasKey 检查记录里是否已显式携带同名字段（有则不重复注入）；
// WithAttrs 带入的键由 traceHandler.hasWithKey 一并判定（#104）。
//
// 递归下钻 slog.Group（logx#219）：`WithGroup("req").Info(m, "trace_id", tid)`
// 的记录里 trace_id 在组内（顶层 attr 是 {"req": GroupValue(...)}），
// r.Attrs 不下钻是 slog 语义——只看顶层会判「没有」而重复注入，输出同时
// 有顶层与组内两个 trace_id，Loki/ES 取值依解析器而定（#129 注释点名的
// 同族风险的第 3 个入口）。
func hasKey(r slog.Record, key string) bool {
	found := false
	var walk func(attrs []slog.Attr) bool
	walk = func(attrs []slog.Attr) bool {
		for _, a := range attrs {
			if a.Key == key {
				return true
			}
			if a.Value.Kind() == slog.KindGroup {
				if walk(a.Value.Group()) {
					return true
				}
			}
		}
		return false
	}
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			found = true
			return false
		}
		if a.Value.Kind() == slog.KindGroup && walk(a.Value.Group()) {
			found = true
			return false
		}
		return true
	})
	return found
}
