#import "SBMainViewController.h"
#import "SBConfigViewController.h"
#import "SBDaemonClient.h"
#import "SBVPNDetector.h"

static const NSUInteger kMaxDisplayedLogEntries = 1200;

@interface SBMainViewController ()
@property (nonatomic, strong) UIView *statusCard;
@property (nonatomic, strong) UIView *statusDot;
@property (nonatomic, strong) UILabel *statusTitleLabel;
@property (nonatomic, strong) UILabel *statusDetailLabel;
@property (nonatomic, strong) UIButton *toggleButton;
@property (nonatomic, strong) UIActivityIndicatorView *actionSpinner;

@property (nonatomic, strong) UIButton *autoScrollButton;
@property (nonatomic, strong) UITextView *logTextView;

@property (nonatomic, strong) NSMutableArray<SBLogEntryModel *> *logEntries;
@property (nonatomic, assign) uint64_t nextLogSeq;
@property (nonatomic, assign) BOOL autoScrollEnabled;
@property (nonatomic, assign) BOOL isTransitioning;
@property (nonatomic, assign) BOOL isPollingStatus;
@property (nonatomic, assign) BOOL isPollingLogs;
@property (nonatomic, strong) SBStatusModel *latestStatus;
@property (nonatomic, strong) NSTimer *pollTimer;
@end

@implementation SBMainViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"日志";
	self.view.backgroundColor = [UIColor systemBackgroundColor];

	_logEntries = [NSMutableArray array];
	_autoScrollEnabled = YES;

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

	[self refreshAll];
	[self startPolling];
}

- (void)viewWillAppear:(BOOL)animated {
	[super viewWillAppear:animated];
	[self refreshAll];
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
	UIBarButtonItem *configItem = [[UIBarButtonItem alloc] initWithTitle:@"配置"
	                                                               style:UIBarButtonItemStylePlain
	                                                              target:self
	                                                              action:@selector(openConfigTapped)];
	UIBarButtonItem *refreshItem = [[UIBarButtonItem alloc] initWithBarButtonSystemItem:UIBarButtonSystemItemRefresh
	                                                                             target:self
	                                                                             action:@selector(refreshAll)];
	self.navigationItem.rightBarButtonItems = @[configItem, refreshItem];
}

- (void)setupUI {
	UILayoutGuide *safe = self.view.safeAreaLayoutGuide;

	// 1. 状态卡片
	self.statusCard = [[UIView alloc] init];
	self.statusCard.translatesAutoresizingMaskIntoConstraints = NO;
	self.statusCard.backgroundColor = [UIColor secondarySystemBackgroundColor];
	self.statusCard.layer.cornerRadius = 14.0;
	[self.view addSubview:self.statusCard];

	self.statusDot = [[UIView alloc] init];
	self.statusDot.translatesAutoresizingMaskIntoConstraints = NO;
	self.statusDot.layer.cornerRadius = 6.0;
	self.statusDot.backgroundColor = [UIColor systemGrayColor];
	[self.statusCard addSubview:self.statusDot];

	self.statusTitleLabel = [[UILabel alloc] init];
	self.statusTitleLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.statusTitleLabel.font = [UIFont systemFontOfSize:18.0 weight:UIFontWeightSemibold];
	self.statusTitleLabel.text = @"正在连接守护进程...";
	[self.statusCard addSubview:self.statusTitleLabel];

	self.statusDetailLabel = [[UILabel alloc] init];
	self.statusDetailLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.statusDetailLabel.font = [UIFont systemFontOfSize:12.5 weight:UIFontWeightRegular];
	self.statusDetailLabel.textColor = [UIColor secondaryLabelColor];
	self.statusDetailLabel.numberOfLines = 2;
	self.statusDetailLabel.text = @"Endpoint: 127.0.0.1:19099";
	[self.statusCard addSubview:self.statusDetailLabel];

	self.toggleButton = [UIButton buttonWithType:UIButtonTypeSystem];
	self.toggleButton.translatesAutoresizingMaskIntoConstraints = NO;
	self.toggleButton.layer.cornerRadius = 10.0;
	self.toggleButton.titleLabel.font = [UIFont systemFontOfSize:16.0 weight:UIFontWeightSemibold];
	[self.toggleButton setTitle:@"启动代理" forState:UIControlStateNormal];
	[self.toggleButton setTitleColor:[UIColor whiteColor] forState:UIControlStateNormal];
	self.toggleButton.backgroundColor = [UIColor systemBlueColor];
	[self.toggleButton addTarget:self action:@selector(toggleTapped) forControlEvents:UIControlEventTouchUpInside];
	[self.statusCard addSubview:self.toggleButton];

	self.actionSpinner = [[UIActivityIndicatorView alloc] initWithActivityIndicatorStyle:UIActivityIndicatorViewStyleMedium];
	self.actionSpinner.translatesAutoresizingMaskIntoConstraints = NO;
	self.actionSpinner.color = [UIColor whiteColor];
	self.actionSpinner.hidesWhenStopped = YES;
	[self.toggleButton addSubview:self.actionSpinner];

	// 2. 日志工具栏
	UIView *logHeader = [[UIView alloc] init];
	logHeader.translatesAutoresizingMaskIntoConstraints = NO;
	[self.view addSubview:logHeader];

	UILabel *logTitleLabel = [[UILabel alloc] init];
	logTitleLabel.translatesAutoresizingMaskIntoConstraints = NO;
	logTitleLabel.font = [UIFont systemFontOfSize:14.0 weight:UIFontWeightSemibold];
	logTitleLabel.text = @"内核日志";
	[logHeader addSubview:logTitleLabel];

	self.autoScrollButton = [self makeToolbarButtonWithTitle:@"自动滚屏:开" action:@selector(toggleAutoScrollTapped)];
	UIButton *copyButton = [self makeToolbarButtonWithTitle:@"复制" action:@selector(copyLogsTapped)];
	UIButton *clearButton = [self makeToolbarButtonWithTitle:@"清空" action:@selector(clearLogsTapped)];
	[logHeader addSubview:self.autoScrollButton];
	[logHeader addSubview:copyButton];
	[logHeader addSubview:clearButton];

	// 3. 日志控制台视图
	self.logTextView = [[UITextView alloc] init];
	self.logTextView.translatesAutoresizingMaskIntoConstraints = NO;
	self.logTextView.editable = NO;
	self.logTextView.selectable = YES;
	self.logTextView.alwaysBounceVertical = YES;
	self.logTextView.backgroundColor = [UIColor colorWithRed:0.07 green:0.08 blue:0.10 alpha:1.0];
	self.logTextView.layer.cornerRadius = 12.0;
	self.logTextView.textContainerInset = UIEdgeInsetsMake(10.0, 10.0, 10.0, 10.0);
	[self.view addSubview:self.logTextView];

	[NSLayoutConstraint activateConstraints:@[
		[self.statusCard.topAnchor constraintEqualToAnchor:safe.topAnchor constant:12.0],
		[self.statusCard.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[self.statusCard.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],

		[self.statusDot.leadingAnchor constraintEqualToAnchor:self.statusCard.leadingAnchor constant:16.0],
		[self.statusDot.centerYAnchor constraintEqualToAnchor:self.statusTitleLabel.centerYAnchor],
		[self.statusDot.widthAnchor constraintEqualToConstant:12.0],
		[self.statusDot.heightAnchor constraintEqualToConstant:12.0],

		[self.statusTitleLabel.topAnchor constraintEqualToAnchor:self.statusCard.topAnchor constant:16.0],
		[self.statusTitleLabel.leadingAnchor constraintEqualToAnchor:self.statusDot.trailingAnchor constant:10.0],
		[self.statusTitleLabel.trailingAnchor constraintEqualToAnchor:self.statusCard.trailingAnchor constant:-16.0],

		[self.statusDetailLabel.topAnchor constraintEqualToAnchor:self.statusTitleLabel.bottomAnchor constant:6.0],
		[self.statusDetailLabel.leadingAnchor constraintEqualToAnchor:self.statusCard.leadingAnchor constant:16.0],
		[self.statusDetailLabel.trailingAnchor constraintEqualToAnchor:self.statusCard.trailingAnchor constant:-16.0],

		[self.toggleButton.topAnchor constraintEqualToAnchor:self.statusDetailLabel.bottomAnchor constant:14.0],
		[self.toggleButton.leadingAnchor constraintEqualToAnchor:self.statusCard.leadingAnchor constant:16.0],
		[self.toggleButton.trailingAnchor constraintEqualToAnchor:self.statusCard.trailingAnchor constant:-16.0],
		[self.toggleButton.heightAnchor constraintEqualToConstant:44.0],
		[self.toggleButton.bottomAnchor constraintEqualToAnchor:self.statusCard.bottomAnchor constant:-16.0],

		[self.actionSpinner.trailingAnchor constraintEqualToAnchor:self.toggleButton.trailingAnchor constant:-16.0],
		[self.actionSpinner.centerYAnchor constraintEqualToAnchor:self.toggleButton.centerYAnchor],

		[logHeader.topAnchor constraintEqualToAnchor:self.statusCard.bottomAnchor constant:14.0],
		[logHeader.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[logHeader.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],
		[logHeader.heightAnchor constraintEqualToConstant:30.0],

		[logTitleLabel.leadingAnchor constraintEqualToAnchor:logHeader.leadingAnchor constant:2.0],
		[logTitleLabel.centerYAnchor constraintEqualToAnchor:logHeader.centerYAnchor],

		[clearButton.trailingAnchor constraintEqualToAnchor:logHeader.trailingAnchor],
		[clearButton.centerYAnchor constraintEqualToAnchor:logHeader.centerYAnchor],

		[copyButton.trailingAnchor constraintEqualToAnchor:clearButton.leadingAnchor constant:-10.0],
		[copyButton.centerYAnchor constraintEqualToAnchor:logHeader.centerYAnchor],

		[self.autoScrollButton.trailingAnchor constraintEqualToAnchor:copyButton.leadingAnchor constant:-10.0],
		[self.autoScrollButton.centerYAnchor constraintEqualToAnchor:logHeader.centerYAnchor],

		[self.logTextView.topAnchor constraintEqualToAnchor:logHeader.bottomAnchor constant:8.0],
		[self.logTextView.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[self.logTextView.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],
		[self.logTextView.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor constant:-12.0],
	]];
}

- (UIButton *)makeToolbarButtonWithTitle:(NSString *)title action:(SEL)action {
	UIButtonConfiguration *cfg = [UIButtonConfiguration plainButtonConfiguration];
	cfg.title = title;
	cfg.contentInsets = NSDirectionalEdgeInsetsMake(4.0, 8.0, 4.0, 8.0);
	cfg.background.backgroundColor = [UIColor secondarySystemBackgroundColor];
	cfg.background.cornerRadius = 6.0;
	cfg.titleTextAttributesTransformer = ^NSDictionary<NSAttributedStringKey, id> *(NSDictionary<NSAttributedStringKey, id> *incoming) {
		NSMutableDictionary *attrs = [incoming mutableCopy];
		attrs[NSFontAttributeName] = [UIFont systemFontOfSize:12.5 weight:UIFontWeightMedium];
		return attrs;
	};
	UIButton *btn = [UIButton buttonWithConfiguration:cfg primaryAction:nil];
	btn.translatesAutoresizingMaskIntoConstraints = NO;
	[btn addTarget:self action:action forControlEvents:UIControlEventTouchUpInside];
	return btn;
}

- (void)startPolling {
	[self stopPolling];
	self.pollTimer = [NSTimer scheduledTimerWithTimeInterval:0.8
	                                                  target:self
	                                                selector:@selector(pollTick)
	                                                userInfo:nil
	                                                 repeats:YES];
}

- (void)stopPolling {
	[self.pollTimer invalidate];
	self.pollTimer = nil;
}

- (void)appDidBecomeActive {
	[self refreshAll];
	[self startPolling];
}

- (void)appDidEnterBackground {
	[self stopPolling];
}

- (void)pollTick {
	[self fetchStatusOnly];
	[self fetchIncrementalLogs];
}

- (void)refreshAll {
	[self fetchStatusOnly];
	[self fetchIncrementalLogs];
}

- (void)fetchStatusOnly {
	if (self.isPollingStatus) {
		return;
	}
	self.isPollingStatus = YES;
	[[SBDaemonClient sharedClient] fetchStatus:^(SBStatusModel * _Nullable status, NSError * _Nullable error) {
		self.isPollingStatus = NO;
		[self applyStatus:status error:error];
	}];
}

- (void)fetchIncrementalLogs {
	if (self.isPollingLogs) {
		return;
	}
	self.isPollingLogs = YES;
	[[SBDaemonClient sharedClient] fetchLogsSince:self.nextLogSeq
	                                   completion:^(NSArray<SBLogEntryModel *> * _Nullable entries, uint64_t nextSeq, BOOL truncated, NSError * _Nullable error) {
		self.isPollingLogs = NO;
		if (error) {
			return;
		}
		if (truncated) {
			[self.logEntries removeAllObjects];
		}
		if (entries.count > 0) {
			[self.logEntries addObjectsFromArray:entries];
			if (self.logEntries.count > kMaxDisplayedLogEntries) {
				NSRange trimRange = NSMakeRange(0, self.logEntries.count - kMaxDisplayedLogEntries);
				[self.logEntries removeObjectsInRange:trimRange];
			}
			self.nextLogSeq = nextSeq;
			[self renderLogs];
		} else if (nextSeq > self.nextLogSeq) {
			self.nextLogSeq = nextSeq;
		}
	}];
}

- (NSArray<NSString *> *)mergedExternalVPNInterfacesForStatus:(SBStatusModel * _Nullable)status {
	NSString *ownTun = status.running ? status.activeTunName : nil;
	NSMutableOrderedSet<NSString *> *set = [NSMutableOrderedSet orderedSetWithArray:[SBVPNDetector activeSystemVPNInterfacesExcluding:ownTun]];
	if (status.externalVPNInterfaces.count > 0) {
		for (NSString *iface in status.externalVPNInterfaces) {
			if (ownTun.length > 0 && [iface isEqualToString:ownTun]) {
				continue;
			}
			[set addObject:iface];
		}
	}
	return set.array;
}

- (void)applyStatus:(SBStatusModel * _Nullable)status error:(NSError * _Nullable)error {
	self.latestStatus = status;

	if (error || !status || !status.daemonOK) {
		self.statusDot.backgroundColor = [UIColor systemRedColor];
		self.statusTitleLabel.text = @"守护进程未连接";
		self.statusDetailLabel.textColor = [UIColor systemRedColor];
		self.statusDetailLabel.text = error.localizedDescription ?: @"无法访问 127.0.0.1:19099，请确认 singboxd 已启动";
		[self updateActionButtonForRunning:NO enabled:NO];
		return;
	}

	NSArray<NSString *> *extVPN = [self mergedExternalVPNInterfacesForStatus:status];

	if (status.running) {
		self.statusDot.backgroundColor = extVPN.count > 0 ? [UIColor systemOrangeColor] : [UIColor systemGreenColor];
		NSString *tunLabel = status.activeTunName.length > 0 ? status.activeTunName : @"utun";
		self.statusTitleLabel.text = [NSString stringWithFormat:@"内核运行中 (%@)", tunLabel];
		if (extVPN.count > 0) {
			self.statusDetailLabel.textColor = [UIColor systemOrangeColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"PID: %ld · 时长: %@ · 警告: 存在外部 VPN (%@)",
				(long)status.pid, [self formatDuration:status.uptimeSec], [extVPN componentsJoinedByString:@", "]];
		} else {
			self.statusDetailLabel.textColor = [UIColor secondaryLabelColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"PID: %ld · 运行时长: %@ · %@",
				(long)status.pid, [self formatDuration:status.uptimeSec], [status mixedAddressText]];
		}
		[self updateActionButtonForRunning:YES enabled:YES];
	} else {
		self.statusDot.backgroundColor = extVPN.count > 0 ? [UIColor systemOrangeColor] : [UIColor systemGrayColor];
		self.statusTitleLabel.text = @"内核已停止";
		if (extVPN.count > 0) {
			self.statusDetailLabel.textColor = [UIColor systemOrangeColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"检测到系统 VPN (%@) 已开启，启动前建议先断开",
				[extVPN componentsJoinedByString:@", "]];
		} else if (status.lastError.length > 0) {
			self.statusDetailLabel.textColor = [UIColor systemOrangeColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"上次错误: %@", status.lastError];
		} else {
			self.statusDetailLabel.textColor = [UIColor secondaryLabelColor];
			self.statusDetailLabel.text = [NSString stringWithFormat:@"守护进程 PID: %ld · 待命中", (long)status.pid];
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
			[self fetchIncrementalLogs];
			if (error) {
				[self showErrorAlert:error.localizedDescription];
			}
		}];
		return;
	}

	// 启动前先检测系统 VPN，并尝试断开可控的 VPN 会话；若存在无法自动断开的第三方 VPN 则弹窗提示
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
		[self fetchIncrementalLogs];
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
	NSString *msg = [NSString stringWithFormat:@"检测到系统 VPN 接口 (%@) 处于开启状态（例如 Karing 等第三方代理）。\n\n受 iOS 系统隔离限制，当前无法自动断开第三方系统 VPN；同时运行会导致路由与 DNS 冲突，请先关闭后再启动。", ifacesStr];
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

- (void)openConfigTapped {
	SBConfigViewController *cfgVC = [[SBConfigViewController alloc] init];
	__weak typeof(self) weakSelf = self;
	cfgVC.onConfigSaved = ^{
		[weakSelf fetchIncrementalLogs];
	};
	UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:cfgVC];
	[self presentViewController:nav animated:YES completion:nil];
}

- (void)toggleAutoScrollTapped {
	self.autoScrollEnabled = !self.autoScrollEnabled;
	UIButtonConfiguration *cfg = [self.autoScrollButton.configuration copy];
	cfg.title = self.autoScrollEnabled ? @"自动滚屏:开" : @"自动滚屏:关";
	self.autoScrollButton.configuration = cfg;
	if (self.autoScrollEnabled) {
		[self scrollLogsToBottom];
	}
}

- (void)copyLogsTapped {
	[UIPasteboard generalPasteboard].string = self.logTextView.text ?: @"";
	UIAlertController *toast = [UIAlertController alertControllerWithTitle:nil
	                                                               message:@"已复制当前日志到剪贴板"
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[self presentViewController:toast animated:YES completion:^{
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.9 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
			[toast dismissViewControllerAnimated:YES completion:nil];
		});
	}];
}

- (void)clearLogsTapped {
	[[SBDaemonClient sharedClient] clearLogsWithCompletion:^(NSError * _Nullable error) {
		if (error) {
			[self showErrorAlert:error.localizedDescription];
			return;
		}
		[self.logEntries removeAllObjects];
		self.nextLogSeq = 0;
		self.logTextView.attributedText = [[NSAttributedString alloc] initWithString:@""];
		[self fetchIncrementalLogs];
	}];
}

- (void)renderLogs {
	NSMutableAttributedString *output = [[NSMutableAttributedString alloc] init];
	UIFont *monoFont = [UIFont monospacedSystemFontOfSize:11.0 weight:UIFontWeightRegular];
	UIColor *timeColor = [UIColor colorWithRed:0.55 green:0.60 blue:0.68 alpha:1.0];
	UIColor *msgColor = [UIColor colorWithRed:0.90 green:0.93 blue:0.96 alpha:1.0];

	for (SBLogEntryModel *entry in self.logEntries) {
		UIColor *levelColor = [self colorForLevel:entry.level];
		NSString *levelTag = [NSString stringWithFormat:@"[%@] ", entry.level.uppercaseString];

		if (entry.timestamp.length > 0) {
			[output appendAttributedString:[[NSAttributedString alloc] initWithString:[entry.timestamp stringByAppendingString:@" "]
			                                                               attributes:@{
				NSFontAttributeName: monoFont,
				NSForegroundColorAttributeName: timeColor
			}]];
		}
		[output appendAttributedString:[[NSAttributedString alloc] initWithString:levelTag
		                                                               attributes:@{
			NSFontAttributeName: monoFont,
			NSForegroundColorAttributeName: levelColor
		}]];
		[output appendAttributedString:[[NSAttributedString alloc] initWithString:[entry.message stringByAppendingString:@"\n"]
		                                                               attributes:@{
			NSFontAttributeName: monoFont,
			NSForegroundColorAttributeName: msgColor
		}]];
	}

	self.logTextView.attributedText = output;
	if (self.autoScrollEnabled) {
		[self scrollLogsToBottom];
	}
}

- (void)scrollLogsToBottom {
	NSUInteger len = self.logTextView.text.length;
	if (len > 0) {
		[self.logTextView scrollRangeToVisible:NSMakeRange(len - 1, 1)];
	}
}

- (UIColor *)colorForLevel:(NSString *)level {
	NSString *lower = level.lowercaseString;
	if ([lower isEqualToString:@"error"] || [lower isEqualToString:@"fatal"] || [lower isEqualToString:@"panic"]) {
		return [UIColor colorWithRed:1.0 green:0.42 blue:0.42 alpha:1.0];
	}
	if ([lower isEqualToString:@"warn"] || [lower isEqualToString:@"warning"]) {
		return [UIColor colorWithRed:0.98 green:0.78 blue:0.28 alpha:1.0];
	}
	if ([lower isEqualToString:@"debug"] || [lower isEqualToString:@"trace"]) {
		return [UIColor colorWithRed:0.62 green:0.68 blue:0.76 alpha:1.0];
	}
	return [UIColor colorWithRed:0.34 green:0.82 blue:0.62 alpha:1.0];
}

- (NSString *)formatDuration:(int64_t)seconds {
	int64_t h = seconds / 3600;
	int64_t m = (seconds % 3600) / 60;
	int64_t s = seconds % 60;
	return [NSString stringWithFormat:@"%02lld:%02lld:%02lld", h, m, s];
}

- (void)showErrorAlert:(NSString *)message {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"操作失败"
	                                                               message:message
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
	[self presentViewController:alert animated:YES completion:nil];
}

@end
