package logx

import (
	"bytes"
	"fmt"
	"log"
	"strings"
	"testing"
)

// mustPanic 执行 fn 并断言其 panic，返回 panic 值的文本形态。
func mustPanic(t *testing.T, name string, fn func()) string {
	t.Helper()
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		fn()
	}()
	if recovered == nil {
		t.Fatalf("%s: 期望 panic，实际未 panic", name)
	}
	return fmt.Sprint(recovered)
}

// TestWithFilter_NestedFilterFuncOnlyBypassPanics 钉住 fail-closed 绕过修复：
// 只配 FilterFunc 构造的 filterLogger 方法集**仍实现 AttrKeyMasker**（方法
// 在类型上），嵌套 WithFilter(inner, FilterKey(...)) 的构造期类型断言因此
// 通过；此前 filterLogger.WithAttrKeyMask 遇底座不支持时静默跳过下沉 ⇒
// 外层 FilterKey 对底座已挂持久属性永不生效（明文落盘）。现在按同一文案
// panic，并把检查提前到外层 WithFilter 构造期。
func TestWithFilter_NestedFilterFuncOnlyBypassPanics(t *testing.T) {
	nm := &nonMaskerRecordingLogger{inner: &fakeLogger{}}
	inner := WithFilter(nm, FilterFunc(func(string, []any) bool { return false }))
	msg := mustPanic(t, "nested WithFilter over FilterFunc-only wrapper", func() {
		WithFilter(inner, FilterKey("secret"))
	})
	for _, want := range []string{"AttrKeyMasker", "nonMaskerRecordingLogger"} {
		if !strings.Contains(msg, want) {
			t.Errorf("panic 消息应含 %q，got: %s", want, msg)
		}
	}

	// 直接调用 filterLogger.WithAttrKeyMask 同样 fail-closed。
	if _, ok := any(inner).(AttrKeyMasker); !ok {
		t.Fatal("测试前提：filterLogger 应实现 AttrKeyMasker")
	}
	msg = mustPanic(t, "direct filterLogger.WithAttrKeyMask", func() {
		inner.(AttrKeyMasker).WithAttrKeyMask(map[string]struct{}{"secret": {}})
	})
	for _, want := range []string{"AttrKeyMasker", "nonMaskerRecordingLogger"} {
		if !strings.Contains(msg, want) {
			t.Errorf("panic 消息应含 %q，got: %s", want, msg)
		}
	}
}

// TestWithFilter_AuditNonMaskerBypassPanics 钉住 auditLogger 同样 fail-closed：
// auditLogger 恒实现 AttrKeyMasker（方法集），若内部 logger 不支持下沉，
// 嵌套 WithFilter(FilterKey) 必须 panic 同文案而非静默跳过。
func TestWithFilter_AuditNonMaskerBypassPanics(t *testing.T) {
	inner := auditLogger{Logger: &nonMaskerRecordingLogger{inner: &fakeLogger{}}}
	msg := mustPanic(t, "WithFilter over auditLogger wrapping non-masker", func() {
		WithFilter(inner, FilterKey("secret"))
	})
	for _, want := range []string{"AttrKeyMasker", "nonMaskerRecordingLogger"} {
		if !strings.Contains(msg, want) {
			t.Errorf("panic 消息应含 %q，got: %s", want, msg)
		}
	}
}

// TestWithFilter_MixedNestedStillMasks 回归护栏：FilterFunc-only 内层包装
// 合法底座（slog 后端实现 AttrKeyMasker）时，外层 FilterKey 照常下沉，
// pre-existing 持久属性被脱敏——修复不伤合理嵌套用法。
func TestWithFilter_MixedNestedStillMasks(t *testing.T) {
	read, _ := captureStdout(t)
	base := NewSlogLogger("svc").WithAttrs(Attr{Key: "secret", Value: "hunter2"})
	inner := WithFilter(base, FilterFunc(func(string, []any) bool { return false }))
	outer := WithFilter(inner, FilterKey("secret"))
	outer.Info("m")

	rec := readJSONRecord(t, read())
	if rec["secret"] != "***" {
		t.Fatalf("嵌套 FilterFunc-only 包装后外层 FilterKey 未下沉: %v", rec)
	}
}

// TestWithFilter_DelegatingNonMaskerPanics 钉住 Delegating 目标不实现
// AttrKeyMasker 时 fail-loud：构造期 resolve 当前默认目标即 panic，绝不
// 静默跳过键集下沉。
func TestWithFilter_DelegatingNonMaskerPanics(t *testing.T) {
	old := Default()
	t.Cleanup(func() { SetDefault(old) })
	SetDefault(&nonMaskerRecordingLogger{inner: &fakeLogger{}})

	msg := mustPanic(t, "WithFilter(Delegating, FilterKey) over non-masker default", func() {
		WithFilter(Delegating(""), FilterKey("token"))
	})
	for _, want := range []string{"AttrKeyMasker", "nonMaskerRecordingLogger"} {
		if !strings.Contains(msg, want) {
			t.Errorf("panic 消息应含 %q，got: %s", want, msg)
		}
	}
}

// TestWithFilter_DelegatingSwapToNonMaskerPanics 钉住 Delegating 懒解析
// 场景：构造时默认目标是 masker（通过校验），SetDefault 换成非 masker
// 后，下一条日志处解析目标仍不满足 ⇒ 继续 fail-loud（不能静默放行）。
func TestWithFilter_DelegatingSwapToNonMaskerPanics(t *testing.T) {
	old := Default()
	t.Cleanup(func() { SetDefault(old) })
	SetDefault(NewSlogLogger("svc"))

	fl := WithFilter(Delegating("comp"), FilterKey("token"))
	SetDefault(&nonMaskerRecordingLogger{inner: &fakeLogger{}})

	msg := mustPanic(t, "Delegating resolved to non-masker after SetDefault", func() {
		fl.Info("m", "token", "tk-xyz")
	})
	for _, want := range []string{"AttrKeyMasker", "nonMaskerRecordingLogger"} {
		if !strings.Contains(msg, want) {
			t.Errorf("panic 消息应含 %q，got: %s", want, msg)
		}
	}
}

// TestWithFilter_FilterFuncOnly_DelegatingNonMaskerWorks 护栏：只配
// FilterFunc（无 FilterKey）时 Delegating 目标可为任意 Logger——fail-loud
// 只针对需要键集下沉的 FilterKey 路径。
func TestWithFilter_FilterFuncOnly_DelegatingNonMaskerWorks(t *testing.T) {
	old := Default()
	t.Cleanup(func() { SetDefault(old) })
	base := &nonMaskerRecordingLogger{inner: &fakeLogger{}}
	SetDefault(base)

	fl := WithFilter(Delegating(""), FilterFunc(func(msg string, _ []any) bool {
		return msg == "drop"
	}))
	fl.Info("drop", "k", "v")
	fl.Info("keep", "k", "v")

	out := base.inner.text()
	if strings.Contains(out, "drop") || !strings.Contains(out, "keep") {
		t.Fatalf("FilterFunc-only + Delegating 非 masker 目标路径异常: %q", out)
	}
}

// TestFilter_WithGroupEmpty_NoPrefixPollution 钉住 WithGroup("") 按后端语义
// no-op：此前 filterLogger.WithGroup("") 把空串写入 groupChain，后续
// WithGroup("user") 得到 ["", "user"]，groupsPrefix 拼出 ".user." ⇒ 内建
// JSON 落盘键带错位前缀（".user.password"），FilterKey("user.password") 点
// 路径匹配失败、敏感值明文落盘。
func TestFilter_WithGroupEmpty_NoPrefixPollution(t *testing.T) {
	// 内置 JSON 路径 + 调用 kv。
	read, _ := captureStdout(t)
	base := NewSlogLogger("svc")
	fl := WithFilter(base, FilterKey("user.password"))
	fl.WithGroup("").WithGroup("user").Info("login", "password", "hunter2")

	rec := readJSONRecord(t, read())
	if rec["user.password"] != "***" {
		t.Fatalf("空组污染后点路径 FilterKey 未命中: %v", rec)
	}
	for _, bad := range []string{".user.password", "..user.password"} {
		if _, ok := rec[bad]; ok {
			t.Fatalf("输出出现错位组前缀键 %q: %v", bad, rec)
		}
	}

	// WithAttrs 路径（组内持久属性）同样不能因空组错位。
	read2, _ := captureStdout(t)
	fl2 := WithFilter(NewSlogLogger("svc"), FilterKey("user.password"))
	fl2.WithGroup("").WithGroup("user").
		WithAttrs(Attr{Key: "password", Value: "s3cret"}).
		Info("login")
	rec2 := readJSONRecord(t, read2())
	if rec2["user.password"] != "***" {
		t.Fatalf("空组污染后 WithAttrs 属性未脱敏: %v", rec2)
	}
	for _, bad := range []string{".user.password", "..user.password"} {
		if _, ok := rec2[bad]; ok {
			t.Fatalf("WithAttrs 输出出现错位组前缀键 %q: %v", bad, rec2)
		}
	}

	// std 后端路径。
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })

	fl3 := WithFilter(NewStdLogger("svc"), FilterKey("user.password"))
	fl3.WithGroup("").WithGroup("user").Info("login", "password", "s3cret2")

	out := buf.String()
	if strings.Contains(out, "s3cret2") {
		t.Fatalf("std 后端空组污染后敏感值泄漏: %q", out)
	}
	if !strings.Contains(out, "user.password=***") {
		t.Fatalf("std 后端未按 user.password=*** 落盘: %q", out)
	}
	if strings.Contains(out, "..user") || strings.Contains(out, " .user.password") {
		t.Fatalf("std 后端输出出现错位组前缀: %q", out)
	}

	// groupsPrefix 防御：组链混入空串时跳过空元素（正常无空组路径不变）。
	if got := groupsPrefix([]string{"", "user"}); got != "user." {
		t.Fatalf("groupsPrefix 未跳过前导空组: %q", got)
	}
	if got := groupsPrefix([]string{"user", ""}); got != "user." {
		t.Fatalf("groupsPrefix 未跳过尾随空组: %q", got)
	}
	if got := groupsPrefix([]string{"", ""}); got != "" {
		t.Fatalf("全空组链应退化为空串: %q", got)
	}
}

// TestTypedNilLoggerGuards 钉住 typed-nil Logger 守卫：接口非 nil 但动态
// 类型为 nil 指针（如 (*stdLogger)(nil)）时 `l == nil` 为 false，构造/设置
// 入口必须在入口处显式拒绝（否则延迟到日志调用的 receiver 解引用才炸）。
func TestTypedNilLoggerGuards(t *testing.T) {
	var nilStd *stdLogger
	if !isNilLogger(nilStd) {
		t.Fatal("isNilLogger((*stdLogger)(nil)) 应为 true")
	}
	if !isNilLogger(nil) {
		t.Fatal("isNilLogger(nil) 应为 true")
	}
	if isNilLogger(plainLogger{}) {
		t.Fatal("isNilLogger(plainLogger{}) 应为 false（值类型非 nil）")
	}

	old := Default()
	t.Cleanup(func() { SetDefault(old) })

	cases := []struct {
		name string
		fn   func()
	}{
		{"SetDefault", func() { SetDefault(nilStd) }},
		{"WithFilter", func() { WithFilter(nilStd) }},
		{"WithFilter+FilterKey", func() { WithFilter(nilStd, FilterKey("password")) }},
		{"SlogHandler", func() { SlogHandler(nilStd) }},
		{"Slogger", func() { Slogger(nilStd) }},
		{"NewBridgeCore", func() { NewBridgeCore(nilStd) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mustPanic(t, tc.name, tc.fn)
		})
	}

	// 拒绝 typed nil 后全局默认 logger 不得被污染。
	if Default() == nil || isNilLogger(Default()) {
		t.Fatal("SetDefault(typed nil) 后默认 logger 被污染")
	}
	Default().Info("still usable")
}
