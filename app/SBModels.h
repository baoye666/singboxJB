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

@interface SBProfileStateModel : NSObject
@property (nonatomic, copy) NSString *mode;
@property (nonatomic, copy) NSString *selectedNodeID;
@property (nonatomic, copy) NSArray<SBSubscriptionModel *> *subscriptions;
@property (nonatomic, copy) NSArray<SBNodeModel *> *nodes;
+ (instancetype)fromDictionary:(NSDictionary *)dict;
@end

NS_ASSUME_NONNULL_END
