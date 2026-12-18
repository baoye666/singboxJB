//go:build !ios

package main

// platformNetworkSignature 在非 iOS 平台不做系统网络采集。
func platformNetworkSignature(_ string) networkSignature {
	return networkSignature{}
}
