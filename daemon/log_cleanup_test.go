package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogStoreRotatesAndBoundsOwnFiles(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "singbox.log")
	store, err := NewLogStore(logPath)
	if err != nil {
		t.Fatalf("NewLogStore failed: %v", err)
	}
	defer store.Close()

	chunk := strings.Repeat("x", 1000)
	for i := 0; i < 2600; i++ {
		store.AppendSystem("info", fmt.Sprintf("%04d %s", i, chunk))
	}

	activeInfo, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("stat active log failed: %v", err)
	}
	archiveInfo, err := os.Stat(logPath + ".1")
	if err != nil {
		t.Fatalf("expected rotated archive .1: %v", err)
	}
	if activeInfo.Size() > maxLogFileBytes {
		t.Fatalf("active log exceeded bound: %d > %d", activeInfo.Size(), maxLogFileBytes)
	}
	if archiveInfo.Size() > maxLogFileBytes {
		t.Fatalf("archive log exceeded bound: %d > %d", archiveInfo.Size(), maxLogFileBytes)
	}
	if archiveInfo.Size() == 0 {
		t.Fatalf("expected non-empty rotated archive")
	}
	if activeInfo.Size()+archiveInfo.Size() > 2*maxLogFileBytes {
		t.Fatalf("total own log size exceeded hard bound: %d", activeInfo.Size()+archiveInfo.Size())
	}
	activeData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read active log failed: %v", err)
	}
	if !bytes.Contains(activeData, []byte("2599")) {
		t.Fatalf("expected latest log line in active log")
	}

	allEntries, _, _ := store.Since(0, 1000)
	if len(allEntries) == 0 || len(allEntries) > 1000 || len(allEntries) > maxLogEntries {
		t.Fatalf("expected bounded in-memory log entries, got %d", len(allEntries))
	}
	recent, _, _ := store.Since(2500, 500)
	if len(recent) == 0 || !strings.Contains(recent[len(recent)-1].Message, "2599") {
		t.Fatalf("expected latest memory entry 2599, got %+v", recent)
	}
}

func TestLogStoreStartupRotatesOversizedActiveLog(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "singbox.log")
	oversized := append(bytes.Repeat([]byte("a"), int(maxLogFileBytes)), []byte("STARTUP-TAIL")...)
	if err := os.WriteFile(logPath, oversized, 0o644); err != nil {
		t.Fatalf("write oversized log failed: %v", err)
	}
	if err := os.WriteFile(logPath+".1", []byte("stale archive marker"), 0o644); err != nil {
		t.Fatalf("write stale archive failed: %v", err)
	}

	store, err := NewLogStore(logPath)
	if err != nil {
		t.Fatalf("NewLogStore failed: %v", err)
	}
	defer store.Close()

	archiveData, err := os.ReadFile(logPath + ".1")
	if err != nil {
		t.Fatalf("read rotated archive failed: %v", err)
	}
	if int64(len(archiveData)) != maxLogFileBytes {
		t.Fatalf("expected archive trimmed to %d bytes, got %d", maxLogFileBytes, len(archiveData))
	}
	if !bytes.HasSuffix(archiveData, []byte("STARTUP-TAIL")) {
		t.Fatalf("expected archive to keep the newest tail bytes")
	}
	if bytes.Contains(archiveData, []byte("stale archive marker")) {
		t.Fatalf("expected stale archive to be replaced")
	}
	activeInfo, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("stat new active log failed: %v", err)
	}
	if activeInfo.Size() != 0 {
		t.Fatalf("expected fresh active log size 0, got %d", activeInfo.Size())
	}
}

func TestLaunchdLogCopyTruncateKeepsInodeAndTrims(t *testing.T) {
	dir := t.TempDir()
	store, err := NewLogStore(filepath.Join(dir, "singbox.log"))
	if err != nil {
		t.Fatalf("NewLogStore failed: %v", err)
	}
	defer store.Close()

	active := filepath.Join(dir, "daemon-stdout.log")
	payload := append(bytes.Repeat([]byte("L"), 700*1024), []byte("TAIL-MARKER")...)
	if err := os.WriteFile(active, payload, 0o644); err != nil {
		t.Fatalf("write launchd log failed: %v", err)
	}
	// 模拟 launchd 已持有重定向文件句柄。
	f, err := os.OpenFile(active, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatalf("open launchd log failed: %v", err)
	}
	defer f.Close()
	before, err := os.Stat(active)
	if err != nil {
		t.Fatalf("stat before failed: %v", err)
	}

	small := filepath.Join(dir, "daemon-stderr.log")
	if err := os.WriteFile(small, []byte("small stderr"), 0o644); err != nil {
		t.Fatalf("write small log failed: %v", err)
	}
	smallBefore, _ := os.Stat(small)

	store.mu.Lock()
	store.cleanupOwnLogsLocked(time.Now())
	store.mu.Unlock()

	after, err := os.Stat(active)
	if err != nil {
		t.Fatalf("stat active after cleanup failed: %v", err)
	}
	if !os.SameFile(before, after) {
		t.Fatalf("active launchd log must be truncated in place, not unlinked/renamed")
	}
	if after.Size() != 0 {
		t.Fatalf("expected active launchd log truncated to 0, got %d", after.Size())
	}
	archive := active + launchdLogArchive
	archiveData, err := os.ReadFile(archive)
	if err != nil {
		t.Fatalf("read launchd archive failed: %v", err)
	}
	if int64(len(archiveData)) != maxLaunchdLogBytes {
		t.Fatalf("expected archive %d bytes, got %d", maxLaunchdLogBytes, len(archiveData))
	}
	if !bytes.HasSuffix(archiveData, []byte("TAIL-MARKER")) {
		t.Fatalf("expected archive to keep latest tail")
	}

	if _, err := f.WriteString("LIVE"); err != nil {
		t.Fatalf("write via kept launchd fd failed: %v", err)
	}
	liveData, err := os.ReadFile(active)
	if err != nil {
		t.Fatalf("read live active log failed: %v", err)
	}
	if string(liveData) != "LIVE" {
		t.Fatalf("expected write through kept fd in same file, got %q", string(liveData))
	}

	smallAfter, err := os.Stat(small)
	if err != nil {
		t.Fatalf("stat small log failed: %v", err)
	}
	if smallAfter.Size() != smallBefore.Size() {
		t.Fatalf("small launchd log should remain untouched")
	}
	if _, err := os.Stat(small + launchdLogArchive); !os.IsNotExist(err) {
		t.Fatalf("small launchd log should not be archived")
	}
}

func TestCleanupOwnLogsNeverTouchesCrashReporterAndRemovesOldArchives(t *testing.T) {
	dir := t.TempDir()
	store, err := NewLogStore(filepath.Join(dir, "singbox.log"))
	if err != nil {
		t.Fatalf("NewLogStore failed: %v", err)
	}
	defer store.Close()

	old := time.Now().Add(-8 * 24 * time.Hour)
	ips := filepath.Join(dir, "JetsamEvent-2026-12-18.ips")
	ipsData := bytes.Repeat([]byte("I"), 1024*1024)
	if err := os.WriteFile(ips, ipsData, 0o644); err != nil {
		t.Fatalf("write ips failed: %v", err)
	}
	if err := os.Chtimes(ips, old, old); err != nil {
		t.Fatalf("chtimes ips failed: %v", err)
	}
	unrelated := filepath.Join(dir, "notes.log")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o644); err != nil {
		t.Fatalf("write unrelated failed: %v", err)
	}
	if err := os.Chtimes(unrelated, old, old); err != nil {
		t.Fatalf("chtimes unrelated failed: %v", err)
	}
	oldLaunchdArchive := filepath.Join(dir, "daemon-stderr.log.old")
	if err := os.WriteFile(oldLaunchdArchive, []byte("old-arch"), 0o644); err != nil {
		t.Fatalf("write old launchd archive failed: %v", err)
	}
	if err := os.Chtimes(oldLaunchdArchive, old, old); err != nil {
		t.Fatalf("chtimes old launchd archive failed: %v", err)
	}
	oldOwnArchive := filepath.Join(dir, "singbox.log.1")
	if err := os.WriteFile(oldOwnArchive, []byte("old-own"), 0o644); err != nil {
		t.Fatalf("write old own archive failed: %v", err)
	}
	if err := os.Chtimes(oldOwnArchive, old, old); err != nil {
		t.Fatalf("chtimes old own archive failed: %v", err)
	}

	store.mu.Lock()
	store.cleanupOwnLogsLocked(time.Now())
	store.mu.Unlock()

	if _, err := os.Stat(oldLaunchdArchive); !os.IsNotExist(err) {
		t.Fatalf("expected old launchd archive removed, err=%v", err)
	}
	if _, err := os.Stat(oldOwnArchive); !os.IsNotExist(err) {
		t.Fatalf("expected old singbox archive removed, err=%v", err)
	}
	gotIPS, err := os.ReadFile(ips)
	if err != nil {
		t.Fatalf("CrashReporter .ips must not be removed: %v", err)
	}
	if !bytes.Equal(gotIPS, ipsData) {
		t.Fatalf("CrashReporter .ips content must not be modified")
	}
	gotUnrelated, err := os.ReadFile(unrelated)
	if err != nil || string(gotUnrelated) != "keep" {
		t.Fatalf("unrelated file must not be touched, err=%v data=%q", err, string(gotUnrelated))
	}
}
