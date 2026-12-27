package logx

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
)

// captureOsStderr 捕获 os.Stderr（panic 一次性报告直写 stderr，不经日志后端）。
func captureOsStderr(t *testing.T) func() string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	read := func() string {
		if os.Stderr == w {
			os.Stderr = old
		}
		_ = w.Close()
		out, _ := io.ReadAll(r)
		_ = r.Close()
		return string(out)
	}
	t.Cleanup(func() {
		if os.Stderr == w {
			os.Stderr = old
		}
	})
	return read
}

// TestAudit340_ExtractTracePanicIsolated 钉住 logx#340：提取器 panic 在
// ExtractTrace 内被隔离，不向日志调用点逃逸；三类 repro 后端调用均正常输出。
func TestAudit340_ExtractTracePanicIsolated(t *testing.T) {
	prev := Default()
	t.Cleanup(func() {
		SetTraceExtractor(nil)
		SetDefault(prev)
	})

	cases := []struct {
		name        string
		setup       func()
		emit        func()
		captureFunc func(*testing.T) func() string
		wantSubstr  string
	}{
		{
			name: "std backend CtxInfo",
			setup: func() {
				SetDefault(NewStdLogger("svc1", WithStdLevel(LevelDebug)))
			},
			emit: func() {
				CtxInfo(context.Background(), "request done")
			},
			captureFunc: func(t *testing.T) func() string {
				buf := captureStderr(t)
				return func() string { return buf.String() }
			},
			wantSubstr: "request done",
		},
		{
			name: "slog backend CtxInfo",
			setup: func() {
				SetDefault(NewSlogLogger("svc2", WithLevel(LevelDebug)))
			},
			emit: func() {
				CtxInfo(context.Background(), "request done")
			},
			captureFunc: func(t *testing.T) func() string {
				read, _ := captureStdout(t)
				return read
			},
			wantSubstr: "\"message\":\"request done\"",
		},
		{
			name: "bound ctx non-Ctx Info",
			setup: func() {
				SetDefault(NewSlogLogger("svc3", WithLevel(LevelDebug)).WithCtx(context.Background()))
			},
			emit: func() {
				Info("request done")
			},
			captureFunc: func(t *testing.T) func() string {
				read, _ := captureStdout(t)
				return read
			},
			wantSubstr: "\"message\":\"request done\"",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			SetTraceExtractor(func(context.Context) string { panic("boom: buggy trace extractor") })
			traceExtractorPanicReported.Store(false)
			tc.setup()
			read := tc.captureFunc(t)
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("提取器 panic 逃逸出日志调用点: %v", r)
					}
				}()
				tc.emit()
			}()
			out := read()
			if !strings.Contains(out, tc.wantSubstr) {
				t.Errorf("日志输出缺失 %q: %q", tc.wantSubstr, out)
			}
			if strings.Contains(out, "trace_id") {
				t.Errorf("panic 提取器应回退空 trace_id（不输出 trace_id 字段）: %q", out)
			}
			if !traceExtractorPanicReported.Load() {
				t.Errorf("提取器 panic 后一次性报告标记应为 true")
			}
		})
	}
}

// TestAudit340_ExtractTracePanicOnceReport 钉住一次报告形态：首次 panic 向
// stderr 留痕（带 panic 值），后续 panic 静默隔离，均返回空串。
func TestAudit340_ExtractTracePanicOnceReport(t *testing.T) {
	t.Cleanup(func() { SetTraceExtractor(nil) })
	read := captureOsStderr(t)
	traceExtractorPanicReported.Store(false)
	SetTraceExtractor(func(context.Context) string { panic("boom-once-marker") })

	if got := ExtractTrace(context.Background()); got != "" {
		t.Errorf("第一次 ExtractTrace = %q, want 空串", got)
	}
	if got := ExtractTrace(context.Background()); got != "" {
		t.Errorf("第二次 ExtractTrace = %q, want 空串", got)
	}
	out := read()
	if n := strings.Count(out, "boom-once-marker"); n != 1 {
		t.Errorf("stderr 报告 panic 值出现 %d 次, want 1: %q", n, out)
	}
	if !strings.Contains(out, "trace extractor panicked") {
		t.Errorf("stderr 报告缺占位文案: %q", out)
	}
}
