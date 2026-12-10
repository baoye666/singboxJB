#import "SBModels.h"

static NSString *SBStr(id obj) {
	return [obj isKindOfClass:[NSString class]] ? (NSString *)obj : @"";
}

@implementation SBStatusModel
@end

@implementation SBLogEntryModel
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
	return m;
}

@end
