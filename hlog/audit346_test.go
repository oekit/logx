// logx#346 回归：hlog 的 4 个 printf 方法（及 Ctx* 变体）在零实参时
// 不再被 fmt.Sprintf 二次解释——FormatWithTraceID 走 sprintf 助手零实参
// 短路，与 std/slog (#341) 输出口径一致。
package hlog

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/oekit/logx"
)

type audit346TraceKey struct{}

func TestAudit346_PrintfZeroArgsFormatNoArtifacts(t *testing.T) {
	logx.SetTraceExtractor(func(ctx context.Context) string {
		if v, ok := ctx.Value(audit346TraceKey{}).(string); ok {
			return v
		}
		return ""
	})
	t.Cleanup(func() { logx.SetTraceExtractor(nil) })

	var buf syncBuffer
	hlog.SetOutput(&buf)
	t.Cleanup(func() { hlog.SetLogger(hlog.DefaultLogger()) })

	l := NewHlogLogger("svc", WithHlogLevel(logx.LevelDebug))
	ctx := context.Background()
	traceCtx := context.WithValue(ctx, audit346TraceKey{}, "t-9")

	type call struct {
		name     string
		ctxAware bool
		fn       func(l logx.Logger, c context.Context, format string, args ...any)
	}
	calls := []call{
		{"Debugf", false, func(l logx.Logger, _ context.Context, f string, a ...any) { l.Debugf(f, a...) }},
		{"Infof", false, func(l logx.Logger, _ context.Context, f string, a ...any) { l.Infof(f, a...) }},
		{"Warnf", false, func(l logx.Logger, _ context.Context, f string, a ...any) { l.Warnf(f, a...) }},
		{"Errorf", false, func(l logx.Logger, _ context.Context, f string, a ...any) { l.Errorf(f, a...) }},
		{"CtxDebugf", true, func(l logx.Logger, c context.Context, f string, a ...any) { l.CtxDebugf(c, f, a...) }},
		{"CtxInfof", true, func(l logx.Logger, c context.Context, f string, a ...any) { l.CtxInfof(c, f, a...) }},
		{"CtxWarnf", true, func(l logx.Logger, c context.Context, f string, a ...any) { l.CtxWarnf(c, f, a...) }},
		{"CtxErrorf", true, func(l logx.Logger, c context.Context, f string, a ...any) { l.CtxErrorf(c, f, a...) }},
	}
	formats := []struct {
		name   string
		format string
		args   []any
		want   string
	}{
		{"尾随裸 %", "progress 99%", nil, "progress 99%"},
		{"裸动词", "value %d missing", nil, "value %d missing"},
		{"带实参仍正常格式化", "progress %d%%", []any{99}, "progress 99%"},
	}
	for _, c := range calls {
		for _, f := range formats {
			for _, useTrace := range []bool{false, true} {
				callCtx := ctx
				want := f.want
				if useTrace && c.ctxAware {
					callCtx = traceCtx
					want = "[trace=t-9] " + want
				}
				buf.buf.Reset()
				c.fn(l, callCtx, f.format, f.args...)
				out := buf.String()
				if !strings.Contains(out, want) {
					t.Errorf("%s/%s(useTrace=%v) 输出缺 %q: %q", c.name, f.name, useTrace, want, out)
				}
				if strings.Contains(out, "%!") {
					t.Errorf("%s/%s(useTrace=%v) 输出含伪影: %q", c.name, f.name, useTrace, out)
				}
			}
		}
	}
}
