//go:build !ios

package main

import "fmt"

// raiseJetsamMemoryLimit 在非 iOS 平台（如 WSL 单元测试）下为空实现。
func raiseJetsamMemoryLimit(targetMB uint32) string {
	return fmt.Sprintf("jetsam control skipped on non-ios host (target=%d MB)", targetMB)
}
