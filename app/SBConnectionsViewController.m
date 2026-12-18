#import "SBConnectionsViewController.h"
#import "SBDaemonClient.h"
#import "SBModels.h"

static NSString *const kSBConnectionCellID = @"SBConnectionCell";

/// 以 1024 为进制格式化字节数（B/KB/MB/GB/TB），与节点页口径一致。
static NSString *SBConnFormatBytes(int64_t bytes) {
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

static NSString *SBConnFormatSpeed(int64_t bytesPerSecond) {
	return [SBConnFormatBytes(bytesPerSecond) stringByAppendingString:@"/s"];
}

static NSString *SBConnResetKindText(NSString *kind) {
	if ([kind isEqualToString:@"auto"]) {
		return @"自动";
	}
	if ([kind isEqualToString:@"manual"]) {
		return @"手动";
	}
	return kind;
}

static NSString *SBConnResetReasonText(NSString *reason) {
	NSDictionary<NSString *, NSString *> *map = @{
		@"primary_interface_changed": @"主网络接口变化",
		@"primary_service_changed": @"主网络服务变化",
		@"route_changed": @"默认路由变化",
		@"address_changed": @"接口地址变化",
		@"network_changed": @"网络变化",
		@"network_restored": @"网络恢复",
		@"manual": @"手动重置",
	};
	NSString *mapped = map[reason];
	return mapped.length > 0 ? mapped : reason;
}

static NSString *SBConnFormatDuration(int64_t milliseconds) {
	if (milliseconds < 0) {
		milliseconds = 0;
	}
	int64_t totalSeconds = milliseconds / 1000;
	int64_t hours = totalSeconds / 3600;
	int64_t minutes = (totalSeconds % 3600) / 60;
	int64_t seconds = totalSeconds % 60;
	return [NSString stringWithFormat:@"%02lld:%02lld:%02lld", (long long)hours, (long long)minutes, (long long)seconds];
}

@interface SBConnectionCell : UITableViewCell
@property (nonatomic, strong) UILabel *hostLabel;
@property (nonatomic, strong) UILabel *metaLabel;
@property (nonatomic, strong) UILabel *ruleLabel;
@property (nonatomic, strong) UILabel *trafficLabel;
@property (nonatomic, strong) UIButton *disconnectButton;
@property (nonatomic, copy, nullable) void (^disconnectHandler)(void);
- (void)configureWithConnection:(SBConnectionModel *)connection busy:(BOOL)busy enabled:(BOOL)enabled;
@end

@implementation SBConnectionCell

- (instancetype)initWithStyle:(UITableViewCellStyle)style reuseIdentifier:(NSString *)reuseIdentifier {
	self = [super initWithStyle:style reuseIdentifier:reuseIdentifier];
	if (self) {
		self.selectionStyle = UITableViewCellSelectionStyleNone;

		_hostLabel = [[UILabel alloc] init];
		_hostLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_hostLabel.font = [UIFont systemFontOfSize:15.0 weight:UIFontWeightMedium];
		_hostLabel.textColor = [UIColor labelColor];
		_hostLabel.lineBreakMode = NSLineBreakByTruncatingTail;
		_hostLabel.numberOfLines = 1;
		[self.contentView addSubview:_hostLabel];

		_disconnectButton = [UIButton buttonWithType:UIButtonTypeSystem];
		_disconnectButton.translatesAutoresizingMaskIntoConstraints = NO;
		_disconnectButton.titleLabel.font = [UIFont systemFontOfSize:12.5 weight:UIFontWeightMedium];
		_disconnectButton.layer.cornerRadius = 8.0;
		_disconnectButton.layer.masksToBounds = YES;
		_disconnectButton.backgroundColor = [UIColor secondarySystemFillColor];
		[_disconnectButton setTitle:@"断开" forState:UIControlStateNormal];
		[_disconnectButton setTitleColor:[UIColor systemRedColor] forState:UIControlStateNormal];
		[_disconnectButton setTitleColor:[UIColor tertiaryLabelColor] forState:UIControlStateDisabled];
		[_disconnectButton setTitleColor:[UIColor systemRedColor] forState:UIControlStateHighlighted];
		[_disconnectButton addTarget:self action:@selector(disconnectTapped) forControlEvents:UIControlEventTouchUpInside];
		[self.contentView addSubview:_disconnectButton];

		_metaLabel = [[UILabel alloc] init];
		_metaLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_metaLabel.font = [UIFont systemFontOfSize:12.0 weight:UIFontWeightRegular];
		_metaLabel.textColor = [UIColor secondaryLabelColor];
		_metaLabel.lineBreakMode = NSLineBreakByTruncatingTail;
		_metaLabel.numberOfLines = 1;
		[self.contentView addSubview:_metaLabel];

		_ruleLabel = [[UILabel alloc] init];
		_ruleLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_ruleLabel.font = [UIFont systemFontOfSize:11.5 weight:UIFontWeightRegular];
		_ruleLabel.textColor = [UIColor tertiaryLabelColor];
		_ruleLabel.lineBreakMode = NSLineBreakByTruncatingTail;
		_ruleLabel.numberOfLines = 1;
		[self.contentView addSubview:_ruleLabel];

		_trafficLabel = [[UILabel alloc] init];
		_trafficLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_trafficLabel.font = [UIFont monospacedDigitSystemFontOfSize:11.5 weight:UIFontWeightRegular];
		_trafficLabel.textColor = [UIColor secondaryLabelColor];
		_trafficLabel.lineBreakMode = NSLineBreakByClipping;
		_trafficLabel.numberOfLines = 1;
		[self.contentView addSubview:_trafficLabel];

		[NSLayoutConstraint activateConstraints:@[
			[_disconnectButton.topAnchor constraintEqualToAnchor:self.contentView.topAnchor constant:8.0],
			[_disconnectButton.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-14.0],
			[_disconnectButton.widthAnchor constraintEqualToConstant:56.0],
			[_disconnectButton.heightAnchor constraintEqualToConstant:28.0],

			[_hostLabel.centerYAnchor constraintEqualToAnchor:_disconnectButton.centerYAnchor],
			[_hostLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:14.0],
			[_hostLabel.trailingAnchor constraintLessThanOrEqualToAnchor:_disconnectButton.leadingAnchor constant:-8.0],

			[_metaLabel.topAnchor constraintEqualToAnchor:_disconnectButton.bottomAnchor constant:4.0],
			[_metaLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:14.0],
			[_metaLabel.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-14.0],

			[_ruleLabel.topAnchor constraintEqualToAnchor:_metaLabel.bottomAnchor constant:3.0],
			[_ruleLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:14.0],
			[_ruleLabel.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-14.0],

			[_trafficLabel.topAnchor constraintEqualToAnchor:_ruleLabel.bottomAnchor constant:4.0],
			[_trafficLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:14.0],
			[_trafficLabel.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-14.0],
			[_trafficLabel.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-10.0],
		]];
	}
	return self;
}

- (void)prepareForReuse {
	[super prepareForReuse];
	self.disconnectHandler = nil;
}

- (void)configureWithConnection:(SBConnectionModel *)connection busy:(BOOL)busy enabled:(BOOL)enabled {
	NSString *host = connection.host.length > 0 ? connection.host : connection.destinationIP;
	if (host.length == 0) {
		host = @"未知目标";
	}
	self.hostLabel.text = host;

	NSString *network = connection.network.uppercaseString;
	NSString *endpoint = network;
	if (connection.destinationPort > 0) {
		NSString *port = [NSString stringWithFormat:@":%ld", (long)connection.destinationPort];
		endpoint = endpoint.length > 0 ? [endpoint stringByAppendingString:port] : port;
	}
	NSMutableArray<NSString *> *metaParts = [NSMutableArray array];
	if (endpoint.length > 0) {
		[metaParts addObject:endpoint];
	}
	if (connection.outbound.length > 0) {
		[metaParts addObject:connection.outbound];
	}
	[metaParts addObject:SBConnFormatDuration(connection.durationMS)];
	self.metaLabel.text = [metaParts componentsJoinedByString:@" · "];

	NSString *rule = connection.rule.length > 0 ? connection.rule : @"—";
	self.ruleLabel.text = [NSString stringWithFormat:@"规则: %@", rule];
	self.trafficLabel.text = [NSString stringWithFormat:@"↑ %@   ↓ %@",
		SBConnFormatBytes(connection.uploadBytes), SBConnFormatBytes(connection.downloadBytes)];

	self.disconnectButton.enabled = enabled && !busy;
	[self.disconnectButton setTitle:(busy ? @"断开中" : @"断开") forState:UIControlStateNormal];
}

- (void)disconnectTapped {
	if (self.disconnectHandler) {
		self.disconnectHandler();
	}
}

@end

@interface SBConnectionsViewController () <UITableViewDataSource, UITableViewDelegate, UISearchBarDelegate>
@property (nonatomic, strong, nullable) SBConnectionsSnapshotModel *snapshot;
@property (nonatomic, copy, nullable) NSString *loadError;
@property (nonatomic, copy) NSArray<SBConnectionModel *> *visibleConnections;
@property (nonatomic, copy) NSString *searchText;
@property (nonatomic, assign) BOOL isPageVisible;
@property (nonatomic, assign) NSInteger consecutiveFailures;
@property (nonatomic, strong, nullable) NSTimer *pollTimer;
@property (nonatomic, strong, nullable) NSURLSessionDataTask *pollTask;
@property (nonatomic, assign) NSUInteger pollGeneration;
@property (nonatomic, strong, nullable) NSURLSessionDataTask *disconnectAllTask;
@property (nonatomic, strong) NSMutableDictionary<NSString *, NSURLSessionDataTask *> *disconnectTasks;
@property (nonatomic, strong) NSMutableSet<NSString *> *disconnectingIDs;
@property (nonatomic, assign) NSUInteger disconnectGeneration;

@property (nonatomic, strong) UIView *trafficCard;
@property (nonatomic, strong) UILabel *statusLabel;
@property (nonatomic, strong) UILabel *proxySpeedLabel;
@property (nonatomic, strong) UILabel *proxyTotalLabel;
@property (nonatomic, strong) UILabel *directSpeedLabel;
@property (nonatomic, strong) UILabel *directTotalLabel;
@property (nonatomic, strong) UILabel *monitorErrorLabel;
@property (nonatomic, strong) UISearchBar *searchBar;
@property (nonatomic, strong) UISegmentedControl *filterControl;
@property (nonatomic, strong) UITableView *tableView;
@property (nonatomic, strong) UILabel *emptyLabel;
@property (nonatomic, strong) UIBarButtonItem *disconnectAllItem;
@property (nonatomic, strong) UIButton *resetNetworkButton;
@property (nonatomic, strong) UILabel *lastResetLabel;
@property (nonatomic, strong, nullable) NSURLSessionDataTask *resetNetworkTask;
@property (nonatomic, assign) NSUInteger resetGeneration;
@end

@implementation SBConnectionsViewController

- (instancetype)init {
	self = [super initWithNibName:nil bundle:nil];
	if (self) {
		_visibleConnections = @[];
		_searchText = @"";
		_disconnectTasks = [NSMutableDictionary dictionary];
		_disconnectingIDs = [NSMutableSet set];
	}
	return self;
}

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"连接";
	self.view.backgroundColor = [UIColor systemGroupedBackgroundColor];

	[self setupNavigationBar];
	[self setupUI];
	[self updateHeader];
	[self updateEmptyState];

	[[NSNotificationCenter defaultCenter] addObserver:self
	                                         selector:@selector(appDidBecomeActive)
	                                             name:UIApplicationDidBecomeActiveNotification
	                                           object:nil];
	[[NSNotificationCenter defaultCenter] addObserver:self
	                                         selector:@selector(appDidEnterBackground)
	                                             name:UIApplicationDidEnterBackgroundNotification
	                                           object:nil];
}

- (void)viewWillAppear:(BOOL)animated {
	[super viewWillAppear:animated];
	self.isPageVisible = YES;
	[self startConnectionsPolling];
}

- (void)viewWillDisappear:(BOOL)animated {
	[super viewWillDisappear:animated];
	self.isPageVisible = NO;
	[self.view endEditing:YES];
	[self stopConnectionsPollingAndCancelRequests];
}

- (void)dealloc {
	[self stopConnectionsPollingAndCancelRequests];
	[[NSNotificationCenter defaultCenter] removeObserver:self];
}

- (void)setupNavigationBar {
	self.disconnectAllItem = [[UIBarButtonItem alloc] initWithTitle:@"全部断开"
	                                                          style:UIBarButtonItemStylePlain
	                                                         target:self
	                                                         action:@selector(disconnectAllTapped)];
	self.disconnectAllItem.tintColor = [UIColor systemRedColor];
	self.disconnectAllItem.enabled = NO;
	self.navigationItem.rightBarButtonItem = self.disconnectAllItem;
}

/// 构造一行「通道名 + 速度 + 累计」的水平布局。
- (UIStackView *)makeTrafficRowWithName:(NSString *)name isProxy:(BOOL)isProxy {
	UILabel *nameLabel = [[UILabel alloc] init];
	nameLabel.font = [UIFont systemFontOfSize:12.5 weight:UIFontWeightMedium];
	nameLabel.textColor = [UIColor secondaryLabelColor];
	nameLabel.text = name;
	[nameLabel.widthAnchor constraintEqualToConstant:30.0].active = YES;

	UILabel *speedLabel = [[UILabel alloc] init];
	speedLabel.font = [UIFont monospacedDigitSystemFontOfSize:13.0 weight:UIFontWeightMedium];
	speedLabel.textColor = [UIColor labelColor];
	speedLabel.text = @"—";
	speedLabel.lineBreakMode = NSLineBreakByTruncatingTail;

	UILabel *totalLabel = [[UILabel alloc] init];
	totalLabel.font = [UIFont monospacedDigitSystemFontOfSize:11.0 weight:UIFontWeightRegular];
	totalLabel.textColor = [UIColor tertiaryLabelColor];
	totalLabel.textAlignment = NSTextAlignmentRight;
	totalLabel.text = @"共 —";
	[totalLabel setContentHuggingPriority:UILayoutPriorityRequired forAxis:UILayoutConstraintAxisHorizontal];
	[totalLabel setContentCompressionResistancePriority:UILayoutPriorityRequired forAxis:UILayoutConstraintAxisHorizontal];

	if (isProxy) {
		self.proxySpeedLabel = speedLabel;
		self.proxyTotalLabel = totalLabel;
	} else {
		self.directSpeedLabel = speedLabel;
		self.directTotalLabel = totalLabel;
	}

	UIStackView *row = [[UIStackView alloc] initWithArrangedSubviews:@[nameLabel, speedLabel, totalLabel]];
	row.translatesAutoresizingMaskIntoConstraints = NO;
	row.axis = UILayoutConstraintAxisHorizontal;
	row.alignment = UIStackViewAlignmentCenter;
	row.spacing = 8.0;
	return row;
}

- (void)setupUI {
	UILayoutGuide *safe = self.view.safeAreaLayoutGuide;

	self.trafficCard = [[UIView alloc] init];
	self.trafficCard.translatesAutoresizingMaskIntoConstraints = NO;
	self.trafficCard.backgroundColor = [UIColor secondarySystemGroupedBackgroundColor];
	self.trafficCard.layer.cornerRadius = 14.0;
	[self.view addSubview:self.trafficCard];

	self.statusLabel = [[UILabel alloc] init];
	self.statusLabel.font = [UIFont systemFontOfSize:13.5 weight:UIFontWeightMedium];
	self.statusLabel.textColor = [UIColor secondaryLabelColor];
	self.statusLabel.text = @"正在读取连接信息…";
	self.statusLabel.lineBreakMode = NSLineBreakByTruncatingTail;

	UIStackView *proxyRow = [self makeTrafficRowWithName:@"代理" isProxy:YES];
	UIStackView *directRow = [self makeTrafficRowWithName:@"直连" isProxy:NO];

	self.monitorErrorLabel = [[UILabel alloc] init];
	self.monitorErrorLabel.font = [UIFont systemFontOfSize:12.0 weight:UIFontWeightRegular];
	self.monitorErrorLabel.textColor = [UIColor systemOrangeColor];
	self.monitorErrorLabel.numberOfLines = 0;
	self.monitorErrorLabel.hidden = YES;

	self.resetNetworkButton = [UIButton buttonWithType:UIButtonTypeSystem];
	self.resetNetworkButton.translatesAutoresizingMaskIntoConstraints = NO;
	self.resetNetworkButton.titleLabel.font = [UIFont systemFontOfSize:13.0 weight:UIFontWeightMedium];
	self.resetNetworkButton.layer.cornerRadius = 8.0;
	self.resetNetworkButton.layer.masksToBounds = YES;
	self.resetNetworkButton.backgroundColor = [UIColor secondarySystemFillColor];
	[self.resetNetworkButton setTitle:@"重置网络" forState:UIControlStateNormal];
	[self.resetNetworkButton setTitleColor:[UIColor systemBlueColor] forState:UIControlStateNormal];
	[self.resetNetworkButton setTitleColor:[UIColor tertiaryLabelColor] forState:UIControlStateDisabled];
	[self.resetNetworkButton addTarget:self action:@selector(resetNetworkTapped) forControlEvents:UIControlEventTouchUpInside];
	[self.resetNetworkButton.heightAnchor constraintEqualToConstant:34.0].active = YES;

	self.lastResetLabel = [[UILabel alloc] init];
	self.lastResetLabel.font = [UIFont systemFontOfSize:11.5 weight:UIFontWeightRegular];
	self.lastResetLabel.textColor = [UIColor tertiaryLabelColor];
	self.lastResetLabel.numberOfLines = 0;
	self.lastResetLabel.text = @"尚未重置网络";

	UIStackView *cardStack = [[UIStackView alloc] initWithArrangedSubviews:@[self.statusLabel, proxyRow, directRow, self.resetNetworkButton, self.lastResetLabel, self.monitorErrorLabel]];
	cardStack.translatesAutoresizingMaskIntoConstraints = NO;
	cardStack.axis = UILayoutConstraintAxisVertical;
	cardStack.alignment = UIStackViewAlignmentFill;
	cardStack.spacing = 6.0;
	[self.trafficCard addSubview:cardStack];

	self.searchBar = [[UISearchBar alloc] init];
	self.searchBar.translatesAutoresizingMaskIntoConstraints = NO;
	self.searchBar.searchBarStyle = UISearchBarStyleMinimal;
	self.searchBar.placeholder = @"搜索域名 / IP / 规则 / 出站";
	self.searchBar.delegate = self;
	self.searchBar.autocapitalizationType = UITextAutocapitalizationTypeNone;
	self.searchBar.autocorrectionType = UITextAutocorrectionTypeNo;
	self.searchBar.spellCheckingType = UITextSpellCheckingTypeNo;
	self.searchBar.returnKeyType = UIReturnKeySearch;
	self.searchBar.showsCancelButton = NO;
	[self.view addSubview:self.searchBar];

	self.filterControl = [[UISegmentedControl alloc] initWithItems:@[@"全部", @"代理", @"直连"]];
	self.filterControl.translatesAutoresizingMaskIntoConstraints = NO;
	self.filterControl.selectedSegmentIndex = 0;
	[self.filterControl addTarget:self action:@selector(filterChanged) forControlEvents:UIControlEventValueChanged];
	[self.view addSubview:self.filterControl];

	self.tableView = [[UITableView alloc] initWithFrame:CGRectZero style:UITableViewStyleInsetGrouped];
	self.tableView.translatesAutoresizingMaskIntoConstraints = NO;
	self.tableView.backgroundColor = [UIColor clearColor];
	self.tableView.dataSource = self;
	self.tableView.delegate = self;
	self.tableView.allowsSelection = NO;
	self.tableView.rowHeight = UITableViewAutomaticDimension;
	self.tableView.estimatedRowHeight = 96.0;
	self.tableView.keyboardDismissMode = UIScrollViewKeyboardDismissModeOnDrag;
	[self.tableView registerClass:[SBConnectionCell class] forCellReuseIdentifier:kSBConnectionCellID];
	[self.view addSubview:self.tableView];

	self.emptyLabel = [[UILabel alloc] init];
	self.emptyLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.emptyLabel.font = [UIFont systemFontOfSize:14.0 weight:UIFontWeightRegular];
	self.emptyLabel.textColor = [UIColor secondaryLabelColor];
	self.emptyLabel.textAlignment = NSTextAlignmentCenter;
	self.emptyLabel.numberOfLines = 0;
	[self.view addSubview:self.emptyLabel];

	[NSLayoutConstraint activateConstraints:@[
		[self.trafficCard.topAnchor constraintEqualToAnchor:safe.topAnchor constant:10.0],
		[self.trafficCard.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[self.trafficCard.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],

		[cardStack.topAnchor constraintEqualToAnchor:self.trafficCard.topAnchor constant:10.0],
		[cardStack.leadingAnchor constraintEqualToAnchor:self.trafficCard.leadingAnchor constant:14.0],
		[cardStack.trailingAnchor constraintEqualToAnchor:self.trafficCard.trailingAnchor constant:-14.0],
		[cardStack.bottomAnchor constraintEqualToAnchor:self.trafficCard.bottomAnchor constant:-10.0],

		[self.searchBar.topAnchor constraintEqualToAnchor:self.trafficCard.bottomAnchor constant:2.0],
		[self.searchBar.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:6.0],
		[self.searchBar.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-6.0],
		[self.searchBar.heightAnchor constraintEqualToConstant:44.0],

		[self.filterControl.topAnchor constraintEqualToAnchor:self.searchBar.bottomAnchor constant:2.0],
		[self.filterControl.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[self.filterControl.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],
		[self.filterControl.heightAnchor constraintEqualToConstant:32.0],

		[self.tableView.topAnchor constraintEqualToAnchor:self.filterControl.bottomAnchor constant:6.0],
		[self.tableView.leadingAnchor constraintEqualToAnchor:self.view.leadingAnchor],
		[self.tableView.trailingAnchor constraintEqualToAnchor:self.view.trailingAnchor],
		[self.tableView.bottomAnchor constraintEqualToAnchor:self.view.keyboardLayoutGuide.topAnchor],

		[self.emptyLabel.centerXAnchor constraintEqualToAnchor:self.tableView.centerXAnchor],
		[self.emptyLabel.centerYAnchor constraintEqualToAnchor:self.tableView.centerYAnchor],
		[self.emptyLabel.leadingAnchor constraintGreaterThanOrEqualToAnchor:safe.leadingAnchor constant:32.0],
		[self.emptyLabel.trailingAnchor constraintLessThanOrEqualToAnchor:safe.trailingAnchor constant:-32.0],
	]];
}

- (void)appDidEnterBackground {
	self.isPageVisible = NO;
	[self stopConnectionsPollingAndCancelRequests];
}

- (void)appDidBecomeActive {
	BOOL visible = (self.view.window != nil);
	self.isPageVisible = visible;
	if (visible) {
		[self startConnectionsPolling];
	}
}

#pragma mark - 轮询

- (void)startConnectionsPolling {
	if (!self.isPageVisible) {
		return;
	}
	if (self.pollTimer != nil || self.pollTask != nil) {
		return;
	}
	self.consecutiveFailures = 0;
	[self pollConnectionsNow];
}

- (void)stopConnectionsPollingAndCancelRequests {
	self.pollGeneration += 1;
	[self.pollTimer invalidate];
	self.pollTimer = nil;
	[self.pollTask cancel];
	self.pollTask = nil;

	self.disconnectGeneration += 1;
	[self.disconnectAllTask cancel];
	self.disconnectAllTask = nil;
	for (NSURLSessionDataTask *task in self.disconnectTasks.allValues) {
		[task cancel];
	}
	[self.disconnectTasks removeAllObjects];
	[self.disconnectingIDs removeAllObjects];

	self.resetGeneration += 1;
	[self.resetNetworkTask cancel];
	self.resetNetworkTask = nil;
	[self updateResetNetworkButton];
}

- (void)scheduleNextPoll {
	if (!self.isPageVisible) {
		return;
	}
	[self.pollTimer invalidate];
	NSTimeInterval interval = 1.0;
	if (self.consecutiveFailures >= 6) {
		interval = 5.0;
	} else if (self.consecutiveFailures >= 3) {
		interval = 3.0;
	}
	self.pollTimer = [NSTimer scheduledTimerWithTimeInterval:interval
	                                                 target:self
	                                               selector:@selector(pollConnectionsNow)
	                                               userInfo:nil
	                                                repeats:NO];
}

- (void)pollConnectionsNow {
	self.pollTimer = nil;
	if (!self.isPageVisible) {
		return;
	}
	if (self.pollTask != nil) {
		[self scheduleNextPoll];
		return;
	}
	self.pollGeneration += 1;
	NSUInteger generation = self.pollGeneration;
	__weak typeof(self) weakSelf = self;
	self.pollTask = [[SBDaemonClient sharedClient] fetchConnectionsWithCompletion:^(SBConnectionsSnapshotModel * _Nullable snapshot, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		if (generation != strongSelf.pollGeneration) {
			return;
		}
		strongSelf.pollTask = nil;
		if (!strongSelf.isPageVisible) {
			return;
		}
		if (error) {
			if (error.code == NSURLErrorCancelled) {
				return;
			}
			strongSelf.consecutiveFailures += 1;
			strongSelf.loadError = @"无法连接守护进程";
			[strongSelf updateHeader];
			[strongSelf updateEmptyState];
			[strongSelf refreshVisibleConnectionCells];
		} else if (snapshot) {
			[strongSelf applySnapshot:snapshot];
		}
		[strongSelf scheduleNextPoll];
	}];
}

- (void)refreshAfterDisconnect {
	if (!self.isPageVisible) {
		return;
	}
	[self.pollTimer invalidate];
	self.pollTimer = nil;
	if (self.pollTask != nil) {
		self.pollGeneration += 1;
		[self.pollTask cancel];
		self.pollTask = nil;
	}
	[self pollConnectionsNow];
}

#pragma mark - 数据与展示

- (BOOL)trimmedSearchTextIsEmpty {
	return [self.searchText stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]].length == 0;
}

- (BOOL)connection:(SBConnectionModel *)connection matchesQuery:(NSString *)query {
	NSMutableArray<NSString *> *parts = [NSMutableArray array];
	if (connection.host.length > 0) [parts addObject:connection.host];
	if (connection.destinationIP.length > 0) [parts addObject:connection.destinationIP];
	if (connection.outbound.length > 0) [parts addObject:connection.outbound];
	if (connection.rule.length > 0) [parts addObject:connection.rule];
	if (connection.ruleAction.length > 0) [parts addObject:connection.ruleAction];
	if (connection.network.length > 0) [parts addObject:connection.network];
	if (connection.destinationPort > 0) [parts addObject:[NSString stringWithFormat:@"%ld", (long)connection.destinationPort]];
	if (connection.chain.count > 0) [parts addObject:[connection.chain componentsJoinedByString:@" "]];
	NSString *haystack = [parts componentsJoinedByString:@" "];
	return [haystack localizedCaseInsensitiveContainsString:query];
}

- (void)recomputeVisibleConnections {
	NSArray<SBConnectionModel *> *all = self.snapshot.connections ?: @[];
	NSString *query = [self.searchText stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	NSInteger filter = self.filterControl.selectedSegmentIndex;
	NSMutableArray<SBConnectionModel *> *visible = [NSMutableArray array];
	for (SBConnectionModel *connection in all) {
		if (filter == 1 && !connection.isProxyConnection) {
			continue;
		}
		if (filter == 2 && !connection.isDirectConnection) {
			continue;
		}
		if (query.length > 0 && ![self connection:connection matchesQuery:query]) {
			continue;
		}
		[visible addObject:connection];
	}
	self.visibleConnections = visible;
}

- (NSArray<NSString *> *)connectionIDsFromArray:(NSArray<SBConnectionModel *> *)connections {
	NSMutableArray<NSString *> *ids = [NSMutableArray arrayWithCapacity:connections.count];
	for (SBConnectionModel *connection in connections) {
		[ids addObject:connection.connectionID ?: @""];
	}
	return ids;
}

- (BOOL)canDisconnectRows {
	if (!self.snapshot.running) {
		return NO;
	}
	if (self.snapshot.connectionsError.length > 0) {
		return NO;
	}
	if (self.loadError.length > 0) {
		return NO;
	}
	return YES;
}

- (void)applySnapshot:(SBConnectionsSnapshotModel *)snapshot {
	NSArray<NSString *> *oldIDs = [self connectionIDsFromArray:self.visibleConnections];
	self.snapshot = snapshot;
	self.loadError = nil;
	self.consecutiveFailures = 0;
	[self recomputeVisibleConnections];
	NSArray<NSString *> *newIDs = [self connectionIDsFromArray:self.visibleConnections];

	[self updateHeader];
	[self updateEmptyState];

	if ([oldIDs isEqualToArray:newIDs]) {
		[self refreshVisibleConnectionCells];
	} else {
		[self.tableView reloadData];
	}
}

- (void)updateHeader {
	SBConnectionsSnapshotModel *snapshot = self.snapshot;
	if (!snapshot) {
		if (self.loadError.length > 0) {
			self.statusLabel.text = @"无法连接守护进程";
			self.statusLabel.textColor = [UIColor systemRedColor];
		} else {
			self.statusLabel.text = @"正在读取连接信息…";
			self.statusLabel.textColor = [UIColor secondaryLabelColor];
		}
		[self showTrafficPlaceholder];
		self.monitorErrorLabel.text = nil;
		self.monitorErrorLabel.hidden = YES;
		[self updateResetInfoAt:@"" kind:@"" reason:@"" error:@""];
		[self updateResetNetworkButton];
		[self updateDisconnectAllButton];
		return;
	}

	if (snapshot.running) {
		if (snapshot.activeNodeName.length > 0) {
			self.statusLabel.text = [NSString stringWithFormat:@"内核运行中 · 节点：%@", snapshot.activeNodeName];
		} else {
			self.statusLabel.text = @"内核运行中";
		}
		self.statusLabel.textColor = [UIColor systemGreenColor];
		self.proxySpeedLabel.text = [NSString stringWithFormat:@"↓ %@   ↑ %@",
			SBConnFormatSpeed(snapshot.traffic.proxy.downSpeed), SBConnFormatSpeed(snapshot.traffic.proxy.upSpeed)];
		self.proxySpeedLabel.textColor = [UIColor labelColor];
		self.proxyTotalLabel.text = [NSString stringWithFormat:@"共 %@",
			SBConnFormatBytes(snapshot.traffic.proxy.upTotal + snapshot.traffic.proxy.downTotal)];
		self.directSpeedLabel.text = [NSString stringWithFormat:@"↓ %@   ↑ %@",
			SBConnFormatSpeed(snapshot.traffic.direct.downSpeed), SBConnFormatSpeed(snapshot.traffic.direct.upSpeed)];
		self.directSpeedLabel.textColor = [UIColor labelColor];
		self.directTotalLabel.text = [NSString stringWithFormat:@"共 %@",
			SBConnFormatBytes(snapshot.traffic.direct.upTotal + snapshot.traffic.direct.downTotal)];
	} else {
		self.statusLabel.text = @"内核未运行";
		self.statusLabel.textColor = [UIColor secondaryLabelColor];
		[self showTrafficPlaceholder];
	}

	NSString *monitorError = snapshot.connectionsError;
	if (monitorError.length == 0 && self.loadError.length > 0 && snapshot) {
		monitorError = @"与守护进程通信失败，当前显示的是上次数据";
	}
	self.monitorErrorLabel.text = monitorError.length > 0 ? monitorError : nil;
	self.monitorErrorLabel.hidden = monitorError.length == 0;
	[self updateResetInfoAt:snapshot.lastNetworkResetAt
	                   kind:snapshot.lastNetworkResetKind
	                 reason:snapshot.lastNetworkResetReason
	                  error:snapshot.lastNetworkResetError];
	[self updateResetNetworkButton];
	[self updateDisconnectAllButton];
}

#pragma mark - 重置网络

- (void)updateResetInfoAt:(NSString *)at kind:(NSString *)kind reason:(NSString *)reason error:(NSString *)error {
	if (at.length == 0) {
		self.lastResetLabel.text = @"尚未重置网络";
		return;
	}
	NSMutableArray<NSString *> *parts = [NSMutableArray arrayWithObject:[NSString stringWithFormat:@"上次重置: %@", at]];
	if (kind.length > 0) {
		[parts addObject:SBConnResetKindText(kind)];
	}
	if (reason.length > 0) {
		[parts addObject:SBConnResetReasonText(reason)];
	}
	if (error.length > 0) {
		[parts addObject:[NSString stringWithFormat:@"失败: %@", error]];
	}
	self.lastResetLabel.text = [parts componentsJoinedByString:@" · "];
}

- (void)updateResetNetworkButton {
	if (self.resetNetworkButton == nil) {
		return;
	}
	BOOL busy = self.resetNetworkTask != nil;
	self.resetNetworkButton.enabled = !busy;
	[self.resetNetworkButton setTitle:(busy ? @"重置中…" : @"重置网络") forState:UIControlStateNormal];
}

- (void)resetNetworkTapped {
	if (!self.isPageVisible || self.resetNetworkTask != nil) {
		return;
	}
	NSUInteger generation = self.resetGeneration;
	__weak typeof(self) weakSelf = self;
	self.resetNetworkTask = [[SBDaemonClient sharedClient] resetNetworkWithCompletion:^(SBStatusModel * _Nullable status, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf || generation != strongSelf.resetGeneration) {
			return;
		}
		strongSelf.resetNetworkTask = nil;
		[strongSelf updateResetNetworkButton];
		if (!strongSelf.isPageVisible) {
			return;
		}
		if (error) {
			if (error.code != NSURLErrorCancelled) {
				[strongSelf showAlertTitle:@"无法重置网络" message:error.localizedDescription ?: @"请稍后重试"];
			}
			return;
		}
		if (status) {
			[strongSelf updateResetInfoAt:status.lastNetworkResetAt
			                         kind:status.lastNetworkResetKind
			                       reason:status.lastNetworkResetReason
			                        error:status.lastNetworkResetError];
		}
		[strongSelf showAlertTitle:@"已重置网络" message:@"已清理滞留连接并刷新 DNS 缓存，核心保持运行。"];
		[strongSelf refreshAfterDisconnect];
	}];
	[self updateResetNetworkButton];
}

- (void)showAlertTitle:(NSString *)title message:(NSString *)message {
	if (!self.isPageVisible) {
		return;
	}
	NSString *text = message.length > 0 ? message : @"请稍后重试";
	void (^present)(void) = ^{
		if (!self.isPageVisible || self.presentedViewController != nil) {
			return;
		}
		UIAlertController *alert = [UIAlertController alertControllerWithTitle:title
		                                                               message:text
		                                                        preferredStyle:UIAlertControllerStyleAlert];
		[alert addAction:[UIAlertAction actionWithTitle:@"好" style:UIAlertActionStyleDefault handler:nil]];
		[self presentViewController:alert animated:YES completion:nil];
	};
	if (self.presentedViewController != nil) {
		__weak typeof(self) weakSelf = self;
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.4 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (!strongSelf) {
				return;
			}
			present();
		});
	} else {
		present();
	}
}

- (void)showTrafficPlaceholder {
	self.proxySpeedLabel.text = @"—";
	self.proxySpeedLabel.textColor = [UIColor tertiaryLabelColor];
	self.proxyTotalLabel.text = @"共 —";
	self.directSpeedLabel.text = @"—";
	self.directSpeedLabel.textColor = [UIColor tertiaryLabelColor];
	self.directTotalLabel.text = @"共 —";
}

- (void)updateEmptyState {
	if (self.visibleConnections.count > 0) {
		self.emptyLabel.hidden = YES;
		return;
	}
	self.emptyLabel.hidden = NO;
	if (!self.snapshot) {
		if (self.loadError.length > 0) {
			self.emptyLabel.text = @"无法获取连接信息\n请确认守护进程正在运行";
		} else {
			self.emptyLabel.text = @"正在加载连接信息…";
		}
		return;
	}
	if (!self.snapshot.running) {
		self.emptyLabel.text = @"代理未运行\n启动后可在此查看实时连接与流量";
		return;
	}
	if (self.snapshot.connectionsError.length > 0) {
		self.emptyLabel.text = @"连接监控暂不可用";
		return;
	}
	if (self.snapshot.connections.count == 0) {
		self.emptyLabel.text = @"当前没有活跃连接";
		return;
	}
	self.emptyLabel.text = @"没有匹配的连接";
}

- (void)updateDisconnectAllButton {
	BOOL enabled = self.snapshot.running
		&& self.snapshot.connections.count > 0
		&& self.snapshot.connectionsError.length == 0
		&& self.loadError == nil
		&& self.disconnectAllTask == nil
		&& self.disconnectingIDs.count == 0;
	self.disconnectAllItem.enabled = enabled;
}

- (void)configureCell:(SBConnectionCell *)cell withConnection:(SBConnectionModel *)connection {
	NSString *connectionID = connection.connectionID;
	BOOL busy = [self.disconnectingIDs containsObject:connectionID];
	BOOL enabled = [self canDisconnectRows] && self.disconnectAllTask == nil;
	[cell configureWithConnection:connection busy:busy enabled:enabled];
	__weak typeof(self) weakSelf = self;
	cell.disconnectHandler = ^{
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		[strongSelf disconnectConnectionWithID:connectionID];
	};
}

- (void)refreshVisibleConnectionCells {
	for (NSIndexPath *indexPath in self.tableView.indexPathsForVisibleRows) {
		if (indexPath.row >= (NSInteger)self.visibleConnections.count) {
			continue;
		}
		SBConnectionCell *cell = (SBConnectionCell *)[self.tableView cellForRowAtIndexPath:indexPath];
		if (![cell isKindOfClass:[SBConnectionCell class]]) {
			continue;
		}
		[self configureCell:cell withConnection:self.visibleConnections[indexPath.row]];
	}
}

#pragma mark - 搜索与筛选

- (void)searchBar:(UISearchBar *)searchBar textDidChange:(NSString *)searchText {
	self.searchText = searchText ?: @"";
	[self recomputeVisibleConnections];
	[self updateEmptyState];
	[self.tableView reloadData];
}

- (void)searchBarSearchButtonClicked:(UISearchBar *)searchBar {
	[searchBar resignFirstResponder];
}

- (void)filterChanged {
	[self recomputeVisibleConnections];
	[self updateEmptyState];
	[self.tableView reloadData];
}

#pragma mark - 断开操作

- (void)disconnectAllTapped {
	if (!self.disconnectAllItem.enabled) {
		return;
	}
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"断开全部连接？"
	                                                               message:@"将关闭当前所有活跃连接，不会停止代理。"
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	__weak typeof(self) weakSelf = self;
	[alert addAction:[UIAlertAction actionWithTitle:@"全部断开" style:UIAlertActionStyleDestructive handler:^(UIAlertAction * _Nonnull action) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		[strongSelf performDisconnectAll];
	}]];
	[self presentViewController:alert animated:YES completion:nil];
}

- (void)performDisconnectAll {
	if (!self.isPageVisible || self.disconnectAllTask != nil || self.disconnectingIDs.count > 0) {
		return;
	}
	NSUInteger generation = self.disconnectGeneration;
	__weak typeof(self) weakSelf = self;
	self.disconnectAllTask = [[SBDaemonClient sharedClient] disconnectAllConnectionsWithCompletion:^(BOOL success, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		if (generation != strongSelf.disconnectGeneration) {
			return;
		}
		strongSelf.disconnectAllTask = nil;
		if (!strongSelf.isPageVisible) {
			return;
		}
		if (error) {
			if (error.code != NSURLErrorCancelled) {
				[strongSelf showErrorAlert:error.localizedDescription ?: @"断开全部连接失败"];
			}
			[strongSelf refreshVisibleConnectionCells];
			[strongSelf updateDisconnectAllButton];
			return;
		}
		if (!success) {
			[strongSelf showErrorAlert:@"断开全部连接失败"];
			[strongSelf refreshVisibleConnectionCells];
			[strongSelf updateDisconnectAllButton];
			return;
		}
		[strongSelf refreshVisibleConnectionCells];
		[strongSelf updateDisconnectAllButton];
		[strongSelf refreshAfterDisconnect];
	}];
	[self refreshVisibleConnectionCells];
	[self updateDisconnectAllButton];
}

- (void)disconnectConnectionWithID:(NSString *)connectionID {
	if (!self.isPageVisible || connectionID.length == 0) {
		return;
	}
	if (![self canDisconnectRows] || self.disconnectAllTask != nil) {
		return;
	}
	if ([self.disconnectingIDs containsObject:connectionID]) {
		return;
	}
	[self.disconnectingIDs addObject:connectionID];
	[self refreshVisibleConnectionCells];
	[self updateDisconnectAllButton];

	NSUInteger generation = self.disconnectGeneration;
	__weak typeof(self) weakSelf = self;
	NSURLSessionDataTask *task = [[SBDaemonClient sharedClient] disconnectConnectionWithID:connectionID completion:^(BOOL success, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		if (generation != strongSelf.disconnectGeneration) {
			return;
		}
		[strongSelf.disconnectTasks removeObjectForKey:connectionID];
		[strongSelf.disconnectingIDs removeObject:connectionID];
		if (!strongSelf.isPageVisible) {
			return;
		}
		if (error) {
			if (error.code != NSURLErrorCancelled) {
				[strongSelf showErrorAlert:error.localizedDescription ?: @"断开连接失败"];
			}
			[strongSelf refreshVisibleConnectionCells];
			[strongSelf updateDisconnectAllButton];
			return;
		}
		if (!success) {
			[strongSelf showErrorAlert:@"断开连接失败"];
			[strongSelf refreshVisibleConnectionCells];
			[strongSelf updateDisconnectAllButton];
			return;
		}
		[strongSelf refreshVisibleConnectionCells];
		[strongSelf updateDisconnectAllButton];
		[strongSelf refreshAfterDisconnect];
	}];
	if (task != nil) {
		self.disconnectTasks[connectionID] = task;
	}
}

- (void)showErrorAlert:(NSString *)message {
	if (!self.isPageVisible) {
		return;
	}
	NSString *text = message.length > 0 ? message : @"请稍后重试";
	void (^present)(void) = ^{
		if (!self.isPageVisible || self.presentedViewController != nil) {
			return;
		}
		UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"操作失败"
		                                                               message:text
		                                                        preferredStyle:UIAlertControllerStyleAlert];
		[alert addAction:[UIAlertAction actionWithTitle:@"好" style:UIAlertActionStyleDefault handler:nil]];
		[self presentViewController:alert animated:YES completion:nil];
	};
	if (self.presentedViewController != nil) {
		__weak typeof(self) weakSelf = self;
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.4 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (!strongSelf) {
				return;
			}
			present();
		});
	} else {
		present();
	}
}

#pragma mark - UITableView

- (NSInteger)tableView:(UITableView *)tableView numberOfRowsInSection:(NSInteger)section {
	return (NSInteger)self.visibleConnections.count;
}

- (UITableViewCell *)tableView:(UITableView *)tableView cellForRowAtIndexPath:(NSIndexPath *)indexPath {
	SBConnectionCell *cell = (SBConnectionCell *)[tableView dequeueReusableCellWithIdentifier:kSBConnectionCellID forIndexPath:indexPath];
	SBConnectionModel *connection = self.visibleConnections[indexPath.row];
	[self configureCell:cell withConnection:connection];
	return cell;
}

@end
