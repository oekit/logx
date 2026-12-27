package logx

import (
	"strings"
	"testing"
)

// TestAudit341_PrintfBackendsAligned 钉住 logx#341：零实参且格式串尾带裸 %
// 时 std/slog 两内置后端消息文本一致（单源 sprintf 零实参短路语义）。
func TestAudit341_PrintfBackendsAligned(t *testing.T) {
	prefix := " [INFO] [svc] "
	cases := []struct {
		name   string
		format string
		args   []any
		want   string
	}{
		{"zero args trailing bare percent", "progress 99%", nil, "progress 99%"},
		{"zero args bare verb", "value %d missing", nil, "value %d missing"},
		{"zero args plain", "plain message", nil, "plain message"},
		{"with args trailing percent", "progress %d%%", []any{99}, "progress 99%"},
		{"with args format", "ok %s", []any{"x"}, "ok x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdBuf := captureStderr(t)
			NewStdLogger("svc", WithStdLevel(LevelDebug)).Infof(tc.format, tc.args...)
			stdOut := stdBuf.String()
			line := strings.TrimRight(strings.SplitN(stdOut, "\n", 2)[0], "\r")
			idx := strings.Index(line, prefix)
			if idx < 0 {
				t.Fatalf("std 输出缺前缀 %q: %q", prefix, stdOut)
			}
			stdMsg := line[idx+len(prefix):]

			read, _ := captureStdout(t)
			NewSlogLogger("svc", WithLevel(LevelDebug)).Infof(tc.format, tc.args...)
			rec := readJSONRecord(t, read())
			slogMsg, _ := rec["message"].(string)

			if stdMsg != tc.want {
				t.Errorf("std msg = %q, want %q", stdMsg, tc.want)
			}
			if slogMsg != tc.want {
				t.Errorf("slog msg = %q, want %q", slogMsg, tc.want)
			}
			if stdMsg != slogMsg {
				t.Errorf("两后端输出分叉: std=%q slog=%q", stdMsg, slogMsg)
			}
			if strings.Contains(stdMsg, "NOVERB") || strings.Contains(slogMsg, "NOVERB") {
				t.Errorf("出现 %%!(NOVERB) 标注: std=%q slog=%q", stdMsg, slogMsg)
			}
		})
	}
}
