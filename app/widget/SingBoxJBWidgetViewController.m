#import "SingBoxJBWidgetViewController.h"
#import <NotificationCenter/NotificationCenter.h>
#import "SBWidgetDaemonClient.h"

/// 与 App 内 SBFormatBytes 完全一致的 1024 进制格式化，保证负一屏与 App 显示同一个数字。
static NSString *SBWidgetFormatBytes(int64_t bytes) {
	if (bytes <= 0) {
		return @"0 B";
	}
	NSArray<NSString *> *units = @[@"B", @"KB", @"MB", @"GB", @"TB"];
	double value = (double)bytes;
	NSUInteger unit = 0;
	while (value >= 1024.0 && unit + 1 < units.count) {
		value /= 1024.0;
		unit++;
	}
	if (unit == 0) {
		return [NSString stringWithFormat:@"%lld B", (long long)bytes];
	}
	if (value < 10.0) {
		return [NSString stringWithFormat:@"%.2f %@", value, units[unit]];
	}
	if (value < 100.0) {
		return [NSString stringWithFormat:@"%.1f %@", value, units[unit]];
	}
	return [NSString stringWithFormat:@"%.0f %@", value, units[unit]];
}

static NSString *SBWidgetFormatRate(int64_t bytesPerSecond) {
	return [SBWidgetFormatBytes(bytesPerSecond) stringByAppendingString:@"/s"];
}

static NSString *SBWidgetTypeBadge(NSString *type) {
	if (type.length == 0) {
		return @"";
	}
	static NSDictionary<NSString *, NSString *> *map = nil;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		map = @{
			@"shadowsocks": @"SS",
			@"hysteria2": @"HY2",
			@"hysteria": @"HY",
			@"trojan": @"TJ",
			@"vmess": @"VM",
			@"vless": @"VL",
			@"tuic": @"TUIC",
			@"naive": @"NAIVE",
			@"socks": @"SOCKS",
			@"http": @"HTTP",
			@"wireguard": @"WG",
			@"ssh": @"SSH",
		};
	});
	NSString *badge = map[type.lowercaseString];
	return badge.length > 0 ? badge : type.uppercaseString;
}

@interface SingBoxJBWidgetViewController () <NCWidgetProviding>
@property (nonatomic, strong) UILabel *statusLabel;
@property (nonatomic, strong) UILabel *proxySpeedLabel;
@property (nonatomic, strong) UILabel *proxyTotalLabel;
@property (nonatomic, strong) UILabel *directSpeedLabel;
@property (nonatomic, strong) UILabel *directTotalLabel;
@property (nonatomic, strong) NSTimer *refreshTimer;
@property (nonatomic, assign) BOOL fetching;
@property (nonatomic, assign) NSUInteger refreshGeneration;
@property (nonatomic, assign) CFTimeInterval refreshStartedAt;
@end

@implementation SingBoxJBWidgetViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.view.backgroundColor = [UIColor clearColor];
	[self buildUI];
	[self applyStatus:nil traffic:nil];
	// 定时器不依赖 appearance 回调：Today 扩展复用进程时系统未必再次回调 viewWillAppear，
	// 只靠 viewWillAppear 启动会让数字停留在上一次快照。
	[self startRefreshTimer];
	[self refreshWithCompletion:nil];
}

- (void)buildUI {
	UIStackView *stack = [[UIStackView alloc] init];
	stack.axis = UILayoutConstraintAxisVertical;
	stack.alignment = UIStackViewAlignmentFill;
	stack.spacing = 4.0;
	stack.translatesAutoresizingMaskIntoConstraints = NO;
	[self.view addSubview:stack];

	_statusLabel = [[UILabel alloc] init];
	_statusLabel.font = [UIFont systemFontOfSize:13.0 weight:UIFontWeightSemibold];
	_statusLabel.textColor = [UIColor labelColor];
	_statusLabel.lineBreakMode = NSLineBreakByTruncatingTail;
	_statusLabel.numberOfLines = 1;

	[stack addArrangedSubview:_statusLabel];
	[stack addArrangedSubview:[self makeChannelRowWithName:@"代理"
	                                            speedLabel:&_proxySpeedLabel
	                                            totalLabel:&_proxyTotalLabel]];
	[stack addArrangedSubview:[self makeChannelRowWithName:@"直连"
	                                            speedLabel:&_directSpeedLabel
	                                            totalLabel:&_directTotalLabel]];

	[NSLayoutConstraint activateConstraints:@[
		[stack.leadingAnchor constraintEqualToAnchor:self.view.leadingAnchor constant:16.0],
		[stack.trailingAnchor constraintEqualToAnchor:self.view.trailingAnchor constant:-16.0],
		[stack.topAnchor constraintEqualToAnchor:self.view.topAnchor constant:12.0],
		[stack.bottomAnchor constraintLessThanOrEqualToAnchor:self.view.bottomAnchor constant:-10.0],
	]];
	// 状态行 + 代理行 + 直连行，与 App 内网速卡片的两行通道一一对应
	self.preferredContentSize = CGSizeMake(0.0, 100.0);
}

/// 构建一行“名称 + 速度 + 累计量”，与 App 的 makeTrafficRowWithName: 视觉一致。
- (UIStackView *)makeChannelRowWithName:(NSString *)name
                            speedLabel:(UILabel * __strong *)outSpeed
                            totalLabel:(UILabel * __strong *)outTotal {
	UILabel *nameLabel = [[UILabel alloc] init];
	nameLabel.font = [UIFont systemFontOfSize:11.5 weight:UIFontWeightMedium];
	nameLabel.textColor = [UIColor secondaryLabelColor];
	nameLabel.text = name;
	[nameLabel.widthAnchor constraintEqualToConstant:30.0].active = YES;
	[nameLabel setContentCompressionResistancePriority:UILayoutPriorityRequired
	                                           forAxis:UILayoutConstraintAxisHorizontal];

	UILabel *speed = [[UILabel alloc] init];
	speed.font = [UIFont monospacedDigitSystemFontOfSize:14.0 weight:UIFontWeightSemibold];
	speed.textColor = [UIColor labelColor];
	speed.text = @"~";
	speed.lineBreakMode = NSLineBreakByClipping;
	speed.numberOfLines = 1;
	speed.adjustsFontSizeToFitWidth = YES;
	speed.minimumScaleFactor = 0.7;
	[speed setContentCompressionResistancePriority:UILayoutPriorityDefaultLow
	                                       forAxis:UILayoutConstraintAxisHorizontal];

	UILabel *total = [[UILabel alloc] init];
	total.font = [UIFont monospacedDigitSystemFontOfSize:10.5 weight:UIFontWeightRegular];
	total.textColor = [UIColor tertiaryLabelColor];
	total.textAlignment = NSTextAlignmentRight;
	total.numberOfLines = 1;
	[total setContentHuggingPriority:UILayoutPriorityRequired forAxis:UILayoutConstraintAxisHorizontal];
	[total setContentCompressionResistancePriority:UILayoutPriorityRequired
	                                       forAxis:UILayoutConstraintAxisHorizontal];

	UIStackView *row = [[UIStackView alloc] initWithArrangedSubviews:@[nameLabel, speed, total]];
	row.axis = UILayoutConstraintAxisHorizontal;
	row.alignment = UIStackViewAlignmentCenter;
	row.spacing = 6.0;

	if (outSpeed != NULL) {
		*outSpeed = speed;
	}
	if (outTotal != NULL) {
		*outTotal = total;
	}
	return row;
}

- (void)viewWillAppear:(BOOL)animated {
	[super viewWillAppear:animated];
	[self startRefreshTimer];
	[self refreshWithCompletion:nil];
}

- (void)dealloc {
	[_refreshTimer invalidate];
	_refreshTimer = nil;
}

- (void)startRefreshTimer {
	if (self.refreshTimer != nil) {
		return;
	}
	NSTimer *timer = [NSTimer timerWithTimeInterval:1.0
	                                  target:self
	                                selector:@selector(refreshTick)
	                                userInfo:nil
	                                 repeats:YES];
	timer.tolerance = 0.2;
	// 加入 common modes：负一屏滚动时主 run loop 处于 tracking 模式，
	// 只挂在 default mode 上的定时器会被暂停，看起来同样像“不动”。
	[[NSRunLoop mainRunLoop] addTimer:timer forMode:NSRunLoopCommonModes];
	self.refreshTimer = timer;
}

- (void)refreshTick {
	[self refreshWithCompletion:nil];
}

- (void)refreshWithCompletion:(void (^ _Nullable)(BOOL success))completion {
	// 3 秒内只允许一次刷新；超时未回包（扩展被挂起后旧任务可能永远不回调）则放行新一轮，
	// 旧回调靠 generation 丢弃，避免 fetching 卡在 YES 导致小组件永久冻结。
	CFAbsoluteTime now = CFAbsoluteTimeGetCurrent();
	if (self.fetching && now - self.refreshStartedAt < 3.0) {
		if (completion != nil) {
			completion(NO);
		}
		return;
	}
	self.fetching = YES;
	self.refreshStartedAt = now;
	NSUInteger generation = self.refreshGeneration + 1;
	self.refreshGeneration = generation;

	__block NSDictionary *traffic = nil;
	__block NSDictionary *status = nil;
	__block NSInteger pending = 2;
	void (^finish)(void) = ^{
		if (pending > 0) {
			pending -= 1;
		}
		if (pending > 0) {
			return;
		}
		dispatch_async(dispatch_get_main_queue(), ^{
			if (generation != self.refreshGeneration) {
				return;
			}
			self.fetching = NO;
			[self applyStatus:status traffic:traffic];
			if (completion != nil) {
				completion(status != nil || traffic != nil);
			}
		});
	};

	[[SBWidgetDaemonClient sharedClient] fetchTraffic:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		traffic = json;
		finish();
	}];
	[[SBWidgetDaemonClient sharedClient] fetchStatus:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		status = json;
		finish();
	}];
}

- (void)applyStatus:(NSDictionary * _Nullable)status traffic:(NSDictionary * _Nullable)traffic {
	BOOL reachable = (status != nil || traffic != nil);
	BOOL running = [traffic[@"running"] boolValue] || [status[@"running"] boolValue];

	if (!reachable) {
		[self setStatusText:@"● 守护进程未连接" color:[UIColor systemRedColor]];
		[self applyChannel:nil toSpeedLabel:self.proxySpeedLabel totalLabel:self.proxyTotalLabel placeholder:@"↓ --   ↑ --"];
		[self applyChannel:nil toSpeedLabel:self.directSpeedLabel totalLabel:self.directTotalLabel placeholder:@"↓ --   ↑ --"];
		return;
	}

	if (!running) {
		[self setStatusText:@"● 代理未运行" color:[UIColor systemGrayColor]];
		[self applyChannel:nil toSpeedLabel:self.proxySpeedLabel totalLabel:self.proxyTotalLabel placeholder:@"↓ ~   ↑ ~"];
		[self applyChannel:nil toSpeedLabel:self.directSpeedLabel totalLabel:self.directTotalLabel placeholder:@"↓ ~   ↑ ~"];
		return;
	}

	NSString *nodeName = traffic[@"active_node_name"];
	if (![nodeName isKindOfClass:[NSString class]] || nodeName.length == 0) {
		nodeName = status[@"selected_node_name"];
	}
	if (![nodeName isKindOfClass:[NSString class]]) {
		nodeName = @"";
	}
	NSString *nodeType = status[@"selected_node_type"];
	if (![nodeType isKindOfClass:[NSString class]]) {
		nodeType = @"";
	}

	NSString *title = nodeName.length > 0 ? nodeName : @"自定义配置";
	NSString *badge = SBWidgetTypeBadge(nodeType);
	if (badge.length > 0) {
		title = [NSString stringWithFormat:@"%@ [%@]", title, badge];
	}
	[self setStatusText:[NSString stringWithFormat:@"● 运行中 · %@", title] color:[UIColor systemGreenColor]];

	// 与 App 一致：代理、直连各占一行，各自显示实时速度与累计流量。
	[self applyChannel:traffic[@"proxy"]
	       toSpeedLabel:self.proxySpeedLabel
	         totalLabel:self.proxyTotalLabel
	        placeholder:@"↓ --   ↑ --"];
	[self applyChannel:traffic[@"direct"]
	       toSpeedLabel:self.directSpeedLabel
	         totalLabel:self.directTotalLabel
	        placeholder:@"↓ --   ↑ --"];
}

/// 把 /api/traffic 里的一个通道写入对应行；通道缺失时退回占位符。
- (void)applyChannel:(NSDictionary * _Nullable)channel
        toSpeedLabel:(UILabel *)speedLabel
          totalLabel:(UILabel *)totalLabel
         placeholder:(NSString *)placeholder {
	if (![channel isKindOfClass:[NSDictionary class]]) {
		speedLabel.text = placeholder;
		speedLabel.textColor = [UIColor tertiaryLabelColor];
		totalLabel.text = @"";
		return;
	}
	speedLabel.text = [NSString stringWithFormat:@"↓ %@   ↑ %@",
		SBWidgetFormatRate([channel[@"down_speed"] longLongValue]),
		SBWidgetFormatRate([channel[@"up_speed"] longLongValue])];
	speedLabel.textColor = [UIColor labelColor];
	totalLabel.text = [NSString stringWithFormat:@"共 %@",
		SBWidgetFormatBytes([channel[@"up_total"] longLongValue] + [channel[@"down_total"] longLongValue])];
}

- (void)setStatusText:(NSString *)text color:(UIColor *)color {
	NSMutableAttributedString *attr = [[NSMutableAttributedString alloc] initWithString:text];
	[attr addAttribute:NSFontAttributeName
	             value:[UIFont systemFontOfSize:13.0 weight:UIFontWeightSemibold]
	             range:NSMakeRange(0, attr.length)];
	if (attr.length > 0) {
		[attr addAttribute:NSForegroundColorAttributeName value:color range:NSMakeRange(0, 1)];
	}
	self.statusLabel.attributedText = attr;
}

#pragma mark - NCWidgetProviding

- (void)widgetPerformUpdateWithCompletionHandler:(void (^)(NCUpdateResult))completionHandler {
	[self refreshWithCompletion:^(BOOL success) {
		completionHandler(success ? NCUpdateResultNewData : NCUpdateResultNoData);
	}];
}

@end
