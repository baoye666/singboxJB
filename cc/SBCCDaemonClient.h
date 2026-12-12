#import <Foundation/Foundation.h>

NS_ASSUME_NONNULL_BEGIN

typedef void (^SBCCJSONCompletion)(NSDictionary * _Nullable json, NSError * _Nullable error);

/// 控制中心模块专用的极简 daemon 客户端。
/// 模块运行在 SpringBoard 进程内，这里只做「查状态 / 启停」，
/// 所有失败都以 NSError 返回（失败信息里带上 daemon 的 error 字段），不抛异常。
@interface SBCCDaemonClient : NSObject

+ (instancetype)sharedClient;

- (void)fetchStatus:(SBCCJSONCompletion)completion;
- (void)startProxy:(SBCCJSONCompletion)completion;
- (void)stopProxy:(SBCCJSONCompletion)completion;

@end

NS_ASSUME_NONNULL_END
