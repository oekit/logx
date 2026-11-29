package kitexlog

import (
	"github.com/cloudwego/kitex/pkg/klog"
	"github.com/oekit/logx"
)

// kclogAdapter 将 ekit logx.Logger 适配为 Kitex klog.FullLogger。
//
// 映射关系（21 方法 + SetOutput 单源在 logx.BridgeCore，logx#256 收编——
// 本类型只剩 Kitex 侧的 SetLevel 五档 switch 与接口断言）：
//   - Trace → Debug（logx 无 Trace 级别）
//   - Notice → Info（logx 无 Notice 级别）
//   - Fatal → Error（ekit 不做 os.Exit）
type kclogAdapter struct {
	*logx.BridgeCore
}

var _ klog.FullLogger = (*kclogAdapter)(nil)

// NewLogger 将 ekit [logx.Logger] 适配为 Kitex [klog.FullLogger]。
//
// caller 归属：21 个映射方法现居 logx.BridgeCore（bridge.go），其文件经
// NewBridgeCore 自注册为 logx 内部帧（SkipCallerFiles），经由适配器的框架
// 日志 caller 归属真实调用方；副作用仅此一项。
//
// 使用方式（必须传 slog 实例，不可传 hlog 后端的 Logger）：
//
//	klog.SetLogger(kitexlog.NewLogger(logx.NewSlogLogger("my-rpc")))
//
// ⚠️ 禁止传入 hlog 后端的 Logger（如 logx.WithService(...)），否则会形成
// adapter → logx → hlog → adapter 的无限递归，导致栈溢出和进程挂死。
// 此函数会在检测到 hlog 后端时 panic 以防止生产环境不可控故障。
func NewLogger(logger logx.Logger) klog.FullLogger {
	if logger == nil {
		panic("kitexlog.NewLogger: logger must not be nil")
	}
	if logx.IsHlogBacked(logger) {
		panic("kitexlog.NewLogger: hlog-backed Logger causes infinite recursion; use logx.NewSlogLogger(\"svc\") or logx.UseSlog(\"svc\")")
	}
	return &kclogAdapter{BridgeCore: logx.NewBridgeCore(logger)}
}

// SetLevel 按五档 switch 把 klog.Level 映射到 logx.Level（枚举异构，
// 本侧独有；档位切分与方法级映射一致：Notice → Info）。
func (a *kclogAdapter) SetLevel(lv klog.Level) {
	switch {
	case lv <= klog.LevelDebug:
		a.SetLogLevel(logx.LevelDebug)
	case lv <= klog.LevelInfo:
		a.SetLogLevel(logx.LevelInfo)
	case lv <= klog.LevelNotice:
		// 与方法级映射一致：Notice → Info（CtxNoticef → CtxInfof）
		a.SetLogLevel(logx.LevelInfo)
	case lv <= klog.LevelWarn:
		a.SetLogLevel(logx.LevelWarn)
	default:
		a.SetLogLevel(logx.LevelError)
	}
}
