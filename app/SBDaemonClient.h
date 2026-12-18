#import <Foundation/Foundation.h>
#import "SBModels.h"

NS_ASSUME_NONNULL_BEGIN

/// 后端字段级校验失败时，NSError.userInfo 中携带的字段 key。
FOUNDATION_EXPORT NSString * const SBDaemonErrorFieldKey;

@interface SBDaemonClient : NSObject

+ (instancetype)sharedClient;

- (void)fetchStatus:(void (^)(SBStatusModel * _Nullable status, NSError * _Nullable error))completion;
- (void)fetchTrafficWithCompletion:(void (^)(SBTrafficModel * _Nullable traffic, NSError * _Nullable error))completion;

/// 获取连接监控快照。返回的任务可用于页面退出或 App 进入后台时取消请求。
- (NSURLSessionDataTask * _Nullable)fetchConnectionsWithCompletion:(void (^)(SBConnectionsSnapshotModel * _Nullable snapshot, NSError * _Nullable error))completion;
/// 断开单条连接（DELETE /api/connections/{id}）。返回的任务可取消。
- (NSURLSessionDataTask * _Nullable)disconnectConnectionWithID:(NSString *)connectionID
                                                   completion:(void (^)(BOOL success, NSError * _Nullable error))completion;
/// 断开全部连接（DELETE /api/connections），不会停止代理。返回的任务可取消。
- (NSURLSessionDataTask * _Nullable)disconnectAllConnectionsWithCompletion:(void (^)(BOOL success, NSError * _Nullable error))completion;

- (void)startServiceForce:(BOOL)force
               completion:(void (^)(SBStatusModel * _Nullable status, NSArray<NSString *> * _Nullable conflictInterfaces, NSError * _Nullable error))completion;
- (void)stopServiceWithCompletion:(void (^)(SBStatusModel * _Nullable status, NSError * _Nullable error))completion;

/// 手动触发一次核心网络重置（清理滞留连接并刷新 DNS）。核心未运行时返回 HTTP 409 明确错误，不会启动核心。
- (NSURLSessionDataTask * _Nullable)resetNetworkWithCompletion:(void (^)(SBStatusModel * _Nullable status, NSError * _Nullable error))completion;

- (void)fetchConfigWithCompletion:(void (^)(NSString * _Nullable configJSON, NSError * _Nullable error))completion;
- (void)saveConfig:(NSString *)configJSON completion:(void (^)(NSString * _Nullable savedJSON, NSError * _Nullable error))completion;
- (void)resetConfigWithCompletion:(void (^)(NSString * _Nullable savedJSON, NSError * _Nullable error))completion;

/// v0.3.9 持久化设置（dataDir/settings.json），与自定义 config.json 分离。
- (void)fetchSettingsWithCompletion:(void (^)(SBSettingsModel * _Nullable settings, BOOL restartRequired, NSError * _Nullable error))completion;
- (void)saveSettings:(SBSettingsModel *)settings
         completion:(void (^)(SBSettingsModel * _Nullable savedSettings, BOOL restartRequired, NSError * _Nullable error))completion;
- (void)resetSettingsWithCompletion:(void (^)(SBSettingsModel * _Nullable settings, BOOL restartRequired, NSError * _Nullable error))completion;

- (void)fetchLogsSince:(uint64_t)sinceSeq
            completion:(void (^)(NSArray<SBLogEntryModel *> * _Nullable entries, uint64_t nextSeq, BOOL truncated, NSError * _Nullable error))completion;
- (void)clearLogsWithCompletion:(void (^)(NSError * _Nullable error))completion;

- (void)fetchProfilesWithCompletion:(void (^)(SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error))completion;
- (void)importNodesContent:(NSString *)content
                completion:(void (^)(NSInteger addedCount, SBProfileStateModel * _Nullable state, NSError * _Nullable error))completion;
- (void)deleteNodeWithID:(NSString *)nodeID
              completion:(void (^)(SBProfileStateModel * _Nullable state, NSError * _Nullable error))completion;
- (void)selectMode:(NSString * _Nullable)mode
            nodeID:(NSString * _Nullable)nodeID
  restartIfRunning:(BOOL)restart
        completion:(void (^)(SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error))completion;
- (void)pingNodes:(NSArray<NSString *> * _Nullable)nodeIDs
       completion:(void (^)(SBProfileStateModel * _Nullable state, NSError * _Nullable error))completion;

/// 启动异步测速任务。若已有任务在跑（HTTP 409），conflict=YES 且返回该任务快照，error=nil。
- (void)startPingJobWithNodeIDs:(NSArray<NSString *> *)nodeIDs
                     completion:(void (^)(SBNodePingJobModel * _Nullable job, BOOL conflict, NSError * _Nullable error))completion;
- (void)fetchPingJobWithID:(NSString *)jobID
                completion:(void (^)(SBNodePingJobModel * _Nullable job, NSError * _Nullable error))completion;
- (void)cancelPingJobWithID:(NSString *)jobID
                 completion:(void (^)(SBNodePingJobModel * _Nullable job, NSError * _Nullable error))completion;

- (void)fetchManualNodeDetailWithID:(NSString *)nodeID
                         completion:(void (^)(SBNodeModel * _Nullable node, NSDictionary * _Nullable fields, BOOL editable, NSArray<NSString *> * _Nullable unsupportedFields, NSError * _Nullable error))completion;
- (void)saveManualNodeWithID:(NSString * _Nullable)nodeID
                        type:(NSString *)type
                        name:(NSString *)name
                      server:(NSString *)server
                        port:(NSInteger)port
                      fields:(NSDictionary *)fields
                  completion:(void (^)(SBProfileStateModel * _Nullable state, BOOL saved, BOOL restarted, NSString * _Nullable warning, NSError * _Nullable error))completion;

/// 克隆任意节点为手动节点（不改变选择、模式、配置，也不启动内核）。
- (void)cloneNodeWithID:(NSString *)nodeID
             completion:(void (^)(SBNodeModel * _Nullable clonedNode, SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error))completion;

/// 获取节点分享内容；返回内容包含节点密钥，仅可保存在内存中。
- (void)fetchNodeShareWithID:(NSString *)nodeID
                  completion:(void (^)(NSDictionary * _Nullable share, NSError * _Nullable error))completion;

- (void)saveSubscriptionID:(NSString * _Nullable)subID
                      name:(NSString *)name
                       url:(NSString *)url
                  fetchNow:(BOOL)fetchNow
                completion:(void (^)(SBSubscriptionModel * _Nullable sub, SBProfileStateModel * _Nullable state, NSString * _Nullable warning, NSError * _Nullable error))completion;
- (void)updateSubscriptionID:(NSString * _Nullable)subID
                  completion:(void (^)(SBProfileStateModel * _Nullable state, NSString * _Nullable warning, NSError * _Nullable error))completion;
/// 一键更新全部订阅，返回逐条结果；单条失败不影响其他订阅。
- (void)updateAllSubscriptionsWithCompletion:(void (^)(NSArray<SBSubscriptionUpdateResultModel *> * _Nullable results, SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error))completion;
- (void)deleteSubscriptionID:(NSString *)subID
                  completion:(void (^)(SBProfileStateModel * _Nullable state, NSError * _Nullable error))completion;

- (void)inspectScanContent:(NSString *)content
                completion:(void (^)(SBScanInspectResultModel * _Nullable result, NSError * _Nullable error))completion;

- (void)fetchRoutingWithCompletion:(void (^)(NSArray<SBRoutingRuleModel *> * _Nullable rules, NSArray<SBRulePresetModel *> * _Nullable presets, SBRoutingResourceStatusModel * _Nullable resources, SBProfileStateModel * _Nullable state, NSError * _Nullable error))completion;
- (void)saveRoutingRules:(NSArray<SBRoutingRuleModel *> * _Nullable)rules
                   reset:(BOOL)reset
        restartIfRunning:(BOOL)restart
              completion:(void (^)(NSArray<SBRoutingRuleModel *> * _Nullable rules, SBRoutingResourceStatusModel * _Nullable resources, SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error))completion;
- (void)updateRoutingResourcesWithCompletion:(void (^)(SBRoutingResourceStatusModel * _Nullable resources, SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error))completion;

@end

NS_ASSUME_NONNULL_END
