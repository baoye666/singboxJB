#import <UIKit/UIKit.h>

@interface SBSubscriptionsViewController : UIViewController

/// 订阅页「自动刷新」开关（默认开启，状态存 UserDefaults）。
+ (BOOL)subscriptionAutoRefreshEnabled;
+ (void)setSubscriptionAutoRefreshEnabled:(BOOL)enabled;
/// App 启动/回前台时调用：距上次尝试满 6 小时才静默更新全部订阅，失败不弹窗。
+ (void)performAutoRefreshIfDue;

@end
