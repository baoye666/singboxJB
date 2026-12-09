#import <Foundation/Foundation.h>

NS_ASSUME_NONNULL_BEGIN

@interface SBStatusModel : NSObject
@property (nonatomic, assign) BOOL daemonOK;
@property (nonatomic, assign) BOOL running;
@property (nonatomic, assign) NSInteger pid;
@property (nonatomic, assign) int64_t uptimeSec;
@property (nonatomic, copy) NSString *activeTunName;
@property (nonatomic, copy) NSArray<NSString *> *externalVPNInterfaces;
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

@interface SBDaemonClient : NSObject

+ (instancetype)sharedClient;

- (void)fetchStatus:(void (^)(SBStatusModel * _Nullable status, NSError * _Nullable error))completion;
- (void)startServiceWithCompletion:(void (^)(SBStatusModel * _Nullable status, NSError * _Nullable error))completion;
- (void)startServiceForce:(BOOL)force
               completion:(void (^)(SBStatusModel * _Nullable status, NSArray<NSString *> * _Nullable conflictInterfaces, NSError * _Nullable error))completion;
- (void)stopServiceWithCompletion:(void (^)(SBStatusModel * _Nullable status, NSError * _Nullable error))completion;

- (void)fetchConfigWithCompletion:(void (^)(NSString * _Nullable configJSON, NSError * _Nullable error))completion;
- (void)saveConfig:(NSString *)configJSON completion:(void (^)(NSString * _Nullable savedJSON, NSError * _Nullable error))completion;
- (void)resetConfigWithCompletion:(void (^)(NSString * _Nullable savedJSON, NSError * _Nullable error))completion;

- (void)fetchLogsSince:(uint64_t)sinceSeq
            completion:(void (^)(NSArray<SBLogEntryModel *> * _Nullable entries, uint64_t nextSeq, BOOL truncated, NSError * _Nullable error))completion;
- (void)clearLogsWithCompletion:(void (^)(NSError * _Nullable error))completion;

@end

NS_ASSUME_NONNULL_END
