#import <UIKit/UIKit.h>

@interface SBConfigViewController : UIViewController

@property (nonatomic, copy) void (^onConfigSaved)(void);

@end
