#import <UIKit/UIKit.h>

@interface SBSubscriptionsViewController : UIViewController

/// 缓存的后端自动刷新开关（默认开启；v0.3.9 起持久化在 dataDir/settings.json）。
+ (BOOL)subscriptionAutoRefreshEnabled;
+ (void)setSubscriptionAutoRefreshEnabled:(BOOL)enabled
                              completion:(void (^ _Nullable)(BOOL success, NSError * _Nullable error))completion;
/// App 启动/回前台时调用：先迁移旧 UserDefaults 偏好，再按后端开关与刷新间隔静默更新全部订阅，失败不弹窗。
+ (void)performAutoRefreshIfDue;

@end
