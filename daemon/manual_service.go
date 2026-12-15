package main

import (
	"fmt"
	"os"
)

// ManualSaveResult 是手动节点保存后的统一返回体。
type ManualSaveResult struct {
	Node      ManualNodeDetail `json:"node"`
	State     ProfileState     `json:"state"`
	Status    StatusSnapshot   `json:"status"`
	Saved     bool             `json:"saved"`
	Restarted bool             `json:"restarted"`
	Warning   string           `json:"warning,omitempty"`
}

// ManualDeleteResult 是手动节点删除后的返回体。
type ManualDeleteResult struct {
	State   ProfileState   `json:"state"`
	Status  StatusSnapshot `json:"status"`
	Stopped bool           `json:"stopped_core"`
}

// ManualNodeDetailByID 返回手动节点的元信息与可回填表单字段。
func (s *Service) ManualNodeDetailByID(nodeID string) (ManualNodeDetail, error) {
	node, err := s.profiles.GetNode(nodeID)
	if err != nil {
		return ManualNodeDetail{}, err
	}
	return ManualFieldsForNode(node)
}

// SaveManualNode 校验并保存手动节点。新增不自动选中；编辑选中节点时按模式重建配置，
// 运行中仅重启一次。所有校验在落盘前完成，失败不会覆盖原配置。
func (s *Service) SaveManualNode(in ManualNodeInput) (*ManualSaveResult, error) {
	node, err := manualNodeFromInput(in)
	if err != nil {
		return nil, err
	}
	valid, err := s.ValidateNodes([]Node{node})
	if err != nil {
		return nil, err
	}
	if len(valid) != 1 {
		return nil, manualFieldErr("type", "节点配置校验失败")
	}
	node = valid[0]
	if node.ID != "" {
		if existing, getErr := s.profiles.GetNode(node.ID); getErr == nil {
			if existing.SubID != ManualSubID {
				return nil, manualFieldErr("id", "仅手动导入的节点支持编辑")
			}
			existingDetail, existingErr := ManualFieldsForNode(existing)
			if existingErr != nil {
				return nil, existingErr
			}
			if !existingDetail.Editable {
				return nil, manualFieldErr("", "该节点包含手动表单不支持的字段，无法编辑")
			}
		}
	}

	savedNode, state, err := s.profiles.UpsertManualNode(node)
	if err != nil {
		return nil, err
	}
	detail, detailErr := ManualFieldsForNode(savedNode)
	if detailErr != nil {
		return nil, detailErr
	}
	result := &ManualSaveResult{
		Node:   detail,
		State:  state,
		Status: s.Status(),
		Saved:  true,
	}
	s.logs.AppendSystem("info", fmt.Sprintf("manual node saved: %s (%s)", savedNode.Name, savedNode.Type))

	selected := state.SelectedNodeID == savedNode.ID
	mode := state.Mode
	if !selected || (mode != ModeRule && mode != ModeGlobal) {
		return result, nil
	}

	if s.IsRunning() {
		if _, restartErr := s.restartCoreIfRunning(); restartErr != nil {
			result.Warning = "已保存但重启失败: " + restartErr.Error()
			s.logs.AppendSystem("error", result.Warning)
			return result, fmt.Errorf("%s", result.Warning)
		}
		result.Restarted = true
		result.Status = s.Status()
		result.State = s.profiles.Snapshot()
		s.logs.AppendSystem("info", "active manual node reloaded")
		return result, nil
	}

	generated, genErr := s.buildConfigForMode(mode, &savedNode)
	if genErr != nil {
		result.Warning = "已保存但生成配置失败: " + genErr.Error()
		s.logs.AppendSystem("error", result.Warning)
		return result, fmt.Errorf("%s", result.Warning)
	}
	if _, _, parseErr := s.parseAndFormatConfig(generated); parseErr != nil {
		result.Warning = "已保存但配置校验失败: " + parseErr.Error()
		s.logs.AppendSystem("error", result.Warning)
		return result, fmt.Errorf("%s", result.Warning)
	}
	s.mu.Lock()
	writeErr := os.WriteFile(s.configPath, generated, 0o644)
	s.mu.Unlock()
	if writeErr != nil {
		result.Warning = "已保存但写入配置失败: " + writeErr.Error()
		s.logs.AppendSystem("error", result.Warning)
		return result, fmt.Errorf("%s", result.Warning)
	}
	result.State = s.profiles.Snapshot()
	result.Status = s.Status()
	return result, nil
}

// DeleteManualNode 删除手动节点。删除当前选中且运行中的节点时先停止内核，
// 再删除并清空选中，不自动切换到其他节点。
func (s *Service) DeleteManualNode(nodeID string) (*ManualDeleteResult, error) {
	node, err := s.profiles.GetNode(nodeID)
	if err != nil {
		return nil, err
	}
	if node.SubID != ManualSubID {
		return nil, fmt.Errorf("仅手动导入的节点支持此删除方式")
	}
	state := s.profiles.Snapshot()
	selected := state.SelectedNodeID == nodeID
	running := s.IsRunning()
	stopped := false

	if selected && running {
		if err := s.Stop(); err != nil {
			return nil, fmt.Errorf("停止内核失败，节点未删除: %w", err)
		}
		stopped = true
	}

	state, err = s.profiles.DeleteNodeClearingSelection(nodeID)
	if err != nil {
		return nil, err
	}
	s.Traffic().DropNode(nodeID)
	s.logs.AppendSystem("info", fmt.Sprintf("manual node deleted: %s (%s)", node.Name, node.Type))
	return &ManualDeleteResult{
		State:   state,
		Status:  s.Status(),
		Stopped: stopped,
	}, nil
}
