package hlog

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/oekit/logx"
)

// TestHlogLogger_WithGroup_PrefixesKv 钉住 hlog WithGroup 不再静默丢组名：
// 调用 kv 键按 logx 全仓口径平铺 "<g>." 前缀（与 std/slog 后端一致），
// 链式 WithGroup 累积为 "<a>.<b>."。
func TestHlogLogger_WithGroup_PrefixesKv(t *testing.T) {
	var buf syncBuffer
	hlog.SetOutput(&buf)
	t.Cleanup(func() { hlog.SetLogger(hlog.DefaultLogger()) })

	NewHlogLogger("svc-grp").WithGroup("g").Info("m", "k", "v")
	if out := buf.String(); !strings.Contains(out, "g.k=v") {
		t.Fatalf("WithGroup 组前缀未施加到 call kv: %q", out)
	}

	buf.reset()
	NewHlogLogger("svc-grp").WithGroup("a").WithGroup("b").Info("m", "k", 1)
	if out := buf.String(); !strings.Contains(out, "a.b.k=1") {
		t.Fatalf("链式 WithGroup 未累积嵌套: %q", out)
	}

	// 空组名 no-op（对齐 slog.Handler.WithGroup 语义）。
	buf.reset()
	NewHlogLogger("svc-grp").WithGroup("").Info("m", "k", "v")
	if out := buf.String(); !strings.Contains(out, " k=v") || strings.Contains(out, ".k=v") {
		t.Fatalf("空组名不应产生前缀: %q", out)
	}
}

// TestHlogLogger_WithGroup_OddKvTailKeyPrefix（#327）：奇数长度 kv 的尾键
// （无配对值）同样施加组前缀——std/slog 后端 prefixedKvs 用 i < len，hlog
// 此前用 i+1 < len 导致尾键裸奔，跨后端 schema 分叉。钉住 g.lonely=(MISSING)。
func TestHlogLogger_WithGroup_OddKvTailKeyPrefix(t *testing.T) {
	var buf syncBuffer
	hlog.SetOutput(&buf)
	t.Cleanup(func() { hlog.SetLogger(hlog.DefaultLogger()) })

	NewHlogLogger("svc-grp").WithGroup("g").Info("msg", "lonely")
	out := buf.String()
	if !strings.Contains(out, "g.lonely=(MISSING)") {
		t.Fatalf("奇数 kv 尾键未施加组前缀: %q", out)
	}
	if strings.Contains(out, " lonely=(MISSING)") {
		t.Fatalf("奇数 kv 尾键不应裸奔: %q", out)
	}
}

// TestHlogLogger_WithGroup_MountOrder 钉住挂载时刻语义（logx #192/#222）：
// WithAttrs 先于 WithGroup 的属性留在组外，之后的属性与调用 kv 进组。
func TestHlogLogger_WithGroup_MountOrder(t *testing.T) {
	var buf syncBuffer
	hlog.SetOutput(&buf)
	t.Cleanup(func() { hlog.SetLogger(hlog.DefaultLogger()) })

	l := NewHlogLogger("svc-grp").
		WithAttrs(logx.Attr{Key: "before", Value: "1"}).
		WithGroup("g").
		WithAttrs(logx.Attr{Key: "inside", Value: "2"})
	l.Info("m", "call", "3")

	out := buf.String()
	for _, want := range []string{"before=1", "g.inside=2", "g.call=3"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出缺 %q: %q", want, out)
		}
	}
	if strings.Contains(out, "g.before") {
		t.Errorf("WithGroup 之前挂的属性不应进组（#192）: %q", out)
	}
}

// TestHlogLogger_WithGroup_PrintfAttrs 钉住 printf 路径持久属性同样带组前缀。
func TestHlogLogger_WithGroup_PrintfAttrs(t *testing.T) {
	var buf syncBuffer
	hlog.SetOutput(&buf)
	t.Cleanup(func() { hlog.SetLogger(hlog.DefaultLogger()) })

	l := NewHlogLogger("svc-grp").WithAttrs(logx.Attr{Key: "outside", Value: "o"}).
		WithGroup("g").
		WithAttrs(logx.Attr{Key: "inside", Value: "i"})
	l.Infof("hello %s", "world")

	out := buf.String()
	for _, want := range []string{"outside=o", "g.inside=i", "hello world"} {
		if !strings.Contains(out, want) {
			t.Errorf("printf 路径输出缺 %q: %q", want, out)
		}
	}
}

// TestHlogLogger_WithGroup_DerivePreservesGroup 钉住派生（WithCtx/WithService/
// WithAttrKeyMask）保持组链，且 WithFilter 的组链过滤与 hlog 组前缀闭合。
func TestHlogLogger_WithGroup_DerivePreservesGroup(t *testing.T) {
	var buf syncBuffer
	hlog.SetOutput(&buf)
	t.Cleanup(func() { hlog.SetLogger(hlog.DefaultLogger()) })

	l := NewHlogLogger("svc-grp").WithGroup("g").
		WithCtx(context.Background()).
		WithService("svc-grp-2").
		WithGroup("h")
	l.Info("m", "k", "v")
	out := buf.String()
	if !strings.Contains(out, "g.h.k=v") || !strings.Contains(out, "svc-grp-2") {
		t.Fatalf("派生后组链或 service 丢失: %q", out)
	}

	// FilterKey 点路径 + WithGroup（base 先带组，属性挂在组下）：
	// 渲染面按「裸键 + 挂载组前缀键」双匹配，调用 kv 同样脱敏。
	buf.reset()
	base := NewHlogLogger("svc-grp").WithGroup("user").
		WithAttrs(logx.Attr{Key: "password", Value: "hunter2"})
	fl := logx.WithFilter(base, logx.FilterKey("user.password"))
	fl.Info("login", "password", "s3cret")
	fl.Infof("login as %s", "alice")

	out = buf.String()
	for _, leak := range []string{"hunter2", "s3cret"} {
		if strings.Contains(out, leak) {
			t.Fatalf("组前缀路径明文泄漏（%q）: %q", leak, out)
		}
	}
	if n := strings.Count(out, "user.password=***"); n != 3 {
		t.Fatalf("user.password=*** 应在 attrs/call kv/printf 三处落盘，got %d: %q", n, out)
	}

	// 包装层先建组链（WithFilter 后 WithGroup），Wrapper 脱敏 + 后端前缀
	// 叠加同样闭合。
	buf.reset()
	fl2 := logx.WithFilter(NewHlogLogger("svc-grp"), logx.FilterKey("user.password")).
		WithGroup("user")
	fl2.Info("login", "password", "s3cret2")
	out = buf.String()
	if strings.Contains(out, "s3cret2") {
		t.Fatalf("包装层组链脱敏失败: %q", out)
	}
	if !strings.Contains(out, "user.password=***") {
		t.Fatalf("包装层组链未生成点路径键: %q", out)
	}
}
