#import <Foundation/Foundation.h>

NS_ASSUME_NONNULL_BEGIN

@interface SBStatusModel : NSObject
@property (nonatomic, assign) BOOL daemonOK;
@property (nonatomic, assign) BOOL running;
@property (nonatomic, assign) NSInteger pid;
@property (nonatomic, assign) int64_t uptimeSec;
@property (nonatomic, copy) NSString *activeTunName;
@property (nonatomic, copy) NSArray<NSString *> *externalVPNInterfaces;
@property (nonatomic, copy) NSString *mode;
@property (nonatomic, copy) NSString *selectedNodeID;
@property (nonatomic, copy) NSString *selectedNodeName;
@property (nonatomic, copy) NSString *selectedNodeType;
@property (nonatomic, copy) NSString *lastError;
@property (nonatomic, copy) NSString *configPath;
@property (nonatomic, copy) NSString *logPath;
@end

/// 单条流量通道的速率与累计值，单位均为字节。
@interface SBTrackStatModel : NSObject
@property (nonatomic, assign) int64_t upSpeed;
@property (nonatomic, assign) int64_t downSpeed;
@property (nonatomic, assign) int64_t upTotal;
@property (nonatomic, assign) int64_t downTotal;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

/// /api/traffic 的解析结果：代理/直连通道 + 各节点累计代理流量。
@interface SBTrafficModel : NSObject
@property (nonatomic, assign) BOOL running;
@property (nonatomic, copy) NSString *activeNodeID;
@property (nonatomic, copy) NSString *activeNodeName;
@property (nonatomic, strong) SBTrackStatModel *proxy;
@property (nonatomic, strong) SBTrackStatModel *direct;
@property (nonatomic, copy) NSDictionary<NSString *, SBTrackStatModel *> *nodes;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

@interface SBLogEntryModel : NSObject
@property (nonatomic, assign) uint64_t seq;
@property (nonatomic, copy) NSString *timestamp;
@property (nonatomic, copy) NSString *level;
@property (nonatomic, copy) NSString *message;
@end

@interface SBSubscriptionModel : NSObject
@property (nonatomic, copy) NSString *subID;
@property (nonatomic, copy) NSString *name;
@property (nonatomic, copy) NSString *url;
@property (nonatomic, copy) NSString *updatedAt;
@property (nonatomic, assign) NSInteger nodeCount;
@property (nonatomic, copy) NSString *lastError;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

@interface SBNodeModel : NSObject
@property (nonatomic, copy) NSString *nodeID;
@property (nonatomic, copy) NSString *subID;
@property (nonatomic, copy) NSString *groupName;
@property (nonatomic, copy) NSString *name;
@property (nonatomic, copy) NSString *type;
@property (nonatomic, copy) NSString *server;
@property (nonatomic, assign) NSInteger port;
@property (nonatomic, copy) NSString *rawURI;
@property (nonatomic, copy) NSString *outboundJSON;
@property (nonatomic, assign) NSInteger latencyMs;
@property (nonatomic, copy) NSString *latencyError;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

@interface SBRoutingRuleModel : NSObject
@property (nonatomic, copy) NSString *ruleID;
@property (nonatomic, assign) BOOL enabled;
@property (nonatomic, copy) NSString *matchType;
@property (nonatomic, copy) NSString *value;
@property (nonatomic, copy) NSString *action;
@property (nonatomic, copy) NSString *note;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
- (NSDictionary *)toDictionary;
@end

@interface SBRulePresetModel : NSObject
@property (nonatomic, copy) NSString *matchType;
@property (nonatomic, copy) NSString *value;
@property (nonatomic, copy) NSString *action;
@property (nonatomic, copy) NSString *label;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

@interface SBRoutingResourceStatusModel : NSObject
@property (nonatomic, copy) NSString *source;
@property (nonatomic, assign) BOOL ready;
@property (nonatomic, copy) NSString *updatedAt;
@property (nonatomic, assign) BOOL geositeCached;
@property (nonatomic, assign) int64_t geositeBytes;
@property (nonatomic, assign) BOOL geoipCached;
@property (nonatomic, assign) int64_t geoipBytes;
@property (nonatomic, assign) int64_t totalSRSBytes;
@property (nonatomic, copy) NSArray<NSDictionary *> *compiledSets;
@property (nonatomic, copy) NSArray<NSString *> *missingSets;
@property (nonatomic, copy) NSString *lastError;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

@interface SBScanInspectResultModel : NSObject
@property (nonatomic, copy) NSString *kind;
@property (nonatomic, assign) BOOL ambiguous;
@property (nonatomic, copy) NSString *summary;
@property (nonatomic, copy) NSArray<SBNodeModel *> *nodes;
@property (nonatomic, copy) NSString *subscriptionURL;
@property (nonatomic, copy) NSString *suggestedName;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

@interface SBProfileStateModel : NSObject
@property (nonatomic, copy) NSString *mode;
@property (nonatomic, copy) NSString *selectedNodeID;
@property (nonatomic, copy) NSArray<SBSubscriptionModel *> *subscriptions;
@property (nonatomic, copy) NSArray<SBNodeModel *> *nodes;
@property (nonatomic, copy) NSArray<SBRoutingRuleModel *> *routingRules;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

NS_ASSUME_NONNULL_END
