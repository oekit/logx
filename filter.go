package logx

import (
	"context"
	"fmt"
	"strings"
)

// FilterOption 配置 WithFilter 的过滤行为。
type FilterOption func(*filterConfig)

type filterConfig struct {
	// keys 中命中的 kv 键，值脱敏为 "***"。
	keys map[string]struct{}
	// drop 返回 true 时整条记录被丢弃（在脱敏之后评估）。
	drop func(msg string, kvs []any) bool
}

// FilterKey 把命中 key 的 kv 值替换为 "***"。键名匹配大小写不敏感（#85，
// EqualFold：HTTP 头的规范键名是 Authorization/X-Api-Key，安全控制不应要求
// 消费方逐大小写枚举——此前配置 FilterKey("authorization") 时 "Authorization"
// 键的值原样落盘），含点路径字面量，如 "user.password"；非 string 键先按
// %v 归一成键名再比对（与后端 emit 侧的键口径一致——emit 侧会
// fmt.Sprintf("%v") 稳定成键，此前非 string 键完全不可脱敏）。
//
// 匹配面含点边界后缀（logx#339）：键名已由外部拍平点路径组段时（如
// slog.Handler 桥把 slog.WithGroup("req") 物化成 "req.password"），裸键
// 配置 "password" 命中的是该点路径的尾段——语义等同于「裸键配置保护任意
// 命名空间下的裸键」。相应误命中面：配置本身含点的字面量键（如
// "user.password"）会同时命中更深命名空间下的同名点路径后缀
// （"x.user.password"），方向为多脱敏（fail-closed）。
//
// 注意：FilterKey 只作用于 kv/Attr 的**值**；printf 路径无键名，不脱敏
// （见 WithFilter 的警告，#80）。
func FilterKey(keys ...string) FilterOption {
	return func(c *filterConfig) {
		if c.keys == nil {
			c.keys = make(map[string]struct{}, len(keys))
		}
		for _, k := range keys {
			c.keys[k] = struct{}{}
		}
	}
}

// MatchMaskKey 判定键名是否命中脱敏键集（#85）：大小写不敏感——HTTP 头的
// 规范键名是 Authorization/X-Api-Key，安全控制不应要求消费方逐大小写枚举。
// 键集通常只有个位数条目，线性 EqualFold 比下小写归一的 map 查找省一次分配。
// 包装层（filterKvs/maskAttrs）与后端渲染面（AttrKeyMasker 下沉，#194）共用
// 本判定。#230 导出：hlog 子包此前逐字复制三份 helper（注释自认「语义变更
// 需两处同步」），下沉后脱敏口径只改这一处。
func MatchMaskKey(keys map[string]struct{}, key string) bool {
	for k := range keys {
		if strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}

// matchMaskKeyScoped 是「裸键 + 组前缀键」双匹配原语（logx#229）：键集命中
// 本地键，或命中 prefix 拼上本地键的完整点路径。prefix 为空串时退化为裸键
// 匹配（无组链 / 组外属性；组链前缀一律经 groupsPrefix 取——joinGroups 对
// 空输入返回 "."，不能直接作 prefix）。
//
// 包装层（filterLogger.matchKeyScoped）与渲染面（MaskKvs/MaskAttrs 及
// json/slog 内联点）对偶共用：
//
//   - 包装层见到的是本地键（组前缀由 base 在 emit 时才加）：配点路径
//     FilterKey("user.password") 时拿「组链拼接键」兜底命中本地键 password
//     （#224 的包装层修复）；
//   - 渲染面见到的键也是本地键、组前缀在渲染时才拼上（持久属性按挂载时刻
//     attrPrefixes/attrChains 快照、调用 kv 按当前组链）：配裸键或配点路径
//     都要命中——此前渲染面只做裸键匹配，配 "user.password" 时组内裸键
//     password 属性明文落盘（#194 下沉与 #224 组链两个机制未对齐，脱敏
//     fail-open）。
//
// 两层叠加后，"password" 与 "user.password" 两种配置在包装与渲染两面闭合。
func matchMaskKeyScoped(keys map[string]struct{}, prefix, key string) bool {
	if MatchMaskKey(keys, key) {
		return true
	}
	if prefix != "" && MatchMaskKey(keys, prefix+key) {
		return true
	}
	// logx#339：键名已携带外部拍平的点路径组段时（SlogHandler 桥把 slog
	// WithGroup("req") 物化成 "req.password"，组链对 logx 自身不可见），
	// 裸键配置按点边界后缀匹配——「裸键配置保护任意命名空间下的裸键」。
	// 误命中面：配置本身含点的字面量键（如 "user.password"）会命中外层
	// 更深命名空间下的同名点路径后缀（"x.user.password"），属 fail-closed
	// 方向（多脱敏不回退）。
	for i := 0; i < len(key); i++ {
		if key[i] == '.' && MatchMaskKey(keys, key[i+1:]) {
			return true
		}
	}
	return false
}

// MaskKvs 返回键命中脱敏键集的 kv 拷贝（值替换为 "***"）。未命中任何键时
// 原样返回（热路径零拷贝）；不改动入参切片。键归一与键匹配口径与包装层
// filterKvs 一致（#85/#174）。供后端渲染面下沉脱敏使用（#194）：字段渲染
// 与降级 rawKv 必须共用同一份已脱敏 kv，否则敏感值会经 rawKv 旁路落盘。
// groupPrefix 是渲染时将施加在调用 kv 键上的当前组链平铺前缀（无组传空串），
// 脱敏按「裸键 + 前缀键」双匹配（logx#229）——配 FilterKey("user.password")
// 时 WithGroup("user") 下的裸键 password 在渲染面同样命中。#230 导出：
// hlog 子包同源副本收敛至此。
func MaskKvs(keys map[string]struct{}, groupPrefix string, kvs []any) []any {
	if len(keys) == 0 || len(kvs) == 0 {
		return kvs
	}
	hit := false
	for i := 0; i+1 < len(kvs); i += 2 {
		if matchMaskKeyScoped(keys, groupPrefix, keyString(kvs[i])) {
			hit = true
			break
		}
	}
	if !hit {
		return kvs
	}
	out := make([]any, len(kvs))
	copy(out, kvs)
	for i := 0; i+1 < len(out); i += 2 {
		if matchMaskKeyScoped(keys, groupPrefix, keyString(out[i])) {
			out[i+1] = "***"
		}
	}
	return out
}

// MaskAttrs 返回键命中脱敏键集的属性拷贝（值替换为 "***"）。未命中任何键
// 时原样返回；不改动入参切片。与包装层 maskAttrs 方法（#85/#224）同口径的
// 渲染面形态（#194）：每条属性按其**挂载时刻**组前缀（attrPrefixes[i]，与
// Attrs 平行的快照，缺失时退回 groupPrefix——json/std 渲染面同款防御）做
// 「裸键 + 前缀键」双匹配（logx#229）。hlog 等无组链后端传 nil/"" 即退化为
// 裸键匹配。#230 导出：hlog 子包同源副本收敛至此。
func MaskAttrs(keys map[string]struct{}, attrs []Attr, attrPrefixes []string, groupPrefix string) []Attr {
	if len(keys) == 0 || len(attrs) == 0 {
		return attrs
	}
	hit := false
	for i := range attrs {
		if matchMaskKeyScoped(keys, attrMountPrefix(i, attrPrefixes, groupPrefix), attrs[i].Key) {
			hit = true
			break
		}
	}
	if !hit {
		return attrs
	}
	out := make([]Attr, len(attrs))
	copy(out, attrs)
	for i := range out {
		if matchMaskKeyScoped(keys, attrMountPrefix(i, attrPrefixes, groupPrefix), out[i].Key) {
			out[i].Value = "***"
		}
	}
	return out
}

// attrMountPrefix 返回第 i 条持久属性的挂载时刻组前缀（#192/#222）：快照
// 缺失时退回当前组前缀（理论不可达——WithAttrs 是 Attrs 的唯一追加方且
// 同步推进快照；防御与 json.go/std.go 渲染面同款）。
func attrMountPrefix(i int, attrPrefixes []string, groupPrefix string) string {
	if i < len(attrPrefixes) {
		return attrPrefixes[i]
	}
	return groupPrefix
}

// MergeMaskKeys 并入脱敏键集（#194）：无既有键集时直接共享入参 map（只读
// 契约），否则拷贝并集——入参不得被改写。#230 导出：hlog 子包同源副本
// 收敛至此（嵌套 WithFilter 时多个键集叠加生效，不互相覆盖）。
func MergeMaskKeys(base, keys map[string]struct{}) map[string]struct{} {
	if len(keys) == 0 {
		return base
	}
	if len(base) == 0 {
		return keys
	}
	merged := make(map[string]struct{}, len(base)+len(keys))
	for k := range base {
		merged[k] = struct{}{}
	}
	for k := range keys {
		merged[k] = struct{}{}
	}
	return merged
}

// FilterFunc 命中即丢弃整条记录（在脱敏之后评估）。
func FilterFunc(fn func(msg string, kvs []any) bool) FilterOption {
	return func(c *filterConfig) { c.drop = fn }
}

// WithFilter 返回带脱敏/丢弃能力的子 logger。
//
// 过滤在 CoreLogger 四方法与 Ctx*/Fmt* 全路径生效：kv 值按 FilterKey 脱敏、
// 记录按 FilterFunc 丢弃。WithAttrs/WithGroup/WithCtx 派生的子 logger 保持
// 相同过滤规则。典型用法（防止敏感信息进日志）：
//
//	l := logx.WithFilter(logx.Default(), logx.FilterKey("password", "token"))
//
// base 已挂属性与 fail-closed 构造（#194）：WithFilter **之前** base 已挂的
// 持久属性由后端直渲、结构上绕过包装层——base 必须实现 AttrKeyMasker 可选
// 接口（内置 std/slog/hlog 后端与 Delegating 均实现），本函数把 FilterKey
// 键集下沉给后端，在其渲染持久 Attrs 的全部路径（结构化/printf）对命中键
// 脱敏。
//
// 配置了 FilterKey 而 base 不实现 AttrKeyMasker 时，构造期直接 panic
// （fail-closed）：第三方 Logger 实现不支持下沉时，base 已挂属性会静默
// 绕过 FilterKey 明文落盘——安全控制不能只靠 doc 注释提醒「先 WithFilter
// 再 WithAttrs」，那仍是一个静默 fail-open 口子。panic 消息点名 base 类型
// 与替代做法。只配 FilterFunc（无 FilterKey 键集）时不对 base 做该要求，
// 任意 Logger 可用。
//
// ⚠️ printf 路径（Debugf/Infof/... 与 Ctx*f）**不做 FilterKey 脱敏**，只做
// FilterFunc 丢弃评估（#80）：printf 参数只有格式化值、没有键名，脱敏无从
// 匹配——格式化串里的 password/token 会原样落盘。敏感数据一律走 kv
// 结构化风格（Info("login", "password", pw)），禁止经 printf 格式化输出。
func WithFilter(l Logger, opts ...FilterOption) Logger {
	if isNilLogger(l) {
		panic("logx: WithFilter called with nil logger")
	}
	cfg := &filterConfig{}
	for _, opt := range opts {
		opt(cfg)
	}
	base := l
	// #194：base 已挂属性由后端直渲、包装层看不见——键集下沉给后端，在
	// 其渲染持久 Attrs 的全部路径生效。cfg.keys 构造后只读，与后端共享。
	// fail-closed：配了 FilterKey 而 base 不支持下沉时构造期 panic，绝不
	// 静默放行 pre-existing 持久属性（安全控制静默失效）。
	if len(cfg.keys) > 0 {
		base = requireAttrKeyMasker(l).WithAttrKeyMask(cfg.keys)
	}
	return &filterLogger{base: base, cfg: cfg, gate: &levelGate{}}
}

// panicAttrKeyMaskerRequired 以统一文案 fail-closed panic：配了 FilterKey
// 而实际渲染持久属性的底座不实现 AttrKeyMasker。WithFilter 构造、嵌套
// filterLogger/auditLogger 转发、Delegating 解析目标共用（「同文案」保证
// 诊断一致）。
func panicAttrKeyMaskerRequired(l Logger) {
	panic(fmt.Sprintf("logx: WithFilter(FilterKey...) requires base logger to implement AttrKeyMasker "+
		"(persistent attrs mounted before WithFilter would otherwise bypass FilterKey and leak); "+
		"built-in std/slog/hlog backends implement it — got %T. "+
		"Use a built-in backend or a base implementing AttrKeyMasker. "+
		"WithFilter with only FilterFunc (no FilterKey) works with any base", l))
}

// requireAttrKeyMasker 校验并返回 l 的 AttrKeyMasker 视图；不满足（含 typed
// nil 底座）时按 fail-closed 文案 panic。
func requireAttrKeyMasker(l Logger) AttrKeyMasker {
	m, ok := l.(AttrKeyMasker)
	if isNilLogger(l) || !ok {
		panicAttrKeyMaskerRequired(l)
	}
	return m
}

// AttrKeyMasker 是后端实现的持久属性键脱敏接口（#194）：WithFilter 在
// 配置了 FilterKey 键集时要求 base 实现本接口（否则构造期 panic，
// fail-closed），并把键集下沉给后端，后端在其**渲染持久 Attrs 的全部路径**
// 上对命中键脱敏。
//
// 为什么需要：filterLogger 只能遮蔽「包装之后经本 logger 传入」的 kv/Attr；
// base 在 WithFilter 之前已挂的属性由后端直渲，结构上绕过包装层——此前
// FilterKey("db_dsn") 对这类属性零生效，明文敏感值原样落盘（#194 探针）。
// 键下沉后，后端渲染面（内置 JSON / 注入 Handler / std / hlog）的持久属性
// 一律过键脱敏；包装层对调用入参的脱敏与后端面叠加幂等（"***" 不再产生
// 新泄漏）。键匹配口径与 FilterKey/maskAttrs 一致：大小写不敏感（#85）。
// keys 映射由 WithFilter 构造后只读共享，实现方不得修改。
//
// 自定义 Logger 若要与 FilterKey 搭配使用必须实现本接口；仅使用 FilterFunc
// 时无需实现。内置 std/slog/hlog 后端与 Delegating/filterLogger/auditLogger
// 均已实现。
type AttrKeyMasker interface {
	WithAttrKeyMask(keys map[string]struct{}) Logger
}

type filterLogger struct {
	base Logger
	cfg  *filterConfig
	// gate 是实例级级别下限（#81）：SetLevel 写入这里，不透传共享的
	// base——此前 filterLogger.SetLevel 直接改 base（base 可能是全局默认
	// logger 或父 logger），级别调整半径远大于「子 logger 独立配置」的直觉。
	// With* 派生时把当前下限值拷贝给子实例（#101：继承派生时刻的下限、
	// 派生后各自独立——与 std/slog/hlog 后端 clone 拷 Level 对齐；此前
	// 派生归零，父实例收紧后子 logger 静默回默认档）。
	// 编码约定（存 Level+1、0=未设置）与 pass/set/derive 实现收敛在
	// wrapper.go 的 levelGate（#162），与 delegatingLogger 共用。
	gate *levelGate
	// groupChain 是 WithGroup 的组链（logx#224）：FilterKey 的点路径示例
	// （"user.password"）在 WithGroup("user") 后必须命中本地键 "password"
	// ——此前过滤只看本地键，点路径永不命中 ⇒ 脱敏 fail-open（安全控制
	// 静默失效，方向与 FilterKey 的存在理由相反）。
	groupChain []string
}

// derive 派生子 logger 时继承父实例的级别下限（#101）：拷贝当前值，
// 派生后父子各自独立（后端 clone 拷 Level 同语义）。
func (f *filterLogger) derive(child *filterLogger) *filterLogger {
	child.gate = f.gate.deriveChild()
	if child.groupChain == nil {
		child.groupChain = f.groupChain
	}
	return child
}

// pass 实例级下限预检：已设置下限且事件级别低于下限时提前丢弃
// （base 自身的级别过滤仍生效，有效级别取两者更严者）。
func (f *filterLogger) pass(level Level) bool {
	return f.gate.pass(level)
}

// matchKeyScoped 判定本地键或「组链拼接键」命中（logx#224）：
// FilterKey godoc 的点路径示例（"user.password"）在 WithGroup("user") 后
// 必须命中本地键 "password"——组前缀由 base 在 emit 时才加，只比对本地
// 键则点路径永不命中、敏感值原样落盘（脱敏 fail-open）。
// 双命中口径：裸键名与完整点路径都脱敏——配 "password" 与配
// "user.password" 的用户都得到预期保护。logx#229：收敛到与渲染面共用的
// matchMaskKeyScoped 原语（前缀取本 wrapper 组链；两层对偶，语义注释见彼处）。
func (f *filterLogger) matchKeyScoped(local string) bool {
	return matchMaskKeyScoped(f.cfg.keys, groupsPrefix(f.groupChain), local)
}

// filterKvs 返回脱敏后的 kv 切片（不入参原切片）。
func (f *filterLogger) filterKvs(kvs []any) []any {
	if len(f.cfg.keys) == 0 || len(kvs) == 0 {
		return kvs
	}
	out := make([]any, len(kvs))
	copy(out, kvs)
	for i := 0; i+1 < len(out); i += 2 {
		// #85：键统一按 %v 归一（非 string 键与 emit 侧键口径一致），
		// 命中判定大小写不敏感；#174 string 键直取免反射。
		if f.matchKeyScoped(keyString(out[i])) {
			out[i+1] = "***"
		}
	}
	return out
}

// dropped 报告记录是否应被丢弃。
func (f *filterLogger) dropped(msg string, kvs []any) bool {
	return f.cfg.drop != nil && f.cfg.drop(msg, kvs)
}

// droppedf 评估 printf 路径的丢弃判定（#169）：FilterFunc 未配置时**不执行**
// fmt.Sprintf。此前 Sprintf 是 dropped 的实参、先于其内部的 drop != nil 短路
// 无条件求值——只配 FilterKey（godoc 给的典型用法）时每次 Ctx*f 都白付一次
// 完整格式化，随后 base.Debugf 再格式化第二次（双重格式化 + 双重分配）。
func (f *filterLogger) droppedf(format string, args ...any) bool {
	if f.cfg.drop == nil {
		return false
	}
	// logx#341：与后端共用 sprintf 助手，drop 评估看到的文本与落盘一致。
	return f.cfg.drop(sprintf(format, args...), nil)
}

// 四组日志方法前置实例级下限预检（#81）：SetLevel 记录在 wrapper 自身，
// 低于下限的事件在脱敏/丢弃评估之前提前丢弃。

func (f *filterLogger) Debug(msg string, kvs ...any) {
	if !f.pass(LevelDebug) {
		return
	}
	kvs = f.filterKvs(kvs)
	if f.dropped(msg, kvs) {
		return
	}
	f.base.Debug(msg, kvs...)
}

func (f *filterLogger) Info(msg string, kvs ...any) {
	if !f.pass(LevelInfo) {
		return
	}
	kvs = f.filterKvs(kvs)
	if f.dropped(msg, kvs) {
		return
	}
	f.base.Info(msg, kvs...)
}

func (f *filterLogger) Warn(msg string, kvs ...any) {
	if !f.pass(LevelWarn) {
		return
	}
	kvs = f.filterKvs(kvs)
	if f.dropped(msg, kvs) {
		return
	}
	f.base.Warn(msg, kvs...)
}

func (f *filterLogger) Error(msg string, kvs ...any) {
	if !f.pass(LevelError) {
		return
	}
	kvs = f.filterKvs(kvs)
	if f.dropped(msg, kvs) {
		return
	}
	f.base.Error(msg, kvs...)
}

func (f *filterLogger) Debugf(format string, args ...any) {
	if !f.pass(LevelDebug) {
		return
	}
	if f.droppedf(format, args...) {
		return
	}
	f.base.Debugf(format, args...)
}

func (f *filterLogger) Infof(format string, args ...any) {
	if !f.pass(LevelInfo) {
		return
	}
	if f.droppedf(format, args...) {
		return
	}
	f.base.Infof(format, args...)
}

func (f *filterLogger) Warnf(format string, args ...any) {
	if !f.pass(LevelWarn) {
		return
	}
	if f.droppedf(format, args...) {
		return
	}
	f.base.Warnf(format, args...)
}

func (f *filterLogger) Errorf(format string, args ...any) {
	if !f.pass(LevelError) {
		return
	}
	if f.droppedf(format, args...) {
		return
	}
	f.base.Errorf(format, args...)
}

func (f *filterLogger) CtxDebug(ctx context.Context, msg string, kvs ...any) {
	if !f.pass(LevelDebug) {
		return
	}
	kvs = f.filterKvs(kvs)
	if f.dropped(msg, kvs) {
		return
	}
	f.base.CtxDebug(ctx, msg, kvs...)
}

func (f *filterLogger) CtxInfo(ctx context.Context, msg string, kvs ...any) {
	if !f.pass(LevelInfo) {
		return
	}
	kvs = f.filterKvs(kvs)
	if f.dropped(msg, kvs) {
		return
	}
	f.base.CtxInfo(ctx, msg, kvs...)
}

func (f *filterLogger) CtxWarn(ctx context.Context, msg string, kvs ...any) {
	if !f.pass(LevelWarn) {
		return
	}
	kvs = f.filterKvs(kvs)
	if f.dropped(msg, kvs) {
		return
	}
	f.base.CtxWarn(ctx, msg, kvs...)
}

func (f *filterLogger) CtxError(ctx context.Context, msg string, kvs ...any) {
	if !f.pass(LevelError) {
		return
	}
	kvs = f.filterKvs(kvs)
	if f.dropped(msg, kvs) {
		return
	}
	f.base.CtxError(ctx, msg, kvs...)
}

func (f *filterLogger) CtxDebugf(ctx context.Context, format string, args ...any) {
	if !f.pass(LevelDebug) {
		return
	}
	if f.droppedf(format, args...) {
		return
	}
	f.base.CtxDebugf(ctx, format, args...)
}

func (f *filterLogger) CtxInfof(ctx context.Context, format string, args ...any) {
	if !f.pass(LevelInfo) {
		return
	}
	if f.droppedf(format, args...) {
		return
	}
	f.base.CtxInfof(ctx, format, args...)
}

func (f *filterLogger) CtxWarnf(ctx context.Context, format string, args ...any) {
	if !f.pass(LevelWarn) {
		return
	}
	if f.droppedf(format, args...) {
		return
	}
	f.base.CtxWarnf(ctx, format, args...)
}

func (f *filterLogger) CtxErrorf(ctx context.Context, format string, args ...any) {
	if !f.pass(LevelError) {
		return
	}
	if f.droppedf(format, args...) {
		return
	}
	f.base.CtxErrorf(ctx, format, args...)
}

// Builder 方法：派生子 logger 保持过滤规则，并继承派生时刻的实例级
// 级别下限（#101，派生后独立调级）。

func (f *filterLogger) WithCtx(ctx context.Context) Logger {
	return f.derive(&filterLogger{base: f.base.WithCtx(ctx), cfg: f.cfg})
}

func (f *filterLogger) WithService(name string) Logger {
	return f.derive(&filterLogger{base: f.base.WithService(name), cfg: f.cfg})
}

func (f *filterLogger) WithAttrs(attrs ...Attr) Logger {
	return f.derive(&filterLogger{base: f.base.WithAttrs(f.maskAttrs(attrs)...), cfg: f.cfg})
}

// maskAttrs 把命中过滤键的属性值替换为 "***"（脱敏后再交给 base）。
//
// 不脱敏的话，WithAttrs 挂上去的属性会**原样**进日志：过滤只作用于「每次
// 调用传进来的 kv」，WithAttrs 挂的属性完全绕过。WithFilter 的 godoc 明确
// 承诺「WithAttrs/WithGroup/WithCtx 派生的子 logger 保持相同过滤规则」⇒
// 旧实现是**谎报**：敏感信息照常落盘（实测：WithFilter(base, FilterKey("password"))
// 之后 WithAttrs(Attr{Key:"password", Value:"hunter2"}) 会打出 password=hunter2）。
func (f *filterLogger) maskAttrs(attrs []Attr) []Attr {
	if len(f.cfg.keys) == 0 || len(attrs) == 0 {
		return attrs
	}
	out := make([]Attr, len(attrs))
	copy(out, attrs)
	// #85：键匹配大小写不敏感，与 filterKvs 同一口径；
	// logx#224：组链拼接键双命中（点路径示例在 WithGroup 下必须生效）。
	for i := range out {
		if f.matchKeyScoped(out[i].Key) {
			out[i].Value = "***"
		}
	}
	return out
}

// WithGroup 返回带组命名空间的子 logger。空组名按后端语义 no-op（std/
// slog/hlog 的 WithGroup("") 都不产生命名空间），**不得**把 "" 写入
// groupChain：否则 groupsPrefix 会拼出 ".user." / "user.." 前缀，输出
// schema 与脱敏匹配（FilterKey 点路径）双重错位。
func (f *filterLogger) WithGroup(name string) Logger {
	if name == "" {
		return f
	}
	child := f.derive(&filterLogger{base: f.base.WithGroup(name), cfg: f.cfg})
	child.groupChain = append(append([]string(nil), f.groupChain...), name)
	return child
}

// WithAttrKeyMask 实现 AttrKeyMasker（#194）：把下沉键集继续传给底座，
// 叠加在包装层过滤之上——WithFilter(WithFilter(base, k1), k2) 两个键集都
// 生效。
//
// fail-closed：filterLogger 的方法集恒实现 AttrKeyMasker，即使它是仅配
// FilterFunc 构造出来的（底座不实现 AttrKeyMasker）。嵌套 WithFilter(外,
// FilterKey) 的构造期类型断言会因此通过——若此处静默跳过下沉，外层
// FilterKey 对底座已挂持久属性永不生效（明文落盘）。底座不支持时按同一
// 文案 panic，把检查提前到外层 WithFilter 构造期。
func (f *filterLogger) WithAttrKeyMask(keys map[string]struct{}) Logger {
	m := requireAttrKeyMasker(f.base)
	next := &filterLogger{base: m.WithAttrKeyMask(keys), cfg: f.cfg}
	return f.derive(next)
}

// Enabled 判定脱敏后端是否输出该级别——LevelEnabler 实现（#76）。
// 此前 filterLogger 未实现该接口，logx.Enabled 走类型断言失败分支恒
// true：被级别过滤掉的事件仍付出全部序列化/脱敏成本，热路径守卫失效。
// 实例级下限（#81）同样参与判定。
func (f *filterLogger) Enabled(level Level) bool {
	if !f.pass(level) {
		return false
	}
	return Enabled(f.base, level)
}

// Unwrap 暴露被包装的底座 logger（#106）：IsHlogBacked 沿 Unwrap 链向下
// 钻取，WithFilter 包一层后 kitexlog.NewLogger 的 hlog 递归防御仍生效——
// 底座不是 hlog 后端时断言照旧失败（不产生误报）。
func (f *filterLogger) Unwrap() Logger { return f.base }

// SetLevel 实例级调级（#81）：下限记录在本 wrapper 上，**不再透传共享的
// base**——此前直接 base.SetLevel(level)，而 base 可能是全局默认 logger 或
// 父 logger：WithFilter 包一层后调 SetLevel 会改掉整棵树的级别，多组件
// 各自调级互相覆盖。
//
// 边界（与 Delegating.SetLevel 同一声明）：本下限与 base 自身级别取更严者
// 生效——wrapper 只能收紧，不能放宽（base 自己的 ShouldLog 仍拦截）。
func (f *filterLogger) SetLevel(level Level) {
	f.gate.set(level)
	// #238：实例级下限同样被 With* 派生拷入，Delegating 的 component 缓存
	// 须随之失效（filter 可能作为 Default() 被包一层，缓存子实例拷贝了
	// 派生时刻的 gate）。
	bumpLevelGeneration()
}
