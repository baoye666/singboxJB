//go:build ios

package main

/*
#cgo LDFLAGS: -framework CoreFoundation

#include <CoreFoundation/CoreFoundation.h>
#include <dlfcn.h>
#include <notify.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef const void *(*fn_SCDynamicStoreCreate)(CFAllocatorRef, CFStringRef, void *, void *);
typedef CFPropertyListRef (*fn_SCDynamicStoreCopyValue)(const void *, CFStringRef);
typedef Boolean (*fn_SCDynamicStoreSetValue)(const void *, CFStringRef, CFPropertyListRef);
typedef Boolean (*fn_SCDynamicStoreRemoveValue)(const void *, CFStringRef);

static fn_SCDynamicStoreCreate pSCCreate = NULL;
static fn_SCDynamicStoreCopyValue pSCCopy = NULL;
static fn_SCDynamicStoreSetValue pSCSet = NULL;
static fn_SCDynamicStoreRemoveValue pSCRem = NULL;

static int sb_sc_ensure_loaded(void) {
	if (pSCCreate && pSCCopy && pSCSet && pSCRem) {
		return 1;
	}
	dlopen("/System/Library/Frameworks/SystemConfiguration.framework/SystemConfiguration", RTLD_NOW);
	pSCCreate = (fn_SCDynamicStoreCreate)dlsym(RTLD_DEFAULT, "SCDynamicStoreCreate");
	pSCCopy = (fn_SCDynamicStoreCopyValue)dlsym(RTLD_DEFAULT, "SCDynamicStoreCopyValue");
	pSCSet = (fn_SCDynamicStoreSetValue)dlsym(RTLD_DEFAULT, "SCDynamicStoreSetValue");
	pSCRem = (fn_SCDynamicStoreRemoveValue)dlsym(RTLD_DEFAULT, "SCDynamicStoreRemoveValue");
	return (pSCCreate && pSCCopy && pSCSet && pSCRem) ? 1 : 0;
}

static char *sb_cfstring_to_cstr(CFStringRef s) {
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

static void sb_append_cstr(char **dst, size_t *cap, size_t *len, const char *add) {
	if (!add || !add[0]) return;
	size_t alen = strlen(add);
	size_t need = *len + alen + 2;
	if (need > *cap) {
		size_t ncap = need * 2;
		char *nbuf = (char *)realloc(*dst, ncap);
		if (!nbuf) return;
		*dst = nbuf;
		*cap = ncap;
	}
	if (*len > 0) {
		(*dst)[(*len)++] = ',';
	}
	memcpy(*dst + *len, add, alen);
	*len += alen;
	(*dst)[*len] = '\0';
}

// 读取当前全局 IPv4 / IPv6 的 PrimaryService，返回逗号分隔列表。
static int sb_sc_get_primary_services(char **out_csv) {
	*out_csv = NULL;
	if (!sb_sc_ensure_loaded()) return -1;
	const void *store = pSCCreate(kCFAllocatorDefault, CFSTR("singboxd_dns"), NULL, NULL);
	if (!store) return -2;

	size_t cap = 128, len = 0;
	char *res = (char *)calloc(1, cap);

	const CFStringRef keys[2] = {
		CFSTR("State:/Network/Global/IPv4"),
		CFSTR("State:/Network/Global/IPv6")
	};
	for (int i = 0; i < 2; i++) {
		CFPropertyListRef pl = pSCCopy(store, keys[i]);
		if (pl && CFGetTypeID(pl) == CFDictionaryGetTypeID()) {
			CFTypeRef svc = CFDictionaryGetValue((CFDictionaryRef)pl, CFSTR("PrimaryService"));
			if (svc && CFGetTypeID(svc) == CFStringGetTypeID()) {
				char *cstr = sb_cfstring_to_cstr((CFStringRef)svc);
				if (cstr) {
					sb_append_cstr(&res, &cap, &len, cstr);
					free(cstr);
				}
			}
		}
		if (pl) CFRelease(pl);
	}
	CFRelease(store);
	*out_csv = res;
	return 0;
}

// 读取 State:/Network/Global/DNS 当前 ServerAddresses（逗号分隔）。
static int sb_sc_get_global_dns_servers(char **out_csv) {
	*out_csv = NULL;
	if (!sb_sc_ensure_loaded()) return -1;
	const void *store = pSCCreate(kCFAllocatorDefault, CFSTR("singboxd_dns"), NULL, NULL);
	if (!store) return -2;

	size_t cap = 128, len = 0;
	char *res = (char *)calloc(1, cap);
	CFPropertyListRef pl = pSCCopy(store, CFSTR("State:/Network/Global/DNS"));
	if (pl && CFGetTypeID(pl) == CFDictionaryGetTypeID()) {
		CFTypeRef addrs = CFDictionaryGetValue((CFDictionaryRef)pl, CFSTR("ServerAddresses"));
		if (addrs && CFGetTypeID(addrs) == CFArrayGetTypeID()) {
			CFIndex count = CFArrayGetCount((CFArrayRef)addrs);
			for (CFIndex i = 0; i < count; i++) {
				CFTypeRef item = CFArrayGetValueAtIndex((CFArrayRef)addrs, i);
				if (item && CFGetTypeID(item) == CFStringGetTypeID()) {
					char *cstr = sb_cfstring_to_cstr((CFStringRef)item);
					if (cstr) {
						sb_append_cstr(&res, &cap, &len, cstr);
						free(cstr);
					}
				}
			}
		}
	}
	if (pl) CFRelease(pl);
	CFRelease(store);
	*out_csv = res;
	return 0;
}

// 备份指定服务当前的 Setup:/Network/Service/<id>/DNS（序列化为 XML plist）。
static int sb_sc_copy_setup_dns_xml(const char *service_id, int *had_setup, char **out_xml, int *out_len) {
	*had_setup = 0;
	*out_xml = NULL;
	*out_len = 0;
	if (!sb_sc_ensure_loaded()) return -1;
	const void *store = pSCCreate(kCFAllocatorDefault, CFSTR("singboxd_dns"), NULL, NULL);
	if (!store) return -2;

	CFStringRef key = CFStringCreateWithFormat(kCFAllocatorDefault, NULL, CFSTR("Setup:/Network/Service/%s/DNS"), service_id);
	if (!key) {
		CFRelease(store);
		return -3;
	}
	CFPropertyListRef pl = pSCCopy(store, key);
	CFRelease(key);
	CFRelease(store);

	if (!pl) {
		return 0;
	}
	*had_setup = 1;
	CFDataRef xmlData = CFPropertyListCreateData(kCFAllocatorDefault, pl, kCFPropertyListXMLFormat_v1_0, 0, NULL);
	CFRelease(pl);
	if (!xmlData) {
		return -4;
	}
	CFIndex dlen = CFDataGetLength(xmlData);
	char *buf = (char *)malloc((size_t)dlen + 1);
	if (!buf) {
		CFRelease(xmlData);
		return -5;
	}
	CFDataGetBytes(xmlData, CFRangeMake(0, dlen), (UInt8 *)buf);
	buf[dlen] = '\0';
	CFRelease(xmlData);
	*out_xml = buf;
	*out_len = (int)dlen;
	return 0;
}

// 将指定服务的 Setup DNS 指向 utun DNS IP 并通知系统刷新 DNS 配置与缓存。
static int sb_sc_set_setup_dns(const char *service_id, const char *dns_ip) {
	if (!sb_sc_ensure_loaded()) return -1;
	const void *store = pSCCreate(kCFAllocatorDefault, CFSTR("singboxd_dns"), NULL, NULL);
	if (!store) return -2;

	CFStringRef key = CFStringCreateWithFormat(kCFAllocatorDefault, NULL, CFSTR("Setup:/Network/Service/%s/DNS"), service_id);
	CFStringRef ipStr = CFStringCreateWithCString(kCFAllocatorDefault, dns_ip, kCFStringEncodingUTF8);
	if (!key || !ipStr) {
		if (key) CFRelease(key);
		if (ipStr) CFRelease(ipStr);
		CFRelease(store);
		return -3;
	}

	CFTypeRef values[1] = { ipStr };
	CFArrayRef addrArr = CFArrayCreate(kCFAllocatorDefault, values, 1, &kCFTypeArrayCallBacks);
	CFTypeRef dictKeys[1] = { CFSTR("ServerAddresses") };
	CFTypeRef dictVals[1] = { addrArr };
	CFDictionaryRef dict = CFDictionaryCreate(
		kCFAllocatorDefault,
		dictKeys,
		dictVals,
		1,
		&kCFTypeDictionaryKeyCallBacks,
		&kCFTypeDictionaryValueCallBacks
	);
	Boolean ok = pSCSet(store, key, dict);
	CFRelease(dict);
	CFRelease(addrArr);
	CFRelease(ipStr);
	CFRelease(key);
	CFRelease(store);

	if (!ok) return -4;
	notify_post("com.apple.system.config.network_change.dns");
	return 0;
}

// 恢复指定服务的 Setup DNS（原先没有时删除 Setup 覆盖层）。
static int sb_sc_restore_setup_dns(const char *service_id, int had_setup, const char *xml_data, int xml_len) {
	if (!sb_sc_ensure_loaded()) return -1;
	const void *store = pSCCreate(kCFAllocatorDefault, CFSTR("singboxd_dns"), NULL, NULL);
	if (!store) return -2;

	CFStringRef key = CFStringCreateWithFormat(kCFAllocatorDefault, NULL, CFSTR("Setup:/Network/Service/%s/DNS"), service_id);
	if (!key) {
		CFRelease(store);
		return -3;
	}

	Boolean ok = true;
	if (!had_setup) {
		pSCRem(store, key);
	} else if (xml_data && xml_len > 0) {
		CFDataRef data = CFDataCreate(kCFAllocatorDefault, (const UInt8 *)xml_data, (CFIndex)xml_len);
		if (data) {
			CFPropertyListRef pl = CFPropertyListCreateWithData(kCFAllocatorDefault, data, kCFPropertyListImmutable, NULL, NULL);
			CFRelease(data);
			if (pl) {
				ok = pSCSet(store, key, pl);
				CFRelease(pl);
			} else {
				ok = false;
			}
		} else {
			ok = false;
		}
	}
	CFRelease(key);
	CFRelease(store);

	notify_post("com.apple.system.config.network_change.dns");
	return ok ? 0 : -4;
}
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"
)

type dnsBackupEntry struct {
	ServiceID string `json:"service_id"`
	HadSetup  bool   `json:"had_setup"`
	PlistXML  string `json:"plist_xml,omitempty"`
}

type dnsBackupFile struct {
	DNSServer string           `json:"dns_server"`
	Entries   []dnsBackupEntry `json:"entries"`
}

// SystemDNSManager 负责在 Rootless iOS 下通过 SCDynamicStore 接管与恢复系统 DNS。
type SystemDNSManager struct {
	mu         sync.Mutex
	backupPath string
	logs       *LogStore

	activeDNS string
	backups   map[string]dnsBackupEntry
	watchStop chan struct{}
	watchDone chan struct{}
}

// NewSystemDNSManager 初始化系统 DNS 管理器。
func NewSystemDNSManager(dataDir string, logs *LogStore) *SystemDNSManager {
	return &SystemDNSManager{
		backupPath: filepath.Join(dataDir, "dns_backup.json"),
		logs:       logs,
		backups:    make(map[string]dnsBackupEntry),
	}
}

// RecoverIfNeeded 在守护进程启动时检查是否存在上次异常退出遗留的系统 DNS 备份，若存在立即还原。
func (m *SystemDNSManager) RecoverIfNeeded() {
	raw, err := os.ReadFile(m.backupPath)
	if err != nil {
		return
	}
	var bf dnsBackupFile
	if err := json.Unmarshal(raw, &bf); err != nil {
		_ = os.Remove(m.backupPath)
		return
	}
	m.restoreEntries(bf.Entries)
	_ = os.Remove(m.backupPath)
	if m.logs != nil && len(bf.Entries) > 0 {
		m.logs.AppendSystem("warn", fmt.Sprintf("recovered stale system DNS override for %d service(s)", len(bf.Entries)))
	}
}

// Apply 接管当前主网络服务的 DNS 到指定 utun DNS IP，并启动网络切换守护协程。
func (m *SystemDNSManager) Apply(dnsServerIP string) error {
	if strings.TrimSpace(dnsServerIP) == "" {
		return errors.New("empty tun dns server ip")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.stopWatcherLocked()
	m.activeDNS = dnsServerIP

	if err := m.applyCurrentServicesLocked(dnsServerIP); err != nil {
		return err
	}

	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	m.watchStop = stopCh
	m.watchDone = doneCh
	go m.watchLoop(dnsServerIP, stopCh, doneCh)
	return nil
}

// Restore 还原所有被修改过的系统服务 DNS 并清理备份文件。
func (m *SystemDNSManager) Restore() {
	m.mu.Lock()
	m.stopWatcherLocked()
	m.activeDNS = ""
	entries := make([]dnsBackupEntry, 0, len(m.backups))
	for _, e := range m.backups {
		entries = append(entries, e)
	}
	m.backups = make(map[string]dnsBackupEntry)
	m.mu.Unlock()

	if len(entries) == 0 {
		if raw, err := os.ReadFile(m.backupPath); err == nil {
			var bf dnsBackupFile
			if json.Unmarshal(raw, &bf) == nil {
				entries = bf.Entries
			}
		}
	}
	if len(entries) > 0 {
		m.restoreEntries(entries)
		if m.logs != nil {
			m.logs.AppendSystem("info", fmt.Sprintf("restored system DNS for %d service(s)", len(entries)))
		}
	}
	_ = os.Remove(m.backupPath)
}

func (m *SystemDNSManager) stopWatcherLocked() {
	if m.watchStop != nil {
		close(m.watchStop)
		done := m.watchDone
		m.watchStop = nil
		m.watchDone = nil
		m.mu.Unlock()
		if done != nil {
			<-done
		}
		m.mu.Lock()
	}
}

func (m *SystemDNSManager) watchLoop(dnsServerIP string, stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			if err := m.ensureAppliedIfNeeded(dnsServerIP); err != nil && m.logs != nil {
				m.logs.AppendSystem("warn", "refresh system DNS takeover failed: "+err.Error())
			}
		}
	}
}

// EnsureApplied 立即核对并重新接管当前主网络服务的系统 DNS（线程安全，供切网自愈调用）。
func (m *SystemDNSManager) EnsureApplied() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	activeDNS := m.activeDNS
	m.mu.Unlock()
	if activeDNS == "" {
		return nil
	}
	return m.ensureAppliedIfNeeded(activeDNS)
}

func (m *SystemDNSManager) ensureAppliedIfNeeded(dnsServerIP string) error {
	globalServers := readGlobalDNSServers()
	if len(globalServers) == 1 && globalServers[0] == dnsServerIP {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeDNS != dnsServerIP {
		return nil
	}
	return m.applyCurrentServicesLocked(dnsServerIP)
}

func (m *SystemDNSManager) applyCurrentServicesLocked(dnsServerIP string) error {
	services := readPrimaryServices()
	if len(services) == 0 {
		return errors.New("no active primary network service found")
	}

	applied := 0
	for _, svcID := range services {
		if _, exists := m.backups[svcID]; !exists {
			entry, err := copySetupDNSBackup(svcID)
			if err != nil {
				return err
			}
			m.backups[svcID] = entry
		}
		if err := setSetupDNS(svcID, dnsServerIP); err != nil {
			return err
		}
		applied++
	}
	if err := m.persistBackupsLocked(dnsServerIP); err != nil {
		return err
	}
	if m.logs != nil && applied > 0 {
		m.logs.AppendSystem("info", fmt.Sprintf("system DNS redirected to %s (services=%s)", dnsServerIP, strings.Join(services, ",")))
	}
	return nil
}

func (m *SystemDNSManager) persistBackupsLocked(dnsServerIP string) error {
	bf := dnsBackupFile{
		DNSServer: dnsServerIP,
		Entries:   make([]dnsBackupEntry, 0, len(m.backups)),
	}
	for _, e := range m.backups {
		bf.Entries = append(bf.Entries, e)
	}
	raw, err := json.MarshalIndent(bf, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.backupPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.backupPath)
}

func (m *SystemDNSManager) restoreEntries(entries []dnsBackupEntry) {
	for _, e := range entries {
		if err := restoreSetupDNS(e); err != nil && m.logs != nil {
			m.logs.AppendSystem("warn", fmt.Sprintf("restore DNS for %s failed: %v", e.ServiceID, err))
		}
	}
}

func readPrimaryServices() []string {
	var cstr *C.char
	if C.sb_sc_get_primary_services(&cstr) != 0 || cstr == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(cstr))
	raw := C.GoString(cstr)
	if raw == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func readGlobalDNSServers() []string {
	var cstr *C.char
	if C.sb_sc_get_global_dns_servers(&cstr) != 0 || cstr == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(cstr))
	raw := C.GoString(cstr)
	if raw == "" {
		return nil
	}
	var out []string
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func copySetupDNSBackup(serviceID string) (dnsBackupEntry, error) {
	cSvc := C.CString(serviceID)
	defer C.free(unsafe.Pointer(cSvc))

	var hadSetup C.int
	var cXML *C.char
	var xmlLen C.int
	rc := C.sb_sc_copy_setup_dns_xml(cSvc, &hadSetup, &cXML, &xmlLen)
	if cXML != nil {
		defer C.free(unsafe.Pointer(cXML))
	}
	if rc != 0 {
		return dnsBackupEntry{}, fmt.Errorf("SCDynamicStore copy setup DNS failed (rc=%d)", int(rc))
	}
	entry := dnsBackupEntry{
		ServiceID: serviceID,
		HadSetup:  hadSetup != 0,
	}
	if cXML != nil && xmlLen > 0 {
		entry.PlistXML = C.GoStringN(cXML, xmlLen)
	}
	return entry, nil
}

func setSetupDNS(serviceID, dnsServerIP string) error {
	cSvc := C.CString(serviceID)
	defer C.free(unsafe.Pointer(cSvc))
	cDNS := C.CString(dnsServerIP)
	defer C.free(unsafe.Pointer(cDNS))

	if rc := C.sb_sc_set_setup_dns(cSvc, cDNS); rc != 0 {
		return fmt.Errorf("SCDynamicStore set setup DNS failed (rc=%d)", int(rc))
	}
	return nil
}

func restoreSetupDNS(entry dnsBackupEntry) error {
	cSvc := C.CString(entry.ServiceID)
	defer C.free(unsafe.Pointer(cSvc))

	var had C.int
	if entry.HadSetup {
		had = 1
	}
	var cXML *C.char
	var xmlLen C.int
	if entry.PlistXML != "" {
		cXML = C.CString(entry.PlistXML)
		defer C.free(unsafe.Pointer(cXML))
		xmlLen = C.int(len(entry.PlistXML))
	}
	if rc := C.sb_sc_restore_setup_dns(cSvc, had, cXML, xmlLen); rc != 0 {
		return fmt.Errorf("SCDynamicStore restore setup DNS failed (rc=%d)", int(rc))
	}
	return nil
}
