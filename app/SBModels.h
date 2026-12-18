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
@property (nonatomic, copy) NSString *lastNetworkResetAt;
@property (nonatomic, copy) NSString *lastNetworkResetKind;
@property (nonatomic, copy) NSString *lastNetworkResetReason;
@property (nonatomic, copy) NSString *lastNetworkResetError;
@property (nonatomic, assign) BOOL mixedEnabled;
@property (nonatomic, copy) NSString *mixedListen;
@property (nonatomic, assign) NSInteger mixedPort;
@property (nonatomic, assign) BOOL settingsRestartRequired;
/// 根据后端状态生成动态混合代理摘要（关闭时显示“Mixed 已关闭”）。
- (NSString *)mixedAddressText;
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

/// 单条活跃连接（/api/connections）。不包含源地址、进程路径等敏感字段。
@interface SBConnectionModel : NSObject
@property (nonatomic, copy) NSString *connectionID;
@property (nonatomic, copy) NSString *host;
@property (nonatomic, copy) NSString *destinationIP;
@property (nonatomic, assign) NSInteger destinationPort;
@property (nonatomic, copy) NSString *network;
@property (nonatomic, copy) NSString *rule;
@property (nonatomic, copy) NSString *ruleAction;
@property (nonatomic, copy) NSString *outbound;
@property (nonatomic, copy) NSString *outboundTag;
@property (nonatomic, copy) NSArray<NSString *> *chain;
@property (nonatomic, assign) int64_t uploadBytes;
@property (nonatomic, assign) int64_t downloadBytes;
@property (nonatomic, copy) NSString *startedAt;
@property (nonatomic, assign) int64_t durationMS;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
- (BOOL)isProxyConnection;
- (BOOL)isDirectConnection;
@end

/// /api/connections 快照：内核状态、流量与当前活跃连接。
@interface SBConnectionsSnapshotModel : NSObject
@property (nonatomic, assign) BOOL running;
@property (nonatomic, copy) NSString *activeNodeID;
@property (nonatomic, copy) NSString *activeNodeName;
@property (nonatomic, copy) NSString *activeNodeType;
@property (nonatomic, strong) SBTrafficModel *traffic;
@property (nonatomic, copy) NSString *connectionsError;
@property (nonatomic, copy) NSArray<SBConnectionModel *> *connections;
@property (nonatomic, copy) NSString *lastNetworkResetAt;
@property (nonatomic, copy) NSString *lastNetworkResetKind;
@property (nonatomic, copy) NSString *lastNetworkResetReason;
@property (nonatomic, copy) NSString *lastNetworkResetError;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

@interface SBLogEntryModel : NSObject
@property (nonatomic, assign) uint64_t seq;
@property (nonatomic, copy) NSString *timestamp;
@property (nonatomic, copy) NSString *level;
@property (nonatomic, copy) NSString *message;
@end

/// 订阅响应头 subscription-userinfo 的可选流量/到期信息（单位：字节、Unix 秒）。
@interface SBSubscriptionUserInfoModel : NSObject
@property (nonatomic, assign) int64_t upload;
@property (nonatomic, assign) int64_t download;
@property (nonatomic, assign) int64_t total;
@property (nonatomic, assign) int64_t expire;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
- (int64_t)usedBytes;
- (BOOL)hasTrafficInfo;
@end

@interface SBSubscriptionModel : NSObject
@property (nonatomic, copy) NSString *subID;
@property (nonatomic, copy) NSString *name;
@property (nonatomic, copy) NSString *url;
@property (nonatomic, copy) NSString *updatedAt;
@property (nonatomic, assign) NSInteger nodeCount;
@property (nonatomic, copy) NSString *lastError;
@property (nonatomic, strong, nullable) SBSubscriptionUserInfoModel *userInfo;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

/// 批量/单条订阅更新结果（POST /api/subscriptions/update）。
@interface SBSubscriptionUpdateResultModel : NSObject
@property (nonatomic, copy) NSString *subID;
@property (nonatomic, copy) NSString *name;
@property (nonatomic, assign) BOOL ok;
@property (nonatomic, assign) NSInteger nodeCount;
@property (nonatomic, assign) BOOL selectionChanged;
@property (nonatomic, copy) NSString *warning;
@property (nonatomic, copy) NSString *errorMessage;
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

/// 异步测速任务快照（/api/nodes/ping/jobs）。
@interface SBNodePingJobModel : NSObject
@property (nonatomic, copy) NSString *jobID;
@property (nonatomic, copy) NSString *status;
@property (nonatomic, assign) NSInteger total;
@property (nonatomic, assign) NSInteger done;
@property (nonatomic, copy) NSDictionary<NSString *, NSDictionary *> *results;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
- (BOOL)isRunning;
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

/// /api/settings 返回的后端设置项（v0.3.9）。
@interface SBSettingsModel : NSObject
@property (nonatomic, assign) NSInteger version;
@property (nonatomic, assign) NSInteger mtu;
@property (nonatomic, copy) NSString *logLevel;
@property (nonatomic, assign) BOOL bypassLAN;
@property (nonatomic, assign) BOOL sniffEnabled;
@property (nonatomic, copy) NSString *ipv6Mode;
@property (nonatomic, copy) NSString *localDNS;
@property (nonatomic, copy) NSString *remoteDNS;
@property (nonatomic, assign) BOOL fakeIPEnabled;
@property (nonatomic, assign) BOOL networkSelfHeal;
@property (nonatomic, assign) NSInteger pingConcurrency;
@property (nonatomic, assign) BOOL mixedEnabled;
@property (nonatomic, assign) NSInteger mixedPort;
@property (nonatomic, assign) BOOL mixedAllowLAN;
@property (nonatomic, assign) BOOL subscriptionAutoRefresh;
@property (nonatomic, assign) NSInteger subscriptionRefreshIntervalHours;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
- (NSDictionary *)dictionaryRepresentation;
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
