#import <Foundation/Foundation.h>

NS_ASSUME_NONNULL_BEGIN

typedef void (^SBWidgetJSONCompletion)(NSDictionary * _Nullable json, NSError * _Nullable error);

/// 小组件专用的轻量 daemon 客户端：只读 /api/status、/api/traffic，超时比 App 内更短，
/// 避免扩展进程在 daemon 未启动时被长时间挂起。
@interface SBWidgetDaemonClient : NSObject

+ (instancetype)sharedClient;

- (void)fetchStatus:(SBWidgetJSONCompletion)completion;
- (void)fetchTraffic:(SBWidgetJSONCompletion)completion;

@end

NS_ASSUME_NONNULL_END
