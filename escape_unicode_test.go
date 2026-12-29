package logx

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// pySplitLinesCount 是 Python str.splitlines() 口径的行计数：Python 把 \v \f
// \x1c-\x1e \x85 \u2028 \u2029 与 CR/LF/CRLF 一律认作行边界。按行切分的日志
// 消费面（采集脚本 / SIEM 文本解析 / 编辑器）默认如此，EscapeControl 的输出
// 经它切行后不应多出行（logx#359）。
func pySplitLinesCount(s string) int {
	if s == "" {
		return 0
	}
	lines := 1
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch r {
		case '\n', '\v', '\f', '\u001c', '\u001d', '\u001e', '\u0085', '\u2028', '\u2029':
			if i < len(s) {
				lines++
			}
		case '\r':
			if i < len(s) && s[i] == '\n' {
				i++
			}
			if i < len(s) {
				lines++
			}
		}
	}
	return lines
}

// TestEscapeControl_UnicodeLineBoundariesAndC1 钉住 logx#359：EscapeControl
// 按 rune 扫描，C1 控制字符（U+0080-U+009F）写 \xNN、Unicode 行/段分隔符
// U+2028/U+2029 写 \uXXXX；其余合法 UTF-8（含非 ASCII）与非法 UTF-8 单字节
// 原样透传。
func TestEscapeControl_UnicodeLineBoundariesAndC1(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "NEL U+0085", in: "a\u0085b", want: "a\\x85b"},
		{name: "C1 首 U+0080", in: "a\u0080b", want: "a\\x80b"},
		{name: "C1 尾 U+009F", in: "a\u009fb", want: "a\\x9fb"},
		{name: "CSI U+009B", in: "a\u009bb", want: "a\\x9bb"},
		{name: "LS U+2028", in: "a\u2028b", want: "a\\u2028b"},
		{name: "PS U+2029", in: "a\u2029b", want: "a\\u2029b"},
		{name: "多个行边界混合", in: "x\u0085\u2028\u2029y", want: "x\\x85\\u2028\\u2029y"},
		{name: "非 ASCII 文本不变", in: "中文 café 😀", want: "中文 café 😀"},
		{name: "非法 UTF-8 单字节原样透传", in: "a\xffb", want: "a\xffb"},
		{name: "非法 UTF-8 与 C1 混合", in: "\xff\u0085", want: "\xff\\x85"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EscapeControl(tt.in); got != tt.want {
				t.Errorf("EscapeControl(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestEscapeControl_SplitlinesLineCount 钉住 logx#359 的威胁模型：含 C1 NEL、
// U+2028、U+2029 的载荷经 EscapeControl 后，按 Python splitlines 口径切行
// 行数不增。
func TestEscapeControl_SplitlinesLineCount(t *testing.T) {
	for _, payload := range []string{"a\u0085b", "a\u2028b", "a\u2029b"} {
		out := EscapeControl(payload)
		if got := pySplitLinesCount(out); got != 1 {
			t.Errorf("EscapeControl(%q) = %q 被 splitlines 切成 %d 行，期望 1 行", payload, out, got)
		}
		for _, r := range []rune{'\u0085', '\u2028', '\u2029'} {
			if strings.ContainsRune(out, r) {
				t.Errorf("EscapeControl(%q) = %q 仍含原始行边界码点 %U", payload, out, r)
			}
		}
	}
}

// TestStdLogger_UnicodeLineBoundariesOnePhysicalLine 钉住 logx#359 的落盘面：
// msg 与属性值里的 C1/U+2028/U+2029 经 std 后端转义后，一条事件仍只占一个
// 物理行（按 splitlines 口径亦不增行）。
func TestStdLogger_UnicodeLineBoundariesOnePhysicalLine(t *testing.T) {
	buf := captureStderr(t)
	l := NewStdLogger("probe", WithStdLevel(LevelDebug))
	payload := "ok\u0085\u2028\u2029forged"
	l.Info(payload, "k", payload)
	out := buf.String()

	if got := pySplitLinesCount(out); got != 1 {
		t.Fatalf("单条事件经 splitlines 应恰 1 行，got %d:\n%s", got, out)
	}
	for _, r := range []rune{'\u0085', '\u2028', '\u2029'} {
		if strings.ContainsRune(out, r) {
			t.Errorf("落盘文本仍含原始行边界码点 %U: %q", r, out)
		}
	}
	for _, lit := range []string{"\\x85", "\\u2028", "\\u2029"} {
		if !strings.Contains(out, lit) {
			t.Errorf("落盘文本应含字面量转义 %s，got: %q", lit, out)
		}
	}
}
