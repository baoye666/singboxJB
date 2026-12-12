#import "SBCCDebugTrace.h"
#import <sys/time.h>
#import <stdio.h>

static const char *kTracePath = "/var/mobile/sbcc_trace.log";

void SBCCMark(const char *stage) {
	struct timeval tv;
	gettimeofday(&tv, NULL);
	FILE *fp = fopen(kTracePath, "a");
	if (fp == NULL) {
		return;
	}
	fprintf(fp, "%ld.%06d %s\n", (long)tv.tv_sec, (int)tv.tv_usec, stage);
	fclose(fp);
}

// dyld 加载本 bundle 时立刻执行：能证明 dlopen 走到了我们的镜像。
__attribute__((constructor)) static void SBCCBundleConstructor(void) {
	SBCCMark("ctor: bundle image loaded");
	// 一次性自检：若 dyld 真的执行了我们的镜像初始化，SpringBoard 会立刻 SIGABRT 崩溃
	// （崩溃日志里会点名本 bundle）；若仍是 60 秒 watchdog，则说明卡在 dyld 加载阶段，与我们的代码无关。
	abort();
}
