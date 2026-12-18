#import "SBNodesViewController.h"
#import "SBDaemonClient.h"
#import "SBModels.h"
#import "SBNodeFormSchema.h"
#import "SBNodeFormViewController.h"
#import "SBProtocolPickerViewController.h"
#import "SBNodeShareViewController.h"
#import "SBQRScannerViewController.h"
#import "SBVPNDetector.h"
#import "SBSettingsViewController.h"

static NSString *const kSBGroupAllID = @"__all__";
static NSString *const kSBGroupManualID = @"manual";

/// 以 1024 为进制格式化字节数（B/KB/MB/GB/TB）。
static NSString *SBFormatBytes(int64_t bytes) {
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

/// 速率显示：字节/秒。
static NSString *SBFormatSpeed(int64_t bytesPerSecond) {
	return [SBFormatBytes(bytesPerSecond) stringByAppendingString:@"/s"];
}

typedef NS_ENUM(NSInteger, SBNodeLatencySortMode) {
	SBNodeLatencySortModeDefault = 0,
	SBNodeLatencySortModeAscending = 1,
};

/// 延迟排序分组：0=成功测速，1=未测速，2=失败/超时。
static NSInteger SBNodeLatencyRank(SBNodeModel *node) {
	if (node.latencyMs < 0 || node.latencyError.length > 0) {
		return 2;
	}
	if (node.latencyMs > 0) {
		return 0;
	}
	return 1;
}

/// 汇总测速结果中的成功与失败数量。
static void SBNodePingCountResults(NSDictionary<NSString *, NSDictionary *> *results, NSInteger *success, NSInteger *failure) {
	NSInteger ok = 0;
	NSInteger bad = 0;
	for (id value in results.allValues) {
		if (![value isKindOfClass:[NSDictionary class]]) {
			continue;
		}
		NSDictionary *result = (NSDictionary *)value;
		id err = result[@"error"];
		BOOL failed = ([err isKindOfClass:[NSString class]] && ((NSString *)err).length > 0) || [result[@"latency_ms"] integerValue] <= 0;
		if (failed) {
			bad++;
		} else {
			ok++;
		}
	}
	if (success) {
		*success = ok;
	}
	if (failure) {
		*failure = bad;
	}
}

@interface SBNodeTableCell : UITableViewCell
@property (nonatomic, strong) UILabel *protoBadgeLabel;
@property (nonatomic, strong) UILabel *nameLabel;
@property (nonatomic, strong) UILabel *detailLabel;
@property (nonatomic, strong) UILabel *trafficLabel;
@property (nonatomic, strong) UIStackView *subtitleStack;
@property (nonatomic, strong) UILabel *latencyLabel;
@end

@implementation SBNodeTableCell

- (instancetype)initWithStyle:(UITableViewCellStyle)style reuseIdentifier:(NSString *)reuseIdentifier {
	self = [super initWithStyle:style reuseIdentifier:reuseIdentifier];
	if (self) {
		_protoBadgeLabel = [[UILabel alloc] init];
		_protoBadgeLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_protoBadgeLabel.font = [UIFont monospacedSystemFontOfSize:10.5 weight:UIFontWeightBold];
		_protoBadgeLabel.textAlignment = NSTextAlignmentCenter;
		_protoBadgeLabel.textColor = [UIColor whiteColor];
		_protoBadgeLabel.layer.cornerRadius = 5.0;
		_protoBadgeLabel.layer.masksToBounds = YES;
		[self.contentView addSubview:_protoBadgeLabel];

		_nameLabel = [[UILabel alloc] init];
		_nameLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_nameLabel.font = [UIFont systemFontOfSize:15.5 weight:UIFontWeightMedium];
		_nameLabel.lineBreakMode = NSLineBreakByTruncatingTail;
		[self.contentView addSubview:_nameLabel];

		_detailLabel = [[UILabel alloc] init];
		_detailLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_detailLabel.font = [UIFont systemFontOfSize:12.0 weight:UIFontWeightRegular];
		_detailLabel.textColor = [UIColor secondaryLabelColor];
		_detailLabel.lineBreakMode = NSLineBreakByTruncatingMiddle;

		_trafficLabel = [[UILabel alloc] init];
		_trafficLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_trafficLabel.font = [UIFont monospacedDigitSystemFontOfSize:11.0 weight:UIFontWeightRegular];
		_trafficLabel.textColor = [UIColor secondaryLabelColor];
		_trafficLabel.lineBreakMode = NSLineBreakByTruncatingTail;
		_trafficLabel.hidden = YES;

		// detail 与流量文本纵向堆叠，隐藏流量行时高度自动回收。
		_subtitleStack = [[UIStackView alloc] initWithArrangedSubviews:@[_detailLabel, _trafficLabel]];
		_subtitleStack.translatesAutoresizingMaskIntoConstraints = NO;
		_subtitleStack.axis = UILayoutConstraintAxisVertical;
		_subtitleStack.spacing = 3.0;
		[self.contentView addSubview:_subtitleStack];

		_latencyLabel = [[UILabel alloc] init];
		_latencyLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_latencyLabel.font = [UIFont monospacedDigitSystemFontOfSize:12.5 weight:UIFontWeightSemibold];
		_latencyLabel.textAlignment = NSTextAlignmentRight;
		[_latencyLabel setContentCompressionResistancePriority:UILayoutPriorityRequired forAxis:UILayoutConstraintAxisHorizontal];
		[_latencyLabel setContentHuggingPriority:UILayoutPriorityRequired forAxis:UILayoutConstraintAxisHorizontal];
		[self.contentView addSubview:_latencyLabel];

		[NSLayoutConstraint activateConstraints:@[
			[_protoBadgeLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:14.0],
			[_protoBadgeLabel.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],
			[_protoBadgeLabel.widthAnchor constraintGreaterThanOrEqualToConstant:52.0],
			[_protoBadgeLabel.heightAnchor constraintEqualToConstant:22.0],

			[_latencyLabel.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-12.0],
			[_latencyLabel.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],
			[_latencyLabel.widthAnchor constraintGreaterThanOrEqualToConstant:48.0],

			[_nameLabel.topAnchor constraintEqualToAnchor:self.contentView.topAnchor constant:10.0],
			[_nameLabel.leadingAnchor constraintEqualToAnchor:_protoBadgeLabel.trailingAnchor constant:10.0],
			[_nameLabel.trailingAnchor constraintLessThanOrEqualToAnchor:_latencyLabel.leadingAnchor constant:-8.0],

			[_subtitleStack.topAnchor constraintEqualToAnchor:_nameLabel.bottomAnchor constant:3.0],
			[_subtitleStack.leadingAnchor constraintEqualToAnchor:_nameLabel.leadingAnchor],
			[_subtitleStack.trailingAnchor constraintLessThanOrEqualToAnchor:_latencyLabel.leadingAnchor constant:-8.0],
			[_subtitleStack.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-10.0],
		]];
	}
	return self;
}

- (void)configureWithNode:(SBNodeModel *)node selected:(BOOL)selected traffic:(SBTrackStatModel *)traffic isActive:(BOOL)isActive {
	NSString *typeUpper = node.type.uppercaseString;
	if ([node.type isEqualToString:@"shadowsocks"]) {
		typeUpper = @"SS";
	} else if ([node.type isEqualToString:@"hysteria2"]) {
		typeUpper = @"HY2";
	}
	self.protoBadgeLabel.text = [NSString stringWithFormat:@" %@ ", typeUpper];
	self.protoBadgeLabel.backgroundColor = [self colorForType:node.type];

	self.nameLabel.text = node.name.length > 0 ? node.name : node.server;
	self.detailLabel.text = [NSString stringWithFormat:@"%@:%ld · %@", node.server, (long)node.port,
		node.groupName.length > 0 ? node.groupName : @"手动导入"];

	if (node.latencyMs > 0) {
		self.latencyLabel.text = [NSString stringWithFormat:@"%ld ms", (long)node.latencyMs];
		if (node.latencyMs < 150) {
			self.latencyLabel.textColor = [UIColor systemGreenColor];
		} else if (node.latencyMs < 350) {
			self.latencyLabel.textColor = [UIColor systemOrangeColor];
		} else {
			self.latencyLabel.textColor = [UIColor systemRedColor];
		}
	} else if (node.latencyMs < 0) {
		self.latencyLabel.text = @"超时";
		self.latencyLabel.textColor = [UIColor systemRedColor];
	} else {
		self.latencyLabel.text = @"--";
		self.latencyLabel.textColor = [UIColor tertiaryLabelColor];
	}

	self.accessoryType = selected ? UITableViewCellAccessoryCheckmark : UITableViewCellAccessoryNone;
	self.backgroundColor = selected ? [UIColor tertiarySystemFillColor] : [UIColor secondarySystemGroupedBackgroundColor];
	[self configureTraffic:traffic isActive:isActive];
}

/// 只刷新第三行流量文本，避免轮询时重建整个 cell。
- (void)configureTraffic:(SBTrackStatModel *)traffic isActive:(BOOL)isActive {
	if (!traffic || (traffic.upTotal <= 0 && traffic.downTotal <= 0)) {
		self.trafficLabel.hidden = YES;
		self.trafficLabel.text = nil;
		return;
	}
	self.trafficLabel.hidden = NO;
	if (isActive) {
		self.trafficLabel.text = [NSString stringWithFormat:@"↑ %@  ↓ %@ · 共 ↑%@ ↓%@",
			SBFormatSpeed(traffic.upSpeed), SBFormatSpeed(traffic.downSpeed),
			SBFormatBytes(traffic.upTotal), SBFormatBytes(traffic.downTotal)];
		self.trafficLabel.textColor = [UIColor systemBlueColor];
	} else {
		self.trafficLabel.text = [NSString stringWithFormat:@"代理 ↑%@  ↓%@",
			SBFormatBytes(traffic.upTotal), SBFormatBytes(traffic.downTotal)];
		self.trafficLabel.textColor = [UIColor secondaryLabelColor];
	}
}

- (UIColor *)colorForType:(NSString *)type {
	if ([type isEqualToString:@"naive"]) {
		return [UIColor systemIndigoColor];
	}
	if ([type isEqualToString:@"vless"]) {
		return [UIColor systemBlueColor];
	}
	if ([type isEqualToString:@"hysteria2"] || [type isEqualToString:@"tuic"]) {
		return [UIColor systemPurpleColor];
	}
	if ([type isEqualToString:@"trojan"]) {
		return [UIColor systemTealColor];
	}
	if ([type isEqualToString:@"vmess"]) {
		return [UIColor systemOrangeColor];
	}
	if ([type isEqualToString:@"shadowsocks"]) {
		return [UIColor systemGreenColor];
	}
	return [UIColor systemGrayColor];
}

@end

@interface SBManualImportViewController : UIViewController
@property (nonatomic, strong) UITextView *textView;
@property (nonatomic, copy) void (^onImported)(void);
@end

@implementation SBManualImportViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"导入节点 / 链接";
	self.view.backgroundColor = [UIColor systemBackgroundColor];

	self.navigationItem.leftBarButtonItem = [[UIBarButtonItem alloc] initWithTitle:@"取消"
	                                                                         style:UIBarButtonItemStylePlain
	                                                                        target:self
	                                                                        action:@selector(closeTapped)];
	UIBarButtonItem *pasteItem = [[UIBarButtonItem alloc] initWithTitle:@"粘贴"
	                                                              style:UIBarButtonItemStylePlain
	                                                             target:self
	                                                             action:@selector(pasteTapped)];
	UIBarButtonItem *importItem = [[UIBarButtonItem alloc] initWithTitle:@"导入"
	                                                               style:UIBarButtonItemStyleDone
	                                                              target:self
	                                                              action:@selector(importTapped)];
	self.navigationItem.rightBarButtonItems = @[importItem, pasteItem];

	UILabel *hint = [[UILabel alloc] init];
	hint.translatesAutoresizingMaskIntoConstraints = NO;
	hint.numberOfLines = 0;
	hint.font = [UIFont systemFontOfSize:12.5];
	hint.textColor = [UIColor secondaryLabelColor];
	hint.text = @"支持单条或多行粘贴 vless://、vmess://、trojan://、ss://、hysteria2://、tuic://、naive+https://、naive+quic://、anytls://、socks://、http://，以及 Base64 / Clash YAML / sing-box JSON。";
	[self.view addSubview:hint];

	self.textView = [[UITextView alloc] init];
	self.textView.translatesAutoresizingMaskIntoConstraints = NO;
	self.textView.font = [UIFont monospacedSystemFontOfSize:12.0 weight:UIFontWeightRegular];
	self.textView.autocapitalizationType = UITextAutocapitalizationTypeNone;
	self.textView.autocorrectionType = UITextAutocorrectionTypeNo;
	self.textView.smartQuotesType = UITextSmartQuotesTypeNo;
	self.textView.backgroundColor = [UIColor secondarySystemBackgroundColor];
	self.textView.layer.cornerRadius = 10.0;
	self.textView.textContainerInset = UIEdgeInsetsMake(10, 10, 10, 10);
	[self.view addSubview:self.textView];

	UILayoutGuide *safe = self.view.safeAreaLayoutGuide;
	[NSLayoutConstraint activateConstraints:@[
		[hint.topAnchor constraintEqualToAnchor:safe.topAnchor constant:12.0],
		[hint.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[hint.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],

		[self.textView.topAnchor constraintEqualToAnchor:hint.bottomAnchor constant:10.0],
		[self.textView.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[self.textView.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],
		[self.textView.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor constant:-16.0],
	]];

	NSString *clip = [UIPasteboard generalPasteboard].string;
	if (clip.length > 0 && ([clip containsString:@"://"] || [clip containsString:@"proxies:"] || [clip hasPrefix:@"{"])) {
		self.textView.text = clip;
	}
}

- (void)pasteTapped {
	NSString *clip = [UIPasteboard generalPasteboard].string;
	if (clip.length > 0) {
		self.textView.text = clip;
	}
}

- (void)closeTapped {
	[self dismissViewControllerAnimated:YES completion:nil];
}

- (void)importTapped {
	NSString *raw = self.textView.text ?: @"";
	self.navigationItem.rightBarButtonItem.enabled = NO;
	[[SBDaemonClient sharedClient] importNodesContent:raw completion:^(NSInteger addedCount, SBProfileStateModel * _Nullable state, NSError * _Nullable error) {
		self.navigationItem.rightBarButtonItem.enabled = YES;
		if (error) {
			UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"导入失败"
			                                                               message:error.localizedDescription
			                                                        preferredStyle:UIAlertControllerStyleAlert];
			[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
			[self presentViewController:alert animated:YES completion:nil];
			return;
		}
		if (self.onImported) {
			self.onImported();
		}
		[self dismissViewControllerAnimated:YES completion:nil];
	}];
}

@end

@interface SBNodesViewController () <UITableViewDataSource, UITableViewDelegate>
@property (nonatomic, strong) UIView *controlCard;
@property (nonatomic, strong) UIView *statusDot;
@property (nonatomic, strong) UILabel *statusTitleLabel;
@property (nonatomic, strong) UILabel *statusDetailLabel;
@property (nonatomic, strong) UISegmentedControl *modeControl;
@property (nonatomic, strong) UIButton *toggleButton;
@property (nonatomic, strong) UIActivityIndicatorView *actionSpinner;

@property (nonatomic, strong) UIView *trafficCard;
@property (nonatomic, strong) UILabel *trafficTitleLabel;
@property (nonatomic, strong) UILabel *proxySpeedLabel;
@property (nonatomic, strong) UILabel *proxyTotalLabel;
@property (nonatomic, strong) UILabel *directSpeedLabel;
@property (nonatomic, strong) UILabel *directTotalLabel;
@property (nonatomic, strong) SBTrafficModel *traffic;
@property (nonatomic, strong) NSTimer *trafficTimer;

@property (nonatomic, strong) UIScrollView *groupScrollView;
@property (nonatomic, strong) UIStackView *groupStackView;
@property (nonatomic, strong) UITableView *tableView;
@property (nonatomic, strong) UILabel *emptyLabel;

@property (nonatomic, strong) SBStatusModel *latestStatus;
@property (nonatomic, strong) SBProfileStateModel *profileState;
@property (nonatomic, strong) NSArray<SBNodeModel *> *filteredNodes;
/// 当前分组未经排序的原始顺序（测速目标与分组计数使用）。
@property (nonatomic, copy) NSArray<SBNodeModel *> *groupNodes;
@property (nonatomic, copy) NSString *selectedGroupID;
@property (nonatomic, assign) SBNodeLatencySortMode latencySortMode;
@property (nonatomic, strong) UIBarButtonItem *pingItem;
@property (nonatomic, strong) UIBarButtonItem *sortItem;

@property (nonatomic, assign) BOOL isTransitioning;
@property (nonatomic, assign) BOOL isPolling;
@property (nonatomic, strong) NSTimer *pollTimer;

@property (nonatomic, strong) SBNodePingJobModel *pingJob;
@property (nonatomic, strong) NSTimer *pingPollTimer;
@property (nonatomic, assign) BOOL isPingStarting;
@property (nonatomic, assign) BOOL isPingCancelling;
@property (nonatomic, assign) BOOL isPingPollInFlight;
@property (nonatomic, assign) NSInteger pingPollFailures;
@property (nonatomic, assign) BOOL isPageVisible;
@property (nonatomic, strong) NSMutableSet<NSString *> *cloningNodeIDs;
@end

@implementation SBNodesViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"节点";
	self.view.backgroundColor = [UIColor systemGroupedBackgroundColor];
	_selectedGroupID = kSBGroupAllID;
	_filteredNodes = @[];
	_groupNodes = @[];
	_latencySortMode = SBNodeLatencySortModeDefault;
	_cloningNodeIDs = [NSMutableSet set];

	[self setupNavigationBar];
	[self setupUI];

	[[NSNotificationCenter defaultCenter] addObserver:self
	                                         selector:@selector(appDidBecomeActive)
	                                             name:UIApplicationDidBecomeActiveNotification
	                                           object:nil];
	[[NSNotificationCenter defaultCenter] addObserver:self
	                                         selector:@selector(appDidEnterBackground)
	                                             name:UIApplicationDidEnterBackgroundNotification
	                                           object:nil];

	[self refreshProfilesAndStatus];
}

- (void)viewWillAppear:(BOOL)animated {
	[super viewWillAppear:animated];
	self.isPageVisible = YES;
	[self refreshProfilesAndStatus];
	[self startPolling];
	if (self.pingJob) {
		[self startPingPolling];
	}
}

- (void)viewWillDisappear:(BOOL)animated {
	[super viewWillDisappear:animated];
	self.isPageVisible = NO;
	[self stopPolling];
	[self stopTrafficPolling];
	[self stopPingPolling];
}

- (void)dealloc {
	[self stopPolling];
	[self stopTrafficPolling];
	[self stopPingPolling];
	[[NSNotificationCenter defaultCenter] removeObserver:self];
}

- (void)openSettingsTapped {
	SBSettingsViewController *controller = [[SBSettingsViewController alloc] init];
	[self.navigationController pushViewController:controller animated:YES];
}

- (void)setupNavigationBar {
	UIBarButtonItem *pingItem = [[UIBarButtonItem alloc] initWithTitle:@"测速"
	                                                             style:UIBarButtonItemStylePlain
	                                                            target:nil
	                                                            action:NULL];
	self.pingItem = pingItem;
	UIBarButtonItem *settingsItem = [[UIBarButtonItem alloc] initWithImage:[UIImage systemImageNamed:@"gearshape"]
	                                                                style:UIBarButtonItemStylePlain
	                                                               target:self
	                                                               action:@selector(openSettingsTapped)];
	settingsItem.accessibilityLabel = @"设置";
	self.navigationItem.leftBarButtonItems = @[settingsItem, pingItem];

	UIBarButtonItem *sortItem = [[UIBarButtonItem alloc] initWithTitle:@"排序"
	                                                             style:UIBarButtonItemStylePlain
	                                                            target:nil
	                                                            action:NULL];
	self.sortItem = sortItem;

	UIBarButtonItem *addItem = [[UIBarButtonItem alloc] initWithBarButtonSystemItem:UIBarButtonSystemItemAdd
	                                                                         target:self
	                                                                         action:@selector(addMenuTapped)];
	UIBarButtonItem *refreshItem = [[UIBarButtonItem alloc] initWithBarButtonSystemItem:UIBarButtonSystemItemRefresh
	                                                                             target:self
	                                                                             action:@selector(refreshProfilesAndStatus)];
	self.navigationItem.rightBarButtonItems = @[addItem, refreshItem, sortItem];
	[self updatePingMenu];
	[self updateSortMenu];
}

/// 构造一行「通道名 + 速度 + 累计」的水平布局。
- (UIStackView *)makeTrafficRowWithName:(NSString *)name {
	UILabel *nameLabel = [[UILabel alloc] init];
	nameLabel.font = [UIFont systemFontOfSize:12.5 weight:UIFontWeightMedium];
	nameLabel.textColor = [UIColor secondaryLabelColor];
	nameLabel.text = name;
	[nameLabel.widthAnchor constraintEqualToConstant:30.0].active = YES;

	UILabel *speedLabel = [[UILabel alloc] init];
	speedLabel.font = [UIFont monospacedDigitSystemFontOfSize:13.0 weight:UIFontWeightMedium];
	speedLabel.textColor = [UIColor labelColor];
	speedLabel.text = @"~";

	UILabel *totalLabel = [[UILabel alloc] init];
	totalLabel.font = [UIFont monospacedDigitSystemFontOfSize:11.0 weight:UIFontWeightRegular];
	totalLabel.textColor = [UIColor tertiaryLabelColor];
	totalLabel.textAlignment = NSTextAlignmentRight;
	[totalLabel setContentHuggingPriority:UILayoutPriorityRequired forAxis:UILayoutConstraintAxisHorizontal];
	[totalLabel setContentCompressionResistancePriority:UILayoutPriorityRequired forAxis:UILayoutConstraintAxisHorizontal];

	UIStackView *row = [[UIStackView alloc] initWithArrangedSubviews:@[nameLabel, speedLabel, totalLabel]];
	row.translatesAutoresizingMaskIntoConstraints = NO;
	row.axis = UILayoutConstraintAxisHorizontal;
	row.alignment = UIStackViewAlignmentCenter;
	row.spacing = 8.0;
	return row;
}

- (void)setupUI {
	UILayoutGuide *safe = self.view.safeAreaLayoutGuide;

	// 顶部主控卡片
	self.controlCard = [[UIView alloc] init];
	self.controlCard.translatesAutoresizingMaskIntoConstraints = NO;
	self.controlCard.backgroundColor = [UIColor secondarySystemGroupedBackgroundColor];
	self.controlCard.layer.cornerRadius = 14.0;
	[self.view addSubview:self.controlCard];

	self.statusDot = [[UIView alloc] init];
	self.statusDot.translatesAutoresizingMaskIntoConstraints = NO;
	self.statusDot.layer.cornerRadius = 5.5;
	self.statusDot.backgroundColor = [UIColor systemGrayColor];
	[self.controlCard addSubview:self.statusDot];

	self.statusTitleLabel = [[UILabel alloc] init];
	self.statusTitleLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.statusTitleLabel.font = [UIFont systemFontOfSize:16.5 weight:UIFontWeightSemibold];
	self.statusTitleLabel.text = @"正在连接守护进程...";
	[self.controlCard addSubview:self.statusTitleLabel];

	self.statusDetailLabel = [[UILabel alloc] init];
	self.statusDetailLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.statusDetailLabel.font = [UIFont systemFontOfSize:12.0];
	self.statusDetailLabel.textColor = [UIColor secondaryLabelColor];
	self.statusDetailLabel.numberOfLines = 2;
	self.statusDetailLabel.text = @"127.0.0.1:19099";
	[self.controlCard addSubview:self.statusDetailLabel];

	self.modeControl = [[UISegmentedControl alloc] initWithItems:@[@"规则", @"全局", @"直连", @"自定义"]];
	self.modeControl.translatesAutoresizingMaskIntoConstraints = NO;
	self.modeControl.selectedSegmentIndex = 2;
	[self.modeControl addTarget:self action:@selector(modeChanged:) forControlEvents:UIControlEventValueChanged];
	[self.controlCard addSubview:self.modeControl];

	self.toggleButton = [UIButton buttonWithType:UIButtonTypeSystem];
	self.toggleButton.translatesAutoresizingMaskIntoConstraints = NO;
	self.toggleButton.layer.cornerRadius = 10.0;
	self.toggleButton.titleLabel.font = [UIFont systemFontOfSize:15.5 weight:UIFontWeightSemibold];
	[self.toggleButton setTitle:@"启动代理" forState:UIControlStateNormal];
	[self.toggleButton setTitleColor:[UIColor whiteColor] forState:UIControlStateNormal];
	self.toggleButton.backgroundColor = [UIColor systemBlueColor];
	[self.toggleButton addTarget:self action:@selector(toggleTapped) forControlEvents:UIControlEventTouchUpInside];
	[self.controlCard addSubview:self.toggleButton];

	self.actionSpinner = [[UIActivityIndicatorView alloc] initWithActivityIndicatorStyle:UIActivityIndicatorViewStyleMedium];
	self.actionSpinner.translatesAutoresizingMaskIntoConstraints = NO;
	self.actionSpinner.color = [UIColor whiteColor];
	self.actionSpinner.hidesWhenStopped = YES;
	[self.toggleButton addSubview:self.actionSpinner];

	// 实时网速卡片（代理 / 直连）
	self.trafficCard = [[UIView alloc] init];
	self.trafficCard.translatesAutoresizingMaskIntoConstraints = NO;
	self.trafficCard.backgroundColor = [UIColor secondarySystemGroupedBackgroundColor];
	self.trafficCard.layer.cornerRadius = 14.0;
	[self.view addSubview:self.trafficCard];

	self.trafficTitleLabel = [[UILabel alloc] init];
	self.trafficTitleLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.trafficTitleLabel.font = [UIFont systemFontOfSize:12.0 weight:UIFontWeightSemibold];
	self.trafficTitleLabel.textColor = [UIColor secondaryLabelColor];
	self.trafficTitleLabel.text = @"实时网速";
	[self.trafficCard addSubview:self.trafficTitleLabel];

	UIStackView *proxyRow = [self makeTrafficRowWithName:@"代理"];
	self.proxySpeedLabel = (UILabel *)proxyRow.arrangedSubviews[1];
	self.proxyTotalLabel = (UILabel *)proxyRow.arrangedSubviews[2];
	[self.trafficCard addSubview:proxyRow];

	UIStackView *directRow = [self makeTrafficRowWithName:@"直连"];
	self.directSpeedLabel = (UILabel *)directRow.arrangedSubviews[1];
	self.directTotalLabel = (UILabel *)directRow.arrangedSubviews[2];
	[self.trafficCard addSubview:directRow];

	// 分组筛选条
	self.groupScrollView = [[UIScrollView alloc] init];
	self.groupScrollView.translatesAutoresizingMaskIntoConstraints = NO;
	self.groupScrollView.showsHorizontalScrollIndicator = NO;
	[self.view addSubview:self.groupScrollView];

	self.groupStackView = [[UIStackView alloc] init];
	self.groupStackView.translatesAutoresizingMaskIntoConstraints = NO;
	self.groupStackView.axis = UILayoutConstraintAxisHorizontal;
	self.groupStackView.spacing = 8.0;
	[self.groupScrollView addSubview:self.groupStackView];

	// 节点列表
	self.tableView = [[UITableView alloc] initWithFrame:CGRectZero style:UITableViewStyleInsetGrouped];
	self.tableView.translatesAutoresizingMaskIntoConstraints = NO;
	self.tableView.dataSource = self;
	self.tableView.delegate = self;
	self.tableView.rowHeight = UITableViewAutomaticDimension;
	self.tableView.estimatedRowHeight = 72.0;
	[self.tableView registerClass:[SBNodeTableCell class] forCellReuseIdentifier:@"NodeCell"];
	[self.view addSubview:self.tableView];

	self.emptyLabel = [[UILabel alloc] init];
	self.emptyLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.emptyLabel.textAlignment = NSTextAlignmentCenter;
	self.emptyLabel.numberOfLines = 0;
	self.emptyLabel.font = [UIFont systemFontOfSize:14.0];
	self.emptyLabel.textColor = [UIColor secondaryLabelColor];
	self.emptyLabel.text = @"暂无节点\n点击右上角 + 导入单节点链接，或前往“订阅”页添加订阅";
	self.emptyLabel.hidden = YES;
	[self.view addSubview:self.emptyLabel];

	[NSLayoutConstraint activateConstraints:@[
		[self.controlCard.topAnchor constraintEqualToAnchor:safe.topAnchor constant:10.0],
		[self.controlCard.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[self.controlCard.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],

		[self.statusDot.leadingAnchor constraintEqualToAnchor:self.controlCard.leadingAnchor constant:14.0],
		[self.statusDot.centerYAnchor constraintEqualToAnchor:self.statusTitleLabel.centerYAnchor],
		[self.statusDot.widthAnchor constraintEqualToConstant:11.0],
		[self.statusDot.heightAnchor constraintEqualToConstant:11.0],

		[self.statusTitleLabel.topAnchor constraintEqualToAnchor:self.controlCard.topAnchor constant:14.0],
		[self.statusTitleLabel.leadingAnchor constraintEqualToAnchor:self.statusDot.trailingAnchor constant:8.0],
		[self.statusTitleLabel.trailingAnchor constraintEqualToAnchor:self.controlCard.trailingAnchor constant:-14.0],

		[self.statusDetailLabel.topAnchor constraintEqualToAnchor:self.statusTitleLabel.bottomAnchor constant:4.0],
		[self.statusDetailLabel.leadingAnchor constraintEqualToAnchor:self.controlCard.leadingAnchor constant:14.0],
		[self.statusDetailLabel.trailingAnchor constraintEqualToAnchor:self.controlCard.trailingAnchor constant:-14.0],

		[self.modeControl.topAnchor constraintEqualToAnchor:self.statusDetailLabel.bottomAnchor constant:10.0],
		[self.modeControl.leadingAnchor constraintEqualToAnchor:self.controlCard.leadingAnchor constant:14.0],
		[self.modeControl.trailingAnchor constraintEqualToAnchor:self.controlCard.trailingAnchor constant:-14.0],

		[self.toggleButton.topAnchor constraintEqualToAnchor:self.modeControl.bottomAnchor constant:10.0],
		[self.toggleButton.leadingAnchor constraintEqualToAnchor:self.controlCard.leadingAnchor constant:14.0],
		[self.toggleButton.trailingAnchor constraintEqualToAnchor:self.controlCard.trailingAnchor constant:-14.0],
		[self.toggleButton.heightAnchor constraintEqualToConstant:40.0],
		[self.toggleButton.bottomAnchor constraintEqualToAnchor:self.controlCard.bottomAnchor constant:-14.0],

		[self.actionSpinner.trailingAnchor constraintEqualToAnchor:self.toggleButton.trailingAnchor constant:-14.0],
		[self.actionSpinner.centerYAnchor constraintEqualToAnchor:self.toggleButton.centerYAnchor],

		[self.trafficCard.topAnchor constraintEqualToAnchor:self.controlCard.bottomAnchor constant:10.0],
		[self.trafficCard.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[self.trafficCard.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],

		[self.trafficTitleLabel.topAnchor constraintEqualToAnchor:self.trafficCard.topAnchor constant:10.0],
		[self.trafficTitleLabel.leadingAnchor constraintEqualToAnchor:self.trafficCard.leadingAnchor constant:14.0],

		[proxyRow.topAnchor constraintEqualToAnchor:self.trafficTitleLabel.bottomAnchor constant:8.0],
		[proxyRow.leadingAnchor constraintEqualToAnchor:self.trafficCard.leadingAnchor constant:14.0],
		[proxyRow.trailingAnchor constraintEqualToAnchor:self.trafficCard.trailingAnchor constant:-14.0],

		[directRow.topAnchor constraintEqualToAnchor:proxyRow.bottomAnchor constant:6.0],
		[directRow.leadingAnchor constraintEqualToAnchor:self.trafficCard.leadingAnchor constant:14.0],
		[directRow.trailingAnchor constraintEqualToAnchor:self.trafficCard.trailingAnchor constant:-14.0],
		[directRow.bottomAnchor constraintEqualToAnchor:self.trafficCard.bottomAnchor constant:-10.0],

		[self.groupScrollView.topAnchor constraintEqualToAnchor:self.trafficCard.bottomAnchor constant:10.0],
		[self.groupScrollView.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[self.groupScrollView.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],
		[self.groupScrollView.heightAnchor constraintEqualToConstant:34.0],

		[self.groupStackView.topAnchor constraintEqualToAnchor:self.groupScrollView.topAnchor],
		[self.groupStackView.bottomAnchor constraintEqualToAnchor:self.groupScrollView.bottomAnchor],
		[self.groupStackView.leadingAnchor constraintEqualToAnchor:self.groupScrollView.leadingAnchor],
		[self.groupStackView.trailingAnchor constraintEqualToAnchor:self.groupScrollView.trailingAnchor],
		[self.groupStackView.heightAnchor constraintEqualToAnchor:self.groupScrollView.heightAnchor],

		[self.tableView.topAnchor constraintEqualToAnchor:self.groupScrollView.bottomAnchor constant:4.0],
		[self.tableView.leadingAnchor constraintEqualToAnchor:self.view.leadingAnchor],
		[self.tableView.trailingAnchor constraintEqualToAnchor:self.view.trailingAnchor],
		[self.tableView.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor],

		[self.emptyLabel.centerXAnchor constraintEqualToAnchor:self.tableView.centerXAnchor],
		[self.emptyLabel.centerYAnchor constraintEqualToAnchor:self.tableView.centerYAnchor],
		[self.emptyLabel.leadingAnchor constraintGreaterThanOrEqualToAnchor:safe.leadingAnchor constant:32.0],
		[self.emptyLabel.trailingAnchor constraintLessThanOrEqualToAnchor:safe.trailingAnchor constant:-32.0],
	]];
}

- (void)startPolling {
	[self stopPolling];
	self.pollTimer = [NSTimer scheduledTimerWithTimeInterval:1.5
	                                                  target:self
	                                                selector:@selector(pollStatusOnly)
	                                                userInfo:nil
	                                                 repeats:YES];
}

- (void)stopPolling {
	[self.pollTimer invalidate];
	self.pollTimer = nil;
}

- (void)appDidEnterBackground {
	self.isPageVisible = NO;
	[self stopPolling];
	[self stopTrafficPolling];
	[self stopPingPolling];
}

- (void)appDidBecomeActive {
	self.isPageVisible = (self.view.window != nil);
	[self refreshProfilesAndStatus];
	if (self.isPageVisible && self.pingJob) {
		[self startPingPolling];
	}
}

- (void)pollStatusOnly {
	if (self.isPolling) {
		return;
	}
	self.isPolling = YES;
	[[SBDaemonClient sharedClient] fetchStatus:^(SBStatusModel * _Nullable status, NSError * _Nullable error) {
		self.isPolling = NO;
		[self applyStatus:status error:error];
	}];
}

- (void)startTrafficPolling {
	if (self.trafficTimer) {
		return;
	}
	[self pollTraffic];
	self.trafficTimer = [NSTimer scheduledTimerWithTimeInterval:1.0
	                                                     target:self
	                                                   selector:@selector(pollTraffic)
	                                                   userInfo:nil
	                                                    repeats:YES];
}

- (void)stopTrafficPolling {
	[self.trafficTimer invalidate];
	self.trafficTimer = nil;
}

- (void)pollTraffic {
	[[SBDaemonClient sharedClient] fetchTrafficWithCompletion:^(SBTrafficModel * _Nullable traffic, NSError * _Nullable error) {
		if (error || !traffic) {
			return;
		}
		[self applyTraffic:traffic];
	}];
}

- (void)applyTraffic:(SBTrafficModel *)traffic {
	self.traffic = traffic;
	if (!traffic.running) {
		[self showTrafficPlaceholder];
		return;
	}
	self.proxySpeedLabel.text = [NSString stringWithFormat:@"↓ %@   ↑ %@",
		SBFormatSpeed(traffic.proxy.downSpeed), SBFormatSpeed(traffic.proxy.upSpeed)];
	self.proxySpeedLabel.textColor = [UIColor labelColor];
	self.proxyTotalLabel.text = [NSString stringWithFormat:@"共 %@",
		SBFormatBytes(traffic.proxy.upTotal + traffic.proxy.downTotal)];
	self.directSpeedLabel.text = [NSString stringWithFormat:@"↓ %@   ↑ %@",
		SBFormatSpeed(traffic.direct.downSpeed), SBFormatSpeed(traffic.direct.upSpeed)];
	self.directSpeedLabel.textColor = [UIColor labelColor];
	self.directTotalLabel.text = [NSString stringWithFormat:@"共 %@",
		SBFormatBytes(traffic.direct.upTotal + traffic.direct.downTotal)];
	[self refreshVisibleCellTraffic];
}

/// 内核停止或守护进程不可达时显示占位符。
- (void)showTrafficPlaceholder {
	self.proxySpeedLabel.text = @"~";
	self.directSpeedLabel.text = @"~";
	self.proxySpeedLabel.textColor = [UIColor tertiaryLabelColor];
	self.directSpeedLabel.textColor = [UIColor tertiaryLabelColor];
	self.proxyTotalLabel.text = @"";
	self.directTotalLabel.text = @"";
	[self refreshVisibleCellTraffic];
}

- (SBTrackStatModel *)trafficStatForNode:(SBNodeModel *)node {
	if (node.nodeID.length == 0) {
		return nil;
	}
	return self.traffic.nodes[node.nodeID];
}

- (BOOL)isActiveNode:(SBNodeModel *)node {
	return self.traffic.running && node.nodeID.length > 0 && [node.nodeID isEqualToString:self.traffic.activeNodeID];
}

/// 只更新可见 cell 的流量行，避免每秒 reloadData 打断滚动与选中态。
- (void)refreshVisibleCellTraffic {
	for (SBNodeTableCell *cell in self.tableView.visibleCells) {
		NSIndexPath *indexPath = [self.tableView indexPathForCell:cell];
		if (!indexPath || indexPath.row >= (NSInteger)self.filteredNodes.count) {
			continue;
		}
		SBNodeModel *node = self.filteredNodes[indexPath.row];
		[cell configureTraffic:[self trafficStatForNode:node] isActive:[self isActiveNode:node]];
	}
}

- (void)refreshProfilesAndStatus {
	[[SBDaemonClient sharedClient] fetchProfilesWithCompletion:^(SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error) {
		if (state) {
			self.profileState = state;
			[self rebuildGroupTabs];
			[self reloadFilteredNodes];
		}
		[self applyStatus:status error:error];
	}];
}

- (void)rebuildGroupTabs {
	for (UIView *v in self.groupStackView.arrangedSubviews) {
		[self.groupStackView removeArrangedSubview:v];
		[v removeFromSuperview];
	}

	NSMutableArray<NSDictionary *> *groups = [NSMutableArray array];
	[groups addObject:@{@"id": kSBGroupAllID, @"title": [NSString stringWithFormat:@"全部 (%lu)", (unsigned long)self.profileState.nodes.count]}];

	NSUInteger manualCount = 0;
	for (SBNodeModel *n in self.profileState.nodes) {
		if ([n.subID isEqualToString:kSBGroupManualID] || n.subID.length == 0) {
			manualCount++;
		}
	}
	[groups addObject:@{@"id": kSBGroupManualID, @"title": [NSString stringWithFormat:@"手动导入 (%lu)", (unsigned long)manualCount]}];

	BOOL foundSelected = [self.selectedGroupID isEqualToString:kSBGroupAllID] || [self.selectedGroupID isEqualToString:kSBGroupManualID];
	for (SBSubscriptionModel *sub in self.profileState.subscriptions) {
		NSString *title = [NSString stringWithFormat:@"%@ (%ld)", sub.name, (long)sub.nodeCount];
		[groups addObject:@{@"id": sub.subID, @"title": title}];
		if ([self.selectedGroupID isEqualToString:sub.subID]) {
			foundSelected = YES;
		}
	}
	if (!foundSelected) {
		self.selectedGroupID = kSBGroupAllID;
	}

	for (NSUInteger i = 0; i < groups.count; i++) {
		NSDictionary *g = groups[i];
		NSString *gid = g[@"id"];
		BOOL active = [gid isEqualToString:self.selectedGroupID];

		UIButtonConfiguration *cfg = [UIButtonConfiguration plainButtonConfiguration];
		cfg.title = g[@"title"];
		cfg.contentInsets = NSDirectionalEdgeInsetsMake(5.0, 12.0, 5.0, 12.0);
		cfg.background.cornerRadius = 14.0;
		cfg.background.backgroundColor = active ? [UIColor systemBlueColor] : [UIColor secondarySystemGroupedBackgroundColor];
		cfg.baseForegroundColor = active ? [UIColor whiteColor] : [UIColor labelColor];
		cfg.titleTextAttributesTransformer = ^NSDictionary<NSAttributedStringKey, id> *(NSDictionary<NSAttributedStringKey, id> *incoming) {
			NSMutableDictionary *attrs = [incoming mutableCopy];
			attrs[NSFontAttributeName] = [UIFont systemFontOfSize:12.5 weight:active ? UIFontWeightSemibold : UIFontWeightMedium];
			return attrs;
		};

		UIButton *btn = [UIButton buttonWithConfiguration:cfg primaryAction:nil];
		btn.accessibilityIdentifier = gid;
		[btn addTarget:self action:@selector(groupButtonTapped:) forControlEvents:UIControlEventTouchUpInside];
		[self.groupStackView addArrangedSubview:btn];
	}
}

- (void)groupButtonTapped:(UIButton *)sender {
	self.selectedGroupID = sender.accessibilityIdentifier ?: kSBGroupAllID;
	[self rebuildGroupTabs];
	[self reloadFilteredNodes];
}

- (void)reloadFilteredNodes {
	NSArray<SBNodeModel *> *base = nil;
	if ([self.selectedGroupID isEqualToString:kSBGroupAllID]) {
		base = self.profileState.nodes ?: @[];
	} else {
		NSMutableArray<SBNodeModel *> *list = [NSMutableArray array];
		for (SBNodeModel *n in self.profileState.nodes) {
			if ([self.selectedGroupID isEqualToString:kSBGroupManualID]) {
				if ([n.subID isEqualToString:kSBGroupManualID] || n.subID.length == 0) {
					[list addObject:n];
				}
			} else if ([n.subID isEqualToString:self.selectedGroupID]) {
				[list addObject:n];
			}
		}
		base = list;
	}
	self.groupNodes = base;

	if (self.latencySortMode == SBNodeLatencySortModeAscending && base.count > 1) {
		self.filteredNodes = [base sortedArrayWithOptions:NSSortStable usingComparator:^NSComparisonResult(SBNodeModel *a, SBNodeModel *b) {
			NSInteger ra = SBNodeLatencyRank(a);
			NSInteger rb = SBNodeLatencyRank(b);
			if (ra != rb) {
				return ra < rb ? NSOrderedAscending : NSOrderedDescending;
			}
			if (ra == 0 && a.latencyMs != b.latencyMs) {
				return a.latencyMs < b.latencyMs ? NSOrderedAscending : NSOrderedDescending;
			}
			return NSOrderedSame;
		}];
	} else {
		self.filteredNodes = base;
	}
	self.emptyLabel.hidden = self.filteredNodes.count > 0;
	[self.tableView reloadData];
	[self updatePingMenu];
}

- (NSArray<NSString *> *)mergedExternalVPNInterfacesForStatus:(SBStatusModel * _Nullable)status {
	NSString *ownTun = status.running ? status.activeTunName : nil;
	NSMutableOrderedSet<NSString *> *set = [NSMutableOrderedSet orderedSetWithArray:[SBVPNDetector activeSystemVPNInterfacesExcluding:ownTun]];
	for (NSString *iface in status.externalVPNInterfaces) {
		if (ownTun.length > 0 && [iface isEqualToString:ownTun]) {
			continue;
		}
		[set addObject:iface];
	}
	return set.array;
}

- (NSInteger)segmentIndexForMode:(NSString *)mode {
	if ([mode isEqualToString:@"rule"]) return 0;
	if ([mode isEqualToString:@"global"]) return 1;
	if ([mode isEqualToString:@"direct"]) return 2;
	if ([mode isEqualToString:@"custom"]) return 3;
	return 2;
}

- (NSString *)modeForSegmentIndex:(NSInteger)idx {
	switch (idx) {
		case 0: return @"rule";
		case 1: return @"global";
		case 2: return @"direct";
		case 3: return @"custom";
		default: return @"direct";
	}
}

- (void)applyStatus:(SBStatusModel * _Nullable)status error:(NSError * _Nullable)error {
	self.latestStatus = status;

	if (error || !status || !status.daemonOK) {
		self.statusDot.backgroundColor = [UIColor systemRedColor];
		self.statusTitleLabel.text = @"守护进程未连接";
		self.statusDetailLabel.textColor = [UIColor systemRedColor];
		self.statusDetailLabel.text = error.localizedDescription ?: @"无法访问 127.0.0.1:19099";
		[self stopTrafficPolling];
		[self showTrafficPlaceholder];
		[self updateActionButtonForRunning:NO enabled:NO];
		return;
	}

	NSInteger targetSeg = [self segmentIndexForMode:status.mode];
	if (self.modeControl.selectedSegmentIndex != targetSeg) {
		self.modeControl.selectedSegmentIndex = targetSeg;
	}

	NSArray<NSString *> *extVPN = [self mergedExternalVPNInterfacesForStatus:status];
	NSString *nodeDesc = status.selectedNodeName.length > 0
		? [NSString stringWithFormat:@"%@ [%@]", status.selectedNodeName, status.selectedNodeType.uppercaseString]
		: @"未选择节点";

	if (status.running) {
		self.statusDot.backgroundColor = extVPN.count > 0 ? [UIColor systemOrangeColor] : [UIColor systemGreenColor];
		NSString *tunLabel = status.activeTunName.length > 0 ? status.activeTunName : @"utun";
		self.statusTitleLabel.text = [NSString stringWithFormat:@"运行中 (%@)", tunLabel];
		if (extVPN.count > 0) {
			self.statusDetailLabel.textColor = [UIColor systemOrangeColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"节点: %@ · 警告: 外部 VPN (%@)",
				nodeDesc, [extVPN componentsJoinedByString:@", "]];
		} else {
			self.statusDetailLabel.textColor = [UIColor secondaryLabelColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"节点: %@ · 时长 %@ · %@",
				nodeDesc, [self formatDuration:status.uptimeSec], [status mixedAddressText]];
		}
		[self startTrafficPolling];
		[self updateActionButtonForRunning:YES enabled:YES];
	} else {
		[self stopTrafficPolling];
		[self showTrafficPlaceholder];
		self.statusDot.backgroundColor = extVPN.count > 0 ? [UIColor systemOrangeColor] : [UIColor systemGrayColor];
		self.statusTitleLabel.text = @"内核已停止";
		if (extVPN.count > 0) {
			self.statusDetailLabel.textColor = [UIColor systemOrangeColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"检测到系统 VPN (%@) 已开启 · 节点: %@",
				[extVPN componentsJoinedByString:@", "], nodeDesc];
		} else if (status.lastError.length > 0) {
			self.statusDetailLabel.textColor = [UIColor systemOrangeColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"上次错误: %@", status.lastError];
		} else {
			self.statusDetailLabel.textColor = [UIColor secondaryLabelColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"当前节点: %@ · %@", nodeDesc, [status mixedAddressText]];
		}
		[self updateActionButtonForRunning:NO enabled:YES];
	}
}

- (void)updateActionButtonForRunning:(BOOL)running enabled:(BOOL)enabled {
	if (self.isTransitioning) {
		self.toggleButton.enabled = NO;
		self.toggleButton.alpha = 0.7;
		[self.actionSpinner startAnimating];
		return;
	}
	[self.actionSpinner stopAnimating];
	self.toggleButton.enabled = enabled;
	self.toggleButton.alpha = enabled ? 1.0 : 0.45;
	if (running) {
		[self.toggleButton setTitle:@"停止代理" forState:UIControlStateNormal];
		self.toggleButton.backgroundColor = [UIColor systemRedColor];
	} else {
		[self.toggleButton setTitle:@"启动代理" forState:UIControlStateNormal];
		self.toggleButton.backgroundColor = [UIColor systemBlueColor];
	}
}

- (void)modeChanged:(UISegmentedControl *)sender {
	NSString *mode = [self modeForSegmentIndex:sender.selectedSegmentIndex];
	self.isTransitioning = YES;
	[self updateActionButtonForRunning:(self.latestStatus && self.latestStatus.running) enabled:NO];

	[[SBDaemonClient sharedClient] selectMode:mode nodeID:nil restartIfRunning:YES completion:^(SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error) {
		self.isTransitioning = NO;
		if (state) {
			self.profileState = state;
			[self reloadFilteredNodes];
		}
		[self applyStatus:status error:error];
		if (error) {
			[self showErrorAlert:error.localizedDescription];
		}
	}];
}

- (void)toggleTapped {
	if (self.isTransitioning) {
		return;
	}
	BOOL shouldStop = self.latestStatus && self.latestStatus.running;
	self.isTransitioning = YES;
	[self updateActionButtonForRunning:shouldStop enabled:NO];

	if (shouldStop) {
		[[SBDaemonClient sharedClient] stopServiceWithCompletion:^(SBStatusModel * _Nullable status, NSError * _Nullable error) {
			self.isTransitioning = NO;
			[self applyStatus:status error:error];
			if (error) {
				[self showErrorAlert:error.localizedDescription];
			}
		}];
		return;
	}

	NSArray<NSString *> *initialExtVPN = [self mergedExternalVPNInterfacesForStatus:self.latestStatus];
	if (initialExtVPN.count > 0) {
		[SBVPNDetector attemptDisconnectControllableVPNWithCompletion:^(BOOL triggeredDisconnect) {
			NSTimeInterval delay = triggeredDisconnect ? 1.2 : 0.0;
			dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(delay * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
				NSArray<NSString *> *remainingVPN = [SBVPNDetector activeSystemVPNInterfacesExcluding:nil];
				if (remainingVPN.count > 0) {
					self.isTransitioning = NO;
					[self applyStatus:self.latestStatus error:nil];
					[self showExternalVPNConflictAlertWithInterfaces:remainingVPN];
					return;
				}
				[self performStartWithForce:NO];
			});
		}];
		return;
	}

	[self performStartWithForce:NO];
}

- (void)performStartWithForce:(BOOL)force {
	self.isTransitioning = YES;
	[self updateActionButtonForRunning:NO enabled:NO];

	[[SBDaemonClient sharedClient] startServiceForce:force completion:^(SBStatusModel * _Nullable status, NSArray<NSString *> * _Nullable conflictInterfaces, NSError * _Nullable error) {
		self.isTransitioning = NO;
		[self applyStatus:status error:error];
		if (error) {
			if (error.code == 409 && conflictInterfaces.count > 0 && !force) {
				[self showExternalVPNConflictAlertWithInterfaces:conflictInterfaces];
				return;
			}
			[self showErrorAlert:error.localizedDescription];
		}
	}];
}

- (void)showExternalVPNConflictAlertWithInterfaces:(NSArray<NSString *> *)interfaces {
	NSString *ifacesStr = [interfaces componentsJoinedByString:@", "];
	NSString *msg = [NSString stringWithFormat:@"检测到系统 VPN 接口 (%@) 处于开启状态。\n\n受 iOS 系统隔离限制，当前无法自动断开第三方系统 VPN；同时开启会导致路由与 DNS 冲突，请先关闭后再启动。", ifacesStr];
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"检测到系统 VPN 正在运行"
	                                                               message:msg
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"前往系统设置" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		NSURL *settingsURL = [NSURL URLWithString:UIApplicationOpenSettingsURLString];
		if (settingsURL) {
			[[UIApplication sharedApplication] openURL:settingsURL options:@{} completionHandler:nil];
		}
	}]];
	[alert addAction:[UIAlertAction actionWithTitle:@"忽略冲突仍启动" style:UIAlertActionStyleDestructive handler:^(UIAlertAction * _Nonnull action) {
		[self performStartWithForce:YES];
	}]];
	[alert addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	[self presentViewController:alert animated:YES completion:nil];
}

- (void)addMenuTapped {
	UIAlertController *sheet = [UIAlertController alertControllerWithTitle:@"导入代理 / 订阅"
	                                                               message:@"支持扫码（自动区分节点与订阅）及全部主流协议链接"
	                                                        preferredStyle:UIAlertControllerStyleActionSheet];
	[sheet addAction:[UIAlertAction actionWithTitle:@"手动添加节点" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		[self openManualNodePicker];
	}]];
	[sheet addAction:[UIAlertAction actionWithTitle:@"扫码识别链接" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		__weak typeof(self) weakSelf = self;
		[SBQRScannerViewController presentFromViewController:self onNodeImported:^{
			[weakSelf refreshProfilesAndStatus];
		} onSubscriptionSaved:^{
			[weakSelf refreshProfilesAndStatus];
		}];
	}]];
	[sheet addAction:[UIAlertAction actionWithTitle:@"从剪贴板导入" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		[self importFromClipboard];
	}]];
	[sheet addAction:[UIAlertAction actionWithTitle:@"手动输入 / 粘贴多行链接" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		[self openManualImportModal];
	}]];
	[sheet addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];

	if (sheet.popoverPresentationController) {
		sheet.popoverPresentationController.barButtonItem = self.navigationItem.rightBarButtonItems.firstObject;
	}
	[self presentViewController:sheet animated:YES completion:nil];
}

- (void)importFromClipboard {
	NSString *clip = [UIPasteboard generalPasteboard].string;
	if (clip.length == 0) {
		[self showErrorAlert:@"剪贴板为空"];
		return;
	}
	[[SBDaemonClient sharedClient] importNodesContent:clip completion:^(NSInteger addedCount, SBProfileStateModel * _Nullable state, NSError * _Nullable error) {
		if (error) {
			[self showErrorAlert:error.localizedDescription];
			return;
		}
		if (state) {
			self.profileState = state;
			[self rebuildGroupTabs];
			[self reloadFilteredNodes];
		}
		[self refreshProfilesAndStatus];
		[self showToast:[NSString stringWithFormat:@"成功导入 %ld 个节点", (long)addedCount]];
	}];
}

- (BOOL)isManualNode:(SBNodeModel *)node {
	return [node.subID isEqualToString:kSBGroupManualID] || node.subID.length == 0;
}

- (void)openManualNodePicker {
	SBProtocolPickerViewController *picker = [[SBProtocolPickerViewController alloc] init];
	__weak typeof(self) weakSelf = self;
	__weak SBProtocolPickerViewController *weakPicker = picker;
	picker.onProtocolSelected = ^(SBNodeFormProtocol *protocol) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		SBNodeFormViewController *form = [[SBNodeFormViewController alloc] initWithProtocol:protocol];
		form.onSaved = ^{
			[strongSelf refreshProfilesAndStatus];
		};
		[weakPicker.navigationController pushViewController:form animated:YES];
	};
	UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:picker];
	[self presentViewController:nav animated:YES completion:nil];
}

- (void)openEditorForNode:(SBNodeModel *)node {
	SBNodeFormProtocol *protocol = [SBNodeFormSchema protocolForType:node.type];
	if (!protocol) {
		[self showErrorAlert:[NSString stringWithFormat:@"暂不支持编辑 %@ 协议的节点", node.type]];
		return;
	}
	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] fetchManualNodeDetailWithID:node.nodeID completion:^(SBNodeModel * _Nullable detailNode, NSDictionary * _Nullable fields, BOOL editable, NSArray<NSString *> * _Nullable unsupportedFields, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		if (error) {
			[strongSelf showErrorAlert:error.localizedDescription ?: @"获取节点信息失败"];
			return;
		}
		if (!editable) {
			NSString *detail = unsupportedFields.count > 0
				? [NSString stringWithFormat:@"该节点包含手动表单不支持的字段：%@，为避免丢失配置无法编辑。", [unsupportedFields componentsJoinedByString:@"、"]]
				: @"该节点包含手动表单不支持的字段，为避免丢失配置无法编辑。";
			[strongSelf showErrorAlert:detail];
			return;
		}
		SBNodeFormViewController *form = [[SBNodeFormViewController alloc] initWithProtocol:protocol nodeID:node.nodeID];
		__weak typeof(strongSelf) weakNodeVC = strongSelf;
		form.onSaved = ^{
			[weakNodeVC refreshProfilesAndStatus];
		};
		UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:form];
		[strongSelf presentViewController:nav animated:YES completion:nil];
	}];
}

- (void)cloneNode:(SBNodeModel *)node completion:(void (^ _Nullable)(BOOL started))completion {
	if (node.nodeID.length == 0 || [self.cloningNodeIDs containsObject:node.nodeID]) {
		if (completion) {
			completion(NO);
		}
		return;
	}
	[self.cloningNodeIDs addObject:node.nodeID];
	if (completion) {
		completion(YES);
	}
	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] cloneNodeWithID:node.nodeID completion:^(SBNodeModel * _Nullable clonedNode, SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		[strongSelf.cloningNodeIDs removeObject:node.nodeID];
		if (error) {
			if (strongSelf.isPageVisible) {
				[strongSelf showErrorAlert:error.localizedDescription ?: @"克隆节点失败"];
			}
			return;
		}
		if (state) {
			strongSelf.profileState = state;
			[strongSelf rebuildGroupTabs];
			[strongSelf reloadFilteredNodes];
		}
		if (status) {
			[strongSelf applyStatus:status error:nil];
		}
		[strongSelf refreshProfilesAndStatus];
		NSString *name = clonedNode.name.length > 0 ? clonedNode.name : node.name;
		if (strongSelf.isPageVisible) {
			dispatch_async(dispatch_get_main_queue(), ^{
				if (strongSelf.isPageVisible) {
					[strongSelf showToast:[NSString stringWithFormat:@"已克隆为手动节点：%@", name]];
				}
			});
		}
	}];
}

- (void)openShareForNode:(SBNodeModel *)node {
	SBNodeShareViewController *share = [[SBNodeShareViewController alloc] initWithNodeID:node.nodeID nodeName:node.name];
	[self.navigationController pushViewController:share animated:YES];
}

- (void)openManualImportModal {
	SBManualImportViewController *vc = [[SBManualImportViewController alloc] init];
	__weak typeof(self) weakSelf = self;
	vc.onImported = ^{
		[weakSelf refreshProfilesAndStatus];
	};
	UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:vc];
	[self presentViewController:nav animated:YES completion:nil];
}

- (UIMenu *)buildPingMenu {
	NSMutableArray<UIMenuElement *> *children = [NSMutableArray array];
	__weak typeof(self) weakSelf = self;

	UIAction *info = [UIAction actionWithTitle:@"TCP 握手延迟（非代理延迟）"
	                                    image:nil
	                               identifier:nil
	                                  handler:^(__kindof UIAction * _Nonnull action) {}];
	info.attributes = UIMenuElementAttributesDisabled;

	if (self.pingJob) {
		NSString *title = [NSString stringWithFormat:@"取消测速（%ld/%ld）", (long)self.pingJob.done, (long)self.pingJob.total];
		UIAction *cancel = [UIAction actionWithTitle:title image:nil identifier:nil handler:^(__kindof UIAction * _Nonnull action) {
			__strong typeof(weakSelf) strongSelf = weakSelf;
			[strongSelf cancelPingTapped];
		}];
		cancel.attributes = UIMenuElementAttributesDestructive | (self.isPingCancelling ? UIMenuElementAttributesDisabled : 0);
		[children addObject:cancel];
		[children addObject:info];
		return [UIMenu menuWithChildren:children];
	}

	BOOL busy = self.isPingStarting || self.isPingCancelling;
	NSInteger groupCount = (NSInteger)self.groupNodes.count;
	NSInteger allCount = (NSInteger)self.profileState.nodes.count;

	UIAction *current = [UIAction actionWithTitle:[NSString stringWithFormat:@"测速当前分组（%ld）", (long)groupCount]
	                                        image:nil
	                                   identifier:nil
	                                      handler:^(__kindof UIAction * _Nonnull action) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		[strongSelf startPingWithNodeIDs:[strongSelf nodeIDsFromNodes:strongSelf.groupNodes]];
	}];
	current.attributes = (groupCount == 0 || busy) ? UIMenuElementAttributesDisabled : 0;
	[children addObject:current];

	UIAction *all = [UIAction actionWithTitle:[NSString stringWithFormat:@"测速全部节点（%ld）", (long)allCount]
	                                   image:nil
	                              identifier:nil
	                                 handler:^(__kindof UIAction * _Nonnull action) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		[strongSelf startPingWithNodeIDs:[strongSelf nodeIDsFromNodes:strongSelf.profileState.nodes ?: @[]]];
	}];
	all.attributes = (allCount == 0 || busy) ? UIMenuElementAttributesDisabled : 0;
	[children addObject:all];
	[children addObject:info];
	return [UIMenu menuWithChildren:children];
}

- (void)updatePingMenu {
	if (!self.pingItem) {
		return;
	}
	if (self.pingJob) {
		self.pingItem.title = [NSString stringWithFormat:@"测速 %ld/%ld", (long)self.pingJob.done, (long)self.pingJob.total];
	} else if (self.isPingStarting) {
		self.pingItem.title = @"测速…";
	} else {
		self.pingItem.title = @"测速";
	}
	self.pingItem.menu = [self buildPingMenu];
}

- (UIMenu *)buildSortMenu {
	__weak typeof(self) weakSelf = self;
	UIAction *byDefault = [UIAction actionWithTitle:@"默认顺序" image:nil identifier:nil handler:^(__kindof UIAction * _Nonnull action) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		strongSelf.latencySortMode = SBNodeLatencySortModeDefault;
		[strongSelf reloadFilteredNodes];
		[strongSelf updateSortMenu];
	}];
	byDefault.state = self.latencySortMode == SBNodeLatencySortModeDefault ? UIMenuElementStateOn : UIMenuElementStateOff;

	UIAction *ascending = [UIAction actionWithTitle:@"延迟升序（失败排末尾）" image:nil identifier:nil handler:^(__kindof UIAction * _Nonnull action) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		strongSelf.latencySortMode = SBNodeLatencySortModeAscending;
		[strongSelf reloadFilteredNodes];
		[strongSelf updateSortMenu];
	}];
	ascending.state = self.latencySortMode == SBNodeLatencySortModeAscending ? UIMenuElementStateOn : UIMenuElementStateOff;
	return [UIMenu menuWithChildren:@[byDefault, ascending]];
}

- (void)updateSortMenu {
	if (!self.sortItem) {
		return;
	}
	self.sortItem.menu = [self buildSortMenu];
}

- (NSArray<NSString *> *)nodeIDsFromNodes:(NSArray<SBNodeModel *> *)nodes {
	NSMutableArray<NSString *> *ids = [NSMutableArray arrayWithCapacity:nodes.count];
	for (SBNodeModel *n in nodes) {
		if (n.nodeID.length > 0) {
			[ids addObject:n.nodeID];
		}
	}
	return ids;
}

- (void)startPingWithNodeIDs:(NSArray<NSString *> *)nodeIDs {
	if (self.isPingStarting || self.isPingCancelling || self.pingJob) {
		return;
	}
	if (nodeIDs.count == 0) {
		[self showToast:@"当前没有可测速的节点"];
		return;
	}
	self.isPingStarting = YES;
	self.pingPollFailures = 0;
	[self updatePingMenu];

	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] startPingJobWithNodeIDs:nodeIDs completion:^(SBNodePingJobModel * _Nullable job, BOOL conflict, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		strongSelf.isPingStarting = NO;
		if (error || !job) {
			[strongSelf updatePingMenu];
			if (strongSelf.isPageVisible) {
				[strongSelf showErrorAlert:error.localizedDescription ?: @"测速任务启动失败"];
			}
			return;
		}
		if (strongSelf.pingJob) {
			[strongSelf updatePingMenu];
			return;
		}
		strongSelf.pingJob = job;
		strongSelf.pingPollFailures = 0;
		[strongSelf updatePingMenu];
		if (strongSelf.isPageVisible) {
			[strongSelf startPingPolling];
		}
	}];
}

- (void)startPingPolling {
	[self stopPingPolling];
	if (!self.pingJob) {
		return;
	}
	[self pollPingJob];
	self.pingPollTimer = [NSTimer scheduledTimerWithTimeInterval:1.0
	                                                     target:self
	                                                   selector:@selector(pollPingJob)
	                                                   userInfo:nil
	                                                    repeats:YES];
}

- (void)stopPingPolling {
	[self.pingPollTimer invalidate];
	self.pingPollTimer = nil;
}

- (void)pollPingJob {
	if (!self.pingJob) {
		return;
	}
	if (!self.isPageVisible) {
		[self stopPingPolling];
		return;
	}
	if (self.isPingPollInFlight) {
		return;
	}
	NSString *jobID = self.pingJob.jobID;
	self.isPingPollInFlight = YES;

	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] fetchPingJobWithID:jobID completion:^(SBNodePingJobModel * _Nullable job, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		strongSelf.isPingPollInFlight = NO;
		if (!strongSelf.pingJob || ![strongSelf.pingJob.jobID isEqualToString:jobID]) {
			return;
		}
		if (!strongSelf.isPageVisible) {
			return;
		}
		if (error) {
			if (error.code == 404) {
				[strongSelf finishPingJobWithStatus:nil errorMessage:@"测速任务不存在或已过期"];
				return;
			}
			strongSelf.pingPollFailures++;
			if (strongSelf.pingPollFailures >= 3) {
				[strongSelf finishPingJobWithStatus:nil errorMessage:[NSString stringWithFormat:@"获取测速进度失败：%@", error.localizedDescription ?: @"网络错误"]];
			}
			return;
		}
		if (!job) {
			return;
		}
		strongSelf.pingPollFailures = 0;
		strongSelf.pingJob = job;
		if (![job isRunning]) {
			[strongSelf finishPingJobWithStatus:job errorMessage:nil];
		} else {
			[strongSelf updatePingMenu];
		}
	}];
}

- (void)cancelPingTapped {
	if (!self.pingJob || self.isPingCancelling) {
		return;
	}
	self.isPingCancelling = YES;
	NSString *jobID = self.pingJob.jobID;
	[self updatePingMenu];

	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] cancelPingJobWithID:jobID completion:^(SBNodePingJobModel * _Nullable job, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		strongSelf.isPingCancelling = NO;
		if (!strongSelf.pingJob || ![strongSelf.pingJob.jobID isEqualToString:jobID]) {
			[strongSelf updatePingMenu];
			return;
		}
		if (error) {
			if (error.code == 404) {
				[strongSelf finishPingJobWithStatus:nil errorMessage:@"测速任务不存在或已过期"];
				return;
			}
			[strongSelf updatePingMenu];
			if (strongSelf.isPageVisible) {
				[strongSelf showErrorAlert:error.localizedDescription ?: @"取消测速失败"];
			}
			return;
		}
		if (job) {
			strongSelf.pingJob = job;
			if (![job isRunning]) {
				[strongSelf finishPingJobWithStatus:job errorMessage:nil];
			} else {
				[strongSelf updatePingMenu];
			}
		} else {
			[strongSelf updatePingMenu];
		}
	}];
}

- (void)finishPingJobWithStatus:(SBNodePingJobModel * _Nullable)job errorMessage:(NSString * _Nullable)message {
	if (!self.pingJob) {
		return;
	}
	SBNodePingJobModel *finished = job ?: self.pingJob;
	[self stopPingPolling];
	self.pingJob = nil;
	self.isPingCancelling = NO;
	self.isPingPollInFlight = NO;
	self.pingPollFailures = 0;
	[self updatePingMenu];

	BOOL visible = self.isPageVisible;
	if (message.length > 0) {
		if (visible) {
			[self showErrorAlert:message];
		}
	} else if (finished) {
		NSInteger success = 0;
		NSInteger failure = 0;
		SBNodePingCountResults(finished.results, &success, &failure);
		NSString *summary = nil;
		if ([finished.status isEqualToString:@"cancelled"]) {
			summary = [NSString stringWithFormat:@"已取消测速：成功 %ld，失败 %ld（完成 %ld/%ld）", (long)success, (long)failure, (long)finished.done, (long)finished.total];
		} else if ([finished.status isEqualToString:@"timeout"]) {
			summary = [NSString stringWithFormat:@"测速超时：成功 %ld，失败 %ld（完成 %ld/%ld）", (long)success, (long)failure, (long)finished.done, (long)finished.total];
		} else {
			summary = [NSString stringWithFormat:@"测速完成：成功 %ld，失败 %ld", (long)success, (long)failure];
		}
		if (visible) {
			[self showToast:summary];
		}
	}
	[self refreshProfilesAndStatus];
}

#pragma mark - UITableViewDataSource & Delegate

- (NSInteger)tableView:(UITableView *)tableView numberOfRowsInSection:(NSInteger)section {
	return self.filteredNodes.count;
}

- (UITableViewCell *)tableView:(UITableView *)tableView cellForRowAtIndexPath:(NSIndexPath *)indexPath {
	SBNodeTableCell *cell = [tableView dequeueReusableCellWithIdentifier:@"NodeCell" forIndexPath:indexPath];
	SBNodeModel *node = self.filteredNodes[indexPath.row];
	BOOL selected = [node.nodeID isEqualToString:self.profileState.selectedNodeID];
	[cell configureWithNode:node selected:selected
	                 traffic:[self trafficStatForNode:node]
	                  isActive:[self isActiveNode:node]];
	return cell;
}

- (void)tableView:(UITableView *)tableView didSelectRowAtIndexPath:(NSIndexPath *)indexPath {
	[tableView deselectRowAtIndexPath:indexPath animated:YES];
	SBNodeModel *node = self.filteredNodes[indexPath.row];

	NSString *targetMode = nil;
	if ([self.profileState.mode isEqualToString:@"direct"] || [self.profileState.mode isEqualToString:@"custom"]) {
		targetMode = @"rule";
	}

	self.isTransitioning = YES;
	[self updateActionButtonForRunning:(self.latestStatus && self.latestStatus.running) enabled:NO];
	[[SBDaemonClient sharedClient] selectMode:targetMode nodeID:node.nodeID restartIfRunning:YES completion:^(SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error) {
		self.isTransitioning = NO;
		if (state) {
			self.profileState = state;
			[self reloadFilteredNodes];
		}
		[self applyStatus:status error:error];
		if (error) {
			[self showErrorAlert:error.localizedDescription];
		}
	}];
}

- (UISwipeActionsConfiguration *)tableView:(UITableView *)tableView trailingSwipeActionsConfigurationForRowAtIndexPath:(NSIndexPath *)indexPath {
	SBNodeModel *node = self.filteredNodes[indexPath.row];

	UIContextualAction *deleteAction = [UIContextualAction contextualActionWithStyle:UIContextualActionStyleDestructive
	                                                                           title:@"删除"
	                                                                         handler:^(UIContextualAction * _Nonnull action, UIView * _Nonnull sourceView, void (^ _Nonnull completionHandler)(BOOL)) {
		[[SBDaemonClient sharedClient] deleteNodeWithID:node.nodeID completion:^(SBProfileStateModel * _Nullable state, NSError * _Nullable error) {
			if (state) {
				self.profileState = state;
				[self rebuildGroupTabs];
				[self reloadFilteredNodes];
			}
			completionHandler(error == nil);
		}];
	}];

	UIContextualAction *detailAction = [UIContextualAction contextualActionWithStyle:UIContextualActionStyleNormal
	                                                                           title:@"详情"
	                                                                         handler:^(UIContextualAction * _Nonnull action, UIView * _Nonnull sourceView, void (^ _Nonnull completionHandler)(BOOL)) {
		[self showNodeDetail:node];
		completionHandler(YES);
	}];
	detailAction.backgroundColor = [UIColor systemBlueColor];

	UIContextualAction *shareAction = [UIContextualAction contextualActionWithStyle:UIContextualActionStyleNormal
	                                                                          title:@"分享"
	                                                                        handler:^(UIContextualAction * _Nonnull action, UIView * _Nonnull sourceView, void (^ _Nonnull completionHandler)(BOOL)) {
		[self openShareForNode:node];
		completionHandler(YES);
	}];
	shareAction.backgroundColor = [UIColor systemGreenColor];

	UIContextualAction *cloneAction = [UIContextualAction contextualActionWithStyle:UIContextualActionStyleNormal
	                                                                          title:@"克隆"
	                                                                        handler:^(UIContextualAction * _Nonnull action, UIView * _Nonnull sourceView, void (^ _Nonnull completionHandler)(BOOL)) {
		[self cloneNode:node completion:^(BOOL started) {
			completionHandler(started);
		}];
	}];
	cloneAction.backgroundColor = [UIColor systemTealColor];

	if ([self isManualNode:node]) {
		UIContextualAction *editAction = [UIContextualAction contextualActionWithStyle:UIContextualActionStyleNormal
		                                                                          title:@"编辑"
		                                                                        handler:^(UIContextualAction * _Nonnull action, UIView * _Nonnull sourceView, void (^ _Nonnull completionHandler)(BOOL)) {
			[self openEditorForNode:node];
			completionHandler(YES);
		}];
		editAction.backgroundColor = [UIColor systemOrangeColor];
		return [UISwipeActionsConfiguration configurationWithActions:@[deleteAction, shareAction, cloneAction, editAction, detailAction]];
	}

	return [UISwipeActionsConfiguration configurationWithActions:@[deleteAction, shareAction, cloneAction, detailAction]];
}

- (void)showNodeDetail:(SBNodeModel *)node {
	NSString *msg = [NSString stringWithFormat:@"协议: %@\n地址: %@:%ld\n分组: %@\n\n%@",
		node.type, node.server, (long)node.port, node.groupName, node.outboundJSON ?: @"{}"];
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:node.name
	                                                               message:msg
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"复制配置" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		[UIPasteboard generalPasteboard].string = node.outboundJSON ?: @"";
	}]];
	[alert addAction:[UIAlertAction actionWithTitle:@"关闭" style:UIAlertActionStyleCancel handler:nil]];
	[self presentViewController:alert animated:YES completion:nil];
}

- (NSString *)formatDuration:(int64_t)seconds {
	int64_t h = seconds / 3600;
	int64_t m = (seconds % 3600) / 60;
	int64_t s = seconds % 60;
	return [NSString stringWithFormat:@"%02lld:%02lld:%02lld", h, m, s];
}

- (void)showToast:(NSString *)message {
	UIAlertController *toast = [UIAlertController alertControllerWithTitle:nil message:message preferredStyle:UIAlertControllerStyleAlert];
	[self presentViewController:toast animated:YES completion:^{
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.0 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
			[toast dismissViewControllerAnimated:YES completion:nil];
		});
	}];
}

- (void)showErrorAlert:(NSString *)message {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"提示" message:message preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
	[self presentViewController:alert animated:YES completion:nil];
}

@end
