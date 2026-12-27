package logx

import (
	"log/slog"
	"strings"
	"testing"
)

// TestAudit339_SlogHandlerWithGroupFilterKeyMasked 钉住 logx#339：SlogHandler
// 桥把 slog.WithGroup 组名拍平进键名后（"req.password"），FilterKey 裸键配置
// 必须在包装层与渲染面双层命中——此前 groupChain/groupPrefix 均空、裸键
// EqualFold 失配，组内敏感值明文落盘（fail-open）。
func TestAudit339_SlogHandlerWithGroupFilterKeyMasked(t *testing.T) {
	cases := []struct {
		name       string
		filterKeys []string
		log        func(*slog.Logger)
		wantKey    string
		wantVal    any
		secret     string
	}{
		{
			name:       "bridge slog WithGroup + bare FilterKey",
			filterKeys: []string{"password"},
			log: func(sl *slog.Logger) {
				sl.WithGroup("req").Info("login", "password", "SECRET-B")
			},
			wantKey: "req.password",
			wantVal: "***",
			secret:  "SECRET-B",
		},
		{
			name:       "bridge nested groups + bare FilterKey",
			filterKeys: []string{"password"},
			log: func(sl *slog.Logger) {
				sl.WithGroup("req").WithGroup("auth").Info("login", "password", "SECRET-N")
			},
			wantKey: "req.auth.password",
			wantVal: "***",
			secret:  "SECRET-N",
		},
		{
			name:       "bridge WithAttrs after WithGroup + bare FilterKey",
			filterKeys: []string{"password"},
			log: func(sl *slog.Logger) {
				sl.WithGroup("req").With("password", "SECRET-A").Info("login")
			},
			wantKey: "req.password",
			wantVal: "***",
			secret:  "SECRET-A",
		},
		{
			name:       "dotted config suffix matches deeper flattened namespace",
			filterKeys: []string{"user.password"},
			log: func(sl *slog.Logger) {
				sl.Info("login", "outer.user.password", "SECRET-D")
			},
			wantKey: "outer.user.password",
			wantVal: "***",
			secret:  "SECRET-D",
		},
		{
			name:       "non-matching key untouched",
			filterKeys: []string{"password"},
			log: func(sl *slog.Logger) {
				sl.WithGroup("req").Info("login", "passwd", "VISIBLE")
			},
			wantKey: "req.passwd",
			wantVal: "VISIBLE",
			secret:  "VISIBLE",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			read, _ := captureStdout(t)
			l := WithFilter(NewSlogLogger("svc"), FilterKey(tc.filterKeys...))
			sl := slog.New(SlogHandler(l))
			tc.log(sl)
			out := read()
			rec := readJSONRecord(t, out)
			got, ok := rec[tc.wantKey]
			if !ok {
				t.Fatalf("输出缺键 %q: %s", tc.wantKey, out)
			}
			if got != tc.wantVal {
				t.Errorf("%s = %v, want %v (out=%s)", tc.wantKey, got, tc.wantVal, out)
			}
			if tc.wantVal == "***" && strings.Contains(out, tc.secret) {
				t.Errorf("敏感值 %q 明文落盘: %s", tc.secret, out)
			}
		})
	}

	// 对照组（issue 复现 Case A）：logx 原生 WithGroup 经包装层与渲染面双层
	// 脱敏仍正确输出 req.password=***。
	t.Run("native logx WithGroup case A", func(t *testing.T) {
		read, _ := captureStdout(t)
		l := WithFilter(NewSlogLogger("svc"), FilterKey("password"))
		l.WithGroup("req").Info("login", "password", "SECRET-A")
		out := read()
		rec := readJSONRecord(t, out)
		if got := rec["req.password"]; got != "***" {
			t.Errorf("req.password = %v, want *** (out=%s)", got, out)
		}
		if strings.Contains(out, "SECRET-A") {
			t.Errorf("敏感值明文落盘: %s", out)
		}
	})
}
