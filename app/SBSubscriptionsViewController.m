#import "SBSubscriptionsViewController.h"
#import "SBDaemonClient.h"
#import "SBModels.h"
#import "SBQRScannerViewController.h"

static NSString *const kSBSubscriptionAutoRefreshLegacyEnabledKey = @"SBSubscriptionAutoRefreshEnabled";
static NSString *const kSBSubscriptionAutoRefreshMigratedKey = @"SBSubscriptionAutoRefreshMigratedV039";
static NSString *const kSBSubscriptionAutoRefreshLastAttemptKey = @"SBSubscriptionAutoRefreshLastAttemptAt";
static BOOL sSBSubscriptionAutoRefreshInFlight = NO;
static BOOL sSBSubscriptionAutoRefreshEnabled = YES;
static NSInteger sSBSubscriptionRefreshIntervalHours = 6;
static NSString *const kSBSubscriptionsAutoRefreshFinishedNotification = @"SBSubscriptionsAutoRefreshFinishedNotification";

static NSString *SBSubFormatBytes(int64_t bytes) {
	if (bytes <= 0) {
		return @"0 B";
	}
	NSArray<NSString *> *units = @[@"B", @"KB", @"MB", @"GB", @"TB", @"PB"];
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

static NSString *SBSubFormatExpireDate(int64_t expire) {
	static NSDateFormatter *formatter = nil;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		formatter = [[NSDateFormatter alloc] init];
		formatter.locale = [NSLocale localeWithLocaleIdentifier:@"en_US_POSIX"];
		formatter.dateFormat = @"yyyy-MM-dd";
	});
	NSDate *date = [NSDate dateWithTimeIntervalSince1970:(NSTimeInterval)expire];
	return [formatter stringFromDate:date];
}

static NSString *SBSubUsageText(SBSubscriptionUserInfoModel * _Nullable info) {
	if (info == nil) {
		return @"";
	}
	NSMutableArray<NSString *> *parts = [NSMutableArray array];
	int64_t used = info.usedBytes;
	if (info.total > 0) {
		double percent = (double)used * 100.0 / (double)info.total;
		if (percent < 0.0) {
			percent = 0.0;
		}
		if (percent > 100.0) {
			percent = 100.0;
		}
		[parts addObject:[NSString stringWithFormat:@"已用 %@ / %@ (%.0f%%)", SBSubFormatBytes(used), SBSubFormatBytes(info.total), percent]];
	} else if (used > 0) {
		[parts addObject:[NSString stringWithFormat:@"已用 %@", SBSubFormatBytes(used)]];
	}
	if (info.expire > 0) {
		NSDate *expiry = [NSDate dateWithTimeIntervalSince1970:(NSTimeInterval)info.expire];
		NSString *dateText = SBSubFormatExpireDate(info.expire);
		if ([expiry timeIntervalSinceNow] < 0) {
			[parts addObject:[NSString stringWithFormat:@"已到期 %@", dateText]];
		} else {
			[parts addObject:[NSString stringWithFormat:@"到期 %@", dateText]];
		}
	}
	return [parts componentsJoinedByString:@" · "];
}

@interface SBSubTableCell : UITableViewCell
@property (nonatomic, strong) UILabel *titleLabel;
@property (nonatomic, strong) UILabel *urlLabel;
@property (nonatomic, strong) UILabel *metaLabel;
@property (nonatomic, strong) UILabel *infoLabel;
@end

@implementation SBSubTableCell

- (instancetype)initWithStyle:(UITableViewCellStyle)style reuseIdentifier:(NSString *)reuseIdentifier {
	self = [super initWithStyle:style reuseIdentifier:reuseIdentifier];
	if (self) {
		_titleLabel = [[UILabel alloc] init];
		_titleLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_titleLabel.font = [UIFont systemFontOfSize:16.0 weight:UIFontWeightSemibold];
		[self.contentView addSubview:_titleLabel];

		_urlLabel = [[UILabel alloc] init];
		_urlLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_urlLabel.font = [UIFont systemFontOfSize:12.0];
		_urlLabel.textColor = [UIColor secondaryLabelColor];
		_urlLabel.lineBreakMode = NSLineBreakByTruncatingMiddle;
		[self.contentView addSubview:_urlLabel];

		_metaLabel = [[UILabel alloc] init];
		_metaLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_metaLabel.font = [UIFont systemFontOfSize:12.0];
		_metaLabel.numberOfLines = 2;
		[self.contentView addSubview:_metaLabel];

		_infoLabel = [[UILabel alloc] init];
		_infoLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_infoLabel.font = [UIFont systemFontOfSize:11.5];
		_infoLabel.textColor = [UIColor secondaryLabelColor];
		_infoLabel.numberOfLines = 2;
		[self.contentView addSubview:_infoLabel];

		[NSLayoutConstraint activateConstraints:@[
			[_titleLabel.topAnchor constraintEqualToAnchor:self.contentView.topAnchor constant:10.0],
			[_titleLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:16.0],
			[_titleLabel.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-16.0],

			[_urlLabel.topAnchor constraintEqualToAnchor:_titleLabel.bottomAnchor constant:3.0],
			[_urlLabel.leadingAnchor constraintEqualToAnchor:_titleLabel.leadingAnchor],
			[_urlLabel.trailingAnchor constraintEqualToAnchor:_titleLabel.trailingAnchor],

			[_metaLabel.topAnchor constraintEqualToAnchor:_urlLabel.bottomAnchor constant:4.0],
			[_metaLabel.leadingAnchor constraintEqualToAnchor:_titleLabel.leadingAnchor],
			[_metaLabel.trailingAnchor constraintEqualToAnchor:_titleLabel.trailingAnchor],

			[_infoLabel.topAnchor constraintEqualToAnchor:_metaLabel.bottomAnchor constant:2.0],
			[_infoLabel.leadingAnchor constraintEqualToAnchor:_titleLabel.leadingAnchor],
			[_infoLabel.trailingAnchor constraintEqualToAnchor:_titleLabel.trailingAnchor],
			[_infoLabel.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-10.0],
		]];
	}
	return self;
}

@end

@interface SBSubscriptionsViewController () <UITableViewDataSource, UITableViewDelegate>
@property (nonatomic, strong) UITableView *tableView;
@property (nonatomic, strong) UIRefreshControl *refreshControl;
@property (nonatomic, strong) UILabel *emptyLabel;
@property (nonatomic, strong) NSArray<SBSubscriptionModel *> *subscriptions;
@property (nonatomic, strong) UISwitch *autoRefreshSwitch;
@property (nonatomic, strong) UILabel *autoRefreshLabel;
@end

@implementation SBSubscriptionsViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"订阅";
	self.view.backgroundColor = [UIColor systemGroupedBackgroundColor];
	_subscriptions = @[];

	UIBarButtonItem *addItem = [[UIBarButtonItem alloc] initWithBarButtonSystemItem:UIBarButtonSystemItemAdd
	                                                                         target:self
	                                                                         action:@selector(addTapped)];
	UIBarButtonItem *updateAllItem = [[UIBarButtonItem alloc] initWithTitle:@"全部更新"
	                                                                  style:UIBarButtonItemStylePlain
	                                                                 target:self
	                                                                 action:@selector(updateAllTapped)];
	self.navigationItem.rightBarButtonItems = @[addItem, updateAllItem];

	self.tableView = [[UITableView alloc] initWithFrame:CGRectZero style:UITableViewStyleInsetGrouped];
	self.tableView.translatesAutoresizingMaskIntoConstraints = NO;
	self.tableView.dataSource = self;
	self.tableView.delegate = self;
	self.tableView.rowHeight = UITableViewAutomaticDimension;
	self.tableView.estimatedRowHeight = 96.0;
	[self.tableView registerClass:[SBSubTableCell class] forCellReuseIdentifier:@"SubCell"];
	[self.view addSubview:self.tableView];

	self.refreshControl = [[UIRefreshControl alloc] init];
	[self.refreshControl addTarget:self action:@selector(updateAllTapped) forControlEvents:UIControlEventValueChanged];
	self.tableView.refreshControl = self.refreshControl;

	[self setupAutoRefreshHeader];
	[[NSNotificationCenter defaultCenter] addObserver:self
	                                         selector:@selector(autoRefreshDidFinish:)
	                                             name:kSBSubscriptionsAutoRefreshFinishedNotification
	                                           object:nil];

	self.emptyLabel = [[UILabel alloc] init];
	self.emptyLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.emptyLabel.textAlignment = NSTextAlignmentCenter;
	self.emptyLabel.numberOfLines = 0;
	self.emptyLabel.font = [UIFont systemFontOfSize:14.0];
	self.emptyLabel.textColor = [UIColor secondaryLabelColor];
	self.emptyLabel.text = @"暂无订阅\n点击右上角 + 添加机场或自建订阅链接";
	self.emptyLabel.hidden = YES;
	[self.view addSubview:self.emptyLabel];

	UILayoutGuide *safe = self.view.safeAreaLayoutGuide;
	[NSLayoutConstraint activateConstraints:@[
		[self.tableView.topAnchor constraintEqualToAnchor:safe.topAnchor],
		[self.tableView.leadingAnchor constraintEqualToAnchor:self.view.leadingAnchor],
		[self.tableView.trailingAnchor constraintEqualToAnchor:self.view.trailingAnchor],
		[self.tableView.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor],

		[self.emptyLabel.centerXAnchor constraintEqualToAnchor:self.view.centerXAnchor],
		[self.emptyLabel.centerYAnchor constraintEqualToAnchor:self.view.centerYAnchor],
		[self.emptyLabel.leadingAnchor constraintGreaterThanOrEqualToAnchor:safe.leadingAnchor constant:32.0],
		[self.emptyLabel.trailingAnchor constraintLessThanOrEqualToAnchor:safe.trailingAnchor constant:-32.0],
	]];
}

- (void)dealloc {
	[[NSNotificationCenter defaultCenter] removeObserver:self];
}

- (void)setupAutoRefreshHeader {
	UIView *header = [[UIView alloc] initWithFrame:CGRectMake(0.0, 0.0, self.view.bounds.size.width, 44.0)];
	header.autoresizingMask = UIViewAutoresizingFlexibleWidth;

	UILabel *label = [[UILabel alloc] init];
	label.translatesAutoresizingMaskIntoConstraints = NO;
	label.font = [UIFont systemFontOfSize:13.0 weight:UIFontWeightRegular];
	label.textColor = [UIColor secondaryLabelColor];
	label.text = [NSString stringWithFormat:@"自动刷新（每 %ld 小时）", (long)[SBSubscriptionsViewController subscriptionRefreshIntervalHours]];
	[header addSubview:label];
	self.autoRefreshLabel = label;

	self.autoRefreshSwitch = [[UISwitch alloc] init];
	self.autoRefreshSwitch.translatesAutoresizingMaskIntoConstraints = NO;
	self.autoRefreshSwitch.on = [SBSubscriptionsViewController subscriptionAutoRefreshEnabled];
	[self.autoRefreshSwitch addTarget:self action:@selector(autoRefreshSwitchChanged:) forControlEvents:UIControlEventValueChanged];
	[header addSubview:self.autoRefreshSwitch];

	[NSLayoutConstraint activateConstraints:@[
		[label.leadingAnchor constraintEqualToAnchor:header.leadingAnchor constant:20.0],
		[label.centerYAnchor constraintEqualToAnchor:header.centerYAnchor],
		[self.autoRefreshSwitch.trailingAnchor constraintEqualToAnchor:header.trailingAnchor constant:-20.0],
		[self.autoRefreshSwitch.centerYAnchor constraintEqualToAnchor:header.centerYAnchor],
	]];
	self.tableView.tableHeaderView = header;
}

- (void)viewWillAppear:(BOOL)animated {
	[super viewWillAppear:animated];
	[self loadSubscriptions];
	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] fetchSettingsWithCompletion:^(SBSettingsModel * _Nullable settings, BOOL restartRequired, NSError * _Nullable error) {
		if (error || !settings) {
			return;
		}
		[SBSubscriptionsViewController applySettingsToCache:settings];
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		strongSelf.autoRefreshSwitch.on = settings.subscriptionAutoRefresh;
		strongSelf.autoRefreshLabel.text = [NSString stringWithFormat:@"自动刷新（每 %ld 小时）", (long)[SBSubscriptionsViewController subscriptionRefreshIntervalHours]];
	}];
}

- (void)loadSubscriptions {
	[[SBDaemonClient sharedClient] fetchProfilesWithCompletion:^(SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error) {
		if (state) {
			self.subscriptions = state.subscriptions ?: @[];
			self.emptyLabel.hidden = self.subscriptions.count > 0;
			[self.tableView reloadData];
		}
	}];
}

- (void)addTapped {
	UIAlertController *sheet = [UIAlertController alertControllerWithTitle:@"添加订阅 / 扫码识别"
	                                                               message:@"可扫描机场订阅或单节点二维码，自动识别类型"
	                                                        preferredStyle:UIAlertControllerStyleActionSheet];
	[sheet addAction:[UIAlertAction actionWithTitle:@"扫码识别链接" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		__weak typeof(self) weakSelf = self;
		[SBQRScannerViewController presentFromViewController:self onNodeImported:^{
			[weakSelf loadSubscriptions];
		} onSubscriptionSaved:^{
			[weakSelf loadSubscriptions];
		}];
	}]];
	[sheet addAction:[UIAlertAction actionWithTitle:@"手动输入订阅链接" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		[self presentEditorForSubscription:nil];
	}]];
	[sheet addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	if (sheet.popoverPresentationController) {
		sheet.popoverPresentationController.barButtonItem = self.navigationItem.rightBarButtonItems.firstObject;
	}
	[self presentViewController:sheet animated:YES completion:nil];
}

- (void)presentEditorForSubscription:(SBSubscriptionModel * _Nullable)existing {
	NSString *title = existing ? @"编辑订阅" : @"添加订阅";
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:title
	                                                               message:@"支持 Base64 / 分享链接列表 / Clash YAML / sing-box JSON"
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addTextFieldWithConfigurationHandler:^(UITextField * _Nonnull tf) {
		tf.placeholder = @"订阅名称（例如 机场A）";
		tf.text = existing ? existing.name : @"";
	}];
	[alert addTextFieldWithConfigurationHandler:^(UITextField * _Nonnull tf) {
		tf.placeholder = @"订阅 URL (https://...)";
		tf.keyboardType = UIKeyboardTypeURL;
		tf.autocapitalizationType = UITextAutocapitalizationTypeNone;
		tf.autocorrectionType = UITextAutocorrectionTypeNo;
		tf.text = existing ? existing.url : @"";
	}];

	[alert addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	[alert addAction:[UIAlertAction actionWithTitle:@"保存并更新" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		NSString *name = alert.textFields[0].text ?: @"";
		NSString *url = alert.textFields[1].text ?: @"";
		[[SBDaemonClient sharedClient] saveSubscriptionID:existing.subID name:name url:url fetchNow:YES completion:^(SBSubscriptionModel * _Nullable sub, SBProfileStateModel * _Nullable state, NSString * _Nullable warning, NSError * _Nullable error) {
			if (error) {
				[self showAlertTitle:@"保存失败" message:error.localizedDescription];
				return;
			}
			if (state) {
				self.subscriptions = state.subscriptions ?: @[];
				self.emptyLabel.hidden = self.subscriptions.count > 0;
				[self.tableView reloadData];
			}
			if (warning.length > 0) {
				[self showAlertTitle:@"订阅已保存" message:warning];
			}
		}];
	}]];
	[self presentViewController:alert animated:YES completion:nil];
}

- (void)updateAllTapped {
	if (self.subscriptions.count == 0) {
		[self.refreshControl endRefreshing];
		return;
	}
	[[SBDaemonClient sharedClient] updateAllSubscriptionsWithCompletion:^(NSArray<SBSubscriptionUpdateResultModel *> * _Nullable results, SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error) {
		[self.refreshControl endRefreshing];
		if (state) {
			self.subscriptions = state.subscriptions ?: @[];
			self.emptyLabel.hidden = self.subscriptions.count > 0;
			[self.tableView reloadData];
		}
		if (error) {
			[self showAlertTitle:@"更新失败" message:error.localizedDescription];
			return;
		}
		if (results.count == 0) {
			return;
		}
		NSInteger successCount = 0;
		NSInteger failedCount = 0;
		NSMutableArray<NSString *> *lines = [NSMutableArray array];
		for (SBSubscriptionUpdateResultModel *result in results) {
			NSString *displayName = result.name.length > 0 ? result.name : result.subID;
			if (result.ok) {
				successCount += 1;
				NSMutableString *line = [NSMutableString stringWithFormat:@"成功：%@（%ld 个节点）", displayName, (long)result.nodeCount];
				if (result.warning.length > 0) {
					[line appendFormat:@"\n提示：%@", result.warning];
				}
				[lines addObject:line];
			} else {
				failedCount += 1;
				NSString *reason = result.errorMessage.length > 0 ? result.errorMessage : @"更新失败";
				[lines addObject:[NSString stringWithFormat:@"失败：%@（%@）", displayName, reason]];
			}
		}
		NSString *summary = [NSString stringWithFormat:@"成功 %ld 个，失败 %ld 个", (long)successCount, (long)failedCount];
		NSString *message = [NSString stringWithFormat:@"%@\n%@", summary, [lines componentsJoinedByString:@"\n"]];
		[self showAlertTitle:(failedCount > 0 ? @"部分订阅更新失败" : @"订阅更新完成") message:message];
	}];
}

#pragma mark - TableView

- (NSInteger)tableView:(UITableView *)tableView numberOfRowsInSection:(NSInteger)section {
	return self.subscriptions.count;
}

- (UITableViewCell *)tableView:(UITableView *)tableView cellForRowAtIndexPath:(NSIndexPath *)indexPath {
	SBSubTableCell *cell = [tableView dequeueReusableCellWithIdentifier:@"SubCell" forIndexPath:indexPath];
	SBSubscriptionModel *sub = self.subscriptions[indexPath.row];
	cell.titleLabel.text = sub.name;
	cell.urlLabel.text = sub.url;
	if (sub.lastError.length > 0) {
		cell.metaLabel.textColor = [UIColor systemRedColor];
		cell.metaLabel.text = [NSString stringWithFormat:@"%ld 个节点 · 错误: %@", (long)sub.nodeCount, sub.lastError];
	} else {
		cell.metaLabel.textColor = [UIColor secondaryLabelColor];
		NSString *timeStr = sub.updatedAt.length > 0 ? sub.updatedAt : @"尚未更新";
		cell.metaLabel.text = [NSString stringWithFormat:@"%ld 个节点 · 更新时间: %@", (long)sub.nodeCount, timeStr];
	}
	NSString *usageText = SBSubUsageText(sub.userInfo);
	cell.infoLabel.text = usageText;
	cell.infoLabel.hidden = usageText.length == 0;
	return cell;
}

- (void)tableView:(UITableView *)tableView didSelectRowAtIndexPath:(NSIndexPath *)indexPath {
	[tableView deselectRowAtIndexPath:indexPath animated:YES];
	SBSubscriptionModel *sub = self.subscriptions[indexPath.row];

	UIAlertController *sheet = [UIAlertController alertControllerWithTitle:sub.name message:sub.url preferredStyle:UIAlertControllerStyleActionSheet];
	[sheet addAction:[UIAlertAction actionWithTitle:@"立即更新" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		[[SBDaemonClient sharedClient] updateSubscriptionID:sub.subID completion:^(SBProfileStateModel * _Nullable state, NSString * _Nullable warning, NSError * _Nullable error) {
			if (state) {
				self.subscriptions = state.subscriptions ?: @[];
				[self.tableView reloadData];
			}
			if (error) {
				[self showAlertTitle:@"更新失败" message:error.localizedDescription];
			} else if (warning.length > 0) {
				[self showAlertTitle:@"订阅已更新" message:warning];
			}
		}];
	}]];
	[sheet addAction:[UIAlertAction actionWithTitle:@"编辑" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		[self presentEditorForSubscription:sub];
	}]];
	[sheet addAction:[UIAlertAction actionWithTitle:@"删除订阅及节点" style:UIAlertActionStyleDestructive handler:^(UIAlertAction * _Nonnull action) {
		[[SBDaemonClient sharedClient] deleteSubscriptionID:sub.subID completion:^(SBProfileStateModel * _Nullable state, NSError * _Nullable error) {
			if (error) {
				[self showAlertTitle:@"删除失败" message:error.localizedDescription];
				return;
			}
			if (state) {
				self.subscriptions = state.subscriptions ?: @[];
				self.emptyLabel.hidden = self.subscriptions.count > 0;
				[self.tableView reloadData];
			}
		}];
	}]];
	[sheet addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];

	if (sheet.popoverPresentationController) {
		UITableViewCell *cell = [tableView cellForRowAtIndexPath:indexPath];
		sheet.popoverPresentationController.sourceView = cell;
		sheet.popoverPresentationController.sourceRect = cell.bounds;
	}
	[self presentViewController:sheet animated:YES completion:nil];
}

- (void)showAlertTitle:(NSString *)title message:(NSString *)message {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:title message:message preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
	[self presentViewController:alert animated:YES completion:nil];
}

#pragma mark - 自动刷新

- (void)autoRefreshSwitchChanged:(UISwitch *)sender {
	BOOL desired = sender.on;
	sender.enabled = NO;
	[SBSubscriptionsViewController setSubscriptionAutoRefreshEnabled:desired completion:^(BOOL success, NSError * _Nullable error) {
		sender.enabled = YES;
		if (!success) {
			[sender setOn:!desired animated:YES];
			[self showAlertTitle:@"保存失败" message:error.localizedDescription ?: @"无法更新自动刷新设置"];
			return;
		}
		self.autoRefreshLabel.text = [NSString stringWithFormat:@"自动刷新（每 %ld 小时）", (long)[SBSubscriptionsViewController subscriptionRefreshIntervalHours]];
	}];
}

- (void)autoRefreshDidFinish:(NSNotification *)notification {
	SBProfileStateModel *state = [notification.object isKindOfClass:[SBProfileStateModel class]] ? notification.object : nil;
	if (!state) {
		return;
	}
	self.subscriptions = state.subscriptions ?: @[];
	self.emptyLabel.hidden = self.subscriptions.count > 0;
	[self.tableView reloadData];
}

+ (BOOL)subscriptionAutoRefreshEnabled {
	return sSBSubscriptionAutoRefreshEnabled;
}

+ (NSInteger)subscriptionRefreshIntervalHours {
	return sSBSubscriptionRefreshIntervalHours;
}

+ (void)applySettingsToCache:(SBSettingsModel *)settings {
	if (!settings) {
		return;
	}
	sSBSubscriptionAutoRefreshEnabled = settings.subscriptionAutoRefresh;
	NSInteger hours = settings.subscriptionRefreshIntervalHours;
	if (hours != 6 && hours != 12 && hours != 24) {
		hours = 6;
	}
	sSBSubscriptionRefreshIntervalHours = hours;
}

+ (void)setSubscriptionAutoRefreshEnabled:(BOOL)enabled
                              completion:(void (^ _Nullable)(BOOL, NSError * _Nullable))completion {
	[[SBDaemonClient sharedClient] fetchSettingsWithCompletion:^(SBSettingsModel * _Nullable settings, BOOL restartRequired, NSError * _Nullable error) {
		if (error || !settings) {
			if (completion) completion(NO, error);
			return;
		}
		settings.subscriptionAutoRefresh = enabled;
		[[SBDaemonClient sharedClient] saveSettings:settings completion:^(SBSettingsModel * _Nullable saved, BOOL restartRequiredAfterSave, NSError * _Nullable saveError) {
			if (saveError || !saved) {
				if (completion) completion(NO, saveError);
				return;
			}
			[self applySettingsToCache:saved];
			if (completion) completion(YES, nil);
		}];
	}];
}

/// 旧版开关存放在本地 UserDefaults；只有后端保存成功后才标记迁移完成并移除旧键。
+ (void)migrateLegacyAutoRefreshPreferenceWithCompletion:(void (^)(BOOL ready))completion {
	NSUserDefaults *defaults = [NSUserDefaults standardUserDefaults];
	if ([defaults boolForKey:kSBSubscriptionAutoRefreshMigratedKey]) {
		completion(YES);
		return;
	}
	if ([defaults objectForKey:kSBSubscriptionAutoRefreshLegacyEnabledKey] == nil) {
		[defaults setBool:YES forKey:kSBSubscriptionAutoRefreshMigratedKey];
		completion(YES);
		return;
	}
	BOOL legacyEnabled = [defaults boolForKey:kSBSubscriptionAutoRefreshLegacyEnabledKey];
	[[SBDaemonClient sharedClient] fetchSettingsWithCompletion:^(SBSettingsModel * _Nullable settings, BOOL restartRequired, NSError * _Nullable error) {
		if (error || !settings) {
			completion(NO);
			return;
		}
		settings.subscriptionAutoRefresh = legacyEnabled;
		[[SBDaemonClient sharedClient] saveSettings:settings completion:^(SBSettingsModel * _Nullable saved, BOOL restartRequiredAfterSave, NSError * _Nullable saveError) {
			if (saveError || !saved) {
				completion(NO);
				return;
			}
			[defaults setBool:YES forKey:kSBSubscriptionAutoRefreshMigratedKey];
			[defaults removeObjectForKey:kSBSubscriptionAutoRefreshLegacyEnabledKey];
			[self applySettingsToCache:saved];
			completion(YES);
		}];
	}];
}

+ (void)performAutoRefreshIfDue {
	if (sSBSubscriptionAutoRefreshInFlight) {
		return;
	}
	sSBSubscriptionAutoRefreshInFlight = YES;
	[self migrateLegacyAutoRefreshPreferenceWithCompletion:^(BOOL ready) {
		if (!ready) {
			sSBSubscriptionAutoRefreshInFlight = NO;
			return;
		}
		[[SBDaemonClient sharedClient] fetchSettingsWithCompletion:^(SBSettingsModel * _Nullable settings, BOOL restartRequired, NSError * _Nullable error) {
			if (error || !settings) {
				sSBSubscriptionAutoRefreshInFlight = NO;
				return;
			}
			[self applySettingsToCache:settings];
			if (!sSBSubscriptionAutoRefreshEnabled) {
				sSBSubscriptionAutoRefreshInFlight = NO;
				return;
			}
			NSUserDefaults *defaults = [NSUserDefaults standardUserDefaults];
			NSTimeInterval now = [[NSDate date] timeIntervalSince1970];
			NSTimeInterval interval = (NSTimeInterval)sSBSubscriptionRefreshIntervalHours * 60.0 * 60.0;
			if (interval <= 0.0) {
				interval = 6.0 * 60.0 * 60.0;
			}
			NSTimeInterval lastAttempt = [defaults doubleForKey:kSBSubscriptionAutoRefreshLastAttemptKey];
			if (lastAttempt > 0.0 && now >= lastAttempt && now - lastAttempt < interval) {
				sSBSubscriptionAutoRefreshInFlight = NO;
				return;
			}
			[defaults setDouble:now forKey:kSBSubscriptionAutoRefreshLastAttemptKey];
			[[SBDaemonClient sharedClient] updateAllSubscriptionsWithCompletion:^(NSArray<SBSubscriptionUpdateResultModel *> * _Nullable results, SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error) {
				sSBSubscriptionAutoRefreshInFlight = NO;
				if (state) {
					[[NSNotificationCenter defaultCenter] postNotificationName:kSBSubscriptionsAutoRefreshFinishedNotification object:state];
				}
			}];
		}];
	}];
}

@end
