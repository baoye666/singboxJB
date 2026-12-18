#import "SBModels.h"

static NSString *SBStr(id obj) {
	return [obj isKindOfClass:[NSString class]] ? (NSString *)obj : @"";
}

@implementation SBStatusModel

- (NSString *)mixedAddressText {
	if (!self.mixedEnabled) {
		return @"Mixed 已关闭";
	}
	NSString *host = self.mixedListen.length > 0 ? self.mixedListen : @"127.0.0.1";
	return [NSString stringWithFormat:@"Mixed %@:%ld", host, (long)self.mixedPort];
}

@end

@implementation SBTrackStatModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBTrackStatModel *m = [[SBTrackStatModel alloc] init];
	m.upSpeed = [dict[@"up_speed"] longLongValue];
	m.downSpeed = [dict[@"down_speed"] longLongValue];
	m.upTotal = [dict[@"up_total"] longLongValue];
	m.downTotal = [dict[@"down_total"] longLongValue];
	return m;
}

@end

@implementation SBTrafficModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBTrafficModel *m = [[SBTrafficModel alloc] init];
	m.running = [dict[@"running"] boolValue];
	m.activeNodeID = SBStr(dict[@"active_node_id"]);
	m.activeNodeName = SBStr(dict[@"active_node_name"]);
	m.proxy = [dict[@"proxy"] isKindOfClass:[NSDictionary class]]
		? [SBTrackStatModel fromDictionary:dict[@"proxy"]]
		: [SBTrackStatModel fromDictionary:@{}];
	m.direct = [dict[@"direct"] isKindOfClass:[NSDictionary class]]
		? [SBTrackStatModel fromDictionary:dict[@"direct"]]
		: [SBTrackStatModel fromDictionary:@{}];

	NSMutableDictionary<NSString *, SBTrackStatModel *> *nodes = [NSMutableDictionary dictionary];
	id nodeStats = dict[@"nodes"];
	if ([nodeStats isKindOfClass:[NSDictionary class]]) {
		[(NSDictionary *)nodeStats enumerateKeysAndObjectsUsingBlock:^(id key, id value, BOOL *stop) {
			if ([key isKindOfClass:[NSString class]] && [value isKindOfClass:[NSDictionary class]]) {
				nodes[key] = [SBTrackStatModel fromDictionary:value];
			}
		}];
	}
	m.nodes = nodes;
	return m;
}

@end

@implementation SBConnectionModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBConnectionModel *m = [[SBConnectionModel alloc] init];
	m.connectionID = SBStr(dict[@"id"]);
	m.host = SBStr(dict[@"host"]);
	m.destinationIP = SBStr(dict[@"destination_ip"]);
	m.destinationPort = [dict[@"destination_port"] integerValue];
	m.network = SBStr(dict[@"network"]);
	m.rule = SBStr(dict[@"rule"]);
	m.ruleAction = SBStr(dict[@"rule_action"]);
	m.outbound = SBStr(dict[@"outbound"]);
	m.outboundTag = SBStr(dict[@"outbound_tag"]);
	m.uploadBytes = [dict[@"upload_bytes"] longLongValue];
	m.downloadBytes = [dict[@"download_bytes"] longLongValue];
	m.startedAt = SBStr(dict[@"started_at"]);
	m.durationMS = [dict[@"duration_ms"] longLongValue];

	NSMutableArray<NSString *> *chain = [NSMutableArray array];
	id rawChain = dict[@"chain"];
	if ([rawChain isKindOfClass:[NSArray class]]) {
		for (id item in (NSArray *)rawChain) {
			if ([item isKindOfClass:[NSString class]]) {
				[chain addObject:item];
			}
		}
	}
	m.chain = chain;
	return m;
}

- (BOOL)isProxyConnection {
	return [self.outboundTag isEqualToString:@"proxy"];
}

- (BOOL)isDirectConnection {
	return [self.outboundTag isEqualToString:@"direct"];
}

@end

@implementation SBConnectionsSnapshotModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBConnectionsSnapshotModel *m = [[SBConnectionsSnapshotModel alloc] init];
	m.running = [dict[@"running"] boolValue];
	m.activeNodeID = SBStr(dict[@"active_node_id"]);
	m.activeNodeName = SBStr(dict[@"active_node_name"]);
	m.activeNodeType = SBStr(dict[@"active_node_type"]);
	m.traffic = [dict[@"traffic"] isKindOfClass:[NSDictionary class]]
		? [SBTrafficModel fromDictionary:dict[@"traffic"]]
		: [SBTrafficModel fromDictionary:@{}];
	m.connectionsError = SBStr(dict[@"connections_error"]);
	m.lastNetworkResetAt = SBStr(dict[@"last_network_reset_at"]);
	m.lastNetworkResetKind = SBStr(dict[@"last_network_reset_kind"]);
	m.lastNetworkResetReason = SBStr(dict[@"last_network_reset_reason"]);
	m.lastNetworkResetError = SBStr(dict[@"last_network_reset_error"]);

	NSArray *rawConnections = [dict[@"connections"] isKindOfClass:[NSArray class]] ? dict[@"connections"] : @[];
	NSMutableArray<SBConnectionModel *> *connections = [NSMutableArray arrayWithCapacity:rawConnections.count];
	for (id item in rawConnections) {
		if ([item isKindOfClass:[NSDictionary class]]) {
			[connections addObject:[SBConnectionModel fromDictionary:item]];
		}
	}
	m.connections = connections;
	return m;
}

@end

@implementation SBLogEntryModel
@end

@implementation SBSubscriptionUserInfoModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBSubscriptionUserInfoModel *m = [[SBSubscriptionUserInfoModel alloc] init];
	int64_t upload = [dict[@"upload"] longLongValue];
	int64_t download = [dict[@"download"] longLongValue];
	int64_t total = [dict[@"total"] longLongValue];
	int64_t expire = [dict[@"expire"] longLongValue];
	m.upload = upload > 0 ? upload : 0;
	m.download = download > 0 ? download : 0;
	m.total = total > 0 ? total : 0;
	m.expire = expire > 0 ? expire : 0;
	return m;
}

- (int64_t)usedBytes {
	if (self.upload > INT64_MAX - self.download) {
		return INT64_MAX;
	}
	return self.upload + self.download;
}

- (BOOL)hasTrafficInfo {
	return self.usedBytes > 0 || self.total > 0;
}

@end

@implementation SBSubscriptionModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBSubscriptionModel *m = [[SBSubscriptionModel alloc] init];
	m.subID = SBStr(dict[@"id"]);
	m.name = SBStr(dict[@"name"]);
	m.url = SBStr(dict[@"url"]);
	m.updatedAt = SBStr(dict[@"updated_at"]);
	m.nodeCount = [dict[@"node_count"] integerValue];
	m.lastError = SBStr(dict[@"last_error"]);
	m.userInfo = [dict[@"userinfo"] isKindOfClass:[NSDictionary class]]
		? [SBSubscriptionUserInfoModel fromDictionary:dict[@"userinfo"]]
		: nil;
	return m;
}

@end

@implementation SBSubscriptionUpdateResultModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBSubscriptionUpdateResultModel *m = [[SBSubscriptionUpdateResultModel alloc] init];
	m.subID = SBStr(dict[@"id"]);
	m.name = SBStr(dict[@"name"]);
	m.ok = [dict[@"ok"] boolValue];
	m.nodeCount = [dict[@"node_count"] integerValue];
	m.selectionChanged = [dict[@"selection_changed"] boolValue];
	m.warning = SBStr(dict[@"warning"]);
	m.errorMessage = SBStr(dict[@"error"]);
	return m;
}

@end

@implementation SBNodeModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBNodeModel *m = [[SBNodeModel alloc] init];
	m.nodeID = SBStr(dict[@"id"]);
	m.subID = SBStr(dict[@"sub_id"]);
	m.groupName = SBStr(dict[@"group_name"]);
	m.name = SBStr(dict[@"name"]);
	m.type = SBStr(dict[@"type"]);
	m.server = SBStr(dict[@"server"]);
	m.port = [dict[@"port"] integerValue];
	m.rawURI = SBStr(dict[@"raw_uri"]);
	m.latencyMs = [dict[@"latency_ms"] integerValue];
	m.latencyError = SBStr(dict[@"latency_error"]);

	id ob = dict[@"outbound"];
	if ([ob isKindOfClass:[NSDictionary class]] || [ob isKindOfClass:[NSArray class]]) {
		NSData *data = [NSJSONSerialization dataWithJSONObject:ob options:NSJSONWritingPrettyPrinted error:nil];
		m.outboundJSON = data ? [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] : @"{}";
	} else {
		m.outboundJSON = SBStr(ob);
	}
	return m;
}

@end

@implementation SBNodePingJobModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBNodePingJobModel *m = [[SBNodePingJobModel alloc] init];
	m.jobID = SBStr(dict[@"id"]);
	m.status = SBStr(dict[@"status"]);
	m.total = [dict[@"total"] integerValue];
	m.done = [dict[@"done"] integerValue];

	NSMutableDictionary<NSString *, NSDictionary *> *results = [NSMutableDictionary dictionary];
	id rawResults = dict[@"results"];
	if ([rawResults isKindOfClass:[NSDictionary class]]) {
		[(NSDictionary *)rawResults enumerateKeysAndObjectsUsingBlock:^(id key, id value, BOOL *stop) {
			if ([key isKindOfClass:[NSString class]] && [value isKindOfClass:[NSDictionary class]]) {
				results[key] = value;
			}
		}];
	}
	m.results = results;
	return m;
}

- (BOOL)isRunning {
	return [self.status isEqualToString:@"running"];
}

@end

@implementation SBRoutingRuleModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBRoutingRuleModel *m = [[SBRoutingRuleModel alloc] init];
	m.ruleID = SBStr(dict[@"id"]);
	m.enabled = [dict[@"enabled"] boolValue];
	m.matchType = SBStr(dict[@"match_type"]);
	m.value = SBStr(dict[@"value"]);
	m.action = SBStr(dict[@"action"]);
	m.note = SBStr(dict[@"note"]);
	return m;
}

- (NSDictionary *)toDictionary {
	NSMutableDictionary *d = [NSMutableDictionary dictionary];
	if (self.ruleID.length > 0) {
		d[@"id"] = self.ruleID;
	}
	d[@"enabled"] = @(self.enabled);
	d[@"match_type"] = self.matchType ?: @"";
	d[@"value"] = self.value ?: @"";
	d[@"action"] = self.action ?: @"direct";
	if (self.note.length > 0) {
		d[@"note"] = self.note;
	}
	return d;
}

@end

@implementation SBRulePresetModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBRulePresetModel *m = [[SBRulePresetModel alloc] init];
	m.matchType = SBStr(dict[@"match_type"]);
	m.value = SBStr(dict[@"value"]);
	m.action = SBStr(dict[@"action"]);
	m.label = SBStr(dict[@"label"]);
	return m;
}

@end

@implementation SBRoutingResourceStatusModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBRoutingResourceStatusModel *m = [[SBRoutingResourceStatusModel alloc] init];
	m.source = SBStr(dict[@"source"]);
	m.ready = [dict[@"ready"] boolValue];
	m.updatedAt = SBStr(dict[@"updated_at"]);
	m.geositeCached = [dict[@"geosite_cached"] boolValue];
	m.geositeBytes = [dict[@"geosite_bytes"] longLongValue];
	m.geoipCached = [dict[@"geoip_cached"] boolValue];
	m.geoipBytes = [dict[@"geoip_bytes"] longLongValue];
	m.totalSRSBytes = [dict[@"total_srs_bytes"] longLongValue];
	m.compiledSets = [dict[@"compiled_sets"] isKindOfClass:[NSArray class]] ? dict[@"compiled_sets"] : @[];
	m.missingSets = [dict[@"missing_sets"] isKindOfClass:[NSArray class]] ? dict[@"missing_sets"] : @[];
	m.lastError = SBStr(dict[@"last_error"]);
	return m;
}

@end

@implementation SBScanInspectResultModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBScanInspectResultModel *m = [[SBScanInspectResultModel alloc] init];
	m.kind = SBStr(dict[@"kind"]);
	m.ambiguous = [dict[@"ambiguous"] boolValue];
	m.summary = SBStr(dict[@"summary"]);
	m.subscriptionURL = SBStr(dict[@"subscription_url"]);
	m.suggestedName = SBStr(dict[@"suggested_name"]);

	NSArray *rawNodes = [dict[@"nodes"] isKindOfClass:[NSArray class]] ? dict[@"nodes"] : @[];
	NSMutableArray<SBNodeModel *> *nodes = [NSMutableArray arrayWithCapacity:rawNodes.count];
	for (id item in rawNodes) {
		if ([item isKindOfClass:[NSDictionary class]]) {
			[nodes addObject:[SBNodeModel fromDictionary:item]];
		}
	}
	m.nodes = nodes;
	return m;
}

@end

@implementation SBSettingsModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBSettingsModel *m = [[SBSettingsModel alloc] init];
	m.version = [dict[@"version"] integerValue];
	m.mtu = [dict[@"mtu"] integerValue];
	NSString *logLevel = SBStr(dict[@"log_level"]);
	m.logLevel = logLevel.length > 0 ? logLevel : @"info";
	m.bypassLAN = [dict[@"bypass_lan"] boolValue];
	m.sniffEnabled = [dict[@"sniff_enabled"] boolValue];
	NSString *ipv6Mode = SBStr(dict[@"ipv6_mode"]);
	m.ipv6Mode = ipv6Mode.length > 0 ? ipv6Mode : @"ipv4_only";
	m.localDNS = SBStr(dict[@"local_dns"]);
	m.remoteDNS = SBStr(dict[@"remote_dns"]);
	m.fakeIPEnabled = [dict[@"fake_ip_enabled"] boolValue];
	m.networkSelfHeal = [dict[@"network_self_heal"] boolValue];
	m.pingConcurrency = [dict[@"ping_concurrency"] integerValue];
	m.mixedEnabled = [dict[@"mixed_enabled"] boolValue];
	m.mixedPort = [dict[@"mixed_port"] integerValue];
	m.mixedAllowLAN = [dict[@"mixed_allow_lan"] boolValue];
	m.subscriptionAutoRefresh = [dict[@"subscription_auto_refresh"] boolValue];
	m.subscriptionRefreshIntervalHours = [dict[@"subscription_refresh_interval_hours"] integerValue];
	return m;
}

- (NSDictionary *)dictionaryRepresentation {
	return @{
		@"version": @(self.version > 0 ? self.version : 1),
		@"mtu": @(self.mtu),
		@"log_level": self.logLevel ?: @"info",
		@"bypass_lan": @(self.bypassLAN),
		@"sniff_enabled": @(self.sniffEnabled),
		@"ipv6_mode": self.ipv6Mode ?: @"ipv4_only",
		@"local_dns": self.localDNS ?: @"",
		@"remote_dns": self.remoteDNS ?: @"",
		@"fake_ip_enabled": @(self.fakeIPEnabled),
		@"network_self_heal": @(self.networkSelfHeal),
		@"ping_concurrency": @(self.pingConcurrency),
		@"mixed_enabled": @(self.mixedEnabled),
		@"mixed_port": @(self.mixedPort),
		@"mixed_allow_lan": @(self.mixedAllowLAN),
		@"subscription_auto_refresh": @(self.subscriptionAutoRefresh),
		@"subscription_refresh_interval_hours": @(self.subscriptionRefreshIntervalHours),
	};
}

@end

@implementation SBProfileStateModel

+ (instancetype)fromDictionary:(NSDictionary *)dict {
	SBProfileStateModel *m = [[SBProfileStateModel alloc] init];
	m.mode = SBStr(dict[@"mode"]);
	if (m.mode.length == 0) {
		m.mode = @"direct";
	}
	m.selectedNodeID = SBStr(dict[@"selected_node_id"]);

	NSArray *rawSubs = [dict[@"subscriptions"] isKindOfClass:[NSArray class]] ? dict[@"subscriptions"] : @[];
	NSMutableArray<SBSubscriptionModel *> *subs = [NSMutableArray arrayWithCapacity:rawSubs.count];
	for (id item in rawSubs) {
		if ([item isKindOfClass:[NSDictionary class]]) {
			[subs addObject:[SBSubscriptionModel fromDictionary:item]];
		}
	}
	m.subscriptions = subs;

	NSArray *rawNodes = [dict[@"nodes"] isKindOfClass:[NSArray class]] ? dict[@"nodes"] : @[];
	NSMutableArray<SBNodeModel *> *nodes = [NSMutableArray arrayWithCapacity:rawNodes.count];
	for (id item in rawNodes) {
		if ([item isKindOfClass:[NSDictionary class]]) {
			[nodes addObject:[SBNodeModel fromDictionary:item]];
		}
	}
	m.nodes = nodes;

	NSArray *rawRules = [dict[@"routing_rules"] isKindOfClass:[NSArray class]] ? dict[@"routing_rules"] : @[];
	NSMutableArray<SBRoutingRuleModel *> *rules = [NSMutableArray arrayWithCapacity:rawRules.count];
	for (id item in rawRules) {
		if ([item isKindOfClass:[NSDictionary class]]) {
			[rules addObject:[SBRoutingRuleModel fromDictionary:item]];
		}
	}
	m.routingRules = rules;
	return m;
}

@end
