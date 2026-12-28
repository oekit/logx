package logx

import "strings"

// EscapeControl 将 s 中的控制字符转义为可见字面量，保证渲染后的日志事件
// 不因载荷自带换行而被拆成多个物理行（日志注入，logx#351/#352）。
//
// 转义口径：CR（0x0D）→ 字面量 `\r`，LF（0x0A）→ 字面量 `\n`（与 slog
// 后端的转义形态一致）；其余 C0 控制字符（< 0x20，含 TAB/ESC）与 DEL
// （0x7F）→ 字面量 `\xNN`（两位小写十六进制）。
//
// 不含控制字符的输入逐字节原样返回（零分配快路径）——非 ASCII 的 UTF-8
// 字节均 ≥ 0x80，不受影响。
func EscapeControl(s string) string {
	need := false
	for i := 0; i < len(s); i++ {
		if b := s[i]; b < 0x20 || b == 0x7f {
			need = true
			break
		}
	}
	if !need {
		return s
	}
	const hex = "0123456789abcdef"
	var sb strings.Builder
	sb.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		b := s[i]
		switch {
		case b == '\r':
			sb.WriteString(`\r`)
		case b == '\n':
			sb.WriteString(`\n`)
		case b < 0x20 || b == 0x7f:
			sb.WriteString(`\x`)
			sb.WriteByte(hex[b>>4])
			sb.WriteByte(hex[b&0x0f])
		default:
			sb.WriteByte(b)
		}
	}
	return sb.String()
}
