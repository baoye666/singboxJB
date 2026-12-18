//go:build ios

package main

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

typedef const void *(*sbn_SCDynamicStoreCreate)(CFAllocatorRef, CFStringRef, void *, void *);
typedef CFPropertyListRef (*sbn_SCDynamicStoreCopyValue)(const void *, CFStringRef);

static sbn_SCDynamicStoreCreate pNCreate = NULL;
static sbn_SCDynamicStoreCopyValue pNCopy = NULL;

static int sb_net_ensure_loaded(void) {
	if (pNCreate && pNCopy) return 1;
	dlopen("/System/Library/Frameworks/SystemConfiguration.framework/SystemConfiguration", RTLD_NOW);
	pNCreate = (sbn_SCDynamicStoreCreate)dlsym(RTLD_DEFAULT, "SCDynamicStoreCreate");
	pNCopy = (sbn_SCDynamicStoreCopyValue)dlsym(RTLD_DEFAULT, "SCDynamicStoreCopyValue");
	return (pNCreate && pNCopy) ? 1 : 0;
}

static char *sb_net_cfstring_to_cstr(CFStringRef s) {
	if (!s) return NULL;
	CFIndex len = CFStringGetLength(s);
	CFIndex maxSize = CFStringGetMaximumSizeForEncoding(len, kCFStringEncodingUTF8) + 1;
	char *buf = (char *)malloc((size_t)maxSize);
	if (!buf) return NULL;
	if (!CFStringGetCString(s, buf, maxSize, kCFStringEncodingUTF8)) {
		free(buf);
		return NULL;
	}
	return buf;
}

typedef struct {
	char *data;
	size_t len;
	size_t cap;
} sb_net_buf;

static int sb_net_buf_reserve(sb_net_buf *b, size_t extra) {
	size_t need = b->len + extra + 1;
	if (need <= b->cap) return 1;
	size_t ncap = b->cap ? b->cap : 256;
	while (ncap < need) ncap *= 2;
	char *p = (char *)realloc(b->data, ncap);
	if (!p) return 0;
	b->data = p;
	b->cap = ncap;
	return 1;
}

static void sb_net_buf_append(sb_net_buf *b, const char *s) {
	if (!s || !s[0]) return;
	size_t n = strlen(s);
	if (!sb_net_buf_reserve(b, n)) return;
	memcpy(b->data + b->len, s, n);
	b->len += n;
	b->data[b->len] = '\0';
}

static void sb_net_buf_append_kv(sb_net_buf *b, const char *key, const char *val) {
	if (!key || !val || !val[0]) return;
	sb_net_buf_append(b, key);
	sb_net_buf_append(b, "=");
	sb_net_buf_append(b, val);
	sb_net_buf_append(b, "\n");
}

static char *sb_net_dict_copy_cstr(CFDictionaryRef dict, CFStringRef key) {
	CFTypeRef v = CFDictionaryGetValue(dict, key);
	if (!v || CFGetTypeID(v) != CFStringGetTypeID()) return NULL;
	return sb_net_cfstring_to_cstr((CFStringRef)v);
}

static void sb_net_buf_append_cf_kv(sb_net_buf *b, const char *prefix, CFTypeRef value) {
	if (!value || CFGetTypeID(value) != CFStringGetTypeID()) return;
	char *s = sb_net_cfstring_to_cstr((CFStringRef)value);
	if (s) {
		sb_net_buf_append_kv(b, prefix, s);
		free(s);
	}
}

static void sb_net_append_addresses(const void *store, CFStringRef key, const char *prefix, sb_net_buf *b) {
	if (!key) return;
	CFPropertyListRef pl = pNCopy(store, key);
	if (pl) {
		if (CFGetTypeID(pl) == CFDictionaryGetTypeID()) {
			CFTypeRef addrs = CFDictionaryGetValue((CFDictionaryRef)pl, CFSTR("Addresses"));
			if (addrs && CFGetTypeID(addrs) == CFArrayGetTypeID()) {
				CFIndex count = CFArrayGetCount((CFArrayRef)addrs);
				for (CFIndex i = 0; i < count; i++) {
					CFTypeRef item = CFArrayGetValueAtIndex((CFArrayRef)addrs, i);
					sb_net_buf_append_cf_kv(b, prefix, item);
				}
			}
		}
		CFRelease(pl);
	}
	CFRelease(key);
}

static int sb_net_snapshot(char **out_text) {
	*out_text = NULL;
	if (!sb_net_ensure_loaded()) return -1;
	const void *store = pNCreate(kCFAllocatorDefault, CFSTR("singboxd_netmon"), NULL, NULL);
	if (!store) return -2;

	sb_net_buf b;
	b.data = NULL;
	b.len = 0;
	b.cap = 0;
	if (!sb_net_buf_reserve(&b, 256)) {
		CFRelease(store);
		return -3;
	}

	char *service = NULL;
	char *iface = NULL;
	const CFStringRef globalKeys[2] = {
		CFSTR("State:/Network/Global/IPv4"),
		CFSTR("State:/Network/Global/IPv6")
	};
	for (int i = 0; i < 2; i++) {
		CFPropertyListRef pl = pNCopy(store, globalKeys[i]);
		if (pl) {
			if (CFGetTypeID(pl) == CFDictionaryGetTypeID()) {
				CFDictionaryRef dict = (CFDictionaryRef)pl;
				if (!service) service = sb_net_dict_copy_cstr(dict, CFSTR("PrimaryService"));
				if (!iface) iface = sb_net_dict_copy_cstr(dict, CFSTR("PrimaryInterface"));
				sb_net_buf_append_cf_kv(&b, "service", CFDictionaryGetValue(dict, CFSTR("PrimaryService")));
				sb_net_buf_append_cf_kv(&b, "interface", CFDictionaryGetValue(dict, CFSTR("PrimaryInterface")));
				sb_net_buf_append_cf_kv(&b, "router", CFDictionaryGetValue(dict, CFSTR("Router")));
			}
			CFRelease(pl);
		}
	}

	if (service && service[0]) {
		CFStringRef k4 = CFStringCreateWithFormat(kCFAllocatorDefault, NULL, CFSTR("Setup:/Network/Service/%s/IPv4"), service);
		if (k4) sb_net_append_addresses(store, k4, "service_addr", &b);
		CFStringRef k6 = CFStringCreateWithFormat(kCFAllocatorDefault, NULL, CFSTR("Setup:/Network/Service/%s/IPv6"), service);
		if (k6) sb_net_append_addresses(store, k6, "service_addr", &b);
	}
	if (iface && iface[0]) {
		CFStringRef k4 = CFStringCreateWithFormat(kCFAllocatorDefault, NULL, CFSTR("State:/Network/Interface/%s/IPv4"), iface);
		if (k4) sb_net_append_addresses(store, k4, "interface_addr", &b);
		CFStringRef k6 = CFStringCreateWithFormat(kCFAllocatorDefault, NULL, CFSTR("State:/Network/Interface/%s/IPv6"), iface);
		if (k6) sb_net_append_addresses(store, k6, "interface_addr", &b);
	}

	if (service) free(service);
	if (iface) free(iface);
	CFRelease(store);
	*out_text = b.data;
	return 0;
}
*/
import "C"

import (
	"net/netip"
	"sort"
	"strings"
	"unsafe"
)

func shouldIgnoreTunnelInterface(name, ignoreTun string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	if ignoreTun != "" && strings.EqualFold(name, ignoreTun) {
		return true
	}
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "utun") || strings.HasPrefix(lower, "tun")
}

func normalizedNetworkAddress(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if idx := strings.IndexByte(raw, '%'); idx >= 0 {
		raw = raw[:idx]
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return "", false
	}
	if addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return "", false
	}
	return addr.String(), true
}

func uniqueSortedStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// platformNetworkSignature 通过 SCDynamicStore 只读采集底层主服务/接口/路由/地址；
// 不读取 DNS，且显式剔除 utun/tun 自身接口，避免 DNS 写入或自身隧道变化反向触发。
func platformNetworkSignature(ignoreTun string) networkSignature {
	var cstr *C.char
	if C.sb_net_snapshot(&cstr) != 0 || cstr == nil {
		return networkSignature{}
	}
	defer C.free(unsafe.Pointer(cstr))
	raw := C.GoString(cstr)

	var services, interfaces, routers, serviceAddrs, interfaceAddrs []string
	for _, line := range strings.Split(raw, "\n") {
		if line == "" {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := line[:idx]
		value := strings.TrimSpace(line[idx+1:])
		if value == "" {
			continue
		}
		switch key {
		case "service":
			services = append(services, value)
		case "interface":
			interfaces = append(interfaces, value)
		case "router":
			routers = append(routers, value)
		case "service_addr":
			serviceAddrs = append(serviceAddrs, value)
		case "interface_addr":
			interfaceAddrs = append(interfaceAddrs, value)
		}
	}

	sort.Strings(services)
	services = uniqueSortedStrings(services)
	sort.Strings(interfaces)
	interfaces = uniqueSortedStrings(interfaces)
	sort.Strings(routers)
	routers = uniqueSortedStrings(routers)

	physicalInterfaces := make([]string, 0, len(interfaces))
	for _, name := range interfaces {
		if shouldIgnoreTunnelInterface(name, ignoreTun) {
			continue
		}
		physicalInterfaces = append(physicalInterfaces, name)
	}
	hadTunnelInterface := len(physicalInterfaces) < len(interfaces)
	if len(interfaces) > 0 && len(physicalInterfaces) == 0 {
		// 当前系统唯一主接口只剩隧道接口时，绝不把它当作底层网络变化。
		// 若同时有物理主服务与地址可继续观测，否则视为不可用。
		if len(services) == 0 || (len(services) == 1 && (strings.EqualFold(services[0], ignoreTun) || strings.HasPrefix(strings.ToLower(services[0]), "utun"))) {
			return networkSignature{}
		}
		interfaceAddrs = nil
		routers = nil
		interfaces = nil
	} else {
		interfaces = physicalInterfaces
		if hadTunnelInterface {
			// 隧道接口混杂时丢弃可能来自隧道的路由字段，仍保留物理接口与地址。
			routers = nil
		}
		if len(physicalInterfaces) == 0 {
			interfaceAddrs = nil
		}
	}

	var addresses []string
	for _, a := range append(serviceAddrs, interfaceAddrs...) {
		if norm, ok := normalizedNetworkAddress(a); ok {
			addresses = append(addresses, norm)
		}
	}
	addresses = uniqueSortedStrings(addresses)
	services = uniqueSortedStrings(services)
	interfaces = uniqueSortedStrings(interfaces)
	routers = uniqueSortedStrings(routers)

	serviceField := strings.Join(services, ",")
	interfaceField := strings.Join(interfaces, ",")
	routerField := strings.Join(routers, ",")
	available := serviceField != "" || interfaceField != "" || routerField != "" || len(addresses) > 0
	if !available {
		return networkSignature{}
	}
	return networkSignature{
		Available: true,
		Service:   serviceField,
		Interface: interfaceField,
		Router:    routerField,
		Addresses: addresses,
	}
}
