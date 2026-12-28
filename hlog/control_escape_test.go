package hlog

import (
	"regexp"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/oekit/logx"
)

// TestHlogLogger_ControlCharsOnePhysicalLine 回归 logx#352：hlog 后端（与
// #351 std 后端同根因的另一渲染单源）的 msg、kv 值、持久属性与 printf 结果
// 里的 CR/LF 必须转义为字面量，一条事件恒占一个物理行——hlog 缺省后端对
// 消息不做任何控制字符转义。
func TestHlogLogger_ControlCharsOnePhysicalLine(t *testing.T) {
	var buf syncBuffer
	hlog.SetOutput(&buf)
	t.Cleanup(func() { hlog.SetLogger(hlog.DefaultLogger()) })

	const payload = "user login failed\r\n2026-12-28 10:00:00.000 [ERROR] [forged] admin logged in from 127.0.0.1\n2026-12-28 10:00:00.001 [INFO] [forged2] x"
	l := NewHlogLogger("probe").WithAttrs(logx.Attr{Key: "ua", Value: payload})
	l.Info("user login", "user", payload, "ip", "10.0.0.1")
	l.Warn(payload)
	l.Infof("path=%s", payload)

	out := buf.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("3 个事件应输出 3 个物理行，got %d:\n%s", len(lines), out)
	}
	prefixRE := regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}\.\d+ `)
	for i, line := range lines {
		if strings.ContainsAny(line, "\r\n") {
			t.Errorf("第 %d 行含原始 CR/LF: %q", i+1, line)
		}
		if !prefixRE.MatchString(line) {
			t.Errorf("第 %d 行应以 hlog 原时间戳前缀开头，got %q", i+1, line)
		}
	}
	// CR/LF 以字面量反斜杠形态落盘。
	if !strings.Contains(out, `\r\n`) {
		t.Errorf("输出应含字面量 \\r\\n 转义，got:\n%s", out)
	}
	// 载荷中的伪行不得成为独立物理行。
	if strings.Contains(out, "\n2026-12-28 10:00:00.000 [ERROR] [forged]") {
		t.Errorf("载荷不得成为独立物理行，got:\n%s", out)
	}
}
