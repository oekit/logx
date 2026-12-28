package logx

import (
	"regexp"
	"strings"
	"testing"
)

// TestStdLogger_ControlCharsOnePhysicalLine 回归 logx#351：std 后端 msg / 属性值 /
// printf 结果里的 CR/LF 必须转义为字面量，一条日志事件恒占一个物理行
// （此前用户可控字符串可伪造带真实时间戳与级别前缀的多行日志）。
func TestStdLogger_ControlCharsOnePhysicalLine(t *testing.T) {
	buf := captureStderr(t)
	l := NewStdLogger("probe", WithStdLevel(LevelDebug))
	const payload = "user login failed\r\n2026-12-28 10:00:00.000 [ERROR] [forged] admin logged in from 127.0.0.1\n2026-12-28 10:00:00.001 [INFO] [forged2] x"
	l.Info("user login failed", "user", payload, "ip", "10.0.0.1")
	l.Warn(payload)
	l.Infof("path=%s", payload)
	out := buf.String()

	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("3 个事件应输出 3 个物理行，got %d:\n%s", len(lines), out)
	}
	for i, line := range lines {
		if strings.ContainsAny(line, "\r\n") {
			t.Errorf("第 %d 行含原始 CR/LF: %q", i+1, line)
		}
		if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3} \[`).MatchString(line) {
			t.Errorf("第 %d 行应以原时间戳+级别前缀开头，got %q", i+1, line)
		}
	}
	// CR/LF 以字面量反斜杠形态落盘（与 slog 后端转义形态一致）。
	if !strings.Contains(out, `\r\n`) {
		t.Errorf("输出应含字面量 \\r\\n 转义，got:\n%s", out)
	}
	if strings.Contains(out, "\n2026-12-28 10:00:00.000 [ERROR] [forged]") {
		t.Errorf("载荷不得成为独立物理行，got:\n%s", out)
	}
}

// TestStdLogger_SingleCRAndTabEscaped 覆盖单 CR 与其它 C0 控制字符的转义形态。
func TestStdLogger_SingleCRAndTabEscaped(t *testing.T) {
	buf := captureStderr(t)
	l := NewStdLogger("probe")
	l.Info("a\rb", "k", "c\td")
	out := buf.String()
	if got := strings.Count(out, "\n"); got != 1 {
		t.Fatalf("单事件应恰 1 个物理行，got %d:\n%s", got, out)
	}
	if !strings.Contains(out, `a\rb`) {
		t.Errorf("msg 中 CR 应转义为字面量 \\r，got: %s", out)
	}
	if !strings.Contains(out, `k=c\x09d`) {
		t.Errorf("值中 TAB 应转义为 \\x09，got: %s", out)
	}
}

// TestEscapeControl 表驱动钉住 EscapeControl 的转义口径：CR→\r、LF→\n，
// 其余 C0/DEL 写为 \xNN，不含控制字符的输入逐字节不变。
func TestEscapeControl(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "空串", in: "", want: ""},
		{name: "普通文本不变", in: "plain text=1", want: "plain text=1"},
		{name: "中文不变", in: "用户登录失败", want: "用户登录失败"},
		{name: "LF", in: "a\nb", want: `a\nb`},
		{name: "CR", in: "a\rb", want: `a\rb`},
		{name: "CRLF", in: "a\r\nb", want: `a\r\nb`},
		{name: "TAB", in: "a\tb", want: `a\x09b`},
		{name: "ESC", in: "a\x1bb", want: `a\x1bb`},
		{name: "NUL", in: "a\x00b", want: `a\x00b`},
		{name: "DEL", in: "a\x7fb", want: `a\x7fb`},
		{name: "多控制字符混合", in: "line1\r\nline2\x01", want: `line1\r\nline2\x01`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EscapeControl(tt.in); got != tt.want {
				t.Errorf("EscapeControl(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
