package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sagernet/sing-box"
)

const (
	networkMonitorPollInterval = 2 * time.Second
	networkHealDebounce        = 2 * time.Second
	networkHealCooldown        = 10 * time.Second
	networkResetTimeout        = 3 * time.Second
)

var errCoreNotRunning = errors.New("sing-box core is not running")

// networkSignature 是底层默认网络的规范化快照，刻意不包含任何 utun/tunnel 接口。
type networkSignature struct {
	Available bool
	Service   string
	Interface string
	Router    string
	Addresses []string
}

func (s networkSignature) normalized() networkSignature {
	if !s.Available {
		return networkSignature{}
	}
	s.Addresses = append([]string(nil), s.Addresses...)
	sort.Strings(s.Addresses)
	// 去重
	if len(s.Addresses) > 1 {
		out := s.Addresses[:1]
		for _, a := range s.Addresses[1:] {
			if a != out[len(out)-1] {
				out = append(out, a)
			}
		}
		s.Addresses = out
	}
	return s
}

func (s networkSignature) key() string {
	if !s.Available {
		return ""
	}
	return strings.Join([]string{s.Service, s.Interface, s.Router, strings.Join(s.Addresses, ",")}, "")
}

func addressesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func classifyNetworkChange(prev, next networkSignature) string {
	if prev.Interface != next.Interface {
		return "primary_interface_changed"
	}
	if prev.Service != next.Service {
		return "primary_service_changed"
	}
	if prev.Router != next.Router {
		return "route_changed"
	}
	if !addressesEqual(prev.Addresses, next.Addresses) {
		return "address_changed"
	}
	return "network_changed"
}

// networkHealTrigger 描述一次已通过防抖/冷却的状态机触发。
type networkHealTrigger struct {
	Reason string
}

// networkHealEngine 是纯 Go、无副作用的切网自愈状态机。
// 生命周期：先建立基线；网络消失只记录 offline 不触发；恢复或稳定变化后，
// 经过 debounce 且距上次触发 >= cooldown 才触发一次。
type networkHealEngine struct {
	baseline      networkSignature
	hasBaseline   bool
	offline       bool
	pending       bool
	pendingSig    networkSignature
	pendingKey    string
	pendingSince  time.Time
	pendingReason string
	lastHealAt    time.Time
}

func (e *networkHealEngine) clearPending() {
	e.pending = false
	e.pendingSig = networkSignature{}
	e.pendingKey = ""
	e.pendingSince = time.Time{}
	e.pendingReason = ""
}

func (e *networkHealEngine) setPending(sig networkSignature, reason string, now time.Time) {
	e.pending = true
	e.pendingSig = sig
	e.pendingKey = sig.key()
	e.pendingSince = now
	e.pendingReason = reason
}

func (e *networkHealEngine) observe(raw networkSignature, now time.Time) *networkHealTrigger {
	sig := raw.normalized()
	if !sig.Available {
		if !e.hasBaseline {
			e.hasBaseline = true
			e.baseline = networkSignature{}
		}
		e.offline = true
		e.clearPending()
		return nil
	}
	if !e.hasBaseline {
		e.hasBaseline = true
		e.baseline = sig
		e.offline = false
		return nil
	}
	key := sig.key()
	if e.offline {
		e.offline = false
		e.setPending(sig, "network_restored", now)
	} else if key == e.baseline.key() && !(e.pending && e.pendingReason == "network_restored") {
		e.clearPending()
		return nil
	} else if !e.pending || e.pendingKey != key {
		e.setPending(sig, classifyNetworkChange(e.baseline, sig), now)
	}

	if !e.pending {
		return nil
	}
	if now.Sub(e.pendingSince) < networkHealDebounce {
		return nil
	}
	if !e.lastHealAt.IsZero() && now.Sub(e.lastHealAt) < networkHealCooldown {
		return nil
	}
	trigger := &networkHealTrigger{Reason: e.pendingReason}
	e.baseline = e.pendingSig
	e.hasBaseline = true
	e.lastHealAt = now
	e.clearPending()
	return trigger
}

// collectNetworkSignature 使用平台实现；测试可覆盖 Service.networkCollector。
func collectNetworkSignature(ignoreTun string) networkSignature {
	return platformNetworkSignature(ignoreTun)
}

// startNetworkMonitor 启动运行期切网监听。生命周期由 opsSem 串行化；
// 监听协程只读采集并在触发时尝试获取 opsSem，不会自动启动核心。
func (s *Service) startNetworkMonitorLocked(ownTun string) {
	if !s.settingsSnapshot().NetworkSelfHeal {
		return
	}
	s.netMonMu.Lock()
	defer s.netMonMu.Unlock()
	if s.netMonStop != nil {
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	s.netMonStop = stopCh
	s.netMonDone = doneCh
	go s.runNetworkMonitor(ownTun, stopCh, doneCh)
}

// stopNetworkMonitor 信号并等待监听协程退出；不持有 opsSem，避免与正在重置的协程死锁。
func (s *Service) stopNetworkMonitor() {
	s.netMonMu.Lock()
	stopCh := s.netMonStop
	doneCh := s.netMonDone
	s.netMonStop = nil
	s.netMonDone = nil
	s.netMonMu.Unlock()
	if stopCh != nil {
		close(stopCh)
		if doneCh != nil {
			<-doneCh
		}
	}
}

func (s *Service) collectNetworkSignatureForMonitor(ownTun string) networkSignature {
	collector := s.networkCollector
	if collector == nil {
		collector = collectNetworkSignature
	}
	return collector(ownTun)
}

func (s *Service) runNetworkMonitor(ownTun string, stopCh, doneCh chan struct{}) {
	defer close(doneCh)
	var engine networkHealEngine
	observe := func(now time.Time) bool {
		sig := s.collectNetworkSignatureForMonitor(ownTun)
		trigger := engine.observe(sig, now)
		if trigger == nil {
			return true
		}
		s.performAutoNetworkReset(stopCh, trigger.Reason)
		select {
		case <-stopCh:
			return false
		default:
			return true
		}
	}
	// 首次观察只建立基线，不触发重置。
	observe(time.Now())

	ticker := time.NewTicker(networkMonitorPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case now := <-ticker.C:
			if !observe(now) {
				return
			}
		}
	}
}

// performAutoNetworkReset 只在核心仍运行且未请求停止时执行一次轻量自愈。
func (s *Service) performAutoNetworkReset(stopCh <-chan struct{}, reason string) {
	select {
	case <-stopCh:
		return
	case s.opsSem <- struct{}{}:
	}
	defer func() { <-s.opsSem }()
	select {
	case <-stopCh:
		return
	default:
	}
	if _, err := s.resetNetworkWithOps(context.Background(), "auto", reason); err != nil && !errors.Is(err, errCoreNotRunning) {
		// resetNetworkWithOps 已写入日志与状态，不再重复记录。
		_ = err
	}
}

// ResetNetwork 手动触发一次轻量网络重置；核心停止时返回 errCoreNotRunning，绝不拉起核心。
func (s *Service) ResetNetwork(ctx context.Context) (StatusSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !s.acquireOps(ctx) {
		return s.Status(), ctx.Err()
	}
	defer s.releaseOps()
	return s.resetNetworkWithOps(ctx, "manual", "manual")
}

func (s *Service) acquireOps(ctx context.Context) bool {
	if s.opsSem == nil {
		return true
	}
	select {
	case s.opsSem <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *Service) releaseOps() {
	if s.opsSem != nil {
		<-s.opsSem
	}
}

// resetNetworkWithOps 要求调用方持有 opsSem；ResetNetwork 与 Stop/Close 因此严格串行。
func (s *Service) resetNetworkWithOps(parent context.Context, kind, reason string) (StatusSnapshot, error) {
	s.mu.Lock()
	running := s.running
	instance := s.instance
	s.mu.Unlock()
	if !running || instance == nil {
		return s.Status(), errCoreNotRunning
	}

	resetErr := s.executeCoreNetworkReset(parent, instance)

	now := time.Now().Format(time.RFC3339)
	errText := ""
	if resetErr != nil {
		errText = truncateLogError(resetErr.Error())
	}
	s.mu.Lock()
	s.lastNetworkResetAt = now
	s.lastNetworkResetKind = kind
	s.lastNetworkResetReason = reason
	s.lastNetworkResetError = errText
	s.mu.Unlock()

	if resetErr != nil {
		s.logs.AppendSystem("warn", fmt.Sprintf("network reset failed (kind=%s reason=%s): %s", kind, reason, errText))
		return s.Status(), resetErr
	}
	s.logs.AppendSystem("info", fmt.Sprintf("network reset completed (kind=%s reason=%s)", kind, reason))
	return s.Status(), nil
}

func (s *Service) executeCoreNetworkReset(parent context.Context, instance *box.Box) error {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, networkResetTimeout)
	defer cancel()

	if fn := s.networkResetFn; fn != nil {
		fn(ctx, instance)
	} else {
		if instance == nil {
			return errCoreNotRunning
		}
		manager := instance.Network()
		if manager == nil {
			return errors.New("core network manager is unavailable")
		}
		manager.ResetNetwork(ctx)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		if errors.Is(ctxErr, context.DeadlineExceeded) {
			return errors.New("network reset timed out")
		}
		return fmt.Errorf("network reset canceled: %w", ctxErr)
	}

	var dnsErr error
	if s.dnsMgr != nil {
		if err := s.dnsMgr.EnsureApplied(); err != nil {
			dnsErr = fmt.Errorf("system DNS reapply failed: %w", err)
		}
	}
	if instance != nil {
		if manager := instance.Network(); manager != nil {
			manager.FlushSystemDNSCache()
		}
	}
	return dnsErr
}

func truncateLogError(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) > 240 {
		return msg[:240] + "..."
	}
	return msg
}
