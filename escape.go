package logx

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// isControlRune 判定需要转义为可见字面量的码点：Cc 范畴（C0 < U+0020、DEL
// U+007F、C1 U+0080-U+009F 整段）与 Unicode 行/段分隔符 U+2028/U+2029——
// 后者在 Python str.splitlines / ECMAScript LineTerminator 等按行切分的消费
// 面同样是行边界（logx#359）。
func isControlRune(r rune) bool {
	return unicode.Is(unicode.Cc, r) || r == '\u2028' || r == '\u2029'
}

// EscapeControl 将 s 中的控制字符与行分隔符转义为可见字面量，保证渲染后的
// 日志事件不因载荷自带换行而被拆成多个物理行（日志注入，logx#351/#352/#359）。
//
// 转义口径（按 rune 扫描）：
//
//   - CR（U+000D）→ 字面量 `\r`，LF（U+000A）→ 字面量 `\n`（与 slog 后端
//     的转义形态一致）；
//   - 其余 Cc 范畴控制字符——C0（< U+0020，含 TAB/ESC）、DEL（U+007F）与 C1
//     （U+0080–U+009F，含 NEL U+0085、CSI U+009B）→ 字面量 `\xNN`（两位
//     小写十六进制）；
//   - Unicode 行/段分隔符 U+2028（LINE SEPARATOR）与 U+2029（PARAGRAPH
//     SEPARATOR）→ 字面量 `\u2028` / `\u2029`。
//
// C1 与 LS/PS 在按行切分的消费面（采集脚本 / SIEM 文本解析 / 编辑器，如
// Python str.splitlines、ECMAScript LineTerminator）同样是行边界，只挡 C0
// 仍可把一条事件拆成多行（#359）。
//
// 不含上述码点的输入零分配原样返回（快路径）——合法 UTF-8 的其他码点与非法
// UTF-8 单字节均按原字节透传（不引入替换字符）。
func EscapeControl(s string) string {
	need := false
	for _, r := range s {
		if isControlRune(r) {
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
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			// 非法 UTF-8 单字节：原样透传（不引入替换字符）。
			sb.WriteByte(s[i])
			i++
			continue
		}
		switch {
		case r == '\r':
			sb.WriteString(`\r`)
		case r == '\n':
			sb.WriteString(`\n`)
		case unicode.Is(unicode.Cc, r):
			sb.WriteString(`\x`)
			sb.WriteByte(hex[(r>>4)&0x0f])
			sb.WriteByte(hex[r&0x0f])
		case r == '\u2028':
			sb.WriteString(`\u2028`)
		case r == '\u2029':
			sb.WriteString(`\u2029`)
		default:
			sb.WriteString(s[i : i+size])
		}
		i += size
	}
	return sb.String()
}
