#import <Foundation/Foundation.h>

NS_ASSUME_NONNULL_BEGIN

@interface SBVPNDetector : NSObject

/// 返回当前活跃且不属于 ownTunName 的系统 VPN 隧道接口列表（来自 CFNetwork __SCOPED__ 与系统网卡检测）。
+ (NSArray<NSString *> *)activeSystemVPNInterfacesExcluding:(NSString * _Nullable)ownTunName;

/// 尝试通过系统公开 VPN 管理接口断开本应用可控的 VPN 会话，完成后返回是否触发过断开操作。
+ (void)attemptDisconnectControllableVPNWithCompletion:(void (^)(BOOL triggeredDisconnect))completion;

@end

NS_ASSUME_NONNULL_END
