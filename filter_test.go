package logx

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// fakeLogger 记录全部下发条目，供 filter/slogger 断言。
type fakeLogger struct {
	entries []fakeEntry
}

type fakeEntry struct {
	level Level
	msg   string
	kvs   []any
}

func (f *fakeLogger) record(level Level, msg string, kvs []any) {
	f.entries = append(f.entries, fakeEntry{level: level, msg: msg, kvs: kvs})
}

func (f *fakeLogger) text() string {
	var sb strings.Builder
	for _, e := range f.entries {
		sb.WriteString(levelName(e.level) + " " + e.msg)
		for i := 0; i+1 < len(e.kvs); i += 2 {
			fmt.Fprintf(&sb, " %v=%v", e.kvs[i], e.kvs[i+1])
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

func (f *fakeLogger) Debug(msg string, kvs ...any) { f.record(LevelDebug, msg, kvs) }
func (f *fakeLogger) Info(msg string, kvs ...any)  { f.record(LevelInfo, msg, kvs) }
func (f *fakeLogger) Warn(msg string, kvs ...any)  { f.record(LevelWarn, msg, kvs) }
func (f *fakeLogger) Error(msg string, kvs ...any) { f.record(LevelError, msg, kvs) }
func (f *fakeLogger) Debugf(format string, args ...any) {
	f.record(LevelDebug, fmt.Sprintf(format, args...), nil)
}
func (f *fakeLogger) Infof(format string, args ...any) {
	f.record(LevelInfo, fmt.Sprintf(format, args...), nil)
}
func (f *fakeLogger) Warnf(format string, args ...any) {
	f.record(LevelWarn, fmt.Sprintf(format, args...), nil)
}
func (f *fakeLogger) Errorf(format string, args ...any) {
	f.record(LevelError, fmt.Sprintf(format, args...), nil)
}
func (f *fakeLogger) CtxDebug(_ context.Context, msg string, kvs ...any) {
	f.record(LevelDebug, msg, kvs)
}
func (f *fakeLogger) CtxInfo(_ context.Context, msg string, kvs ...any) {
	f.record(LevelInfo, msg, kvs)
}
func (f *fakeLogger) CtxWarn(_ context.Context, msg string, kvs ...any) {
	f.record(LevelWarn, msg, kvs)
}
func (f *fakeLogger) CtxError(_ context.Context, msg string, kvs ...any) {
	f.record(LevelError, msg, kvs)
}
func (f *fakeLogger) CtxDebugf(_ context.Context, format string, args ...any) {
	f.record(LevelDebug, fmt.Sprintf(format, args...), nil)
}
func (f *fakeLogger) CtxInfof(_ context.Context, format string, args ...any) {
	f.record(LevelInfo, fmt.Sprintf(format, args...), nil)
}
func (f *fakeLogger) CtxWarnf(_ context.Context, format string, args ...any) {
	f.record(LevelWarn, fmt.Sprintf(format, args...), nil)
}
func (f *fakeLogger) CtxErrorf(_ context.Context, format string, args ...any) {
	f.record(LevelError, fmt.Sprintf(format, args...), nil)
}
func (f *fakeLogger) WithCtx(_ context.Context) Logger { return f }
func (f *fakeLogger) WithService(_ string) Logger      { return f }
func (f *fakeLogger) WithAttrs(_ ...Attr) Logger       { return f }
func (f *fakeLogger) WithGroup(_ string) Logger        { return f }
func (f *fakeLogger) SetLevel(_ Level)                 {}

// WithAttrKeyMask 让测试桩满足 AttrKeyMasker（fail-closed 构造要求）：
// fakeLogger 不渲染持久属性，下沉键集原样返回自身即可（包装层脱敏断言仍走
// filterLogger）。需要验证「非 AttrKeyMasker base 构造期 panic」的用例使用
// plainLogger。
func (f *fakeLogger) WithAttrKeyMask(_ map[string]struct{}) Logger { return f }

func TestFilterKeyRedaction(t *testing.T) {
	base := &fakeLogger{}
	l := WithFilter(base, FilterKey("password", "user.token"))
	l.Info("login", "user", "alice", "password", "s3cret")
	l.CtxInfo(context.Background(), "api", "user.token", "t-xyz", "plain", "ok")

	out := base.text()
	if strings.Contains(out, "s3cret") || strings.Contains(out, "t-xyz") {
		t.Fatalf("secret leaked: %s", out)
	}
	if !strings.Contains(out, "***") {
		t.Fatalf("redacted marker missing: %s", out)
	}
	if !strings.Contains(out, "alice") || !strings.Contains(out, "plain=ok") {
		t.Fatalf("non-sensitive kv dropped: %s", out)
	}
}

func TestFilterFuncDrop(t *testing.T) {
	base := &fakeLogger{}
	l := WithFilter(base, FilterFunc(func(msg string, _ []any) bool {
		return strings.Contains(msg, "noisy")
	}))
	l.Info("noisy", "k", 1)
	l.Info("keep", "k", 2)
	l.Infof("noisy %d", 3)
	l.Infof("keep %d", 4)

	out := base.text()
	if strings.Contains(out, "noisy") {
		t.Fatalf("noisy records leaked: %s", out)
	}
	if !strings.Contains(out, "keep") || !strings.Contains(out, "keep 4") {
		t.Fatalf("kept records missing: %s", out)
	}
}

func TestFilterSubLoggerKeepsRules(t *testing.T) {
	base := &fakeLogger{}
	l := WithFilter(base, FilterKey("password"))
	sub := l.WithService("svc")
	sub.Info("login", "password", "abc")

	out := base.text()
	if strings.Contains(out, "abc") || !strings.Contains(out, "***") {
		t.Fatalf("sub logger lost filter rules: %s", out)
	}
}

func TestSloggerRoundTrip(t *testing.T) {
	base := &fakeLogger{}
	sl := Slogger(base)
	sl.Info("hello", "k", "v")
	sl.Warn("warned")
	sl.Debug("debug-msg")
	sl.Error("boom", "err", "x")

	out := base.text()
	for _, want := range []string{"INFO hello", "k=v", "WARN warned", "DEBUG debug-msg", "ERROR boom", "err=x"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output: %s", want, out)
		}
	}
}

func TestSloggerGroupPrefix(t *testing.T) {
	base := &fakeLogger{}
	sl := Slogger(base).WithGroup("user")
	sl.Info("login", "name", "alice", "password", "xyz")

	out := base.text()
	if !strings.Contains(out, "user.name=alice") || !strings.Contains(out, "user.password=xyz") {
		t.Fatalf("group prefix missing: %s", out)
	}
}

func levelName(l Level) string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return "INFO"
	}
}

// logx#224：FilterKey 点路径在 WithGroup 下必须命中——此前过滤只比对
// 本地键，"user.password" 对本地键 "password" 永不命中 ⇒ 脱敏 fail-open
// （安全控制静默失效，方向与 FilterKey 的存在理由相反）。
func TestFilterKeyDotPathWithGroup(t *testing.T) {
	// kv 路径：点路径配置
	base := &fakeLogger{}
	l := WithFilter(base, FilterKey("user.password"))
	l.WithGroup("user").Info("login", "password", "s3cret")
	if strings.Contains(base.text(), "s3cret") {
		t.Fatalf("点路径 FilterKey 在 WithGroup 下未命中,敏感值泄漏: %s", base.text())
	}
	if !strings.Contains(base.text(), "***") {
		t.Fatalf("redacted marker missing: %s", base.text())
	}

	// 裸键名配置在组内同样受保护（双命中口径）
	base2 := &fakeLogger{}
	l2 := WithFilter(base2, FilterKey("password"))
	l2.WithGroup("user").Info("login", "password", "s3cret2")
	if strings.Contains(base2.text(), "s3cret2") {
		t.Fatalf("裸键在组内也应脱敏: %s", base2.text())
	}

	// WithAttrs 路径：maskAttrs 同走组链双命中
	fl, ok := l.(*filterLogger)
	if !ok {
		t.Fatalf("WithFilter 应返回 *filterLogger, got %T", l)
	}
	grp := fl.WithGroup("user").(*filterLogger)
	attrs := grp.maskAttrs([]Attr{{Key: "password", Value: "s3cret3"}})
	if attrs[0].Value != "***" {
		t.Fatalf("maskAttrs 组内属性未脱敏: %v", attrs[0].Value)
	}
	// 组外属性不受影响（本地键不命中点路径时保持原值）
	attrs2 := fl.maskAttrs([]Attr{{Key: "username", Value: "alice"}})
	if attrs2[0].Value != "alice" {
		t.Fatalf("非敏感属性被误脱敏: %v", attrs2[0].Value)
	}
}
