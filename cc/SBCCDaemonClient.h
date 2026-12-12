#import <Foundation/Foundation.h>

NS_ASSUME_NONNULL_BEGIN

typedef void (^SBCCJSONCompletion)(NSDictionary * _Nullable json, NSError * _Nullable error);

/// 控制中心模块专用的极简 daemon 客户端。
/// 模块运行在 SpringBoard 进程内，这里只做「查状态 / 启停」，
/// 所有失败都以 NSError 返回（失败信息里带上 daemon 的 error 字段），不抛异常。
@interface SBCCDaemonClient : NSObject

+ (instancetype)sharedClient;

- (void)fetchStatus:(SBCCJSONCompletion)completion;
/// 轻量节点列表（GET /api/nodes）：只含 id/name/type/group_name/latency_ms，
/// 不含 RawURI/Outbound，可安全在 SpringBoard 内解析。
- (void)fetchNodes:(SBCCJSONCompletion)completion;
/// 切换节点（POST /api/selection）。mode 由调用方原样透传，避免覆盖用户路由模式；
/// restartIfRunning 为 YES 时由 daemon 热重载，为 NO 时仅改默认节点、不启动内核。
- (void)selectNode:(NSString *)nodeID
              mode:(NSString *)mode
  restartIfRunning:(BOOL)restartIfRunning
         completion:(SBCCJSONCompletion)completion;
- (void)startProxy:(SBCCJSONCompletion)completion;
- (void)stopProxy:(SBCCJSONCompletion)completion;

@end

NS_ASSUME_NONNULL_END
