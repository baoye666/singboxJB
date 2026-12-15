#import <UIKit/UIKit.h>

NS_ASSUME_NONNULL_BEGIN

/// 节点分享页：从守护进程按需获取分享内容，在本地内存生成二维码并提供复制/系统分享。
@interface SBNodeShareViewController : UIViewController

- (instancetype)initWithNodeID:(NSString *)nodeID nodeName:(NSString *)nodeName;

@end

NS_ASSUME_NONNULL_END
