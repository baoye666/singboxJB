#import "SBQRCodeEncoder.h"
#import "third_party/qrcodegen/qrcodegen.h"
#import <string.h>

NSUInteger const SBQRCodeMaxPayloadBytes = 2953;
NSUInteger const SBQRCodeQuietZoneModules = 4;

static NSString *const SBQRCodeEncoderErrorDomain = @"SBQRCodeEncoderErrorDomain";
static const NSUInteger kSBQRCodeTargetPixels = 900;
static const NSUInteger kSBQRCodeMinModuleScale = 4;
static const NSUInteger kSBQRCodeMaxModuleScale = 16;

static NSError *SBQRCodeEncoderMakeError(NSInteger code, NSString *message) {
	return [NSError errorWithDomain:SBQRCodeEncoderErrorDomain
	                           code:code
	                       userInfo:@{NSLocalizedDescriptionKey: message}];
}

@implementation SBQRCodeEncoder

+ (nullable CGImageRef)newCGImageForPayload:(NSString *)payload
                                      error:(NSError * _Nullable * _Nullable)error {
	NSData *data = [payload dataUsingEncoding:NSUTF8StringEncoding];
	if (data.length == 0 || data.length > SBQRCodeMaxPayloadBytes) {
		if (error) {
			*error = SBQRCodeEncoderMakeError(1, @"二维码内容为空或超过 2953 字节");
		}
		return NULL;
	}

	uint8_t dataAndTemp[qrcodegen_BUFFER_LEN_MAX];
	uint8_t qrcode[qrcodegen_BUFFER_LEN_MAX];
	memcpy(dataAndTemp, data.bytes, data.length);
	if (!qrcodegen_encodeBinary(dataAndTemp, data.length, qrcode, qrcodegen_Ecc_LOW,
	                            qrcodegen_VERSION_MIN, qrcodegen_VERSION_MAX,
	                            qrcodegen_Mask_AUTO, true)) {
		if (error) {
			*error = SBQRCodeEncoderMakeError(2, @"二维码内容超出编码容量");
		}
		return NULL;
	}

	NSUInteger size = (NSUInteger)qrcodegen_getSize(qrcode);
	NSUInteger moduleScale = kSBQRCodeTargetPixels / size;
	if (moduleScale < kSBQRCodeMinModuleScale) {
		moduleScale = kSBQRCodeMinModuleScale;
	}
	if (moduleScale > kSBQRCodeMaxModuleScale) {
		moduleScale = kSBQRCodeMaxModuleScale;
	}
	NSUInteger quietZone = SBQRCodeQuietZoneModules;
	NSUInteger pixelSize = (size + quietZone * 2U) * moduleScale;

	CGColorSpaceRef colorSpace = CGColorSpaceCreateDeviceRGB();
	CGContextRef context = CGBitmapContextCreate(NULL, pixelSize, pixelSize, 8, 0, colorSpace,
	                                             (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
	CGColorSpaceRelease(colorSpace);
	if (!context) {
		if (error) {
			*error = SBQRCodeEncoderMakeError(3, @"无法创建二维码画布");
		}
		return NULL;
	}

	CGContextSetRGBFillColor(context, 1.0, 1.0, 1.0, 1.0);
	CGContextFillRect(context, CGRectMake(0.0, 0.0, (CGFloat)pixelSize, (CGFloat)pixelSize));
	// QR 矩阵的 y=0 在顶部；CGBitmapContext 原点在左下角，翻转坐标系后再绘制模块。
	CGContextTranslateCTM(context, 0.0, (CGFloat)pixelSize);
	CGContextScaleCTM(context, 1.0, -1.0);
	CGContextSetRGBFillColor(context, 0.0, 0.0, 0.0, 1.0);
	CGContextSetShouldAntialias(context, false);
	for (NSUInteger y = 0; y < size; y++) {
		for (NSUInteger x = 0; x < size; x++) {
			if (qrcodegen_getModule(qrcode, (int)x, (int)y)) {
				CGRect rect = CGRectMake((CGFloat)((x + quietZone) * moduleScale),
				                         (CGFloat)((y + quietZone) * moduleScale),
				                         (CGFloat)moduleScale, (CGFloat)moduleScale);
				CGContextFillRect(context, rect);
			}
		}
	}

	CGImageRef image = CGBitmapContextCreateImage(context);
	CGContextRelease(context);
	if (!image) {
		if (error) {
			*error = SBQRCodeEncoderMakeError(4, @"无法生成二维码图像");
		}
		return NULL;
	}
	return image;
}

@end
