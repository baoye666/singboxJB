package main

import (
	"net"
	"net/netip"
	"sort"
	"strings"
)

// DetectExternalVPNInterfaces 探测除 ownTunName 外处于激活状态的 VPN 隧道接口（过滤 iOS 系统仅含链路本地地址的内置 utun）。
func DetectExternalVPNInterfaces(ownTunName string) []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	var detected []string
	for _, iface := range ifaces {
		if ownTunName != "" && iface.Name == ownTunName {
			continue
		}
		if (iface.Flags & net.FlagUp) == 0 {
			continue
		}
		if !isTunnelInterfaceName(iface.Name) {
			continue
		}
		if hasRoutableIPv4(iface) {
			detected = append(detected, iface.Name)
		}
	}
	sort.Strings(detected)
	return detected
}

// FindTunInterfaceByPrefixes 根据配置的 TUN IPv4/IPv6 前缀反查当前创建的 utun 接口名。
func FindTunInterfaceByPrefixes(prefixes []netip.Prefix) string {
	if len(prefixes) == 0 {
		return ""
	}
	targets := make(map[netip.Addr]struct{}, len(prefixes))
	for _, p := range prefixes {
		if p.IsValid() {
			targets[p.Addr()] = struct{}{}
		}
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if !strings.HasPrefix(iface.Name, "utun") && !strings.HasPrefix(iface.Name, "tun") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			addr, ok := netip.AddrFromSlice(ipNet.IP)
			if !ok {
				continue
			}
			if _, matched := targets[addr.Unmap()]; matched {
				return iface.Name
			}
		}
	}
	return ""
}

func isTunnelInterfaceName(name string) bool {
	return strings.HasPrefix(name, "utun") ||
		strings.HasPrefix(name, "ppp") ||
		strings.HasPrefix(name, "tap")
}

func hasRoutableIPv4(iface net.Interface) bool {
	addrs, err := iface.Addrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil {
			continue
		}
		if ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsUnspecified() {
			continue
		}
		return true
	}
	return false
}
