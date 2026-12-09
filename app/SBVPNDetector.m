#import "SBVPNDetector.h"
#import <CFNetwork/CFNetwork.h>
#import <NetworkExtension/NetworkExtension.h>
#import <arpa/inet.h>
#import <ifaddrs.h>
#import <net/if.h>
#import <netinet/in.h>

@implementation SBVPNDetector

+ (BOOL)isTunnelInterfaceName:(NSString *)name {
	return [name hasPrefix:@"utun"] || [name hasPrefix:@"ppp"] || [name hasPrefix:@"tap"];
}

+ (NSArray<NSString *> *)activeSystemVPNInterfacesExcluding:(NSString * _Nullable)ownTunName {
	NSMutableOrderedSet<NSString *> *interfaces = [NSMutableOrderedSet orderedSet];

	// 1. 检查 CFNetworkCopySystemProxySettings()["__SCOPED__"]（NetworkExtension 激活时会写入隧道接口）
	NSDictionary *proxySettings = CFBridgingRelease(CFNetworkCopySystemProxySettings());
	NSDictionary *scoped = [proxySettings[@"__SCOPED__"] isKindOfClass:[NSDictionary class]] ? proxySettings[@"__SCOPED__"] : nil;
	for (id key in scoped.allKeys) {
		if (![key isKindOfClass:[NSString class]]) {
			continue;
		}
		NSString *iface = (NSString *)key;
		if (ownTunName.length > 0 && [iface isEqualToString:ownTunName]) {
			continue;
		}
		if ([self isTunnelInterfaceName:iface]) {
			[interfaces addObject:iface];
		}
	}

	// 2. 补充检查带有可路由 IPv4 地址的活跃隧道网卡（排除 iOS 仅含 fe80:: 的内置系统 utun）
	struct ifaddrs *ifap = NULL;
	if (getifaddrs(&ifap) == 0 && ifap != NULL) {
		for (struct ifaddrs *ifa = ifap; ifa != NULL; ifa = ifa->ifa_next) {
			if (!ifa->ifa_name || !ifa->ifa_addr) {
				continue;
			}
			if ((ifa->ifa_flags & IFF_UP) == 0) {
				continue;
			}
			if (ifa->ifa_addr->sa_family != AF_INET) {
				continue;
			}
			NSString *iface = [NSString stringWithUTF8String:ifa->ifa_name];
			if (ownTunName.length > 0 && [iface isEqualToString:ownTunName]) {
				continue;
			}
			if (![self isTunnelInterfaceName:iface]) {
				continue;
			}
			struct sockaddr_in *sin = (struct sockaddr_in *)ifa->ifa_addr;
			uint32_t addrHost = ntohl(sin->sin_addr.s_addr);
			// 过滤 0.0.0.0、127.0.0.0/8、169.254.0.0/16
			if (addrHost == 0 || (addrHost >> 24) == 127 || (addrHost >> 16) == 0xA9FE) {
				continue;
			}
			[interfaces addObject:iface];
		}
		freeifaddrs(ifap);
	}

	return [interfaces.array sortedArrayUsingSelector:@selector(compare:)];
}

+ (void)attemptDisconnectControllableVPNWithCompletion:(void (^)(BOOL triggeredDisconnect))completion {
	__block BOOL didTrigger = NO;
	dispatch_group_t group = dispatch_group_create();

	dispatch_group_enter(group);
	[NETunnelProviderManager loadAllFromPreferencesWithCompletionHandler:^(NSArray<NETunnelProviderManager *> * _Nullable managers, NSError * _Nullable error) {
		if (!error && managers.count > 0) {
			for (NETunnelProviderManager *manager in managers) {
				NEVPNStatus st = manager.connection.status;
				if (st == NEVPNStatusConnected || st == NEVPNStatusConnecting || st == NEVPNStatusReasserting) {
					[manager.connection stopVPNTunnel];
					didTrigger = YES;
				}
			}
		}
		dispatch_group_leave(group);
	}];

	dispatch_group_enter(group);
	NEVPNManager *shared = [NEVPNManager sharedManager];
	[shared loadFromPreferencesWithCompletionHandler:^(NSError * _Nullable error) {
		if (!error) {
			NEVPNStatus st = shared.connection.status;
			if (st == NEVPNStatusConnected || st == NEVPNStatusConnecting || st == NEVPNStatusReasserting) {
				[shared.connection stopVPNTunnel];
				didTrigger = YES;
			}
		}
		dispatch_group_leave(group);
	}];

	dispatch_group_notify(group, dispatch_get_main_queue(), ^{
		completion(didTrigger);
	});
}

@end
