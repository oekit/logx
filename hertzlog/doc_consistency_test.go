package hertzlog

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestGodocReferencesOnlyLiveAPIs（#105）：包内 godoc/注释不得引用已删除的
// API 名。历史：旧名 AsHlogLogger/AsHlogLoggerFromXxx 于 v0.1.7 删除、
// 现行名 AsHlogLoggerZap/Logrus/Slog/Zerolog 于死面清理（wave A2）删除
// ——四个 identity 透传函数（return z）零外部调用方，适配即直接
// hlog.SetLogger(backend)。此前 zap.go/zerolog.go 的导出注释示例曾教用户
// 调用已删除的名字——pkg.go.dev 直接可见，照抄即编译失败。
func TestGodocReferencesOnlyLiveAPIs(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(thisFile)

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{"AsHlogLogger"}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, pat := range forbidden {
			if strings.Contains(string(raw), pat) {
				t.Errorf("%s 引用已删除的 API（模式 %q）——照抄即编译失败", name, pat)
			}
		}
	}

	// 现行 API 必须存在（编译期之外再钉一次名字，防未来误删）
	var _ = NewZapLogger
	var _ = NewLogrusLogger
	var _ = NewSlogLogger
	var _ = NewZerologLogger
}
