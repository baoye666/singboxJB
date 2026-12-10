package main

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
)

// fakeOutbound 只实现 Tag()，用于验证出站分类逻辑。
type fakeOutbound struct {
	adapter.Outbound
	tag string
}

func (f fakeOutbound) Tag() string { return f.tag }

func TestTrafficBucketForOutbound(t *testing.T) {
	stats := NewTrafficStats(t.TempDir())

	proxyUp, _ := stats.countersFor(fakeOutbound{tag: "proxy"})
	if proxyUp != &stats.proxyUp {
		t.Fatalf("proxy outbound should use proxy counter")
	}

	directUp, _ := stats.countersFor(fakeOutbound{tag: trafficDirectTag})
	if directUp != &stats.directUp {
		t.Fatalf("direct outbound should use direct counter")
	}

	// 未识别的出站（custom 配置）保守归入代理通道。
	unknownUp, _ := stats.countersFor(fakeOutbound{tag: "some-outbound"})
	if unknownUp != &stats.proxyUp {
		t.Fatalf("unknown outbound should fall back to proxy counter")
	}
}

func TestTrafficConnCountersDirection(t *testing.T) {
	stats := NewTrafficStats(t.TempDir())
	clientConn, remoteConn := net.Pipe()
	defer remoteConn.Close()

	wrapped := stats.RoutedConnection(context.Background(), clientConn, adapter.InboundContext{}, nil, fakeOutbound{tag: "proxy"})

	done := make(chan error, 1)
	go func() {
		buffer := make([]byte, 16)
		if _, err := remoteConn.Read(buffer); err != nil {
			done <- err
			return
		}
		_, err := remoteConn.Write([]byte("pong"))
		done <- err
	}()

	// 设备侧 Write = 下行（写回客户端）。
	if _, err := wrapped.Write([]byte("ping-ping")); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	buffer := make([]byte, 16)
	n, err := wrapped.Read(buffer)
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("remote side failed: %v", err)
	}
	wrapped.Close()

	if got := stats.proxyDown.Load(); got != int64(len("ping-ping")) {
		t.Fatalf("download counter = %d, want %d", got, len("ping-ping"))
	}
	if got := stats.proxyUp.Load(); got != int64(n) {
		t.Fatalf("upload counter = %d, want %d", got, n)
	}
	if stats.directUp.Load() != 0 || stats.directDown.Load() != 0 {
		t.Fatalf("direct counters should stay zero")
	}
}

func TestTrafficSpeedSampling(t *testing.T) {
	stats := NewTrafficStats(t.TempDir())
	stats.proxyUp.Add(1500)
	stats.directDown.Add(300)

	stats.sampleOnce()
	snapshot := stats.Snapshot()
	if snapshot.Proxy.UpSpeed != 1500 {
		t.Fatalf("proxy up speed = %d, want 1500", snapshot.Proxy.UpSpeed)
	}
	if snapshot.Direct.DownSpeed != 300 {
		t.Fatalf("direct down speed = %d, want 300", snapshot.Direct.DownSpeed)
	}

	// 无新增流量时速率应回落到 0。
	stats.sampleOnce()
	if speed := stats.Snapshot().Proxy.UpSpeed; speed != 0 {
		t.Fatalf("proxy up speed should drop to 0, got %d", speed)
	}
}

func TestTrafficAttachFoldAndPersist(t *testing.T) {
	dataDir := t.TempDir()
	stats := NewTrafficStats(dataDir)
	stats.Attach(nil, "node_1", "香港 01")

	// 模拟本次运行代理产生的流量。
	stats.proxyUp.Add(1024)
	stats.proxyDown.Add(4096)

	running := stats.Snapshot()
	if !running.Running || running.ActiveNodeID != "node_1" || running.ActiveNodeName != "香港 01" {
		t.Fatalf("unexpected running snapshot: %+v", running)
	}
	if got := running.Nodes["node_1"]; got.UpTotal != 1024 || got.DownTotal != 4096 {
		t.Fatalf("active node totals = %+v, want up=1024 down=4096", got)
	}

	stats.Detach()

	stopped := stats.Snapshot()
	if stopped.Running {
		t.Fatalf("snapshot should be stopped after Detach")
	}
	if stopped.Proxy.UpTotal != 0 || stopped.Proxy.DownTotal != 0 {
		t.Fatalf("session counters should reset after Detach, got %+v", stopped.Proxy)
	}
	if got := stopped.Nodes["node_1"]; got.UpTotal != 1024 || got.DownTotal != 4096 {
		t.Fatalf("persisted node totals = %+v, want up=1024 down=4096", got)
	}

	// 新建实例应能从 traffic.json 恢复节点累计值。
	reloaded := NewTrafficStats(dataDir)
	restored := reloaded.Snapshot()
	if got := restored.Nodes["node_1"]; got.UpTotal != 1024 || got.DownTotal != 4096 {
		t.Fatalf("restored node totals = %+v, want up=1024 down=4096", got)
	}

	// 再次挂载时从零开始累计，且不重复叠加历史值。
	reloaded.Attach(nil, "node_1", "香港 01")
	reloaded.proxyUp.Add(10)
	if got := reloaded.Snapshot().Nodes["node_1"].UpTotal; got != 1034 {
		t.Fatalf("running total after reattach = %d, want 1034", got)
	}
	reloaded.Detach()

	reloaded.DropNode("node_1")
	if _, ok := reloaded.Snapshot().Nodes["node_1"]; ok {
		t.Fatalf("DropNode should remove node stats")
	}
	// DropNode 后落盘，重新加载不应再出现该节点。
	if _, ok := NewTrafficStats(dataDir).Snapshot().Nodes["node_1"]; ok {
		t.Fatalf("dropped node should not be restored from disk")
	}
}

func TestTrafficDetachWithoutAttachIsNoop(t *testing.T) {
	stats := NewTrafficStats(t.TempDir())
	stats.Detach() // 不应 panic 或阻塞
	stats.Detach()
}

func TestTrafficSamplerStopsOnDetach(t *testing.T) {
	stats := NewTrafficStats(t.TempDir())
	stats.Attach(nil, "", "")
	stats.proxyUp.Add(1)

	done := make(chan struct{})
	go func() {
		stats.Detach()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Detach blocked on sampler shutdown")
	}
}
