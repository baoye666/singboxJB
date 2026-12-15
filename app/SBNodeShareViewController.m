#import "SBNodeShareViewController.h"
#import "SBDaemonClient.h"
#import "SBQRCodeEncoder.h"

@interface SBNodeShareViewController ()
@property (nonatomic, copy) NSString *nodeID;
@property (nonatomic, copy) NSString *displayName;
@property (nonatomic, copy, nullable) NSString *payload;
@property (nonatomic, copy) NSString *shareFormat;
@property (nonatomic, copy) NSArray<NSString *> *fallbackFields;
@property (nonatomic, strong, nullable) UIImage *qrImage;
@property (nonatomic, assign) BOOL isLoading;
@property (nonatomic, assign) BOOL isGeneratingQR;

@property (nonatomic, strong) UILabel *nameLabel;
@property (nonatomic, strong) UILabel *metaLabel;
@property (nonatomic, strong) UIView *qrFrame;
@property (nonatomic, strong) UIImageView *qrImageView;
@property (nonatomic, strong) UILabel *qrPlaceholderLabel;
@property (nonatomic, strong) UIActivityIndicatorView *spinner;
@property (nonatomic, strong) UILabel *statusLabel;
@property (nonatomic, strong) UITextView *payloadTextView;
@property (nonatomic, strong) UIButton *payloadCopyButton;
@property (nonatomic, strong) UIButton *shareButton;
@property (nonatomic, strong) UIButton *retryButton;
@end

@implementation SBNodeShareViewController

- (instancetype)initWithNodeID:(NSString *)nodeID nodeName:(NSString *)nodeName {
	self = [super initWithNibName:nil bundle:nil];
	if (self) {
		_nodeID = [nodeID copy] ?: @"";
		_displayName = [nodeName copy] ?: @"";
		_shareFormat = @"";
		_fallbackFields = @[];
	}
	return self;
}

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"分享节点";
	self.view.backgroundColor = [UIColor systemGroupedBackgroundColor];
	[self setupUI];
	[self loadShare];
}

- (void)viewDidDisappear:(BOOL)animated {
	[super viewDidDisappear:animated];
	if (self.isMovingFromParentViewController || self.isBeingDismissed) {
		// 分享内容包含密钥，离开页面后立即丢弃内存副本。
		self.payload = nil;
		self.qrImage = nil;
		self.qrImageView.image = nil;
		self.payloadTextView.text = @"";
	}
}

- (UIButton *)makeButtonWithTitle:(NSString *)title
                    configuration:(UIButtonConfiguration *)configuration
                           action:(SEL)action {
	configuration.title = title;
	configuration.cornerStyle = UIButtonConfigurationCornerStyleMedium;
	UIButton *button = [UIButton buttonWithConfiguration:configuration primaryAction:nil];
	button.translatesAutoresizingMaskIntoConstraints = NO;
	[button addTarget:self action:action forControlEvents:UIControlEventTouchUpInside];
	[button.heightAnchor constraintEqualToConstant:48.0].active = YES;
	return button;
}

- (void)setupUI {
	UIScrollView *scroll = [[UIScrollView alloc] init];
	scroll.translatesAutoresizingMaskIntoConstraints = NO;
	scroll.alwaysBounceVertical = YES;
	scroll.keyboardDismissMode = UIScrollViewKeyboardDismissModeOnDrag;
	[self.view addSubview:scroll];

	UIStackView *stack = [[UIStackView alloc] init];
	stack.translatesAutoresizingMaskIntoConstraints = NO;
	stack.axis = UILayoutConstraintAxisVertical;
	stack.alignment = UIStackViewAlignmentFill;
	stack.spacing = 14.0;
	[scroll addSubview:stack];

	self.nameLabel = [[UILabel alloc] init];
	self.nameLabel.font = [UIFont systemFontOfSize:20.0 weight:UIFontWeightBold];
	self.nameLabel.textColor = [UIColor labelColor];
	self.nameLabel.numberOfLines = 0;
	self.nameLabel.text = self.displayName.length > 0 ? self.displayName : @"节点";
	[stack addArrangedSubview:self.nameLabel];

	self.metaLabel = [[UILabel alloc] init];
	self.metaLabel.font = [UIFont systemFontOfSize:13.0 weight:UIFontWeightMedium];
	self.metaLabel.textColor = [UIColor secondaryLabelColor];
	self.metaLabel.numberOfLines = 0;
	self.metaLabel.text = @"正在读取节点信息…";
	[stack addArrangedSubview:self.metaLabel];

	UIView *qrHolder = [[UIView alloc] init];
	qrHolder.translatesAutoresizingMaskIntoConstraints = NO;
	[qrHolder.heightAnchor constraintEqualToConstant:260.0].active = YES;
	[stack addArrangedSubview:qrHolder];

	self.qrFrame = [[UIView alloc] init];
	self.qrFrame.translatesAutoresizingMaskIntoConstraints = NO;
	self.qrFrame.backgroundColor = [UIColor whiteColor];
	self.qrFrame.layer.cornerRadius = 16.0;
	self.qrFrame.layer.borderWidth = 1.0;
	self.qrFrame.layer.borderColor = [UIColor separatorColor].CGColor;
	self.qrFrame.clipsToBounds = YES;
	[qrHolder addSubview:self.qrFrame];

	self.qrImageView = [[UIImageView alloc] init];
	self.qrImageView.translatesAutoresizingMaskIntoConstraints = NO;
	self.qrImageView.contentMode = UIViewContentModeScaleAspectFit;
	self.qrImageView.backgroundColor = [UIColor whiteColor];
	self.qrImageView.hidden = YES;
	[self.qrFrame addSubview:self.qrImageView];

	self.qrPlaceholderLabel = [[UILabel alloc] init];
	self.qrPlaceholderLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.qrPlaceholderLabel.font = [UIFont systemFontOfSize:13.0];
	self.qrPlaceholderLabel.textColor = [UIColor secondaryLabelColor];
	self.qrPlaceholderLabel.textAlignment = NSTextAlignmentCenter;
	self.qrPlaceholderLabel.numberOfLines = 0;
	self.qrPlaceholderLabel.hidden = YES;
	[self.qrFrame addSubview:self.qrPlaceholderLabel];

	self.spinner = [[UIActivityIndicatorView alloc] initWithActivityIndicatorStyle:UIActivityIndicatorViewStyleLarge];
	self.spinner.translatesAutoresizingMaskIntoConstraints = NO;
	self.spinner.color = [UIColor systemGrayColor];
	self.spinner.hidesWhenStopped = YES;
	[self.qrFrame addSubview:self.spinner];

	self.statusLabel = [[UILabel alloc] init];
	self.statusLabel.font = [UIFont systemFontOfSize:13.0];
	self.statusLabel.textColor = [UIColor secondaryLabelColor];
	self.statusLabel.numberOfLines = 0;
	self.statusLabel.textAlignment = NSTextAlignmentCenter;
	[stack addArrangedSubview:self.statusLabel];

	UILabel *payloadTitle = [[UILabel alloc] init];
	payloadTitle.font = [UIFont systemFontOfSize:13.0 weight:UIFontWeightMedium];
	payloadTitle.textColor = [UIColor secondaryLabelColor];
	payloadTitle.numberOfLines = 0;
	payloadTitle.text = @"分享内容（含密钥，仅在本页内存中显示）";
	[stack addArrangedSubview:payloadTitle];

	self.payloadTextView = [[UITextView alloc] init];
	self.payloadTextView.translatesAutoresizingMaskIntoConstraints = NO;
	self.payloadTextView.editable = NO;
	self.payloadTextView.selectable = YES;
	self.payloadTextView.scrollEnabled = YES;
	self.payloadTextView.font = [UIFont monospacedSystemFontOfSize:12.0 weight:UIFontWeightRegular];
	self.payloadTextView.textColor = [UIColor labelColor];
	self.payloadTextView.backgroundColor = [UIColor secondarySystemGroupedBackgroundColor];
	self.payloadTextView.layer.cornerRadius = 10.0;
	self.payloadTextView.layer.masksToBounds = YES;
	self.payloadTextView.textContainerInset = UIEdgeInsetsMake(10.0, 10.0, 10.0, 10.0);
	self.payloadTextView.text = @"";
	[self.payloadTextView.heightAnchor constraintEqualToConstant:120.0].active = YES;
	[stack addArrangedSubview:self.payloadTextView];

	self.payloadCopyButton = [self makeButtonWithTitle:@"复制分享内容"
	                                 configuration:[UIButtonConfiguration filledButtonConfiguration]
	                                        action:@selector(copyTapped:)];
	self.payloadCopyButton.enabled = NO;
	[stack addArrangedSubview:self.payloadCopyButton];

	self.shareButton = [self makeButtonWithTitle:@"分享 / 保存二维码"
	                                  configuration:[UIButtonConfiguration grayButtonConfiguration]
	                                         action:@selector(shareTapped:)];
	self.shareButton.enabled = NO;
	[stack addArrangedSubview:self.shareButton];

	self.retryButton = [self makeButtonWithTitle:@"重试"
	                                   configuration:[UIButtonConfiguration grayButtonConfiguration]
	                                          action:@selector(retryTapped)];
	self.retryButton.hidden = YES;
	[stack addArrangedSubview:self.retryButton];

	UILabel *footer = [[UILabel alloc] init];
	footer.font = [UIFont systemFontOfSize:12.0];
	footer.textColor = [UIColor tertiaryLabelColor];
	footer.numberOfLines = 0;
	footer.text = @"分享内容仅在当前页面内存中保留，关闭页面后即丢弃，不会写入日志或持久化缓存。";
	[stack addArrangedSubview:footer];

	[NSLayoutConstraint activateConstraints:@[
		[scroll.topAnchor constraintEqualToAnchor:self.view.topAnchor],
		[scroll.leadingAnchor constraintEqualToAnchor:self.view.leadingAnchor],
		[scroll.trailingAnchor constraintEqualToAnchor:self.view.trailingAnchor],
		[scroll.bottomAnchor constraintEqualToAnchor:self.view.bottomAnchor],

		[stack.topAnchor constraintEqualToAnchor:scroll.contentLayoutGuide.topAnchor constant:18.0],
		[stack.bottomAnchor constraintEqualToAnchor:scroll.contentLayoutGuide.bottomAnchor constant:-24.0],
		[stack.leadingAnchor constraintEqualToAnchor:scroll.frameLayoutGuide.leadingAnchor constant:20.0],
		[stack.trailingAnchor constraintEqualToAnchor:scroll.frameLayoutGuide.trailingAnchor constant:-20.0],

		[self.qrFrame.centerXAnchor constraintEqualToAnchor:qrHolder.centerXAnchor],
		[self.qrFrame.centerYAnchor constraintEqualToAnchor:qrHolder.centerYAnchor],
		[self.qrFrame.widthAnchor constraintEqualToConstant:260.0],
		[self.qrFrame.heightAnchor constraintEqualToConstant:260.0],

		[self.qrImageView.topAnchor constraintEqualToAnchor:self.qrFrame.topAnchor constant:12.0],
		[self.qrImageView.bottomAnchor constraintEqualToAnchor:self.qrFrame.bottomAnchor constant:-12.0],
		[self.qrImageView.leadingAnchor constraintEqualToAnchor:self.qrFrame.leadingAnchor constant:12.0],
		[self.qrImageView.trailingAnchor constraintEqualToAnchor:self.qrFrame.trailingAnchor constant:-12.0],

		[self.qrPlaceholderLabel.centerXAnchor constraintEqualToAnchor:self.qrFrame.centerXAnchor],
		[self.qrPlaceholderLabel.centerYAnchor constraintEqualToAnchor:self.qrFrame.centerYAnchor],
		[self.qrPlaceholderLabel.leadingAnchor constraintGreaterThanOrEqualToAnchor:self.qrFrame.leadingAnchor constant:16.0],
		[self.qrPlaceholderLabel.trailingAnchor constraintLessThanOrEqualToAnchor:self.qrFrame.trailingAnchor constant:-16.0],

		[self.spinner.centerXAnchor constraintEqualToAnchor:self.qrFrame.centerXAnchor],
		[self.spinner.centerYAnchor constraintEqualToAnchor:self.qrFrame.centerYAnchor],
	]];
}

- (NSString *)formatLabel {
	if ([self.shareFormat isEqualToString:@"uri"]) {
		return @"分享链接";
	}
	if ([self.shareFormat isEqualToString:@"singbox-json"]) {
		return @"sing-box JSON";
	}
	return self.shareFormat.length > 0 ? self.shareFormat : @"未知格式";
}

- (nullable NSString *)fallbackNote {
	if (self.fallbackFields.count == 0) {
		return nil;
	}
	return [NSString stringWithFormat:@"分享链接无法完整表达以下字段：%@，已改用 sing-box JSON 保留全部参数。",
		[self.fallbackFields componentsJoinedByString:@"、"]];
}

- (void)updateStatusLabelGenerating:(BOOL)generating {
	NSMutableArray<NSString *> *lines = [NSMutableArray array];
	NSString *note = [self fallbackNote];
	if (note.length > 0) {
		[lines addObject:note];
	}
	if (generating) {
		[lines addObject:@"正在生成二维码…"];
	} else if (self.qrImage) {
		[lines addObject:@"使用系统相机或扫码工具扫描二维码，也可保存到相册或通过系统分享发送。"];
	} else {
		[lines addObject:@"当前内容无法生成二维码，可直接复制分享内容或通过系统分享发送文本。"];
	}
	self.statusLabel.text = [lines componentsJoinedByString:@"\n"];
	self.statusLabel.textColor = [UIColor secondaryLabelColor];
}

- (void)showLoadFailure:(NSString *)message {
	self.metaLabel.text = @"读取分享内容失败";
	self.statusLabel.text = message.length > 0 ? message : @"无法获取分享内容";
	self.statusLabel.textColor = [UIColor systemRedColor];
	self.qrImageView.image = nil;
	self.qrImageView.hidden = YES;
	self.qrPlaceholderLabel.text = @"无法生成二维码";
	self.qrPlaceholderLabel.hidden = NO;
	[self.spinner stopAnimating];
	self.payloadCopyButton.enabled = NO;
	self.shareButton.enabled = NO;
	self.retryButton.hidden = NO;
}

- (void)loadShare {
	if (self.isLoading) {
		return;
	}
	self.isLoading = YES;
	self.isGeneratingQR = NO;
	self.payload = nil;
	self.qrImage = nil;
	self.fallbackFields = @[];
	self.metaLabel.text = @"正在读取节点信息…";
	self.statusLabel.text = @"正在获取分享内容…";
	self.statusLabel.textColor = [UIColor secondaryLabelColor];
	self.payloadTextView.text = @"";
	self.qrImageView.image = nil;
	self.qrImageView.hidden = YES;
	self.qrPlaceholderLabel.hidden = YES;
	self.payloadCopyButton.enabled = NO;
	self.shareButton.enabled = NO;
	self.retryButton.hidden = YES;
	[self.spinner startAnimating];

	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] fetchNodeShareWithID:self.nodeID completion:^(NSDictionary * _Nullable share, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		strongSelf.isLoading = NO;
		if (error || !share) {
			[strongSelf showLoadFailure:error.localizedDescription ?: @"获取分享内容失败"];
			return;
		}
		NSString *payload = [share[@"payload"] isKindOfClass:[NSString class]] ? share[@"payload"] : @"";
		if (payload.length == 0) {
			[strongSelf showLoadFailure:@"分享内容为空"];
			return;
		}
		NSString *name = [share[@"name"] isKindOfClass:[NSString class]] ? share[@"name"] : @"";
		if (name.length > 0) {
			strongSelf.displayName = name;
			strongSelf.nameLabel.text = name;
		}
		NSString *type = [share[@"type"] isKindOfClass:[NSString class]] ? share[@"type"] : @"";
		NSString *format = [share[@"format"] isKindOfClass:[NSString class]] ? share[@"format"] : @"";
		strongSelf.shareFormat = format;
		NSMutableArray<NSString *> *fallback = [NSMutableArray array];
		id rawFallback = share[@"fallback_fields"];
		if ([rawFallback isKindOfClass:[NSArray class]]) {
			for (id item in (NSArray *)rawFallback) {
				if ([item isKindOfClass:[NSString class]]) {
					[fallback addObject:item];
				}
			}
		}
		strongSelf.fallbackFields = fallback;
		strongSelf.payload = payload;
		strongSelf.metaLabel.text = [NSString stringWithFormat:@"%@ · %@", type.length > 0 ? type : @"节点", [strongSelf formatLabel]];
		strongSelf.payloadTextView.text = payload;
		strongSelf.payloadCopyButton.enabled = YES;
		[strongSelf generateQRCodeForPayload:payload];
	}];
}

- (void)generateQRCodeForPayload:(NSString *)payload {
	self.isGeneratingQR = YES;
	self.shareButton.enabled = NO;
	self.qrImageView.hidden = YES;
	self.qrPlaceholderLabel.hidden = YES;
	[self.spinner startAnimating];
	[self updateStatusLabelGenerating:YES];

	__weak typeof(self) weakSelf = self;
	dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
		UIImage *image = [SBNodeShareViewController qrImageForPayload:payload];
		dispatch_async(dispatch_get_main_queue(), ^{
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (!strongSelf || ![strongSelf.payload isEqualToString:payload]) {
				return;
			}
			strongSelf.isGeneratingQR = NO;
			strongSelf.qrImage = image;
			[strongSelf.spinner stopAnimating];
			if (image) {
				strongSelf.qrImageView.image = image;
				strongSelf.qrImageView.hidden = NO;
				strongSelf.qrPlaceholderLabel.hidden = YES;
			} else {
				strongSelf.qrImageView.image = nil;
				strongSelf.qrImageView.hidden = YES;
				strongSelf.qrPlaceholderLabel.text = @"内容过长，无法生成二维码";
				strongSelf.qrPlaceholderLabel.hidden = NO;
			}
			strongSelf.shareButton.enabled = YES;
			[strongSelf updateStatusLabelGenerating:NO];
		});
	});
}

/// 纯 CPU 生成带 4 模块白色静区的二维码；不依赖 GPU/CoreImage，可在后台队列安全调用。
+ (nullable UIImage *)qrImageForPayload:(NSString *)payload {
	CGImageRef cgImage = [SBQRCodeEncoder newCGImageForPayload:payload error:NULL];
	if (!cgImage) {
		return nil;
	}
	UIImage *image = [UIImage imageWithCGImage:cgImage];
	CGImageRelease(cgImage);
	return image;
}

- (void)copyTapped:(UIButton *)sender {
	if (self.payload.length == 0) {
		return;
	}
	[UIPasteboard generalPasteboard].string = self.payload;
	UIButtonConfiguration *cfg = self.payloadCopyButton.configuration ?: [UIButtonConfiguration filledButtonConfiguration];
	cfg.title = @"已复制";
	self.payloadCopyButton.configuration = cfg;
	__weak typeof(self) weakSelf = self;
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.5 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf || strongSelf.payload.length == 0) {
			return;
		}
		UIButtonConfiguration *reset = strongSelf.payloadCopyButton.configuration;
		reset.title = @"复制分享内容";
		strongSelf.payloadCopyButton.configuration = reset;
	});
}

- (void)shareTapped:(UIButton *)sender {
	if (self.payload.length == 0) {
		return;
	}
	NSMutableArray *items = [NSMutableArray array];
	if (self.qrImage) {
		[items addObject:self.qrImage];
	}
	[items addObject:self.payload];
	UIActivityViewController *activity = [[UIActivityViewController alloc] initWithActivityItems:items applicationActivities:nil];
	if (activity.popoverPresentationController) {
		activity.popoverPresentationController.sourceView = sender;
		activity.popoverPresentationController.sourceRect = sender.bounds;
		activity.popoverPresentationController.permittedArrowDirections = 0;
	}
	[self presentViewController:activity animated:YES completion:nil];
}

- (void)retryTapped {
	[self loadShare];
}

@end
