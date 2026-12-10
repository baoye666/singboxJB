#import <Foundation/Foundation.h>
#import "SBModels.h"

NS_ASSUME_NONNULL_BEGIN

@interface SBDaemonClient : NSObject

+ (instancetype)sharedClient;

- (void)fetchStatus:(void (^)(SBStatusModel * _Nullable status, NSError * _Nullable error))completion;
- (void)fetchTrafficWithCompletion:(void (^)(SBTrafficModel * _Nullable traffic, NSError * _Nullable error))completion;
- (void)startServiceForce:(BOOL)force
               completion:(void (^)(SBStatusModel * _Nullable status, NSArray<NSString *> * _Nullable conflictInterfaces, NSError * _Nullable error))completion;
- (void)stopServiceWithCompletion:(void (^)(SBStatusModel * _Nullable status, NSError * _Nullable error))completion;

- (void)fetchConfigWithCompletion:(void (^)(NSString * _Nullable configJSON, NSError * _Nullable error))completion;
- (void)saveConfig:(NSString *)configJSON completion:(void (^)(NSString * _Nullable savedJSON, NSError * _Nullable error))completion;
- (void)resetConfigWithCompletion:(void (^)(NSString * _Nullable savedJSON, NSError * _Nullable error))completion;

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

- (void)saveSubscriptionID:(NSString * _Nullable)subID
                      name:(NSString *)name
                       url:(NSString *)url
                  fetchNow:(BOOL)fetchNow
                completion:(void (^)(SBSubscriptionModel * _Nullable sub, SBProfileStateModel * _Nullable state, NSString * _Nullable warning, NSError * _Nullable error))completion;
- (void)updateSubscriptionID:(NSString * _Nullable)subID
                  completion:(void (^)(SBProfileStateModel * _Nullable state, NSString * _Nullable warning, NSError * _Nullable error))completion;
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
