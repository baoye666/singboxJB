#import <Foundation/Foundation.h>
#import "SBNodeFormModels.h"

NS_ASSUME_NONNULL_BEGIN

@interface SBNodeFormSchema : NSObject

/// 全部支持的协议，常用协议排在前面。
+ (NSArray<SBNodeFormProtocol *> *)allProtocols;
+ (nullable SBNodeFormProtocol *)protocolForType:(NSString *)type;
+ (NSArray<SBNodeFormProtocol *> *)commonProtocols;
+ (NSArray<SBNodeFormProtocol *> *)otherProtocols;
+ (NSString *)displayNameForType:(NSString *)type;

@end

NS_ASSUME_NONNULL_END
