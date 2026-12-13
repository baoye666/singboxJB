#import <UIKit/UIKit.h>

NS_ASSUME_NONNULL_BEGIN

@interface SBFormTextCell : UITableViewCell <UITextFieldDelegate>
@property (nonatomic, copy, nullable) void (^onTextChanged)(NSString *text);
- (void)configureWithTitle:(NSString *)title
                     value:(NSString *)value
               placeholder:(NSString *)placeholder
                    secure:(BOOL)secure
                    number:(BOOL)number;
- (void)setErrorHighlight:(BOOL)highlighted;
@end

@interface SBFormToggleCell : UITableViewCell
@property (nonatomic, copy, nullable) void (^onToggleChanged)(BOOL on);
- (void)configureWithTitle:(NSString *)title on:(BOOL)on;
@end

@interface SBFormSelectCell : UITableViewCell
- (void)configureWithTitle:(NSString *)title valueText:(NSString *)valueText;
@end

@interface SBFormMultilineCell : UITableViewCell <UITextViewDelegate>
@property (nonatomic, copy, nullable) void (^onTextChanged)(NSString *text);
- (void)configureWithTitle:(NSString *)title value:(NSString *)value placeholder:(NSString *)placeholder;
@end

@interface SBFormInfoCell : UITableViewCell
- (void)configureWithText:(NSString *)text;
@end

NS_ASSUME_NONNULL_END
