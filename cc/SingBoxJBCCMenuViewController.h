#import <UIKit/UIKit.h>
#import "CCUIMenuPrivate.h"

NS_ASSUME_NONNULL_BEGIN

/// 控制中心「代理」展开后的菜单。
///
/// 运行在 SpringBoard 主线程：所有渲染只读内存缓存，网络请求一律异步；
/// 展开时先用缓存秒渲染，再发起 2 秒超时的 /api/nodes 后台刷新。
@interface SingBoxJBCCMenuViewController : CCUIMenuModuleViewController

/// 控制中心图标被点按（非长按展开）时调用：直接开/关代理。
- (void)toggleProxyFromIcon;

@end

NS_ASSUME_NONNULL_END
