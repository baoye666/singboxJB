//go:build !ios

package main

// SystemDNSManager 在非 iOS 平台为空实现，便于本地开发与单元测试。
type SystemDNSManager struct{}

func NewSystemDNSManager(_ string, _ *LogStore) *SystemDNSManager {
	return &SystemDNSManager{}
}

func (m *SystemDNSManager) RecoverIfNeeded() {}

func (m *SystemDNSManager) Apply(_ string) error {
	return nil
}

func (m *SystemDNSManager) Restore() {}

func (m *SystemDNSManager) EnsureApplied() error {
	return nil
}
