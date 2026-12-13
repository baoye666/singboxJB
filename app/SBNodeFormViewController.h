#import <UIKit/UIKit.h>

NS_ASSUME_NONNULL_BEGIN

@class SBNodeFormProtocol;

/// 手动节点新增 / 编辑表单。所有网络请求均通过 SBDaemonClient 异步执行。
@interface SBNodeFormViewController : UITableViewController

@property (nonatomic, copy, nullable) void (^onSaved)(void);

- (instancetype)initWithProtocol:(SBNodeFormProtocol *)protocol;
- (instancetype)initWithProtocol:(SBNodeFormProtocol *)protocol nodeID:(NSString * _Nullable)nodeID;

@end

NS_ASSUME_NONNULL_END
