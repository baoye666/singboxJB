#import <Foundation/Foundation.h>
#import <CoreGraphics/CoreGraphics.h>

NS_ASSUME_NONNULL_BEGIN

/// 二维码在 L 纠错下可容纳的最大 UTF-8 字节数（版本 40 的硬上限）。
FOUNDATION_EXPORT NSUInteger const SBQRCodeMaxPayloadBytes;
/// 二维码四周保留的白色静区模块数，保证系统相机可识别。
FOUNDATION_EXPORT NSUInteger const SBQRCodeQuietZoneModules;

/// 纯 CPU 的二维码编码与渲染器。
/// iOS 16 上无有效签名（ad-hoc）的 App 无法获取 Metal/GPU，CoreImage 创建
/// CIContext 时会在 GLContext 中崩溃；这里使用自带编码器 + CGBitmapContext，
/// 不依赖 GPU，也不调用 CoreImage。
@interface SBQRCodeEncoder : NSObject

/// 在调用线程同步生成二维码 CGImage（调用方负责释放）。应放在后台队列调用。
/// @param payload 待编码文本（UTF-8）；超过 SBQRCodeMaxPayloadBytes 或内容为空时失败。
/// @param error   失败时返回错误原因，可为 NULL。
+ (nullable CGImageRef)newCGImageForPayload:(NSString *)payload
                                      error:(NSError * _Nullable * _Nullable)error CF_RETURNS_RETAINED;

@end

NS_ASSUME_NONNULL_END
