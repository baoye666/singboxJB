#import <UIKit/UIKit.h>

NS_ASSUME_NONNULL_BEGIN

@class SBNodeFormProtocol;

/// 协议选择页。选中后回调，由调用方负责 push 表单。
@interface SBProtocolPickerViewController : UITableViewController
@property (nonatomic, copy, nullable) void (^onProtocolSelected)(SBNodeFormProtocol *protocol);
@end

NS_ASSUME_NONNULL_END
