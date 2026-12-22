package logx

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"sync"
)

// BridgeCore 是「logx.Logger → 框架 FullLogger」适配族的**共享内核**
// （logx#256，2026-11-30 深挖审计收编）。
//
// 此前全矩阵恰好两份逐字双生的适配器：kitexlog.kclogAdapter（klog.FullLogger）
// 与 hertz.hlogAdapter（hlog.FullLogger）——21 个映射方法 + SetOutput no-op
// 全族一致（Trace→Debug / Notice→Info / Fatal→Error），两份独立维护即映射
// 策略漂移温床（kitex 仓根 log.go 已搬迁、hertz 侧注释还指着搬迁前路径，
// 文档已先漂移一处）。本类型承载全部可共享面，各框架适配器收为：
//
//	嵌入 BridgeCore（继承 21 方法 + SetOutput）+ 各自的 SetLevel 五档 switch
//	（hlog.Level 与 klog.Level 枚举异构，无法单源）+ 构造守卫（panic 文案
//	按框架措辞保留）。
//
// caller 归属：本文件经 registerBridgeFileOnce 注册为 logx 内部帧
// （SkipCallerFiles）——方法体内移后，框架调用栈的最外层封装帧是这里的
// 方法体，不注册则 caller 会归属到 bridge.go 而非框架真实调用方。
// 各适配器自己的 NewLogger 文件不再含方法体，无需重复注册。
//
// 构造守卫（nil / IsHlogBacked 无限递归 panic）不在 Core 做：两仓的 panic
// 文案各自带框架语境（实测值、常见触发路径），收拢会抹平措辞；守卫留在
// 各仓 NewLogger，Core 假定入参已守卫。
type BridgeCore struct {
	logger Logger
}

// bridge-core 文件自注册（仅一次）：caller 归属语义见类型注释。
var registerBridgeCoreFileOnce sync.Once

// NewBridgeCore 以 logger 构造 BridgeCore。nil 入参 panic（守卫与各仓
// NewLogger 双保险：Core 是导出构造器，直调方也要 fail-fast）。
func NewBridgeCore(logger Logger) *BridgeCore {
	if isNilLogger(logger) {
		panic("logx.NewBridgeCore: logger must not be nil")
	}
	registerBridgeCoreFileOnce.Do(func() {
		if _, file, _, ok := runtime.Caller(0); ok {
			SkipCallerFiles(file)
		}
	})
	return &BridgeCore{logger: logger}
}

// --- Logger 接口（7 级，variadic；Trace/Notice/Fatal 是框架特有档位，
// 按既有映射落到 logx 最近的级别） ---

func (c *BridgeCore) Trace(v ...any)  { c.logger.Debug(fmt.Sprint(v...)) }
func (c *BridgeCore) Debug(v ...any)  { c.logger.Debug(fmt.Sprint(v...)) }
func (c *BridgeCore) Info(v ...any)   { c.logger.Info(fmt.Sprint(v...)) }
func (c *BridgeCore) Notice(v ...any) { c.logger.Info(fmt.Sprint(v...)) }
func (c *BridgeCore) Warn(v ...any)   { c.logger.Warn(fmt.Sprint(v...)) }
func (c *BridgeCore) Error(v ...any)  { c.logger.Error(fmt.Sprint(v...)) }
func (c *BridgeCore) Fatal(v ...any)  { c.logger.Error(fmt.Sprint(v...)) }

// --- FormatLogger 接口（7 级，printf 风格） ---

func (c *BridgeCore) Tracef(format string, v ...any)  { c.logger.Debugf(format, v...) }
func (c *BridgeCore) Debugf(format string, v ...any)  { c.logger.Debugf(format, v...) }
func (c *BridgeCore) Infof(format string, v ...any)   { c.logger.Infof(format, v...) }
func (c *BridgeCore) Noticef(format string, v ...any) { c.logger.Infof(format, v...) }
func (c *BridgeCore) Warnf(format string, v ...any)   { c.logger.Warnf(format, v...) }
func (c *BridgeCore) Errorf(format string, v ...any)  { c.logger.Errorf(format, v...) }
func (c *BridgeCore) Fatalf(format string, v ...any)  { c.logger.Errorf(format, v...) }

// --- CtxLogger 接口（7 级，context 感知，自动提取 trace_id） ---

func (c *BridgeCore) CtxTracef(ctx context.Context, format string, v ...any) {
	c.logger.CtxDebugf(ctx, format, v...)
}
func (c *BridgeCore) CtxDebugf(ctx context.Context, format string, v ...any) {
	c.logger.CtxDebugf(ctx, format, v...)
}
func (c *BridgeCore) CtxInfof(ctx context.Context, format string, v ...any) {
	c.logger.CtxInfof(ctx, format, v...)
}
func (c *BridgeCore) CtxNoticef(ctx context.Context, format string, v ...any) {
	c.logger.CtxInfof(ctx, format, v...)
}
func (c *BridgeCore) CtxWarnf(ctx context.Context, format string, v ...any) {
	c.logger.CtxWarnf(ctx, format, v...)
}
func (c *BridgeCore) CtxErrorf(ctx context.Context, format string, v ...any) {
	c.logger.CtxErrorf(ctx, format, v...)
}
func (c *BridgeCore) CtxFatalf(ctx context.Context, format string, v ...any) {
	c.logger.CtxErrorf(ctx, format, v...)
}

// SetLogLevel 把 logx.Level 透传给底层 logger：各框架适配器的 SetLevel
// 五档 switch（枚举异构面）判档后落到这里，与本包 Level 解耦。
func (c *BridgeCore) SetLogLevel(lv Level) { c.logger.SetLevel(lv) }

// SetOutput 有意 no-op：logx.Logger 的输出目标由后端（slog/hlog/std）统一
// 管理，不暴露 per-logger writer；本方法仅为满足框架 Control 契约而存在
// （kitexlog 与 hertz 两份同款注释合并于此）。
func (c *BridgeCore) SetOutput(_ io.Writer) {}
