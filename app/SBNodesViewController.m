#import "SBNodesViewController.h"
#import "SBDaemonClient.h"
#import "SBModels.h"
#import "SBQRScannerViewController.h"
#import "SBVPNDetector.h"

static NSString *const kSBGroupAllID = @"__all__";
static NSString *const kSBGroupManualID = @"manual";

@interface SBNodeTableCell : UITableViewCell
@property (nonatomic, strong) UILabel *protoBadgeLabel;
@property (nonatomic, strong) UILabel *nameLabel;
@property (nonatomic, strong) UILabel *detailLabel;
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
		[self.contentView addSubview:_detailLabel];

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

			[_detailLabel.topAnchor constraintEqualToAnchor:_nameLabel.bottomAnchor constant:3.0],
			[_detailLabel.leadingAnchor constraintEqualToAnchor:_nameLabel.leadingAnchor],
			[_detailLabel.trailingAnchor constraintLessThanOrEqualToAnchor:_latencyLabel.leadingAnchor constant:-8.0],
			[_detailLabel.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-10.0],
		]];
	}
	return self;
}

- (void)configureWithNode:(SBNodeModel *)node selected:(BOOL)selected {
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

@property (nonatomic, strong) UIScrollView *groupScrollView;
@property (nonatomic, strong) UIStackView *groupStackView;
@property (nonatomic, strong) UITableView *tableView;
@property (nonatomic, strong) UILabel *emptyLabel;

@property (nonatomic, strong) SBStatusModel *latestStatus;
@property (nonatomic, strong) SBProfileStateModel *profileState;
@property (nonatomic, strong) NSArray<SBNodeModel *> *filteredNodes;
@property (nonatomic, copy) NSString *selectedGroupID;

@property (nonatomic, assign) BOOL isTransitioning;
@property (nonatomic, assign) BOOL isPolling;
@property (nonatomic, strong) NSTimer *pollTimer;
@end

@implementation SBNodesViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"节点";
	self.view.backgroundColor = [UIColor systemGroupedBackgroundColor];
	_selectedGroupID = kSBGroupAllID;
	_filteredNodes = @[];

	[self setupNavigationBar];
	[self setupUI];

	[[NSNotificationCenter defaultCenter] addObserver:self
	                                         selector:@selector(refreshProfilesAndStatus)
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
	[self refreshProfilesAndStatus];
	[self startPolling];
}

- (void)viewWillDisappear:(BOOL)animated {
	[super viewWillDisappear:animated];
	[self stopPolling];
}

- (void)dealloc {
	[self stopPolling];
	[[NSNotificationCenter defaultCenter] removeObserver:self];
}

- (void)setupNavigationBar {
	UIBarButtonItem *pingItem = [[UIBarButtonItem alloc] initWithTitle:@"测速"
	                                                             style:UIBarButtonItemStylePlain
	                                                            target:self
	                                                            action:@selector(pingVisibleTapped)];
	self.navigationItem.leftBarButtonItem = pingItem;

	UIBarButtonItem *addItem = [[UIBarButtonItem alloc] initWithBarButtonSystemItem:UIBarButtonSystemItemAdd
	                                                                         target:self
	                                                                         action:@selector(addMenuTapped)];
	UIBarButtonItem *refreshItem = [[UIBarButtonItem alloc] initWithBarButtonSystemItem:UIBarButtonSystemItemRefresh
	                                                                             target:self
	                                                                             action:@selector(refreshProfilesAndStatus)];
	self.navigationItem.rightBarButtonItems = @[addItem, refreshItem];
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
	self.tableView.estimatedRowHeight = 58.0;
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

		[self.groupScrollView.topAnchor constraintEqualToAnchor:self.controlCard.bottomAnchor constant:10.0],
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
	[self stopPolling];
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
	if ([self.selectedGroupID isEqualToString:kSBGroupAllID]) {
		self.filteredNodes = self.profileState.nodes ?: @[];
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
		self.filteredNodes = list;
	}
	self.emptyLabel.hidden = self.filteredNodes.count > 0;
	[self.tableView reloadData];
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
			self.statusDetailLabel.text = [NSString stringWithFormat:@"节点: %@ · 时长 %@",
				nodeDesc, [self formatDuration:status.uptimeSec]];
		}
		[self updateActionButtonForRunning:YES enabled:YES];
	} else {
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
			self.statusDetailLabel.text = [NSString stringWithFormat:@"当前节点: %@ · Mixed 127.0.0.1:7890", nodeDesc];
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

- (void)openManualImportModal {
	SBManualImportViewController *vc = [[SBManualImportViewController alloc] init];
	__weak typeof(self) weakSelf = self;
	vc.onImported = ^{
		[weakSelf refreshProfilesAndStatus];
	};
	UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:vc];
	[self presentViewController:nav animated:YES completion:nil];
}

- (void)pingVisibleTapped {
	if (self.filteredNodes.count == 0) {
		return;
	}
	NSMutableArray<NSString *> *ids = [NSMutableArray arrayWithCapacity:self.filteredNodes.count];
	for (SBNodeModel *n in self.filteredNodes) {
		[ids addObject:n.nodeID];
	}
	self.navigationItem.leftBarButtonItem.enabled = NO;
	self.navigationItem.leftBarButtonItem.title = @"测速中...";
	[[SBDaemonClient sharedClient] pingNodes:ids completion:^(SBProfileStateModel * _Nullable state, NSError * _Nullable error) {
		self.navigationItem.leftBarButtonItem.enabled = YES;
		self.navigationItem.leftBarButtonItem.title = @"测速";
		if (error) {
			[self showErrorAlert:error.localizedDescription];
			return;
		}
		if (state) {
			self.profileState = state;
			[self reloadFilteredNodes];
		}
	}];
}

#pragma mark - UITableViewDataSource & Delegate

- (NSInteger)tableView:(UITableView *)tableView numberOfRowsInSection:(NSInteger)section {
	return self.filteredNodes.count;
}

- (UITableViewCell *)tableView:(UITableView *)tableView cellForRowAtIndexPath:(NSIndexPath *)indexPath {
	SBNodeTableCell *cell = [tableView dequeueReusableCellWithIdentifier:@"NodeCell" forIndexPath:indexPath];
	SBNodeModel *node = self.filteredNodes[indexPath.row];
	BOOL selected = [node.nodeID isEqualToString:self.profileState.selectedNodeID];
	[cell configureWithNode:node selected:selected];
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

	return [UISwipeActionsConfiguration configurationWithActions:@[deleteAction, detailAction]];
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
