package logx

import (
	"context"
	"strings"
	"testing"
)

// TestStdLogger_TraceIDControlEscaped 回归 logx#365：trace_id 进入控制字符
// 转义面——buildPrefix 此前把 traceID 原样拼进前缀，含 \n 的 trace_id（常来自
// 入站请求头）可伪造带真实时间戳与级别前缀的假日志行（与 #351/#352/#359 同
// 威胁模型）。转义后一条事件恒占一个物理行。
func TestStdLogger_TraceIDControlEscaped(t *testing.T) {
	restore := setTestExtractor()
	defer restore()
	buf := captureStderr(t)

	const payload = "abc123\n2026-01-01 00:00:00.000 [ERROR] [trace=fake] svc forged-line"
	ctx := withTestTrace(context.Background(), payload)
	l := NewStdLogger("svc", WithStdLevel(LevelDebug))
	l.CtxInfo(ctx, "hello", "k", "v")

	out := buf.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("含换行的 trace_id 不得拆成多条物理行，got %d 行:\n%s", len(lines), out)
	}
	if strings.ContainsAny(lines[0], "\r\n") {
		t.Errorf("输出行含原始 CR/LF: %q", lines[0])
	}
	if !strings.Contains(out, `[trace=abc123\n2026-01-01 00:00:00.000`) {
		t.Errorf("trace_id 中 LF 应转义为字面量 \\n，got: %s", out)
	}
	if strings.Contains(out, "\n2026-01-01 00:00:00.000 [ERROR] [trace=fake]") {
		t.Errorf("trace_id 载荷不得成为独立物理行，got:\n%s", out)
	}
	if !strings.Contains(out, "hello") {
		t.Errorf("消息缺失: %s", out)
	}
}
