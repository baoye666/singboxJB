#import <Foundation/Foundation.h>

/// 轻量落地打点：直接 append 到 /var/mobile/sbcc_trace.log。
/// SpringBoard 启动路径上 os_log 可能来不及接通或不被 relay 转发，
/// 用文件落盘才能证明代码到底跑没跑、跑到哪一步。
void SBCCMark(const char *stage);
