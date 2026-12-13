#import <UIKit/UIKit.h>
#import "SBNodeFormModels.h"

NS_ASSUME_NONNULL_BEGIN

/// 通用单选列表，用于长枚举（加密方式、传输方式、指纹等）。
@interface SBFormOptionPickerViewController : UITableViewController

- (instancetype)initWithTitle:(NSString *)title
                      options:(NSArray<SBNodeFormOption *> *)options
                selectedValue:(NSString *)selectedValue
                     onSelect:(void (^)(NSString *value))onSelect;

@end

NS_ASSUME_NONNULL_END
