//go:build ios

package main

/*
#include <stdint.h>
#include <stddef.h>
#include <errno.h>

#define SB_MEMORYSTATUS_CMD_SET_JETSAM_HIGH_WATER_MARK 5
#define SB_MEMORYSTATUS_CMD_SET_JETSAM_TASK_LIMIT      6
#define SB_MEMORYSTATUS_CMD_GET_MEMLIMIT_PROPERTIES    8

typedef struct {
	int32_t  memlimit_active;
	uint32_t memlimit_active_attr;
	int32_t  memlimit_inactive;
	uint32_t memlimit_inactive_attr;
} sb_memlimit_props_t;

extern int memorystatus_control(uint32_t command, int32_t pid, uint32_t flags, void *buffer, size_t buffersize);

static int sb_get_memlimit(int32_t pid, int32_t *active_mb, int32_t *inactive_mb, int *out_errno) {
	sb_memlimit_props_t props = {0};
	int rc = memorystatus_control(SB_MEMORYSTATUS_CMD_GET_MEMLIMIT_PROPERTIES, pid, 0, &props, sizeof(props));
	if (rc != 0) {
		*out_errno = errno;
		return rc;
	}
	*active_mb = props.memlimit_active;
	*inactive_mb = props.memlimit_inactive;
	*out_errno = 0;
	return 0;
}

static int sb_set_jetsam_task_limit(int32_t pid, uint32_t limit_mb, int *out_errno) {
	int rc = memorystatus_control(SB_MEMORYSTATUS_CMD_SET_JETSAM_TASK_LIMIT, pid, limit_mb, NULL, 0);
	*out_errno = (rc != 0) ? errno : 0;
	return rc;
}
*/
import "C"

import (
	"fmt"
	"os"
	"syscall"
)

// raiseJetsamMemoryLimit 在 iOS root 守护进程启动时主动提升 Jetsam 内存限额，避免触发默认 6 MB 强杀。
func raiseJetsamMemoryLimit(targetMB uint32) string {
	pid := C.int32_t(os.Getpid())

	var beforeActive, beforeInactive C.int32_t
	var getErr C.int
	beforeText := "unknown"
	if C.sb_get_memlimit(pid, &beforeActive, &beforeInactive, &getErr) == 0 {
		beforeText = fmt.Sprintf("%d/%d MB", int32(beforeActive), int32(beforeInactive))
	}

	var setErr C.int
	if C.sb_set_jetsam_task_limit(pid, C.uint32_t(targetMB), &setErr) != 0 {
		return fmt.Sprintf("jetsam memlimit update failed (before=%s, err=%s)", beforeText, syscall.Errno(setErr).Error())
	}

	var afterActive, afterInactive C.int32_t
	if C.sb_get_memlimit(pid, &afterActive, &afterInactive, &getErr) == 0 {
		return fmt.Sprintf("jetsam memlimit updated: %s -> %d/%d MB", beforeText, int32(afterActive), int32(afterInactive))
	}
	return fmt.Sprintf("jetsam memlimit updated: %s -> %d MB", beforeText, targetMB)
}
