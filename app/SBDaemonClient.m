#import "SBDaemonClient.h"

static NSString *const kDaemonBaseURL = @"http://127.0.0.1:19099";
NSString * const SBDaemonErrorFieldKey = @"SingBoxJBField";

@interface SBDaemonClient ()
@property (nonatomic, strong) NSURLSession *session;
- (SBSettingsModel *)settingsFromJSON:(NSDictionary *)json restartRequired:(BOOL *)restartRequired;
@end

@implementation SBDaemonClient

+ (instancetype)sharedClient {
	static SBDaemonClient *instance = nil;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		instance = [[SBDaemonClient alloc] init];
	});
	return instance;
}

- (instancetype)init {
	self = [super init];
	if (self) {
		NSURLSessionConfiguration *cfg = [NSURLSessionConfiguration ephemeralSessionConfiguration];
		cfg.timeoutIntervalForRequest = 120.0;
		cfg.timeoutIntervalForResource = 150.0;
		_session = [NSURLSession sessionWithConfiguration:cfg];
	}
	return self;
}

- (NSURLSessionDataTask * _Nullable)requestPath:(NSString *)path
                                        method:(NSString *)method
                                      jsonBody:(NSDictionary * _Nullable)bodyDict
                                       timeout:(NSTimeInterval)timeout
                                    completion:(void (^)(NSDictionary * _Nullable json, NSError * _Nullable error))completion {
	NSURL *url = [NSURL URLWithString:[kDaemonBaseURL stringByAppendingString:path]];
	NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:url
	                                                 cachePolicy:NSURLRequestReloadIgnoringLocalCacheData
	                                             timeoutInterval:timeout];
	req.HTTPMethod = method;
	if (bodyDict != nil) {
		NSError *encodeErr = nil;
		NSData *data = [NSJSONSerialization dataWithJSONObject:bodyDict options:0 error:&encodeErr];
		if (encodeErr) {
			dispatch_async(dispatch_get_main_queue(), ^{
				completion(nil, encodeErr);
			});
			return nil;
		}
		req.HTTPBody = data;
		[req setValue:@"application/json" forHTTPHeaderField:@"Content-Type"];
	}

	NSURLSessionDataTask *task = [self.session dataTaskWithRequest:req
	                                             completionHandler:^(NSData * _Nullable data, NSURLResponse * _Nullable response, NSError * _Nullable error) {
		if (error) {
			dispatch_async(dispatch_get_main_queue(), ^{
				completion(nil, error);
			});
			return;
		}

		NSHTTPURLResponse *httpResp = (NSHTTPURLResponse *)response;
		NSDictionary *dict = nil;
		NSError *parseErr = nil;
		if (data.length > 0) {
			id obj = [NSJSONSerialization JSONObjectWithData:data options:0 error:&parseErr];
			if ([obj isKindOfClass:[NSDictionary class]]) {
				dict = (NSDictionary *)obj;
			}
		}

		if (httpResp.statusCode >= 400) {
			NSString *msg = dict[@"error"];
			if (![msg isKindOfClass:[NSString class]] || msg.length == 0) {
				msg = [NSString stringWithFormat:@"HTTP %ld", (long)httpResp.statusCode];
			}
			NSMutableDictionary *userInfo = [NSMutableDictionary dictionary];
			userInfo[NSLocalizedDescriptionKey] = msg;
			NSString *field = [dict[@"field"] isKindOfClass:[NSString class]] ? dict[@"field"] : nil;
			if (field.length > 0) {
				userInfo[SBDaemonErrorFieldKey] = field;
			}
			NSError *apiErr = [NSError errorWithDomain:@"SingBoxJB"
			                                      code:httpResp.statusCode
			                                  userInfo:userInfo];
			dispatch_async(dispatch_get_main_queue(), ^{
				completion(dict, apiErr);
			});
			return;
		}

		if (parseErr && data.length > 0) {
			dispatch_async(dispatch_get_main_queue(), ^{
				completion(nil, parseErr);
			});
			return;
		}

		dispatch_async(dispatch_get_main_queue(), ^{
			completion(dict, nil);
		});
	}];
	[task resume];
	return task;
}

- (SBStatusModel *)statusFromDict:(NSDictionary *)dict {
	SBStatusModel *model = [[SBStatusModel alloc] init];
	model.daemonOK = [dict[@"daemon_ok"] boolValue];
	model.running = [dict[@"running"] boolValue];
	model.pid = [dict[@"pid"] integerValue];
	model.uptimeSec = [dict[@"uptime_sec"] longLongValue];
	model.activeTunName = [dict[@"active_tun_name"] isKindOfClass:[NSString class]] ? dict[@"active_tun_name"] : @"";
	model.externalVPNInterfaces = [dict[@"external_vpn_interfaces"] isKindOfClass:[NSArray class]] ? dict[@"external_vpn_interfaces"] : @[];
	model.mode = [dict[@"mode"] isKindOfClass:[NSString class]] ? dict[@"mode"] : @"direct";
	model.selectedNodeID = [dict[@"selected_node_id"] isKindOfClass:[NSString class]] ? dict[@"selected_node_id"] : @"";
	model.selectedNodeName = [dict[@"selected_node_name"] isKindOfClass:[NSString class]] ? dict[@"selected_node_name"] : @"";
	model.selectedNodeType = [dict[@"selected_node_type"] isKindOfClass:[NSString class]] ? dict[@"selected_node_type"] : @"";
	model.lastError = [dict[@"last_error"] isKindOfClass:[NSString class]] ? dict[@"last_error"] : @"";
	model.configPath = [dict[@"config_path"] isKindOfClass:[NSString class]] ? dict[@"config_path"] : @"";
	model.logPath = [dict[@"log_path"] isKindOfClass:[NSString class]] ? dict[@"log_path"] : @"";
	model.lastNetworkResetAt = [dict[@"last_network_reset_at"] isKindOfClass:[NSString class]] ? dict[@"last_network_reset_at"] : @"";
	model.lastNetworkResetKind = [dict[@"last_network_reset_kind"] isKindOfClass:[NSString class]] ? dict[@"last_network_reset_kind"] : @"";
	model.lastNetworkResetReason = [dict[@"last_network_reset_reason"] isKindOfClass:[NSString class]] ? dict[@"last_network_reset_reason"] : @"";
	model.lastNetworkResetError = [dict[@"last_network_reset_error"] isKindOfClass:[NSString class]] ? dict[@"last_network_reset_error"] : @"";
	model.mixedEnabled = [dict[@"mixed_enabled"] boolValue];
	model.mixedListen = [dict[@"mixed_listen"] isKindOfClass:[NSString class]] ? dict[@"mixed_listen"] : @"";
	model.mixedPort = [dict[@"mixed_port"] integerValue];
	model.settingsRestartRequired = [dict[@"settings_restart_required"] boolValue];
	return model;
}

- (void)fetchStatus:(void (^)(SBStatusModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/status" method:@"GET" jsonBody:nil timeout:3.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, error);
			return;
		}
		completion([self statusFromDict:json], nil);
	}];
}

- (void)fetchTrafficWithCompletion:(void (^)(SBTrafficModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/traffic" method:@"GET" jsonBody:nil timeout:2.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, error);
			return;
		}
		completion([SBTrafficModel fromDictionary:json], nil);
	}];
}

- (NSURLSessionDataTask * _Nullable)fetchConnectionsWithCompletion:(void (^)(SBConnectionsSnapshotModel * _Nullable, NSError * _Nullable))completion {
	return [self requestPath:@"/api/connections" method:@"GET" jsonBody:nil timeout:4.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, error);
			return;
		}
		completion([SBConnectionsSnapshotModel fromDictionary:json], nil);
	}];
}

- (NSURLSessionDataTask * _Nullable)disconnectConnectionWithID:(NSString *)connectionID
                                                   completion:(void (^)(BOOL, NSError * _Nullable))completion {
	if (connectionID.length == 0) {
		NSError *err = [NSError errorWithDomain:@"SingBoxJB"
		                                   code:-1
		                               userInfo:@{NSLocalizedDescriptionKey: @"无效的连接 id"}];
		dispatch_async(dispatch_get_main_queue(), ^{
			completion(NO, err);
		});
		return nil;
	}
	NSString *encoded = [connectionID stringByAddingPercentEncodingWithAllowedCharacters:[NSCharacterSet URLPathAllowedCharacterSet]] ?: @"";
	NSString *path = [NSString stringWithFormat:@"/api/connections/%@", encoded];
	return [self requestPath:path method:@"DELETE" jsonBody:nil timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error) {
			completion(NO, error);
			return;
		}
		completion([json[@"ok"] boolValue], nil);
	}];
}

- (NSURLSessionDataTask * _Nullable)disconnectAllConnectionsWithCompletion:(void (^)(BOOL, NSError * _Nullable))completion {
	return [self requestPath:@"/api/connections" method:@"DELETE" jsonBody:nil timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error) {
			completion(NO, error);
			return;
		}
		completion([json[@"ok"] boolValue], nil);
	}];
}

- (void)startServiceForce:(BOOL)force
               completion:(void (^)(SBStatusModel * _Nullable, NSArray<NSString *> * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/start" method:@"POST" jsonBody:@{@"force": @(force)} timeout:15.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBStatusModel *status = [json[@"status"] isKindOfClass:[NSDictionary class]]
			? [self statusFromDict:json[@"status"]]
			: (json ? [self statusFromDict:json] : nil);
		NSArray<NSString *> *conflicts = [json[@"interfaces"] isKindOfClass:[NSArray class]] ? json[@"interfaces"] : nil;
		completion(status, conflicts, error);
	}];
}

- (void)stopServiceWithCompletion:(void (^)(SBStatusModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/stop" method:@"POST" jsonBody:@{} timeout:15.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBStatusModel *status = json ? [self statusFromDict:json] : nil;
		completion(status, error);
	}];
}

- (NSURLSessionDataTask * _Nullable)resetNetworkWithCompletion:(void (^)(SBStatusModel * _Nullable, NSError * _Nullable))completion {
	return [self requestPath:@"/api/network/reset" method:@"POST" jsonBody:@{} timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBStatusModel *status = nil;
		if ([json[@"status"] isKindOfClass:[NSDictionary class]]) {
			status = [self statusFromDict:json[@"status"]];
		} else if ([json isKindOfClass:[NSDictionary class]] && json[@"daemon_ok"] != nil) {
			status = [self statusFromDict:json];
		}
		completion(status, error);
	}];
}

- (void)fetchConfigWithCompletion:(void (^)(NSString * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/config" method:@"GET" jsonBody:nil timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, error);
			return;
		}
		NSString *cfg = [json[@"config"] isKindOfClass:[NSString class]] ? json[@"config"] : @"";
		completion(cfg, nil);
	}];
}

- (void)saveConfig:(NSString *)configJSON completion:(void (^)(NSString * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/config" method:@"POST" jsonBody:@{@"config": configJSON ?: @""} timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, error);
			return;
		}
		NSString *cfg = [json[@"config"] isKindOfClass:[NSString class]] ? json[@"config"] : @"";
		completion(cfg, nil);
	}];
}

- (void)resetConfigWithCompletion:(void (^)(NSString * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/config/reset" method:@"POST" jsonBody:@{} timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, error);
			return;
		}
		NSString *cfg = [json[@"config"] isKindOfClass:[NSString class]] ? json[@"config"] : @"";
		completion(cfg, nil);
	}];
}

- (SBSettingsModel *)settingsFromJSON:(NSDictionary *)json restartRequired:(BOOL *)restartRequired {
	NSDictionary *settingsDict = [json[@"settings"] isKindOfClass:[NSDictionary class]] ? json[@"settings"] : json;
	if (restartRequired) {
		*restartRequired = [json[@"restart_required"] boolValue];
	}
	return [SBSettingsModel fromDictionary:settingsDict];
}

- (void)fetchSettingsWithCompletion:(void (^)(SBSettingsModel * _Nullable, BOOL, NSError * _Nullable))completion {
	[self requestPath:@"/api/settings" method:@"GET" jsonBody:nil timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, NO, error);
			return;
		}
		BOOL restartRequired = NO;
		SBSettingsModel *settings = [self settingsFromJSON:json restartRequired:&restartRequired];
		completion(settings, restartRequired, nil);
	}];
}

- (void)saveSettings:(SBSettingsModel *)settings
         completion:(void (^)(SBSettingsModel * _Nullable, BOOL, NSError * _Nullable))completion {
	NSDictionary *body = [settings dictionaryRepresentation];
	[self requestPath:@"/api/settings" method:@"PUT" jsonBody:body timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, NO, error);
			return;
		}
		BOOL restartRequired = NO;
		SBSettingsModel *saved = [self settingsFromJSON:json restartRequired:&restartRequired];
		completion(saved, restartRequired, nil);
	}];
}

- (void)resetSettingsWithCompletion:(void (^)(SBSettingsModel * _Nullable, BOOL, NSError * _Nullable))completion {
	[self requestPath:@"/api/settings/reset" method:@"POST" jsonBody:@{} timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, NO, error);
			return;
		}
		BOOL restartRequired = NO;
		SBSettingsModel *reset = [self settingsFromJSON:json restartRequired:&restartRequired];
		completion(reset, restartRequired, nil);
	}];
}

- (void)fetchLogsSince:(uint64_t)sinceSeq
            completion:(void (^)(NSArray<SBLogEntryModel *> * _Nullable, uint64_t, BOOL, NSError * _Nullable))completion {
	NSString *path = [NSString stringWithFormat:@"/api/logs?since=%llu&limit=400", sinceSeq];
	[self requestPath:path method:@"GET" jsonBody:nil timeout:3.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, sinceSeq, NO, error);
			return;
		}
		NSArray *rawEntries = [json[@"entries"] isKindOfClass:[NSArray class]] ? json[@"entries"] : @[];
		NSMutableArray<SBLogEntryModel *> *entries = [NSMutableArray arrayWithCapacity:rawEntries.count];
		for (id item in rawEntries) {
			if (![item isKindOfClass:[NSDictionary class]]) {
				continue;
			}
			NSDictionary *d = (NSDictionary *)item;
			SBLogEntryModel *entry = [[SBLogEntryModel alloc] init];
			entry.seq = [d[@"seq"] unsignedLongLongValue];
			entry.timestamp = [d[@"timestamp"] isKindOfClass:[NSString class]] ? d[@"timestamp"] : @"";
			entry.level = [d[@"level"] isKindOfClass:[NSString class]] ? d[@"level"] : @"info";
			entry.message = [d[@"message"] isKindOfClass:[NSString class]] ? d[@"message"] : @"";
			[entries addObject:entry];
		}
		uint64_t nextSeq = [json[@"next_seq"] unsignedLongLongValue];
		BOOL truncated = [json[@"truncated"] boolValue];
		completion(entries, nextSeq, truncated, nil);
	}];
}

- (void)clearLogsWithCompletion:(void (^)(NSError * _Nullable))completion {
	[self requestPath:@"/api/logs/clear" method:@"POST" jsonBody:@{} timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		completion(error);
	}];
}

- (void)fetchProfilesWithCompletion:(void (^)(SBProfileStateModel * _Nullable, SBStatusModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/profiles" method:@"GET" jsonBody:nil timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, nil, error);
			return;
		}
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		SBStatusModel *status = [json[@"status"] isKindOfClass:[NSDictionary class]] ? [self statusFromDict:json[@"status"]] : nil;
		completion(state, status, nil);
	}];
}

- (void)importNodesContent:(NSString *)content
                completion:(void (^)(NSInteger, SBProfileStateModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/nodes/import" method:@"POST" jsonBody:@{@"content": content ?: @""} timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(0, nil, error);
			return;
		}
		NSInteger addedCount = [json[@"added_count"] integerValue];
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		completion(addedCount, state, nil);
	}];
}

- (void)deleteNodeWithID:(NSString *)nodeID
              completion:(void (^)(SBProfileStateModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/nodes/delete" method:@"POST" jsonBody:@{@"id": nodeID ?: @""} timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		completion(state, error);
	}];
}

- (void)selectMode:(NSString * _Nullable)mode
            nodeID:(NSString * _Nullable)nodeID
  restartIfRunning:(BOOL)restart
        completion:(void (^)(SBProfileStateModel * _Nullable, SBStatusModel * _Nullable, NSError * _Nullable))completion {
	NSMutableDictionary *body = [NSMutableDictionary dictionary];
	if (mode.length > 0) {
		body[@"mode"] = mode;
	}
	if (nodeID.length > 0) {
		body[@"node_id"] = nodeID;
	}
	body[@"restart_if_running"] = @(restart);
	[self requestPath:@"/api/selection" method:@"POST" jsonBody:body timeout:15.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		SBStatusModel *status = [json[@"status"] isKindOfClass:[NSDictionary class]] ? [self statusFromDict:json[@"status"]] : nil;
		completion(state, status, error);
	}];
}

- (void)pingNodes:(NSArray<NSString *> * _Nullable)nodeIDs
       completion:(void (^)(SBProfileStateModel * _Nullable, NSError * _Nullable))completion {
	NSDictionary *body = nodeIDs ? @{@"node_ids": nodeIDs} : @{};
	[self requestPath:@"/api/nodes/ping" method:@"POST" jsonBody:body timeout:25.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		completion(state, error);
	}];
}

- (SBNodePingJobModel *)pingJobFromJSON:(NSDictionary * _Nullable)json {
	NSDictionary *jobDict = [json[@"job"] isKindOfClass:[NSDictionary class]] ? json[@"job"] : nil;
	return jobDict ? [SBNodePingJobModel fromDictionary:jobDict] : nil;
}

- (NSError *)invalidPingJobResponseError {
	return [NSError errorWithDomain:@"SingBoxJB"
	                           code:-1
	                       userInfo:@{NSLocalizedDescriptionKey: @"测速服务响应格式异常"}];
}

- (void)startPingJobWithNodeIDs:(NSArray<NSString *> *)nodeIDs
                     completion:(void (^)(SBNodePingJobModel * _Nullable, BOOL, NSError * _Nullable))completion {
	NSDictionary *body = @{@"node_ids": nodeIDs ?: @[]};
	[self requestPath:@"/api/nodes/ping/jobs" method:@"POST" jsonBody:body timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBNodePingJobModel *job = [self pingJobFromJSON:json];
		if (error) {
			if (error.code == 409 && job != nil) {
				completion(job, YES, nil);
				return;
			}
			completion(job, NO, error);
			return;
		}
		if (!job) {
			completion(nil, NO, [self invalidPingJobResponseError]);
			return;
		}
		completion(job, NO, nil);
	}];
}

- (void)fetchPingJobWithID:(NSString *)jobID
                completion:(void (^)(SBNodePingJobModel * _Nullable, NSError * _Nullable))completion {
	NSString *encoded = [jobID stringByAddingPercentEncodingWithAllowedCharacters:[NSCharacterSet URLPathAllowedCharacterSet]] ?: @"";
	NSString *path = [NSString stringWithFormat:@"/api/nodes/ping/jobs/%@", encoded];
	[self requestPath:path method:@"GET" jsonBody:nil timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error) {
			completion(nil, error);
			return;
		}
		SBNodePingJobModel *job = [self pingJobFromJSON:json];
		if (!job) {
			completion(nil, [self invalidPingJobResponseError]);
			return;
		}
		completion(job, nil);
	}];
}

- (void)cancelPingJobWithID:(NSString *)jobID
                 completion:(void (^)(SBNodePingJobModel * _Nullable, NSError * _Nullable))completion {
	NSString *encoded = [jobID stringByAddingPercentEncodingWithAllowedCharacters:[NSCharacterSet URLPathAllowedCharacterSet]] ?: @"";
	NSString *path = [NSString stringWithFormat:@"/api/nodes/ping/jobs/%@/cancel", encoded];
	[self requestPath:path method:@"POST" jsonBody:@{} timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error) {
			completion(nil, error);
			return;
		}
		SBNodePingJobModel *job = [self pingJobFromJSON:json];
		if (!job) {
			completion(nil, [self invalidPingJobResponseError]);
			return;
		}
		completion(job, nil);
	}];
}

- (void)fetchManualNodeDetailWithID:(NSString *)nodeID
                         completion:(void (^)(SBNodeModel * _Nullable node, NSDictionary * _Nullable fields, BOOL editable, NSArray<NSString *> * _Nullable unsupportedFields, NSError * _Nullable error))completion {
	NSString *encoded = [nodeID stringByAddingPercentEncodingWithAllowedCharacters:[NSCharacterSet URLQueryAllowedCharacterSet]] ?: @"";
	NSString *path = [NSString stringWithFormat:@"/api/nodes/manual/detail?id=%@", encoded];
	[self requestPath:path method:@"GET" jsonBody:nil timeout:5.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, nil, NO, nil, error);
			return;
		}
		NSDictionary *nodeDict = [json[@"node"] isKindOfClass:[NSDictionary class]] ? json[@"node"] : nil;
		NSDictionary *fields = [json[@"fields"] isKindOfClass:[NSDictionary class]] ? json[@"fields"] : @{};
		SBNodeModel *node = nodeDict ? [SBNodeModel fromDictionary:nodeDict] : nil;
		// 兼容不返回 editable 的旧守护进程：缺省视为可编辑。
		BOOL editable = json[@"editable"] != nil ? [json[@"editable"] boolValue] : YES;
		NSMutableArray<NSString *> *unsupported = [NSMutableArray array];
		id rawUnsupported = json[@"unsupported_fields"];
		if ([rawUnsupported isKindOfClass:[NSArray class]]) {
			for (id item in (NSArray *)rawUnsupported) {
				if ([item isKindOfClass:[NSString class]]) {
					[unsupported addObject:item];
				}
			}
		}
		completion(node, fields, editable, unsupported, nil);
	}];
}

- (void)saveManualNodeWithID:(NSString * _Nullable)nodeID
                        type:(NSString *)type
                        name:(NSString *)name
                      server:(NSString *)server
                        port:(NSInteger)port
                      fields:(NSDictionary *)fields
                  completion:(void (^)(SBProfileStateModel * _Nullable state, BOOL saved, BOOL restarted, NSString * _Nullable warning, NSError * _Nullable error))completion {
	NSMutableDictionary *body = [NSMutableDictionary dictionary];
	body[@"id"] = nodeID ?: @"";
	body[@"type"] = type ?: @"";
	body[@"name"] = name ?: @"";
	body[@"server"] = server ?: @"";
	body[@"port"] = @(port);
	body[@"fields"] = fields ?: @{};
	[self requestPath:@"/api/nodes/manual/save" method:@"POST" jsonBody:body timeout:20.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		BOOL saved = [json[@"saved"] boolValue];
		BOOL restarted = [json[@"restarted"] boolValue];
		NSString *warning = [json[@"warning"] isKindOfClass:[NSString class]] && ((NSString *)json[@"warning"]).length > 0 ? json[@"warning"] : nil;
		completion(state, saved, restarted, warning, error);
	}];
}

- (void)cloneNodeWithID:(NSString *)nodeID
             completion:(void (^)(SBNodeModel * _Nullable, SBProfileStateModel * _Nullable, SBStatusModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/nodes/clone" method:@"POST" jsonBody:@{@"id": nodeID ?: @""} timeout:20.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		NSDictionary *nodeDict = [json[@"node"] isKindOfClass:[NSDictionary class]] ? json[@"node"] : nil;
		SBNodeModel *cloned = nodeDict ? [SBNodeModel fromDictionary:nodeDict] : nil;
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		SBStatusModel *status = [json[@"status"] isKindOfClass:[NSDictionary class]] ? [self statusFromDict:json[@"status"]] : nil;
		completion(cloned, state, status, error);
	}];
}

- (void)fetchNodeShareWithID:(NSString *)nodeID
                  completion:(void (^)(NSDictionary * _Nullable, NSError * _Nullable))completion {
	NSString *encoded = [nodeID stringByAddingPercentEncodingWithAllowedCharacters:[NSCharacterSet URLQueryAllowedCharacterSet]] ?: @"";
	NSString *path = [NSString stringWithFormat:@"/api/nodes/share?id=%@", encoded];
	[self requestPath:path method:@"GET" jsonBody:nil timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, error);
			return;
		}
		completion(json, nil);
	}];
}

- (void)saveSubscriptionID:(NSString * _Nullable)subID
                      name:(NSString *)name
                       url:(NSString *)url
                  fetchNow:(BOOL)fetchNow
                completion:(void (^)(SBSubscriptionModel * _Nullable, SBProfileStateModel * _Nullable, NSString * _Nullable, NSError * _Nullable))completion {
	NSDictionary *body = @{
		@"id": subID ?: @"",
		@"name": name ?: @"",
		@"url": url ?: @"",
		@"fetch_now": @(fetchNow),
	};
	[self requestPath:@"/api/subscriptions/save" method:@"POST" jsonBody:body timeout:25.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBSubscriptionModel *sub = [json[@"subscription"] isKindOfClass:[NSDictionary class]] ? [SBSubscriptionModel fromDictionary:json[@"subscription"]] : nil;
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		NSString *fetchWarn = [json[@"fetch_warning"] isKindOfClass:[NSString class]] && ((NSString *)json[@"fetch_warning"]).length > 0 ? json[@"fetch_warning"] : nil;
		NSString *successWarn = [json[@"warning"] isKindOfClass:[NSString class]] && ((NSString *)json[@"warning"]).length > 0 ? json[@"warning"] : nil;
		NSString *warn = fetchWarn.length > 0 ? fetchWarn : successWarn;
		completion(sub, state, warn, error);
	}];
}

- (void)updateSubscriptionID:(NSString * _Nullable)subID
                  completion:(void (^)(SBProfileStateModel * _Nullable, NSString * _Nullable, NSError * _Nullable))completion {
	NSDictionary *body = @{@"id": subID ?: @""};
	[self requestPath:@"/api/subscriptions/update" method:@"POST" jsonBody:body timeout:25.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		NSString *warn = [json[@"warning"] isKindOfClass:[NSString class]] && ((NSString *)json[@"warning"]).length > 0 ? json[@"warning"] : nil;
		completion(state, warn, error);
	}];
}

- (void)updateAllSubscriptionsWithCompletion:(void (^)(NSArray<SBSubscriptionUpdateResultModel *> * _Nullable, SBProfileStateModel * _Nullable, SBStatusModel * _Nullable, NSError * _Nullable))completion {
	NSDictionary *body = @{@"id": @""};
	[self requestPath:@"/api/subscriptions/update" method:@"POST" jsonBody:body timeout:75.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		NSMutableArray<SBSubscriptionUpdateResultModel *> *results = [NSMutableArray array];
		NSArray *rawResults = [json[@"results"] isKindOfClass:[NSArray class]] ? json[@"results"] : @[];
		for (id item in rawResults) {
			if ([item isKindOfClass:[NSDictionary class]]) {
				[results addObject:[SBSubscriptionUpdateResultModel fromDictionary:item]];
			}
		}
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		SBStatusModel *status = [json[@"status"] isKindOfClass:[NSDictionary class]] ? [self statusFromDict:json[@"status"]] : nil;
		completion(results, state, status, error);
	}];
}

- (void)deleteSubscriptionID:(NSString *)subID
                  completion:(void (^)(SBProfileStateModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/subscriptions/delete" method:@"POST" jsonBody:@{@"id": subID ?: @""} timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		completion(state, error);
	}];
}

- (void)inspectScanContent:(NSString *)content
                completion:(void (^)(SBScanInspectResultModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/import/inspect" method:@"POST" jsonBody:@{@"content": content ?: @""} timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, error);
			return;
		}
		completion([SBScanInspectResultModel fromDictionary:json], nil);
	}];
}

- (NSArray<SBRoutingRuleModel *> *)parseRulesFromArray:(id)raw {
	NSArray *arr = [raw isKindOfClass:[NSArray class]] ? raw : @[];
	NSMutableArray<SBRoutingRuleModel *> *out = [NSMutableArray arrayWithCapacity:arr.count];
	for (id item in arr) {
		if ([item isKindOfClass:[NSDictionary class]]) {
			[out addObject:[SBRoutingRuleModel fromDictionary:item]];
		}
	}
	return out;
}

- (void)fetchRoutingWithCompletion:(void (^)(NSArray<SBRoutingRuleModel *> * _Nullable, NSArray<SBRulePresetModel *> * _Nullable, SBRoutingResourceStatusModel * _Nullable, SBProfileStateModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/routing" method:@"GET" jsonBody:nil timeout:10.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		if (error || !json) {
			completion(nil, nil, nil, nil, error);
			return;
		}
		NSArray<SBRoutingRuleModel *> *rules = [self parseRulesFromArray:json[@"rules"]];
		NSArray *rawPresets = [json[@"presets"] isKindOfClass:[NSArray class]] ? json[@"presets"] : @[];
		NSMutableArray<SBRulePresetModel *> *presets = [NSMutableArray arrayWithCapacity:rawPresets.count];
		for (id item in rawPresets) {
			if ([item isKindOfClass:[NSDictionary class]]) {
				[presets addObject:[SBRulePresetModel fromDictionary:item]];
			}
		}
		SBRoutingResourceStatusModel *res = [json[@"resources"] isKindOfClass:[NSDictionary class]] ? [SBRoutingResourceStatusModel fromDictionary:json[@"resources"]] : nil;
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		completion(rules, presets, res, state, nil);
	}];
}

- (void)saveRoutingRules:(NSArray<SBRoutingRuleModel *> * _Nullable)rules
                   reset:(BOOL)reset
        restartIfRunning:(BOOL)restart
              completion:(void (^)(NSArray<SBRoutingRuleModel *> * _Nullable, SBRoutingResourceStatusModel * _Nullable, SBProfileStateModel * _Nullable, SBStatusModel * _Nullable, NSError * _Nullable))completion {
	NSMutableArray *serialized = [NSMutableArray array];
	for (SBRoutingRuleModel *r in rules) {
		[serialized addObject:[r toDictionary]];
	}
	NSDictionary *body = @{
		@"rules": serialized,
		@"reset": @(reset),
		@"restart_if_running": @(restart),
	};
	[self requestPath:@"/api/routing/save" method:@"POST" jsonBody:body timeout:30.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		NSArray<SBRoutingRuleModel *> *savedRules = [json[@"rules"] isKindOfClass:[NSArray class]] ? [self parseRulesFromArray:json[@"rules"]] : nil;
		SBRoutingResourceStatusModel *res = [json[@"resources"] isKindOfClass:[NSDictionary class]] ? [SBRoutingResourceStatusModel fromDictionary:json[@"resources"]] : nil;
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		SBStatusModel *status = [json[@"status"] isKindOfClass:[NSDictionary class]] ? [self statusFromDict:json[@"status"]] : nil;
		completion(savedRules, res, state, status, error);
	}];
}

- (void)updateRoutingResourcesWithCompletion:(void (^)(SBRoutingResourceStatusModel * _Nullable, SBProfileStateModel * _Nullable, SBStatusModel * _Nullable, NSError * _Nullable))completion {
	[self requestPath:@"/api/routing/update" method:@"POST" jsonBody:@{} timeout:120.0 completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		SBRoutingResourceStatusModel *res = [json[@"resources"] isKindOfClass:[NSDictionary class]] ? [SBRoutingResourceStatusModel fromDictionary:json[@"resources"]] : nil;
		SBProfileStateModel *state = [json[@"state"] isKindOfClass:[NSDictionary class]] ? [SBProfileStateModel fromDictionary:json[@"state"]] : nil;
		SBStatusModel *status = [json[@"status"] isKindOfClass:[NSDictionary class]] ? [self statusFromDict:json[@"status"]] : nil;
		completion(res, state, status, error);
	}];
}

@end
