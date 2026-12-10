#import <UIKit/UIKit.h>

NS_ASSUME_NONNULL_BEGIN

@interface SBQRScannerViewController : UIViewController

@property (nonatomic, copy) void (^onScannedText)(NSString *rawText);

/// 打开扫码界面（支持相机与相册识别），自动区分节点链接与订阅链接并引导完成导入。
+ (void)presentFromViewController:(UIViewController *)hostVC
                   onNodeImported:(nullable void (^)(void))onNodeImported
              onSubscriptionSaved:(nullable void (^)(void))onSubscriptionSaved;

@end

NS_ASSUME_NONNULL_END
