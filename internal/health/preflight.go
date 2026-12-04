package health

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"crestload/internal/model"
	"crestload/internal/platform"
)

const dnsLookupTimeout = 3 * time.Second

// lookupHostFunc matches net.Resolver.LookupHost.
type lookupHostFunc func(ctx context.Context, host string) ([]string, error)

// tempFile is the subset of *os.File that verifyDataDir needs.
type tempFile interface {
	Name() string
	Close() error
}

// Variables are injectable so tests never touch the real network or platform.
var (
	dnsLookupHost  = net.DefaultResolver.LookupHost
	detectPlatform = platform.Detect
	// createTempFile is a seam so tests can exercise the create/close failure
	// paths without depending on filesystem ACLs.
	createTempFile = func(dir, pattern string) (tempFile, error) {
		return os.CreateTemp(dir, pattern)
	}
)

// Preflight runs non-blocking startup checks: the data directory must be
// writable, the connection budget should fit the platform limits, and the
// base_url host should resolve. Problems are reported as warnings; Preflight
// never prevents a run from starting.
//
// Callers that have already compiled a scenario should use PreflightWithDemand
// so the socket budget accounts for reusable WebSocket connections.
func Preflight(cfg model.RunConfig, dataDir string) []model.PreflightWarning {
	return PreflightWithDemand(cfg, dataDir, model.SocketDemand{})
}

// PreflightWithDemand is Preflight plus the compiled scenario's per-VU socket
// footprint. A zero demand means "unknown" and falls back to one socket per VU.
func PreflightWithDemand(cfg model.RunConfig, dataDir string, demand model.SocketDemand) []model.PreflightWarning {
	warnings := make([]model.PreflightWarning, 0, 8)

	if dataDir != "" {
		if err := verifyDataDir(dataDir); err != nil {
			warnings = append(warnings, warning("data_dir_unwritable",
				fmt.Sprintf("数据目录不可写：%s（%v）", dataDir, err)))
		}
	}

	limits := detectPlatform()
	warnings = append(warnings, info("platform_limits", describeLimits(limits)))
	warnings = append(warnings, connectionBudgetWarnings(cfg, limits, demand)...)
	for _, target := range []struct{ field, raw string }{
		{"base_url", cfg.BaseURL},
		{"ws_base_url", cfg.WSBaseURL},
	} {
		if warning := dnsWarning(target.field, target.raw, dnsLookupHost); warning != nil {
			warnings = append(warnings, *warning)
		}
	}
	return warnings
}

// verifyDataDir creates the directory when needed and round-trips a temp file.
func verifyDataDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := createTempFile(dir, ".crestload-preflight-*")
	if err != nil {
		return err
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Remove(name)
}

// connectionBudgetWarnings estimates whether the configured VU count can be
// backed by the platform handle and ephemeral port budgets.
func connectionBudgetWarnings(cfg model.RunConfig, limits platform.Limits, demand model.SocketDemand) []model.PreflightWarning {
	warnings := make([]model.PreflightWarning, 0, 2)

	users := cfg.Users
	if users <= 0 {
		users = model.DefaultRunConfig().Users
	}

	// Each active VU keeps at most one target-facing request in flight; the
	// constant allowance covers listeners, logs and store files.
	neededFileDescriptors := users + 32
	if limits.MaxOpenFiles > 0 && neededFileDescriptors > limits.MaxOpenFiles {
		warnings = append(warnings, warning("fd_budget_low",
			fmt.Sprintf("配置 %d 个虚拟用户，估计需要约 %d 个文件句柄，但进程上限为 %d；请调低 users 或提高文件句柄上限",
				users, neededFileDescriptors, limits.MaxOpenFiles)))
	}

	warnings = append(warnings, portBudgetWarnings(cfg, limits, users, demand)...)
	warnings = append(warnings, containerWarnings(limits, users)...)
	return warnings
}

const (
	// timeWaitSeconds is how long a closed connection holds its ephemeral port
	// on Linux (TCP_TIMEWAIT_LEN). Windows and the BSDs use similar values.
	timeWaitSeconds = 60.0
	// containerBridgeWarnUsers is the concurrency above which a container
	// bridge network costs more than it is worth.
	containerBridgeWarnUsers = 1000
)

// portBudgetWarnings estimates the worst-case ephemeral port demand.
//
// Two terms add up:
//   - persistent: every VU holds one HTTP/TCP connection plus one connection per
//     reuse:true WebSocket endpoint. These ports are unavailable for the whole run.
//   - churn: when the target starts timing out, each abandoned connection parks
//     its port in TIME_WAIT for 60 seconds, so demand becomes users*60/timeout.
//
// A 10,000 VU run against a 10s timeout therefore needs ~60,000 churn ports even
// though it only holds 10,000 connections at any instant. tcp_tw_reuse=1 lets
// new outbound connections reuse TIME_WAIT sockets, so the churn term is
// discounted (not removed) once it is enabled.
func portBudgetWarnings(cfg model.RunConfig, limits platform.Limits, users int, demand model.SocketDemand) []model.PreflightWarning {
	if limits.DynamicPorts <= 0 {
		return nil
	}
	perVU := demand.PerVU
	if perVU < 1 {
		perVU = 1
	}
	persistent := users * perVU
	timeout := cfg.Timeout()
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	churn := int(float64(users) * timeWaitSeconds / timeout.Seconds())
	reuse := timeWaitReuse(limits)
	need := persistent
	if reuse {
		need += churn / 4
	} else {
		need += churn
	}
	if need <= limits.DynamicPorts {
		return nil
	}
	return []model.PreflightWarning{warning("port_budget_low",
		fmt.Sprintf("配置 %d 个虚拟用户：每 VU 约 %d 个常驻连接（HTTP 1 + 复用 WS %d）≈ %d 个端口；目标开始超时后，被放弃的连接会在 TIME_WAIT 中占用端口 60 秒，按当前超时 %s 估算还需约 %d 个（tcp_tw_reuse=%s）；本机动态端口只有 %d 个，合计约 %d > %d，届时会出现 “cannot assign requested address”。请先修目标超时，或执行 sudo cp deploy/sysctl-99-crestload.conf /etc/sysctl.d/99-crestload.conf && sudo sysctl --system 扩大端口范围并启用 TIME_WAIT 复用", users, perVU, demand.ReusedWebSockets, persistent, timeout, churn, twReuseLabel(limits), limits.DynamicPorts, need, limits.DynamicPorts))}
}

// timeWaitReuse reports whether TIME_WAIT sockets may be reused for new outbound
// connections. Value 2 is loopback-only and therefore useless against a remote
// target; value 1 covers every outbound connection.
func timeWaitReuse(limits platform.Limits) bool {
	return strings.TrimSpace(limits.Detail["tcp_tw_reuse"]) == "1"
}

// twReuseLabel renders the observed tcp_tw_reuse value for the warning text.
func twReuseLabel(limits platform.Limits) string {
	if value := strings.TrimSpace(limits.Detail["tcp_tw_reuse"]); value != "" {
		return value
	}
	return "unknown"
}

// containerWarnings flags container-specific costs. crestload cannot tell from
// inside which Docker network mode is in use, so the message states the
// assumption instead of claiming a mode.
func containerWarnings(limits platform.Limits, users int) []model.PreflightWarning {
	if !limits.Container || users < containerBridgeWarnUsers {
		return nil
	}
	return []model.PreflightWarning{warning("container_bridge_network",
		fmt.Sprintf("在容器内以 %d 个虚拟用户运行：默认 bridge 网络下每条连接都要经过 NAT 与 conntrack，高并发时额外消耗 CPU 并受 nf_conntrack 表限制；建议改 network_mode: host（见 docs/docker.md）", users))}
}

// dnsWarning resolves one configured target host with a 3s timeout.
func dnsWarning(field, raw string, lookup lookupHostFunc) *model.PreflightWarning {
	raw = strings.TrimSpace(raw)
	if raw == "" || lookup == nil {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return nil
	}
	host := parsed.Hostname()
	if net.ParseIP(host) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), dnsLookupTimeout)
	defer cancel()
	if _, lookupErr := lookup(ctx, host); lookupErr != nil {
		result := warning("dns_resolve_failed",
			fmt.Sprintf("无法解析 %s 主机 %q：%v；压测请求可能全部失败", field, host, lookupErr))
		return &result
	}
	return nil
}

// describeLimits renders the platform limits for the info warning.
func describeLimits(limits platform.Limits) string {
	keys := make([]string, 0, len(limits.Detail))
	for key := range limits.Detail {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+limits.Detail[key])
	}
	message := fmt.Sprintf("动态端口 %d 个，文件句柄上限 %d", limits.DynamicPorts, limits.MaxOpenFiles)
	if len(parts) > 0 {
		message += "；" + strings.Join(parts, ", ")
	}
	return message
}

func warning(code, message string) model.PreflightWarning {
	return model.PreflightWarning{Level: "warn", Code: code, Message: message}
}

func info(code, message string) model.PreflightWarning {
	return model.PreflightWarning{Level: "info", Code: code, Message: message}
}
