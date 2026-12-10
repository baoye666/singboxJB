package main

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/bufio"
	N "github.com/sagernet/sing/common/network"
)

const (
	// trafficDirectTag 是直连出站的固定 tag，其余出站一律归入代理通道。
	trafficDirectTag = "direct"
	// trafficSampleInterval 是速率采样周期，与前端轮询周期保持一致。
	trafficSampleInterval = time.Second
	// trafficPersistInterval 是节点累计流量的保险落盘周期。
	trafficPersistInterval = 60 * time.Second
	trafficFileVersion     = 1
)

// TrafficChannel 表示一条流量通道（代理或直连）的实时速率与本次运行累计值，单位均为字节。
type TrafficChannel struct {
	UpSpeed   int64 `json:"up_speed"`
	DownSpeed int64 `json:"down_speed"`
	UpTotal   int64 `json:"up_total"`
	DownTotal int64 `json:"down_total"`
}

// NodeTraffic 表示单个节点累计代理过的流量（字节，跨重启持久化）。
type NodeTraffic struct {
	UpTotal   int64 `json:"up_total"`
	DownTotal int64 `json:"down_total"`
}

// TrafficSnapshot 是 /api/traffic 的返回结构。
type TrafficSnapshot struct {
	Running        bool                   `json:"running"`
	ActiveNodeID   string                 `json:"active_node_id"`
	ActiveNodeName string                 `json:"active_node_name"`
	Proxy          TrafficChannel         `json:"proxy"`
	Direct         TrafficChannel         `json:"direct"`
	Nodes          map[string]NodeTraffic `json:"nodes"`
}

// trafficFile 是 traffic.json 的磁盘结构。
type trafficFile struct {
	Version int                    `json:"version"`
	Nodes   map[string]NodeTraffic `json:"nodes"`
}

// TrafficStats 实现 adapter.ConnectionTracker，按最终出站 tag 把流量分入代理/直连两个通道，
// 并统计当前节点在本次运行期间累计的代理流量。所有计数器都是原子量，直接挂在连接读写热路径上。
type TrafficStats struct {
	mu       sync.Mutex
	dataDir  string
	filePath string

	running        bool
	activeNodeID   string
	activeNodeName string

	proxyUp    atomic.Int64
	proxyDown  atomic.Int64
	directUp   atomic.Int64
	directDown atomic.Int64

	proxyUpSpeed    int64
	proxyDownSpeed  int64
	directUpSpeed   int64
	directDownSpeed int64

	sampleProxyUp    int64
	sampleProxyDown  int64
	sampleDirectUp   int64
	sampleDirectDown int64

	nodes  map[string]*NodeTraffic
	stopCh chan struct{}
	wg     sync.WaitGroup
}

var _ adapter.ConnectionTracker = (*TrafficStats)(nil)

// NewTrafficStats 创建流量统计器并尽力加载历史节点流量；文件损坏时按空数据继续。
func NewTrafficStats(dataDir string) *TrafficStats {
	t := &TrafficStats{
		dataDir:  dataDir,
		filePath: filepath.Join(dataDir, "traffic.json"),
		nodes:    make(map[string]*NodeTraffic),
	}
	t.load()
	return t
}

// Attach 在内核实例创建后（尚未启动转发）挂载统计器，并开始 1s 速率采样。
func (t *TrafficStats) Attach(router adapter.Router, nodeID, nodeName string) {
	t.mu.Lock()
	if t.running {
		t.mu.Unlock()
		return
	}
	t.running = true
	t.activeNodeID = nodeID
	t.activeNodeName = nodeName
	t.resetSessionLocked()
	stopCh := make(chan struct{})
	t.stopCh = stopCh
	t.mu.Unlock()

	if router != nil {
		router.AppendTracker(t)
	}

	t.wg.Add(1)
	go t.sampleLoop(stopCh)
}

// Detach 停止采样，并把本次运行的代理流量并入当前节点的累计值后落盘。
func (t *TrafficStats) Detach() {
	t.mu.Lock()
	if !t.running {
		t.mu.Unlock()
		return
	}
	stopCh := t.stopCh
	t.stopCh = nil
	t.foldActiveNodeLocked()
	t.running = false
	t.activeNodeID = ""
	t.activeNodeName = ""
	t.proxyUpSpeed = 0
	t.proxyDownSpeed = 0
	t.directUpSpeed = 0
	t.directDownSpeed = 0
	t.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	t.wg.Wait()
	t.persist()
}

// DropNode 在节点被删除时清理其历史流量记录。
func (t *TrafficStats) DropNode(nodeID string) {
	if nodeID == "" {
		return
	}
	t.mu.Lock()
	_, existed := t.nodes[nodeID]
	delete(t.nodes, nodeID)
	t.mu.Unlock()
	if existed {
		t.persist()
	}
}

// Snapshot 返回当前流量快照；当前节点累计值 = 历史累计 + 本次运行已产生的代理流量。
func (t *TrafficStats) Snapshot() TrafficSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()

	snapshot := TrafficSnapshot{
		Running:        t.running,
		ActiveNodeID:   t.activeNodeID,
		ActiveNodeName: t.activeNodeName,
		Proxy: TrafficChannel{
			UpSpeed:   t.proxyUpSpeed,
			DownSpeed: t.proxyDownSpeed,
			UpTotal:   t.proxyUp.Load(),
			DownTotal: t.proxyDown.Load(),
		},
		Direct: TrafficChannel{
			UpSpeed:   t.directUpSpeed,
			DownSpeed: t.directDownSpeed,
			UpTotal:   t.directUp.Load(),
			DownTotal: t.directDown.Load(),
		},
		Nodes: make(map[string]NodeTraffic, len(t.nodes)),
	}
	sessionUp := t.proxyUp.Load()
	sessionDown := t.proxyDown.Load()
	for nodeID, node := range t.nodes {
		total := NodeTraffic{UpTotal: node.UpTotal, DownTotal: node.DownTotal}
		if t.running && nodeID == t.activeNodeID {
			total.UpTotal += sessionUp
			total.DownTotal += sessionDown
		}
		if total.UpTotal > 0 || total.DownTotal > 0 {
			snapshot.Nodes[nodeID] = total
		}
	}
	// 当前节点首次被使用时还不存在于持久化集合中，需要单独补上本次运行的累计值。
	if t.running && t.activeNodeID != "" {
		if _, ok := snapshot.Nodes[t.activeNodeID]; !ok && (sessionUp > 0 || sessionDown > 0) {
			snapshot.Nodes[t.activeNodeID] = NodeTraffic{UpTotal: sessionUp, DownTotal: sessionDown}
		}
	}
	return snapshot
}

// ===== adapter.ConnectionTracker 实现 =====

// RoutedConnection 为 TCP 连接套上字节计数器；方向以设备视角为准（Read=上行，Write=下行）。
func (t *TrafficStats) RoutedConnection(ctx context.Context, conn net.Conn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) net.Conn {
	if conn == nil {
		return conn
	}
	up, down := t.countersFor(matchOutbound)
	return bufio.NewInt64CounterConn(conn, []*atomic.Int64{up}, []*atomic.Int64{down})
}

// RoutedPacketConnection 为 UDP 连接套上字节计数器。
func (t *TrafficStats) RoutedPacketConnection(ctx context.Context, conn N.PacketConn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) N.PacketConn {
	if conn == nil {
		return conn
	}
	up, down := t.countersFor(matchOutbound)
	return bufio.NewInt64CounterPacketConn(conn, []*atomic.Int64{up}, nil, []*atomic.Int64{down}, nil)
}

// RoutedFlow 为 tun 零拷贝转发路径提供流量计数器。
func (t *TrafficStats) RoutedFlow(ctx context.Context, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) tun.FlowTracker {
	up, down := t.countersFor(matchOutbound)
	return &trafficFlowTracker{up: up, down: down}
}

// countersFor 按最终出站 tag 选择计数器归属；未知出站保守归入代理通道。
func (t *TrafficStats) countersFor(outbound adapter.Outbound) (*atomic.Int64, *atomic.Int64) {
	if outbound != nil && outbound.Tag() == trafficDirectTag {
		return &t.directUp, &t.directDown
	}
	return &t.proxyUp, &t.proxyDown
}

// trafficFlowTracker 只做计数，不需要持有 flow handle。
type trafficFlowTracker struct {
	up   *atomic.Int64
	down *atomic.Int64
}

var _ tun.FlowTracker = (*trafficFlowTracker)(nil)

func (f *trafficFlowTracker) AttachFlow(handle tun.FlowHandle) {}

// CountForward 表示 tun 转发方向上行的字节数。
func (f *trafficFlowTracker) CountForward(n int) {
	if n > 0 {
		f.up.Add(int64(n))
	}
}

// CountReverse 表示 tun 转发方向下行的字节数。
func (f *trafficFlowTracker) CountReverse(n int) {
	if n > 0 {
		f.down.Add(int64(n))
	}
}

func (f *trafficFlowTracker) FlowEstablished() {}

func (f *trafficFlowTracker) CloseFlow(reason tun.FlowCloseReason) {}

// ===== 内部状态 =====

// resetSessionLocked 清零本次运行的累计值与采样基线，节点历史累计不受影响。
func (t *TrafficStats) resetSessionLocked() {
	t.proxyUp.Store(0)
	t.proxyDown.Store(0)
	t.directUp.Store(0)
	t.directDown.Store(0)
	t.proxyUpSpeed = 0
	t.proxyDownSpeed = 0
	t.directUpSpeed = 0
	t.directDownSpeed = 0
	t.sampleProxyUp = 0
	t.sampleProxyDown = 0
	t.sampleDirectUp = 0
	t.sampleDirectDown = 0
}

// foldActiveNodeLocked 把本次运行的代理流量并入当前节点累计值；无归属节点（custom/未选节点）时丢弃。
func (t *TrafficStats) foldActiveNodeLocked() {
	if t.activeNodeID == "" {
		return
	}
	up := t.proxyUp.Load()
	down := t.proxyDown.Load()
	if up > 0 || down > 0 {
		node := t.nodes[t.activeNodeID]
		if node == nil {
			node = &NodeTraffic{}
			t.nodes[t.activeNodeID] = node
		}
		node.UpTotal += up
		node.DownTotal += down
	}
	t.proxyUp.Store(0)
	t.proxyDown.Store(0)
}

func (t *TrafficStats) sampleLoop(stopCh <-chan struct{}) {
	defer t.wg.Done()
	sampleTicker := time.NewTicker(trafficSampleInterval)
	defer sampleTicker.Stop()
	persistTicker := time.NewTicker(trafficPersistInterval)
	defer persistTicker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-sampleTicker.C:
			t.sampleOnce()
		case <-persistTicker.C:
			t.persist()
		}
	}
}

// sampleOnce 用相邻两次采样的差值换算每秒速率；计数回绕（重启）时按 0 处理。
func (t *TrafficStats) sampleOnce() {
	t.mu.Lock()
	defer t.mu.Unlock()

	proxyUp := t.proxyUp.Load()
	proxyDown := t.proxyDown.Load()
	directUp := t.directUp.Load()
	directDown := t.directDown.Load()

	t.proxyUpSpeed = nonNegativeDelta(proxyUp, t.sampleProxyUp)
	t.proxyDownSpeed = nonNegativeDelta(proxyDown, t.sampleProxyDown)
	t.directUpSpeed = nonNegativeDelta(directUp, t.sampleDirectUp)
	t.directDownSpeed = nonNegativeDelta(directDown, t.sampleDirectDown)

	t.sampleProxyUp = proxyUp
	t.sampleProxyDown = proxyDown
	t.sampleDirectUp = directUp
	t.sampleDirectDown = directDown
}

func nonNegativeDelta(current, previous int64) int64 {
	delta := current - previous
	if delta < 0 {
		return 0
	}
	return delta
}

// ===== 持久化 =====

func (t *TrafficStats) load() {
	raw, err := os.ReadFile(t.filePath)
	if err != nil {
		return
	}
	var stored trafficFile
	if err := json.Unmarshal(raw, &stored); err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for nodeID, node := range stored.Nodes {
		if nodeID == "" {
			continue
		}
		copied := node
		t.nodes[nodeID] = &copied
	}
}

// persist 原子写入 traffic.json（临时文件 + rename），避免进程被杀时留下半截 JSON。
func (t *TrafficStats) persist() {
	t.mu.Lock()
	nodes := make(map[string]NodeTraffic, len(t.nodes))
	for nodeID, node := range t.nodes {
		total := *node
		if t.running && nodeID == t.activeNodeID {
			total.UpTotal += t.proxyUp.Load()
			total.DownTotal += t.proxyDown.Load()
		}
		if total.UpTotal > 0 || total.DownTotal > 0 {
			nodes[nodeID] = total
		}
	}
	t.mu.Unlock()

	raw, err := json.Marshal(trafficFile{Version: trafficFileVersion, Nodes: nodes})
	if err != nil {
		return
	}
	tempPath := t.filePath + ".tmp"
	if err := os.WriteFile(tempPath, raw, 0o644); err != nil {
		return
	}
	_ = os.Rename(tempPath, t.filePath)
}
