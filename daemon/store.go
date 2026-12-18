package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	ModeRule   = "rule"
	ModeGlobal = "global"
	ModeDirect = "direct"
	ModeCustom = "custom"

	ManualSubID   = "manual"
	ManualSubName = "手动导入"
)

// SubscriptionUserInfo 保存订阅响应头 Subscription-Userinfo 中的流量与到期信息。
type SubscriptionUserInfo struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	Total    int64 `json:"total"`
	Expire   int64 `json:"expire"`
}

// Subscription 表示一个节点订阅源。
type Subscription struct {
	ID        string                `json:"id"`
	Name      string                `json:"name"`
	URL       string                `json:"url"`
	UpdatedAt string                `json:"updated_at"`
	NodeCount int                   `json:"node_count"`
	LastError string                `json:"last_error"`
	UserInfo  *SubscriptionUserInfo `json:"userinfo,omitempty"`
}

func cloneSubscriptionUserInfo(info *SubscriptionUserInfo) *SubscriptionUserInfo {
	if info == nil {
		return nil
	}
	cp := *info
	return &cp
}

func cloneSubscription(sub Subscription) Subscription {
	sub.UserInfo = cloneSubscriptionUserInfo(sub.UserInfo)
	return sub
}

var (
	errSubscriptionChanged  = errors.New("subscription changed during update")
	errSubscriptionNotFound = errors.New("subscription not found")
)

// Node 表示一个解析后的代理节点及其标准化 sing-box outbound JSON。
type Node struct {
	ID           string          `json:"id"`
	SubID        string          `json:"sub_id"`
	GroupName    string          `json:"group_name"`
	Name         string          `json:"name"`
	Type         string          `json:"type"`
	Server       string          `json:"server"`
	Port         int             `json:"port"`
	RawURI       string          `json:"raw_uri,omitempty"`
	Outbound     json.RawMessage `json:"outbound"`
	LatencyMs    int             `json:"latency_ms"`
	LatencyError string          `json:"latency_error,omitempty"`
}

// ProfileState 保存当前代理模式、选中节点、订阅列表、节点列表及自定义路由规则。
type ProfileState struct {
	Mode           string         `json:"mode"`
	SelectedNodeID string         `json:"selected_node_id"`
	Subscriptions  []Subscription `json:"subscriptions"`
	Nodes          []Node         `json:"nodes"`
	RoutingRules   []RoutingRule  `json:"routing_rules"`
}

// ProfileStore 负责线程安全持久化 profiles.json。
type ProfileStore struct {
	mu    sync.Mutex
	path  string
	state ProfileState
}

// NewProfileStore 加载或初始化 profiles.json。
func NewProfileStore(dataDir string) (*ProfileStore, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "profiles.json")
	store := &ProfileStore{
		path: path,
		state: ProfileState{
			Mode:          ModeDirect,
			Subscriptions: []Subscription{},
			Nodes:         []Node{},
			RoutingRules:  DefaultRoutingRules(),
		},
	}
	if err := store.load(); err != nil {
		return nil, err
	}
	return store, nil
}

func (p *ProfileStore) load() error {
	raw, err := os.ReadFile(p.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return p.saveLocked()
		}
		return err
	}
	if len(raw) == 0 {
		return p.saveLocked()
	}
	var loaded ProfileState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if !isValidMode(loaded.Mode) {
		loaded.Mode = ModeDirect
	}
	if loaded.Subscriptions == nil {
		loaded.Subscriptions = []Subscription{}
	}
	for i := range loaded.Subscriptions {
		if info := loaded.Subscriptions[i].UserInfo; info != nil {
			if info.Upload < 0 {
				info.Upload = 0
			}
			if info.Download < 0 {
				info.Download = 0
			}
			if info.Total < 0 {
				info.Total = 0
			}
			if info.Expire < 0 {
				info.Expire = 0
			}
			loaded.Subscriptions[i].UserInfo = cloneSubscriptionUserInfo(info)
		}
	}
	if loaded.Nodes == nil {
		loaded.Nodes = []Node{}
	}
	if loaded.RoutingRules == nil {
		loaded.RoutingRules = DefaultRoutingRules()
	} else {
		normalized := make([]RoutingRule, 0, len(loaded.RoutingRules))
		for _, r := range loaded.RoutingRules {
			if nr, err := ValidateAndNormalizeRoutingRule(r); err == nil {
				normalized = append(normalized, nr)
			}
		}
		loaded.RoutingRules = normalized
	}
	p.state = loaded
	return nil
}

func (p *ProfileStore) saveLocked() error {
	raw, err := json.MarshalIndent(p.state, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}

func isValidMode(mode string) bool {
	switch mode {
	case ModeRule, ModeGlobal, ModeDirect, ModeCustom:
		return true
	default:
		return false
	}
}

func newID(prefix string) string {
	var buf [6]byte
	_, _ = rand.Read(buf[:])
	return prefix + "_" + hex.EncodeToString(buf[:])
}

// Snapshot 返回状态深拷贝快照。
func (p *ProfileStore) Snapshot() ProfileState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cloneStateLocked()
}

func (p *ProfileStore) cloneStateLocked() ProfileState {
	subs := make([]Subscription, len(p.state.Subscriptions))
	for i := range p.state.Subscriptions {
		subs[i] = cloneSubscription(p.state.Subscriptions[i])
	}
	nodes := make([]Node, len(p.state.Nodes))
	for i, n := range p.state.Nodes {
		if len(n.Outbound) > 0 {
			cp := make([]byte, len(n.Outbound))
			copy(cp, n.Outbound)
			n.Outbound = cp
		}
		nodes[i] = n
	}
	rules := make([]RoutingRule, len(p.state.RoutingRules))
	copy(rules, p.state.RoutingRules)
	return ProfileState{
		Mode:           p.state.Mode,
		SelectedNodeID: p.state.SelectedNodeID,
		Subscriptions:  subs,
		Nodes:          nodes,
		RoutingRules:   rules,
	}
}

// SelectedNode 返回当前选中的节点及当前模式。
func (p *ProfileStore) SelectedNode() (mode string, node *Node) {
	p.mu.Lock()
	defer p.mu.Unlock()
	mode = p.state.Mode
	for _, n := range p.state.Nodes {
		if n.ID == p.state.SelectedNodeID {
			cp := n
			return mode, &cp
		}
	}
	return mode, nil
}

// AddManualNodes 将单节点/手动导入节点追加到手动分组，若当前尚无选中节点则自动选中第一个。
func (p *ProfileStore) AddManualNodes(nodes []Node) ([]Node, ProfileState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	added := make([]Node, 0, len(nodes))
	for _, n := range nodes {
		n.ID = newID("node")
		n.SubID = ManualSubID
		n.GroupName = ManualSubName
		p.state.Nodes = append(p.state.Nodes, n)
		added = append(added, n)
	}
	if p.state.SelectedNodeID == "" && len(added) > 0 {
		p.state.SelectedNodeID = added[0].ID
		if p.state.Mode == ModeDirect {
			p.state.Mode = ModeRule
		}
	}
	if err := p.saveLocked(); err != nil {
		return nil, ProfileState{}, err
	}
	return added, p.cloneStateLocked(), nil
}

// GetNode 返回指定节点的深拷贝。
func (p *ProfileStore) GetNode(nodeID string) (Node, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, n := range p.state.Nodes {
		if n.ID == nodeID {
			if len(n.Outbound) > 0 {
				cp := make([]byte, len(n.Outbound))
				copy(cp, n.Outbound)
				n.Outbound = cp
			}
			return n, nil
		}
	}
	return Node{}, errors.New("node not found")
}

// UpsertManualNode 新增或更新手动节点。新增不会自动选中；更新仅允许手动节点，
// 并保留 ID/SubID/分组，清空旧延迟。调用方负责决定是否重建/重启配置。
func (p *ProfileStore) UpsertManualNode(node Node) (Node, ProfileState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if strings.TrimSpace(node.ID) == "" {
		node.ID = newID("node")
		node.SubID = ManualSubID
		node.GroupName = ManualSubName
		node.LatencyMs = 0
		node.LatencyError = ""
		p.state.Nodes = append(p.state.Nodes, node)
		if err := p.saveLocked(); err != nil {
			return Node{}, ProfileState{}, err
		}
		return node, p.cloneStateLocked(), nil
	}

	for i := range p.state.Nodes {
		if p.state.Nodes[i].ID != node.ID {
			continue
		}
		if p.state.Nodes[i].SubID != ManualSubID {
			return Node{}, ProfileState{}, errors.New("仅手动导入的节点支持编辑")
		}
		node.SubID = ManualSubID
		node.GroupName = p.state.Nodes[i].GroupName
		if node.GroupName == "" {
			node.GroupName = ManualSubName
		}
		node.LatencyMs = 0
		node.LatencyError = ""
		p.state.Nodes[i] = node
		if err := p.saveLocked(); err != nil {
			return Node{}, ProfileState{}, err
		}
		return node, p.cloneStateLocked(), nil
	}
	return Node{}, ProfileState{}, errors.New("node not found")
}

// DeleteNodeClearingSelection 删除节点；若删除的是选中节点则清空选中，不自动切换。
func (p *ProfileStore) DeleteNodeClearingSelection(nodeID string) (ProfileState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	filtered := make([]Node, 0, len(p.state.Nodes))
	found := false
	for _, n := range p.state.Nodes {
		if n.ID == nodeID {
			found = true
			continue
		}
		filtered = append(filtered, n)
	}
	if !found {
		return ProfileState{}, errors.New("node not found")
	}
	p.state.Nodes = filtered
	if p.state.SelectedNodeID == nodeID {
		p.state.SelectedNodeID = ""
	}
	if err := p.saveLocked(); err != nil {
		return ProfileState{}, err
	}
	return p.cloneStateLocked(), nil
}

// DeleteNode 删除指定节点；若删除的是当前选中节点则自动回退选中首个节点或清空。
func (p *ProfileStore) DeleteNode(nodeID string) (ProfileState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	filtered := make([]Node, 0, len(p.state.Nodes))
	found := false
	for _, n := range p.state.Nodes {
		if n.ID == nodeID {
			found = true
			continue
		}
		filtered = append(filtered, n)
	}
	if !found {
		return ProfileState{}, errors.New("node not found")
	}
	p.state.Nodes = filtered
	if p.state.SelectedNodeID == nodeID {
		if len(p.state.Nodes) > 0 {
			p.state.SelectedNodeID = p.state.Nodes[0].ID
		} else {
			p.state.SelectedNodeID = ""
		}
	}
	if err := p.saveLocked(); err != nil {
		return ProfileState{}, err
	}
	return p.cloneStateLocked(), nil
}

// UpsertSubscription 新增或编辑订阅源。
func (p *ProfileStore) UpsertSubscription(id, name, url string) (Subscription, ProfileState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if id == "" {
		sub := Subscription{
			ID:   newID("sub"),
			Name: name,
			URL:  url,
		}
		p.state.Subscriptions = append(p.state.Subscriptions, sub)
		if err := p.saveLocked(); err != nil {
			return Subscription{}, ProfileState{}, err
		}
		return sub, p.cloneStateLocked(), nil
	}

	for i := range p.state.Subscriptions {
		if p.state.Subscriptions[i].ID == id {
			urlChanged := p.state.Subscriptions[i].URL != url
			p.state.Subscriptions[i].Name = name
			p.state.Subscriptions[i].URL = url
			if urlChanged {
				// 订阅地址变化后旧流量/到期信息不再可信，立即清空等待下次拉取。
				p.state.Subscriptions[i].UserInfo = nil
			}
			for j := range p.state.Nodes {
				if p.state.Nodes[j].SubID == id {
					p.state.Nodes[j].GroupName = name
				}
			}
			sub := cloneSubscription(p.state.Subscriptions[i])
			if err := p.saveLocked(); err != nil {
				return Subscription{}, ProfileState{}, err
			}
			return sub, p.cloneStateLocked(), nil
		}
	}
	return Subscription{}, ProfileState{}, errors.New("subscription not found")
}

// GetSubscription 获取订阅信息。
func (p *ProfileStore) GetSubscription(id string) (Subscription, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.state.Subscriptions {
		if s.ID == id {
			return cloneSubscription(s), nil
		}
	}
	return Subscription{}, errSubscriptionNotFound
}

// SubscriptionApplyResult 描述一次订阅节点替换后的选中节点变化与提示。
type SubscriptionApplyResult struct {
	Subscription     Subscription
	State            ProfileState
	SelectionChanged bool
	SelectionTouched bool
	Warning          string
}

func (p *ProfileStore) subscriptionIndexLocked(subID string) int {
	for i := range p.state.Subscriptions {
		if p.state.Subscriptions[i].ID == subID {
			return i
		}
	}
	return -1
}

// matchRenewedNode 优先按名称延续选中节点；同名节点多个时再用协议/服务器/端口区分。
func matchRenewedNode(old *Node, newNodes []Node) string {
	if old == nil {
		return ""
	}
	matches := make([]Node, 0, 1)
	for _, n := range newNodes {
		if n.Name == old.Name {
			matches = append(matches, n)
		}
	}
	if len(matches) == 0 {
		return ""
	}
	if len(matches) == 1 {
		return matches[0].ID
	}
	for _, n := range matches {
		if strings.EqualFold(strings.TrimSpace(n.Type), strings.TrimSpace(old.Type)) &&
			strings.EqualFold(strings.TrimSpace(n.Server), strings.TrimSpace(old.Server)) &&
			n.Port == old.Port {
			return n.ID
		}
	}
	return ""
}

func (p *ProfileStore) applySubscriptionNodesLocked(subID, expectedURL string, newNodes []Node, userinfo *SubscriptionUserInfo, applyUserInfo bool) (SubscriptionApplyResult, error) {
	subIdx := p.subscriptionIndexLocked(subID)
	if subIdx < 0 {
		return SubscriptionApplyResult{}, errSubscriptionNotFound
	}
	if expectedURL != "" && p.state.Subscriptions[subIdx].URL != expectedURL {
		return SubscriptionApplyResult{}, errSubscriptionChanged
	}
	subName := p.state.Subscriptions[subIdx].Name

	var selectedOld *Node
	kept := make([]Node, 0, len(p.state.Nodes)+len(newNodes))
	for _, n := range p.state.Nodes {
		if n.SubID == subID {
			if n.ID == p.state.SelectedNodeID {
				cp := n
				selectedOld = &cp
			}
			continue
		}
		kept = append(kept, n)
	}

	for i := range newNodes {
		newNodes[i].ID = newID("node")
		newNodes[i].SubID = subID
		newNodes[i].GroupName = subName
		kept = append(kept, newNodes[i])
	}
	p.state.Nodes = kept

	selectionChanged := false
	selectionTouched := selectedOld != nil
	warning := ""
	if selectedOld != nil {
		if matchedID := matchRenewedNode(selectedOld, newNodes); matchedID != "" {
			// 逻辑上仍是同一个节点，仅更新为本次生成的新节点 ID，代理模式保持不变。
			p.state.SelectedNodeID = matchedID
		} else if len(newNodes) > 0 {
			p.state.SelectedNodeID = newNodes[0].ID
			selectionChanged = true
			warning = fmt.Sprintf("原选中节点「%s」已不在更新后的订阅中，已切换到「%s」", selectedOld.Name, newNodes[0].Name)
		} else if len(p.state.Nodes) > 0 {
			p.state.SelectedNodeID = p.state.Nodes[0].ID
			selectionChanged = true
			warning = fmt.Sprintf("原选中节点「%s」已不在更新后的订阅中，已回退到「%s」", selectedOld.Name, p.state.Nodes[0].Name)
		} else {
			p.state.SelectedNodeID = ""
			selectionChanged = true
			warning = fmt.Sprintf("原选中节点「%s」已不在更新后的订阅中，当前无可用节点，已清空选择", selectedOld.Name)
		}
	}
	// 原无选中节点、或选中的是手动节点/其他订阅节点时保持原状，绝不自动选中或修改 direct/rule 模式。

	sub := &p.state.Subscriptions[subIdx]
	sub.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	sub.NodeCount = len(newNodes)
	sub.LastError = ""
	if applyUserInfo {
		sub.UserInfo = cloneSubscriptionUserInfo(userinfo)
	}

	if err := p.saveLocked(); err != nil {
		return SubscriptionApplyResult{}, err
	}
	return SubscriptionApplyResult{
		Subscription:     cloneSubscription(*sub),
		State:            p.cloneStateLocked(),
		SelectionChanged: selectionChanged,
		SelectionTouched: selectionTouched,
		Warning:          warning,
	}, nil
}

// ReplaceSubscriptionNodes 用新拉取的节点替换指定订阅下的所有旧节点（兼容旧调用，保留既有 userinfo）。
func (p *ProfileStore) ReplaceSubscriptionNodes(subID string, newNodes []Node) (Subscription, ProfileState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	result, err := p.applySubscriptionNodesLocked(subID, "", newNodes, nil, false)
	if err != nil {
		return Subscription{}, ProfileState{}, err
	}
	return result.Subscription, result.State, nil
}

// ApplySubscriptionUpdate 以原子方式替换订阅节点并写入本次拉取的 userinfo；若订阅地址已变更则拒绝落库。
func (p *ProfileStore) ApplySubscriptionUpdate(subID, expectedURL string, newNodes []Node, userinfo *SubscriptionUserInfo) (SubscriptionApplyResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.applySubscriptionNodesLocked(subID, expectedURL, newNodes, userinfo, true)
}

// UpdateSubscriptionUserInfo 仅在订阅仍存在且地址未变化时更新或清空 userinfo（成功拉取但正文解析失败时也调用）。
func (p *ProfileStore) UpdateSubscriptionUserInfo(subID, expectedURL string, userinfo *SubscriptionUserInfo) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	subIdx := p.subscriptionIndexLocked(subID)
	if subIdx < 0 {
		return errSubscriptionNotFound
	}
	if expectedURL != "" && p.state.Subscriptions[subIdx].URL != expectedURL {
		return errSubscriptionChanged
	}
	p.state.Subscriptions[subIdx].UserInfo = cloneSubscriptionUserInfo(userinfo)
	return p.saveLocked()
}

// MarkSubscriptionErrorIfCurrent 仅在订阅仍存在且地址未变化时记录失败信息。
func (p *ProfileStore) MarkSubscriptionErrorIfCurrent(subID, expectedURL, errMsg string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	subIdx := p.subscriptionIndexLocked(subID)
	if subIdx < 0 {
		return errSubscriptionNotFound
	}
	if expectedURL != "" && p.state.Subscriptions[subIdx].URL != expectedURL {
		return errSubscriptionChanged
	}
	p.state.Subscriptions[subIdx].LastError = errMsg
	return p.saveLocked()
}

// MarkSubscriptionError 记录订阅更新失败信息（兼容旧调用）。
func (p *ProfileStore) MarkSubscriptionError(subID, errMsg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if subIdx := p.subscriptionIndexLocked(subID); subIdx >= 0 {
		p.state.Subscriptions[subIdx].LastError = errMsg
		_ = p.saveLocked()
	}
}

// DeleteSubscription 删除订阅及其下属所有节点。
func (p *ProfileStore) DeleteSubscription(subID string) (ProfileState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	subs := make([]Subscription, 0, len(p.state.Subscriptions))
	found := false
	for _, s := range p.state.Subscriptions {
		if s.ID == subID {
			found = true
			continue
		}
		subs = append(subs, s)
	}
	if !found {
		return ProfileState{}, errors.New("subscription not found")
	}
	p.state.Subscriptions = subs

	nodes := make([]Node, 0, len(p.state.Nodes))
	selectedDeleted := false
	for _, n := range p.state.Nodes {
		if n.SubID == subID {
			if n.ID == p.state.SelectedNodeID {
				selectedDeleted = true
			}
			continue
		}
		nodes = append(nodes, n)
	}
	p.state.Nodes = nodes
	if selectedDeleted {
		if len(p.state.Nodes) > 0 {
			p.state.SelectedNodeID = p.state.Nodes[0].ID
		} else {
			p.state.SelectedNodeID = ""
		}
	}
	if err := p.saveLocked(); err != nil {
		return ProfileState{}, err
	}
	return p.cloneStateLocked(), nil
}

// SetSelection 更新代理路由模式或选中节点。
func (p *ProfileStore) SetSelection(mode, nodeID string) (ProfileState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if mode != "" {
		if !isValidMode(mode) {
			return ProfileState{}, errors.New("invalid proxy mode: " + mode)
		}
		p.state.Mode = mode
	}
	if nodeID != "" {
		exists := false
		for _, n := range p.state.Nodes {
			if n.ID == nodeID {
				exists = true
				break
			}
		}
		if !exists {
			return ProfileState{}, errors.New("node not found")
		}
		p.state.SelectedNodeID = nodeID
	}
	if err := p.saveLocked(); err != nil {
		return ProfileState{}, err
	}
	return p.cloneStateLocked(), nil
}

// UpdateLatencies 批量更新节点延迟测速结果。
func (p *ProfileStore) UpdateLatencies(results map[string]LatencyResult) ProfileState {
	p.mu.Lock()
	defer p.mu.Unlock()

	for i := range p.state.Nodes {
		if res, ok := results[p.state.Nodes[i].ID]; ok {
			p.state.Nodes[i].LatencyMs = res.LatencyMs
			p.state.Nodes[i].LatencyError = res.Error
		}
	}
	_ = p.saveLocked()
	return p.cloneStateLocked()
}

// GetRoutingRules 返回当前持久化路由规则列表的拷贝。
func (p *ProfileStore) GetRoutingRules() []RoutingRule {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]RoutingRule, len(p.state.RoutingRules))
	copy(out, p.state.RoutingRules)
	return out
}

// SetRoutingRules 校验、标准化并持久化自定义路由规则列表。
func (p *ProfileStore) SetRoutingRules(rules []RoutingRule) (ProfileState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	normalized := make([]RoutingRule, 0, len(rules))
	for _, r := range rules {
		nr, err := ValidateAndNormalizeRoutingRule(r)
		if err != nil {
			return ProfileState{}, err
		}
		normalized = append(normalized, nr)
	}
	p.state.RoutingRules = normalized
	if err := p.saveLocked(); err != nil {
		return ProfileState{}, err
	}
	return p.cloneStateLocked(), nil
}

// ResetRoutingRules 将路由规则恢复为默认 Loyalsoldier 预设（含广告拦截）。
func (p *ProfileStore) ResetRoutingRules() (ProfileState, error) {
	return p.SetRoutingRules(DefaultRoutingRules())
}
