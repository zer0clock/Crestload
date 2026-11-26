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

	"gostress/internal/model"
	"gostress/internal/platform"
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
func Preflight(cfg model.RunConfig, dataDir string) []model.PreflightWarning {
	warnings := make([]model.PreflightWarning, 0, 8)

	if dataDir != "" {
		if err := verifyDataDir(dataDir); err != nil {
			warnings = append(warnings, warning("data_dir_unwritable",
				fmt.Sprintf("数据目录不可写：%s（%v）", dataDir, err)))
		}
	}

	limits := detectPlatform()
	warnings = append(warnings, info("platform_limits", describeLimits(limits)))
	warnings = append(warnings, connectionBudgetWarnings(cfg, limits)...)
	if warning := dnsWarning(cfg, dnsLookupHost); warning != nil {
		warnings = append(warnings, *warning)
	}
	return warnings
}

// verifyDataDir creates the directory when needed and round-trips a temp file.
func verifyDataDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := createTempFile(dir, ".gostress-preflight-*")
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
func connectionBudgetWarnings(cfg model.RunConfig, limits platform.Limits) []model.PreflightWarning {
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

	if limits.DynamicPorts > 0 && users > limits.DynamicPorts {
		warnings = append(warnings, warning("port_budget_low",
			fmt.Sprintf("配置 %d 个虚拟用户，超过动态端口数量 %d；新连接可能因端口耗尽失败",
				users, limits.DynamicPorts)))
	}
	return warnings
}

// dnsWarning resolves the base_url host with a 3s timeout.
func dnsWarning(cfg model.RunConfig, lookup lookupHostFunc) *model.PreflightWarning {
	raw := strings.TrimSpace(cfg.BaseURL)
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
			fmt.Sprintf("无法解析 base_url 主机 %q：%v；压测请求可能全部失败", host, lookupErr))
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
