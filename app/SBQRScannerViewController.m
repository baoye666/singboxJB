#import "SBQRScannerViewController.h"
#import "SBDaemonClient.h"
#import "SBModels.h"
#import <AVFoundation/AVFoundation.h>
#import <CoreImage/CoreImage.h>
#import <PhotosUI/PhotosUI.h>

@interface SBQRScannerViewController () <AVCaptureMetadataOutputObjectsDelegate, PHPickerViewControllerDelegate>
@property (nonatomic, strong) AVCaptureSession *captureSession;
@property (nonatomic, strong) AVCaptureVideoPreviewLayer *previewLayer;
@property (nonatomic, strong) dispatch_queue_t sessionQueue;

@property (nonatomic, strong) CAShapeLayer *maskLayer;
@property (nonatomic, strong) CAShapeLayer *frameCornerLayer;
@property (nonatomic, strong) UILabel *hintLabel;
@property (nonatomic, strong) UIButton *torchButton;
@property (nonatomic, assign) BOOL torchOn;
@property (nonatomic, assign) BOOL hasHandledResult;
@end

@implementation SBQRScannerViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"扫码识别链接";
	self.view.backgroundColor = [UIColor blackColor];
	_sessionQueue = dispatch_queue_create("com.baoye.singboxjb.qr.session", DISPATCH_QUEUE_SERIAL);

	UINavigationBarAppearance *appearance = [[UINavigationBarAppearance alloc] init];
	[appearance configureWithOpaqueBackground];
	appearance.backgroundColor = [[UIColor blackColor] colorWithAlphaComponent:0.75];
	appearance.titleTextAttributes = @{NSForegroundColorAttributeName: [UIColor whiteColor]};
	self.navigationItem.standardAppearance = appearance;
	self.navigationItem.scrollEdgeAppearance = appearance;

	UIBarButtonItem *closeItem = [[UIBarButtonItem alloc] initWithTitle:@"取消"
	                                                              style:UIBarButtonItemStylePlain
	                                                             target:self
	                                                             action:@selector(closeTapped)];
	closeItem.tintColor = [UIColor whiteColor];
	self.navigationItem.leftBarButtonItem = closeItem;

	UIBarButtonItem *albumItem = [[UIBarButtonItem alloc] initWithTitle:@"相册"
	                                                              style:UIBarButtonItemStylePlain
	                                                             target:self
	                                                             action:@selector(albumTapped)];
	albumItem.tintColor = [UIColor whiteColor];
	self.navigationItem.rightBarButtonItem = albumItem;

	[self setupOverlayUI];
	[self checkCameraAndStart];
}

- (void)viewDidLayoutSubviews {
	[super viewDidLayoutSubviews];
	self.previewLayer.frame = self.view.bounds;
	[self updateScanOverlayGeometry];
}

- (void)viewWillDisappear:(BOOL)animated {
	[super viewWillDisappear:animated];
	[self stopCaptureSession];
}

- (void)setupOverlayUI {
	self.maskLayer = [CAShapeLayer layer];
	self.maskLayer.fillRule = kCAFillRuleEvenOdd;
	self.maskLayer.fillColor = [[UIColor blackColor] colorWithAlphaComponent:0.55].CGColor;
	[self.view.layer addSublayer:self.maskLayer];

	self.frameCornerLayer = [CAShapeLayer layer];
	self.frameCornerLayer.strokeColor = [UIColor systemCyanColor].CGColor;
	self.frameCornerLayer.fillColor = [UIColor clearColor].CGColor;
	self.frameCornerLayer.lineWidth = 3.5;
	self.frameCornerLayer.lineCap = kCALineCapRound;
	[self.view.layer addSublayer:self.frameCornerLayer];

	self.hintLabel = [[UILabel alloc] init];
	self.hintLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.hintLabel.textColor = [UIColor whiteColor];
	self.hintLabel.font = [UIFont systemFontOfSize:14.0 weight:UIFontWeightMedium];
	self.hintLabel.textAlignment = NSTextAlignmentCenter;
	self.hintLabel.numberOfLines = 0;
	self.hintLabel.text = @"对准节点二维码或订阅二维码\n自动区分代理节点链接与机场订阅链接";
	[self.view addSubview:self.hintLabel];

	UIButtonConfiguration *torchCfg = [UIButtonConfiguration plainButtonConfiguration];
	torchCfg.title = @"手电筒";
	torchCfg.image = [UIImage systemImageNamed:@"flashlight.off.fill"];
	torchCfg.imagePadding = 6.0;
	torchCfg.baseForegroundColor = [UIColor whiteColor];
	torchCfg.background.backgroundColor = [[UIColor whiteColor] colorWithAlphaComponent:0.18];
	torchCfg.background.cornerRadius = 18.0;
	torchCfg.contentInsets = NSDirectionalEdgeInsetsMake(8.0, 16.0, 8.0, 16.0);

	self.torchButton = [UIButton buttonWithConfiguration:torchCfg primaryAction:nil];
	self.torchButton.translatesAutoresizingMaskIntoConstraints = NO;
	self.torchButton.hidden = YES;
	[self.torchButton addTarget:self action:@selector(toggleTorchTapped) forControlEvents:UIControlEventTouchUpInside];
	[self.view addSubview:self.torchButton];

	UILayoutGuide *safe = self.view.safeAreaLayoutGuide;
	[NSLayoutConstraint activateConstraints:@[
		[self.hintLabel.centerXAnchor constraintEqualToAnchor:self.view.centerXAnchor],
		[self.hintLabel.leadingAnchor constraintGreaterThanOrEqualToAnchor:safe.leadingAnchor constant:24.0],
		[self.hintLabel.trailingAnchor constraintLessThanOrEqualToAnchor:safe.trailingAnchor constant:-24.0],
		[self.hintLabel.bottomAnchor constraintEqualToAnchor:self.torchButton.topAnchor constant:-20.0],

		[self.torchButton.centerXAnchor constraintEqualToAnchor:self.view.centerXAnchor],
		[self.torchButton.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor constant:-36.0],
	]];
}

- (CGRect)scanBoxRect {
	CGFloat side = MIN(self.view.bounds.size.width, self.view.bounds.size.height) * 0.64;
	if (side < 180.0) side = 180.0;
	if (side > 280.0) side = 280.0;
	CGFloat x = (self.view.bounds.size.width - side) * 0.5;
	CGFloat y = (self.view.bounds.size.height - side) * 0.44;
	return CGRectMake(x, y, side, side);
}

- (void)updateScanOverlayGeometry {
	CGRect bounds = self.view.bounds;
	CGRect box = [self scanBoxRect];

	UIBezierPath *maskPath = [UIBezierPath bezierPathWithRect:bounds];
	UIBezierPath *holePath = [UIBezierPath bezierPathWithRoundedRect:box cornerRadius:12.0];
	[maskPath appendPath:holePath];
	self.maskLayer.path = maskPath.CGPath;

	CGFloat c = 22.0;
	CGFloat minX = CGRectGetMinX(box), maxX = CGRectGetMaxX(box);
	CGFloat minY = CGRectGetMinY(box), maxY = CGRectGetMaxY(box);
	UIBezierPath *corners = [UIBezierPath bezierPath];

	[corners moveToPoint:CGPointMake(minX, minY + c)];
	[corners addLineToPoint:CGPointMake(minX, minY)];
	[corners addLineToPoint:CGPointMake(minX + c, minY)];

	[corners moveToPoint:CGPointMake(maxX - c, minY)];
	[corners addLineToPoint:CGPointMake(maxX, minY)];
	[corners addLineToPoint:CGPointMake(maxX, minY + c)];

	[corners moveToPoint:CGPointMake(minX, maxY - c)];
	[corners addLineToPoint:CGPointMake(minX, maxY)];
	[corners addLineToPoint:CGPointMake(minX + c, maxY)];

	[corners moveToPoint:CGPointMake(maxX - c, maxY)];
	[corners addLineToPoint:CGPointMake(maxX, maxY)];
	[corners addLineToPoint:CGPointMake(maxX, maxY - c)];

	self.frameCornerLayer.path = corners.CGPath;
}

- (void)checkCameraAndStart {
	AVAuthorizationStatus authStatus = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeVideo];
	if (authStatus == AVAuthorizationStatusAuthorized) {
		[self startCameraCapture];
	} else if (authStatus == AVAuthorizationStatusNotDetermined) {
		[AVCaptureDevice requestAccessForMediaType:AVMediaTypeVideo completionHandler:^(BOOL granted) {
			dispatch_async(dispatch_get_main_queue(), ^{
				if (granted) {
					[self startCameraCapture];
				} else {
					self.hintLabel.text = @"未获得相机权限\n请前往设置授权，或点击右上角“相册”识别二维码图片";
				}
			});
		}];
	} else {
		self.hintLabel.text = @"相机权限已被禁用\n请前往系统设置开启权限，或点击右上角“相册”选图识别";
	}
}

- (void)startCameraCapture {
	AVCaptureDevice *device = [AVCaptureDevice defaultDeviceWithMediaType:AVMediaTypeVideo];
	if (!device) {
		self.hintLabel.text = @"当前设备无可用摄像头\n请点击右上角“相册”选择二维码图片识别";
		return;
	}
	NSError *inputErr = nil;
	AVCaptureDeviceInput *input = [AVCaptureDeviceInput deviceInputWithDevice:device error:&inputErr];
	if (!input || inputErr) {
		self.hintLabel.text = [NSString stringWithFormat:@"无法开启相机: %@\n可点击右上角“相册”选图识别", inputErr.localizedDescription ?: @"未知错误"];
		return;
	}

	AVCaptureSession *session = [[AVCaptureSession alloc] init];
	if ([session canAddInput:input]) {
		[session addInput:input];
	}
	AVCaptureMetadataOutput *output = [[AVCaptureMetadataOutput alloc] init];
	if ([session canAddOutput:output]) {
		[session addOutput:output];
		[output setMetadataObjectsDelegate:self queue:dispatch_get_main_queue()];
		if ([output.availableMetadataObjectTypes containsObject:AVMetadataObjectTypeQRCode]) {
			output.metadataObjectTypes = @[AVMetadataObjectTypeQRCode];
		}
	}

	AVCaptureVideoPreviewLayer *preview = [AVCaptureVideoPreviewLayer layerWithSession:session];
	preview.videoGravity = AVLayerVideoGravityResizeAspectFill;
	preview.frame = self.view.bounds;
	[self.view.layer insertSublayer:preview atIndex:0];

	self.captureSession = session;
	self.previewLayer = preview;
	self.torchButton.hidden = !device.hasTorch;

	dispatch_async(self.sessionQueue, ^{
		[session startRunning];
	});
}

- (void)stopCaptureSession {
	AVCaptureSession *session = self.captureSession;
	if (!session) {
		return;
	}
	dispatch_async(self.sessionQueue, ^{
		if (session.isRunning) {
			[session stopRunning];
		}
	});
}

- (void)toggleTorchTapped {
	AVCaptureDevice *device = [AVCaptureDevice defaultDeviceWithMediaType:AVMediaTypeVideo];
	if (!device || !device.hasTorch) {
		return;
	}
	NSError *err = nil;
	if ([device lockForConfiguration:&err]) {
		self.torchOn = !self.torchOn;
		device.torchMode = self.torchOn ? AVCaptureTorchModeOn : AVCaptureTorchModeOff;
		[device unlockForConfiguration];

		UIButtonConfiguration *cfg = [self.torchButton.configuration copy];
		cfg.image = [UIImage systemImageNamed:(self.torchOn ? @"flashlight.on.fill" : @"flashlight.off.fill")];
		cfg.title = self.torchOn ? @"关闭手电筒" : @"手电筒";
		self.torchButton.configuration = cfg;
	}
}

- (void)closeTapped {
	[self stopCaptureSession];
	[self dismissViewControllerAnimated:YES completion:nil];
}

- (void)albumTapped {
	PHPickerConfiguration *cfg = [[PHPickerConfiguration alloc] init];
	cfg.filter = [PHPickerFilter imagesFilter];
	cfg.selectionLimit = 1;
	PHPickerViewController *picker = [[PHPickerViewController alloc] initWithConfiguration:cfg];
	picker.delegate = self;
	[self presentViewController:picker animated:YES completion:nil];
}

#pragma mark - AVCaptureMetadataOutputObjectsDelegate

- (void)captureOutput:(AVCaptureOutput *)output
didOutputMetadataObjects:(NSArray<__kindof AVMetadataObject *> *)metadataObjects
       fromConnection:(AVCaptureConnection *)connection {
	if (self.hasHandledResult) {
		return;
	}
	for (AVMetadataObject *obj in metadataObjects) {
		if ([obj isKindOfClass:[AVMetadataMachineReadableCodeObject class]]) {
			NSString *val = ((AVMetadataMachineReadableCodeObject *)obj).stringValue;
			if (val.length > 0) {
				[self finishWithScannedString:val];
				return;
			}
		}
	}
}

#pragma mark - PHPickerViewControllerDelegate

- (void)picker:(PHPickerViewController *)picker didFinishPicking:(NSArray<PHPickerResult *> *)results {
	[picker dismissViewControllerAnimated:YES completion:nil];
	PHPickerResult *first = results.firstObject;
	if (!first || ![first.itemProvider canLoadObjectOfClass:[UIImage class]]) {
		return;
	}
	[first.itemProvider loadObjectOfClass:[UIImage class] completionHandler:^(__kindof id<NSItemProviderReading> _Nullable object, NSError * _Nullable error) {
		UIImage *img = [object isKindOfClass:[UIImage class]] ? (UIImage *)object : nil;
		NSString *decoded = img ? [self decodeQRCodeFromImage:img] : nil;
		dispatch_async(dispatch_get_main_queue(), ^{
			if (decoded.length > 0) {
				[self finishWithScannedString:decoded];
			} else {
				UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"未识别到二维码"
				                                                               message:@"所选图片中没有检测到有效的二维码内容。"
				                                                        preferredStyle:UIAlertControllerStyleAlert];
				[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
				[self presentViewController:alert animated:YES completion:nil];
			}
		});
	}];
}

- (nullable NSString *)decodeQRCodeFromImage:(UIImage *)image {
	CIImage *ciImage = image.CIImage;
	if (!ciImage && image.CGImage) {
		ciImage = [CIImage imageWithCGImage:image.CGImage];
	}
	if (!ciImage) {
		return nil;
	}
	CIDetector *detector = [CIDetector detectorOfType:CIDetectorTypeQRCode
	                                          context:nil
	                                          options:@{CIDetectorAccuracy: CIDetectorAccuracyHigh}];
	NSArray<CIFeature *> *features = [detector featuresInImage:ciImage];
	for (CIFeature *f in features) {
		if ([f isKindOfClass:[CIQRCodeFeature class]]) {
			NSString *msg = ((CIQRCodeFeature *)f).messageString;
			if (msg.length > 0) {
				return msg;
			}
		}
	}
	return nil;
}

- (void)finishWithScannedString:(NSString *)rawText {
	if (self.hasHandledResult) {
		return;
	}
	self.hasHandledResult = YES;
	[self stopCaptureSession];

	UIImpactFeedbackGenerator *haptic = [[UIImpactFeedbackGenerator alloc] initWithStyle:UIImpactFeedbackStyleMedium];
	[haptic impactOccurred];

	void (^callback)(NSString *) = [self.onScannedText copy];
	[self dismissViewControllerAnimated:YES completion:^{
		if (callback) {
			callback(rawText);
		}
	}];
}

#pragma mark - 公共入口与智能识别导入流

+ (void)presentFromViewController:(UIViewController *)hostVC
                   onNodeImported:(nullable void (^)(void))onNodeImported
              onSubscriptionSaved:(nullable void (^)(void))onSubscriptionSaved {
	SBQRScannerViewController *scanner = [[SBQRScannerViewController alloc] init];
	__weak UIViewController *weakHost = hostVC;
	scanner.onScannedText = ^(NSString *rawText) {
		UIViewController *strongHost = weakHost;
		if (!strongHost) {
			return;
		}
		[self inspectAndConfirmScannedText:rawText
		                fromViewController:strongHost
		                    onNodeImported:onNodeImported
		               onSubscriptionSaved:onSubscriptionSaved];
	};
	UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:scanner];
	nav.modalPresentationStyle = UIModalPresentationFullScreen;
	[hostVC presentViewController:nav animated:YES completion:nil];
}

+ (void)inspectAndConfirmScannedText:(NSString *)rawText
                  fromViewController:(UIViewController *)hostVC
                      onNodeImported:(nullable void (^)(void))onNodeImported
                 onSubscriptionSaved:(nullable void (^)(void))onSubscriptionSaved {
	[[SBDaemonClient sharedClient] inspectScanContent:rawText completion:^(SBScanInspectResultModel * _Nullable result, NSError * _Nullable error) {
		if (error || !result) {
			UIAlertController *errAlert = [UIAlertController alertControllerWithTitle:@"无法识别二维码"
			                                                                  message:error.localizedDescription ?: @"未识别到有效的代理节点或订阅链接"
			                                                           preferredStyle:UIAlertControllerStyleAlert];
			[errAlert addAction:[UIAlertAction actionWithTitle:@"重新扫码" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
				[self presentFromViewController:hostVC onNodeImported:onNodeImported onSubscriptionSaved:onSubscriptionSaved];
			}]];
			[errAlert addAction:[UIAlertAction actionWithTitle:@"关闭" style:UIAlertActionStyleCancel handler:nil]];
			[hostVC presentViewController:errAlert animated:YES completion:nil];
			return;
		}

		if ([result.kind isEqualToString:@"subscription"]) {
			[self presentSubscriptionConfirmForResult:result
			                                  rawText:rawText
			                       fromViewController:hostVC
			                           onNodeImported:onNodeImported
			                      onSubscriptionSaved:onSubscriptionSaved];
		} else {
			[self presentNodeConfirmForResult:result
			                          rawText:rawText
			               fromViewController:hostVC
			                   onNodeImported:onNodeImported
			              onSubscriptionSaved:onSubscriptionSaved];
		}
	}];
}

+ (void)presentNodeConfirmForResult:(SBScanInspectResultModel *)result
                            rawText:(NSString *)rawText
                 fromViewController:(UIViewController *)hostVC
                     onNodeImported:(nullable void (^)(void))onNodeImported
                onSubscriptionSaved:(nullable void (^)(void))onSubscriptionSaved {
	NSMutableString *detail = [NSMutableString stringWithString:result.summary ?: @"识别为节点链接"];
	NSUInteger previewCount = MIN(result.nodes.count, (NSUInteger)3);
	for (NSUInteger i = 0; i < previewCount; i++) {
		SBNodeModel *n = result.nodes[i];
		[detail appendFormat:@"\n· [%@] %@ (%@:%ld)", n.type.uppercaseString, n.name, n.server, (long)n.port];
	}
	if (result.nodes.count > 3) {
		[detail appendFormat:@"\n…等共 %lu 个节点", (unsigned long)result.nodes.count];
	}

	UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"识别为节点链接"
	                                                               message:detail
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"导入节点" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		[[SBDaemonClient sharedClient] importNodesContent:rawText completion:^(NSInteger addedCount, SBProfileStateModel * _Nullable state, NSError * _Nullable error) {
			if (error) {
				[self showAlertOn:hostVC title:@"导入节点失败" message:error.localizedDescription];
				return;
			}
			if (onNodeImported) {
				onNodeImported();
			}
			[self showToastOn:hostVC message:[NSString stringWithFormat:@"已导入 %ld 个节点", (long)addedCount]];
		}];
	}]];

	if (result.ambiguous && result.subscriptionURL.length > 0) {
		[alert addAction:[UIAlertAction actionWithTitle:@"改按订阅链接添加" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
			[self presentSubscriptionConfirmForResult:result
			                                  rawText:rawText
			                       fromViewController:hostVC
			                           onNodeImported:onNodeImported
			                      onSubscriptionSaved:onSubscriptionSaved];
		}]];
	}

	[alert addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	[hostVC presentViewController:alert animated:YES completion:nil];
}

+ (void)presentSubscriptionConfirmForResult:(SBScanInspectResultModel *)result
                                    rawText:(NSString *)rawText
                         fromViewController:(UIViewController *)hostVC
                             onNodeImported:(nullable void (^)(void))onNodeImported
                        onSubscriptionSaved:(nullable void (^)(void))onSubscriptionSaved {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"识别为订阅链接"
	                                                               message:@"确认名称并保存到“订阅”列表后立即拉取节点"
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addTextFieldWithConfigurationHandler:^(UITextField * _Nonnull tf) {
		tf.placeholder = @"订阅名称";
		tf.text = result.suggestedName.length > 0 ? result.suggestedName : @"扫码订阅";
	}];
	[alert addTextFieldWithConfigurationHandler:^(UITextField * _Nonnull tf) {
		tf.placeholder = @"订阅 URL";
		tf.keyboardType = UIKeyboardTypeURL;
		tf.autocapitalizationType = UITextAutocapitalizationTypeNone;
		tf.autocorrectionType = UITextAutocorrectionTypeNo;
		tf.text = result.subscriptionURL ?: rawText;
	}];

	[alert addAction:[UIAlertAction actionWithTitle:@"保存并更新订阅" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		NSString *name = alert.textFields[0].text ?: @"扫码订阅";
		NSString *url = alert.textFields[1].text ?: @"";
		[[SBDaemonClient sharedClient] saveSubscriptionID:nil name:name url:url fetchNow:YES completion:^(SBSubscriptionModel * _Nullable sub, SBProfileStateModel * _Nullable state, NSString * _Nullable warning, NSError * _Nullable error) {
			if (error) {
				[self showAlertOn:hostVC title:@"添加订阅失败" message:error.localizedDescription];
				return;
			}
			if (onSubscriptionSaved) {
				onSubscriptionSaved();
			}
			if (warning.length > 0) {
				[self showAlertOn:hostVC title:@"订阅已保存，但拉取失败" message:warning];
			} else {
				[self showToastOn:hostVC message:[NSString stringWithFormat:@"订阅“%@”已导入 (%ld 个节点)", sub.name, (long)sub.nodeCount]];
			}
		}];
	}]];

	if (result.ambiguous && result.nodes.count > 0) {
		[alert addAction:[UIAlertAction actionWithTitle:@"改按代理节点导入" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
			[self presentNodeConfirmForResult:result
			                          rawText:rawText
			               fromViewController:hostVC
			                   onNodeImported:onNodeImported
			              onSubscriptionSaved:onSubscriptionSaved];
		}]];
	}

	[alert addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	[hostVC presentViewController:alert animated:YES completion:nil];
}

+ (void)showAlertOn:(UIViewController *)vc title:(NSString *)title message:(NSString *)message {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:title message:message preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
	[vc presentViewController:alert animated:YES completion:nil];
}

+ (void)showToastOn:(UIViewController *)vc message:(NSString *)message {
	UIAlertController *toast = [UIAlertController alertControllerWithTitle:nil message:message preferredStyle:UIAlertControllerStyleAlert];
	[vc presentViewController:toast animated:YES completion:^{
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.1 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
			[toast dismissViewControllerAnimated:YES completion:nil];
		});
	}];
}

@end
