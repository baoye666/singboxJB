#import <UIKit/UIKit.h>

NS_ASSUME_NONNULL_BEGIN

/// 连接页：展示实时流量与活跃连接，支持搜索、全部/代理/直连筛选、单条与全部断开。
/// 仅在页面可见且 App 处于前台时轮询，离开页面或进入后台会停止轮询并取消在途请求。
@interface SBConnectionsViewController : UIViewController

@end

NS_ASSUME_NONNULL_END
