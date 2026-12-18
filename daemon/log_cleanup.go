package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// 自有日志：singbox.log 2 MiB + singbox.log.1 2 MiB，旋转时覆盖旧归档。
	// launchd 重定向文件由 launchd 持有 fd，不能直接 unlink/rename 活跃文件，
	// 因此使用 copytruncate：最多保留一份 .old 归档，活跃文件原地截断。
	maxLaunchdLogBytes = 512 * 1024
	launchdLogArchive  = ".old"
	maxLogArchiveAge   = 7 * 24 * time.Hour
	logCleanupInterval = 10 * time.Minute
)

var launchdLogNames = []string{"daemon-stdout.log", "daemon-stderr.log"}

// cleanupOwnLogsLocked 清理自身日志目录中的归档与 launchd 重定向日志。
// 只处理明确命名的自身日志文件，绝不触碰系统 CrashReporter 的 .ips 日志。
func (l *LogStore) cleanupOwnLogsLocked(now time.Time) {
	logDir := filepath.Dir(l.logPath)
	ownArchive := l.logPath + ".1"
	enforceArchive(ownArchive, maxLogFileBytes, now)

	for _, name := range launchdLogNames {
		active := filepath.Join(logDir, name)
		archive := active + launchdLogArchive
		enforceArchive(archive, maxLaunchdLogBytes, now)
		trimLaunchdLogCopyTruncate(active, archive, maxLaunchdLogBytes)
	}
}

// enforceArchive 删除超过保留期的归档，并把超大归档裁剪到最近 maxBytes。
func enforceArchive(path string, maxBytes int64, now time.Time) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	if now.Sub(info.ModTime()) > maxLogArchiveAge {
		_ = os.Remove(path)
		return
	}
	if info.Size() > maxBytes {
		trimFileTail(path, maxBytes)
	}
}

// trimFileTail 保留文件末尾最多 maxBytes 的内容并原子替换。
func trimFileTail(path string, maxBytes int64) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= maxBytes {
		return
	}
	src, err := os.Open(path)
	if err != nil {
		return
	}
	defer src.Close()
	if _, err := src.Seek(info.Size()-maxBytes, io.SeekStart); err != nil {
		return
	}
	tmp := path + ".trim"
	dst, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return
	}
	_, copyErr := io.Copy(dst, io.LimitReader(src, maxBytes))
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
}

// trimLaunchdLogCopyTruncate 在活跃文件超过上限时，把尾部（最多 maxBytes）
// 复制到 .old 归档，然后原地截断活跃文件。不 unlink 活跃文件，确保 launchd
// 已打开的 fd 仍指向同一 inode 且磁盘空间能够真正释放。
func trimLaunchdLogCopyTruncate(activePath, archivePath string, maxBytes int64) {
	activeInfo, err := os.Lstat(activePath)
	if err != nil || !activeInfo.Mode().IsRegular() || activeInfo.Size() <= maxBytes {
		return
	}

	src, err := os.Open(activePath)
	if err != nil {
		return
	}
	defer src.Close()

	archiveSize := activeInfo.Size()
	if archiveSize > maxBytes {
		archiveSize = maxBytes
	}
	if _, err := src.Seek(activeInfo.Size()-archiveSize, io.SeekStart); err != nil {
		return
	}

	tmpArchive := archivePath + ".tmp"
	dst, err := os.OpenFile(tmpArchive, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return
	}
	_, copyErr := io.Copy(dst, io.LimitReader(src, archiveSize))
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpArchive)
		return
	}
	if err := os.Rename(tmpArchive, archivePath); err != nil {
		_ = os.Remove(tmpArchive)
		return
	}

	// 重新打开活跃文件仅用于原地截断，不删除、不重命名。
	live, err := os.OpenFile(activePath, os.O_WRONLY, 0)
	if err == nil {
		_ = live.Truncate(0)
		_ = live.Close()
	}
}

func (l *LogStore) startCleanupLoop() {
	l.stopCh = make(chan struct{})
	l.doneCh = make(chan struct{})
	go func() {
		defer close(l.doneCh)
		ticker := time.NewTicker(logCleanupInterval)
		defer ticker.Stop()
		for {
			select {
			case <-l.stopCh:
				return
			case now := <-ticker.C:
				l.mu.Lock()
				l.cleanupOwnLogsLocked(now)
				l.rotateLockedIfNeededLocked(0)
				l.mu.Unlock()
			}
		}
	}()
}

func (l *LogStore) stopCleanupLoop() {
	if l.stopCh != nil {
		close(l.stopCh)
		<-l.doneCh
		l.stopCh = nil
	}
}

func isOwnLogFileName(name string) bool {
	if name == "singbox.log" || name == "singbox.log.1" {
		return true
	}
	for _, launchdName := range launchdLogNames {
		if name == launchdName || strings.HasPrefix(name, launchdName+".") {
			return true
		}
	}
	return false
}
