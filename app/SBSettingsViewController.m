#import "SBSettingsViewController.h"
#import "SBDaemonClient.h"
#import "SBModels.h"
#import "SBFormOptionPickerViewController.h"
#import "SBNodeFormModels.h"
#import "SBNodeFormCells.h"

static const NSInteger kSBSetSectionNotice = 0;
static const NSInteger kSBSetSectionCore = 1;
static const NSInteger kSBSetSectionDNS = 2;
static const NSInteger kSBSetSectionMixed = 3;
static const NSInteger kSBSetSectionPing = 4;
static const NSInteger kSBSetSectionSelfHeal = 5;
static const NSInteger kSBSetSectionSubscription = 6;
static const NSInteger kSBSetSectionReset = 7;
static const NSInteger kSBSetSectionCount = 8;

static const NSInteger kSBSetCoreRowMTU = 0;
static const NSInteger kSBSetCoreRowLogLevel = 1;
static const NSInteger kSBSetCoreRowSniff = 2;
static const NSInteger kSBSetCoreRowBypassLAN = 3;
static const NSInteger kSBSetCoreRowIPv6 = 4;

static const NSInteger kSBSetDNSRowLocal = 0;
static const NSInteger kSBSetDNSRowRemote = 1;
static const NSInteger kSBSetDNSRowFakeIP = 2;

static const NSInteger kSBSetMixedRowEnable = 0;
static const NSInteger kSBSetMixedRowSubtitle = 1;
static const NSInteger kSBSetMixedRowPort = 2;
static const NSInteger kSBSetMixedRowAllowLAN = 3;

static const NSInteger kSBSetSubscriptionRowEnable = 0;
static const NSInteger kSBSetSubscriptionRowInterval = 1;

@interface SBSettingsViewController ()
@property (nonatomic, strong) SBSettingsModel *settings;
@property (nonatomic, copy) NSString *mtuText;
@property (nonatomic, copy) NSString *mixedPortText;
@property (nonatomic, copy) NSString *pingText;
@property (nonatomic, assign) BOOL loaded;
@property (nonatomic, assign) BOOL saving;
@property (nonatomic, assign) BOOL restartRequired;
@property (nonatomic, copy) NSString *loadError;
@end

@implementation SBSettingsViewController

- (instancetype)init {
	self = [super initWithStyle:UITableViewStyleInsetGrouped];
	if (self) {
		_settings = [[SBSettingsModel alloc] init];
	}
	return self;
}

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"设置";
	self.tableView.rowHeight = UITableViewAutomaticDimension;
	self.tableView.estimatedRowHeight = 52.0;
	self.tableView.keyboardDismissMode = UIScrollViewKeyboardDismissModeOnDrag;
	self.navigationItem.rightBarButtonItem = [[UIBarButtonItem alloc] initWithTitle:@"保存"
	                                                                         style:UIBarButtonItemStyleDone
	                                                                        target:self
	                                                                        action:@selector(saveTapped)];
	self.navigationItem.rightBarButtonItem.enabled = NO;
	[self loadSettings];
}

- (void)loadSettings {
	self.loadError = nil;
	self.loaded = NO;
	self.navigationItem.rightBarButtonItem.enabled = NO;
	[self.tableView reloadData];
	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] fetchSettingsWithCompletion:^(SBSettingsModel * _Nullable settings, BOOL restartRequired, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		if (error || !settings) {
			strongSelf.loaded = NO;
			strongSelf.loadError = error.localizedDescription ?: @"无法连接守护进程";
			strongSelf.navigationItem.rightBarButtonItem.enabled = NO;
			[strongSelf.tableView reloadData];
			return;
		}
		[strongSelf applyLoadedSettings:settings restartRequired:restartRequired];
	}];
}

- (void)applyLoadedSettings:(SBSettingsModel *)settings restartRequired:(BOOL)restartRequired {
	self.settings = [SBSettingsModel fromDictionary:[settings dictionaryRepresentation]];
	self.mtuText = [NSString stringWithFormat:@"%ld", (long)self.settings.mtu];
	self.mixedPortText = [NSString stringWithFormat:@"%ld", (long)self.settings.mixedPort];
	self.pingText = [NSString stringWithFormat:@"%ld", (long)self.settings.pingConcurrency];
	self.restartRequired = restartRequired;
	self.loaded = YES;
	self.loadError = nil;
	if (!self.saving) {
		self.navigationItem.rightBarButtonItem.enabled = YES;
	}
	[self.tableView reloadData];
}

- (NSString *)noticeText {
	if (self.loadError.length > 0) {
		return [NSString stringWithFormat:@"加载设置失败：%@", self.loadError];
	}
	if (!self.loaded) {
		return @"正在加载设置…";
	}
	if (self.restartRequired) {
		return @"有改动需要手动重启内核后生效。保存设置不会自动启动或重启内核。";
	}
	return @"保存设置不会自动启动或重启内核；标注为立即生效的选项会在后台立即应用。";
}

- (NSString *)logLevelTitle:(NSString *)level {
	if ([level isEqualToString:@"warn"]) {
		return @"警告 (warn)";
	}
	if ([level isEqualToString:@"debug"]) {
		return @"调试 (debug)";
	}
	return @"信息 (info)";
}

- (NSString *)ipv6Title:(NSString *)mode {
	if ([mode isEqualToString:@"disable_ipv6"]) {
		return @"禁用 IPv6";
	}
	if ([mode isEqualToString:@"prefer_ipv4"]) {
		return @"优先 IPv4";
	}
	if ([mode isEqualToString:@"prefer_ipv6"]) {
		return @"优先 IPv6";
	}
	return @"仅 IPv4 解析（默认）";
}

- (NSString *)intervalTitle:(NSInteger)hours {
	return [NSString stringWithFormat:@"每 %ld 小时", (long)hours];
}

- (NSArray<SBNodeFormOption *> *)logLevelOptions {
	return @[
		[SBNodeFormOption optionWithTitle:@"警告 (warn)" value:@"warn"],
		[SBNodeFormOption optionWithTitle:@"信息 (info)" value:@"info"],
		[SBNodeFormOption optionWithTitle:@"调试 (debug)" value:@"debug"],
	];
}

- (NSArray<SBNodeFormOption *> *)ipv6Options {
	return @[
		[SBNodeFormOption optionWithTitle:@"仅 IPv4 解析（默认）" value:@"ipv4_only"],
		[SBNodeFormOption optionWithTitle:@"禁用 IPv6" value:@"disable_ipv6"],
		[SBNodeFormOption optionWithTitle:@"优先 IPv4" value:@"prefer_ipv4"],
		[SBNodeFormOption optionWithTitle:@"优先 IPv6" value:@"prefer_ipv6"],
	];
}

- (NSArray<SBNodeFormOption *> *)intervalOptions {
	return @[
		[SBNodeFormOption optionWithTitle:@"每 6 小时" value:@"6"],
		[SBNodeFormOption optionWithTitle:@"每 12 小时" value:@"12"],
		[SBNodeFormOption optionWithTitle:@"每 24 小时" value:@"24"],
	];
}

#pragma mark - UITableViewDataSource

- (NSInteger)numberOfSectionsInTableView:(UITableView *)tableView {
	return kSBSetSectionCount;
}

- (NSInteger)tableView:(UITableView *)tableView numberOfRowsInSection:(NSInteger)section {
	if (section == kSBSetSectionNotice) {
		return 1;
	}
	if (!self.loaded) {
		return 0;
	}
	switch (section) {
		case kSBSetSectionCore:
			return 5;
		case kSBSetSectionDNS:
			return 3;
		case kSBSetSectionMixed:
			return 4;
		case kSBSetSectionPing:
		case kSBSetSectionSelfHeal:
			return 1;
		case kSBSetSectionSubscription:
			return 2;
		case kSBSetSectionReset:
			return 1;
		default:
			return 0;
	}
}

- (NSString *)tableView:(UITableView *)tableView titleForHeaderInSection:(NSInteger)section {
	if (section == kSBSetSectionCore) return @"内核与路由";
	if (section == kSBSetSectionDNS) return @"DNS 与 FakeIP";
	if (section == kSBSetSectionMixed) return @"本地混合代理";
	if (section == kSBSetSectionPing) return @"批量测速";
	if (section == kSBSetSectionSelfHeal) return @"网络自愈";
	if (section == kSBSetSectionSubscription) return @"订阅自动刷新";
	return nil;
}

- (NSString *)tableView:(UITableView *)tableView titleForFooterInSection:(NSInteger)section {
	if (!self.loaded) {
		return nil;
	}
	if (section == kSBSetSectionCore) {
		return @"TUN 使用内置 Go 协议栈（不写入已弃用的 stack 字段）。除网络自愈、测速并发与订阅自动刷新外，其余内核设置需重启内核后生效。";
	}
	if (section == kSBSetSectionDNS) {
		return @"支持裸 IP[:端口] 与 udp://、tcp://、tls://（DoT）、https://（DoH）；默认端口 53/53/853/443，DoH 默认路径 /dns-query。域名型 DNS 会自动配置 IP 型 223.5.5.5 作为引导解析以防循环。FakeIP 仅在规则模式下生效、仅用内存存储，重启后映射清空。";
	}
	if (section == kSBSetSectionMixed) {
		return @"端口 1–65535，避开保留端口 19091、19099；允许局域网时监听 0.0.0.0，否则仅 127.0.0.1。";
	}
	if (section == kSBSetSectionPing) {
		return @"批量测速同时探测的节点数（1–12，默认 6），保存后立即生效。";
	}
	if (section == kSBSetSectionSelfHeal) {
		return @"运行中检测到网络切换时自动重置连接，保存后立即生效。";
	}
	if (section == kSBSetSectionSubscription) {
		return @"由 App 启动或回到前台时检查，不新增守护进程定时任务。开关与间隔保存后立即生效。";
	}
	return nil;
}

- (UITableViewCell *)tableView:(UITableView *)tableView cellForRowAtIndexPath:(NSIndexPath *)indexPath {
	__weak typeof(self) weakSelf = self;
	if (indexPath.section == kSBSetSectionNotice) {
		SBFormInfoCell *cell = (SBFormInfoCell *)[self dequeueCellOfClass:[SBFormInfoCell class] identifier:@"NoticeInfo" tableView:tableView];
		[cell configureWithText:[self noticeText]];
		return cell;
	}
	if (indexPath.section == kSBSetSectionCore) {
		switch (indexPath.row) {
			case kSBSetCoreRowMTU: {
				SBFormTextCell *cell = (SBFormTextCell *)[self dequeueCellOfClass:[SBFormTextCell class] identifier:@"MTUText" tableView:tableView];
				cell.onTextChanged = ^(NSString *text) {
					__strong typeof(weakSelf) strongSelf = weakSelf;
					if (strongSelf) strongSelf.mtuText = text ?: @"";
				};
				[cell configureWithTitle:@"TUN MTU" value:self.mtuText placeholder:@"1280–9000（默认 1500）" secure:NO number:YES];
				return cell;
			}
			case kSBSetCoreRowLogLevel: {
				SBFormSelectCell *cell = (SBFormSelectCell *)[self dequeueCellOfClass:[SBFormSelectCell class] identifier:@"LogLevelSelect" tableView:tableView];
				[cell configureWithTitle:@"日志级别" valueText:[self logLevelTitle:self.settings.logLevel]];
				return cell;
			}
			case kSBSetCoreRowSniff: {
				SBFormToggleCell *cell = (SBFormToggleCell *)[self dequeueCellOfClass:[SBFormToggleCell class] identifier:@"SniffToggle" tableView:tableView];
				cell.onToggleChanged = ^(BOOL on) {
					__strong typeof(weakSelf) strongSelf = weakSelf;
					if (strongSelf) strongSelf.settings.sniffEnabled = on;
				};
				[cell configureWithTitle:@"流量嗅探" on:self.settings.sniffEnabled];
				return cell;
			}
			case kSBSetCoreRowBypassLAN: {
				SBFormToggleCell *cell = (SBFormToggleCell *)[self dequeueCellOfClass:[SBFormToggleCell class] identifier:@"BypassLANToggle" tableView:tableView];
				cell.onToggleChanged = ^(BOOL on) {
					__strong typeof(weakSelf) strongSelf = weakSelf;
					if (strongSelf) strongSelf.settings.bypassLAN = on;
				};
				[cell configureWithTitle:@"绕过局域网" on:self.settings.bypassLAN];
				return cell;
			}
			case kSBSetCoreRowIPv6: {
				SBFormSelectCell *cell = (SBFormSelectCell *)[self dequeueCellOfClass:[SBFormSelectCell class] identifier:@"IPv6Select" tableView:tableView];
				[cell configureWithTitle:@"IPv6 模式" valueText:[self ipv6Title:self.settings.ipv6Mode]];
				return cell;
			}
			default:
				break;
		}
	}
	if (indexPath.section == kSBSetSectionDNS) {
		switch (indexPath.row) {
			case kSBSetDNSRowLocal: {
				SBFormTextCell *cell = (SBFormTextCell *)[self dequeueCellOfClass:[SBFormTextCell class] identifier:@"LocalDNSText" tableView:tableView];
				cell.onTextChanged = ^(NSString *text) {
					__strong typeof(weakSelf) strongSelf = weakSelf;
					if (strongSelf) strongSelf.settings.localDNS = text ?: @"";
				};
				[cell configureWithTitle:@"本机 DNS" value:self.settings.localDNS placeholder:@"udp://223.5.5.5:53" secure:NO number:NO];
				return cell;
			}
			case kSBSetDNSRowRemote: {
				SBFormTextCell *cell = (SBFormTextCell *)[self dequeueCellOfClass:[SBFormTextCell class] identifier:@"RemoteDNSText" tableView:tableView];
				cell.onTextChanged = ^(NSString *text) {
					__strong typeof(weakSelf) strongSelf = weakSelf;
					if (strongSelf) strongSelf.settings.remoteDNS = text ?: @"";
				};
				[cell configureWithTitle:@"远程 DNS" value:self.settings.remoteDNS placeholder:@"tcp://8.8.8.8:53" secure:NO number:NO];
				return cell;
			}
			case kSBSetDNSRowFakeIP: {
				SBFormToggleCell *cell = (SBFormToggleCell *)[self dequeueCellOfClass:[SBFormToggleCell class] identifier:@"FakeIPToggle" tableView:tableView];
				cell.onToggleChanged = ^(BOOL on) {
					__strong typeof(weakSelf) strongSelf = weakSelf;
					if (strongSelf) strongSelf.settings.fakeIPEnabled = on;
				};
				[cell configureWithTitle:@"FakeIP（仅规则模式）" on:self.settings.fakeIPEnabled];
				return cell;
			}
			default:
				break;
		}
	}
	if (indexPath.section == kSBSetSectionMixed) {
		switch (indexPath.row) {
			case kSBSetMixedRowEnable: {
				SBFormToggleCell *cell = (SBFormToggleCell *)[self dequeueCellOfClass:[SBFormToggleCell class] identifier:@"MixedEnableToggle" tableView:tableView];
				cell.onToggleChanged = ^(BOOL on) {
					__strong typeof(weakSelf) strongSelf = weakSelf;
					if (strongSelf) strongSelf.settings.mixedEnabled = on;
				};
				[cell configureWithTitle:@"启用本地混合代理" on:self.settings.mixedEnabled];
				return cell;
			}
			case kSBSetMixedRowSubtitle: {
				SBFormInfoCell *cell = (SBFormInfoCell *)[self dequeueCellOfClass:[SBFormInfoCell class] identifier:@"MixedSubtitle" tableView:tableView];
				[cell configureWithText:@"关闭后，订阅/规则下载也将不再走本地混合端口回退。"];
				return cell;
			}
			case kSBSetMixedRowPort: {
				SBFormTextCell *cell = (SBFormTextCell *)[self dequeueCellOfClass:[SBFormTextCell class] identifier:@"MixedPortText" tableView:tableView];
				cell.onTextChanged = ^(NSString *text) {
					__strong typeof(weakSelf) strongSelf = weakSelf;
					if (strongSelf) strongSelf.mixedPortText = text ?: @"";
				};
				[cell configureWithTitle:@"混合端口" value:self.mixedPortText placeholder:@"1–65535（默认 10808）" secure:NO number:YES];
				return cell;
			}
			case kSBSetMixedRowAllowLAN: {
				SBFormToggleCell *cell = (SBFormToggleCell *)[self dequeueCellOfClass:[SBFormToggleCell class] identifier:@"MixedLANToggle" tableView:tableView];
				cell.onToggleChanged = ^(BOOL on) {
					__strong typeof(weakSelf) strongSelf = weakSelf;
					if (strongSelf) strongSelf.settings.mixedAllowLAN = on;
				};
				[cell configureWithTitle:@"允许局域网连接" on:self.settings.mixedAllowLAN];
				return cell;
			}
			default:
				break;
		}
	}
	if (indexPath.section == kSBSetSectionPing) {
		SBFormTextCell *cell = (SBFormTextCell *)[self dequeueCellOfClass:[SBFormTextCell class] identifier:@"PingText" tableView:tableView];
		cell.onTextChanged = ^(NSString *text) {
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (strongSelf) strongSelf.pingText = text ?: @"";
		};
		[cell configureWithTitle:@"批量测速并发数" value:self.pingText placeholder:@"1–12（默认 6）" secure:NO number:YES];
		return cell;
	}
	if (indexPath.section == kSBSetSectionSelfHeal) {
		SBFormToggleCell *cell = (SBFormToggleCell *)[self dequeueCellOfClass:[SBFormToggleCell class] identifier:@"SelfHealToggle" tableView:tableView];
		cell.onToggleChanged = ^(BOOL on) {
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (strongSelf) strongSelf.settings.networkSelfHeal = on;
		};
		[cell configureWithTitle:@"启用网络自愈" on:self.settings.networkSelfHeal];
		return cell;
	}
	if (indexPath.section == kSBSetSectionSubscription) {
		if (indexPath.row == kSBSetSubscriptionRowEnable) {
			SBFormToggleCell *cell = (SBFormToggleCell *)[self dequeueCellOfClass:[SBFormToggleCell class] identifier:@"SubRefreshToggle" tableView:tableView];
			cell.onToggleChanged = ^(BOOL on) {
				__strong typeof(weakSelf) strongSelf = weakSelf;
				if (strongSelf) strongSelf.settings.subscriptionAutoRefresh = on;
			};
			[cell configureWithTitle:@"启用自动刷新" on:self.settings.subscriptionAutoRefresh];
			return cell;
		}
		SBFormSelectCell *cell = (SBFormSelectCell *)[self dequeueCellOfClass:[SBFormSelectCell class] identifier:@"SubIntervalSelect" tableView:tableView];
		[cell configureWithTitle:@"刷新间隔" valueText:[self intervalTitle:self.settings.subscriptionRefreshIntervalHours]];
		return cell;
	}
	if (indexPath.section == kSBSetSectionReset) {
		UITableViewCell *cell = [tableView dequeueReusableCellWithIdentifier:@"ResetCell"];
		if (!cell) {
			cell = [[UITableViewCell alloc] initWithStyle:UITableViewCellStyleDefault reuseIdentifier:@"ResetCell"];
		}
		cell.textLabel.text = @"恢复默认设置";
		cell.textLabel.textColor = [UIColor systemRedColor];
		cell.textLabel.textAlignment = NSTextAlignmentCenter;
		cell.accessoryType = UITableViewCellAccessoryNone;
		return cell;
	}
	return [[UITableViewCell alloc] initWithStyle:UITableViewCellStyleDefault reuseIdentifier:nil];
}

- (UITableViewCell *)dequeueCellOfClass:(Class)cls identifier:(NSString *)identifier tableView:(UITableView *)tableView {
	UITableViewCell *cell = [tableView dequeueReusableCellWithIdentifier:identifier];
	if (!cell) {
		cell = [[cls alloc] initWithStyle:UITableViewCellStyleDefault reuseIdentifier:identifier];
	}
	return cell;
}

#pragma mark - UITableViewDelegate

- (void)tableView:(UITableView *)tableView didSelectRowAtIndexPath:(NSIndexPath *)indexPath {
	[tableView deselectRowAtIndexPath:indexPath animated:YES];
	if (!self.loaded || self.saving) {
		return;
	}
	__weak typeof(self) weakSelf = self;
	if (indexPath.section == kSBSetSectionCore && indexPath.row == kSBSetCoreRowLogLevel) {
		SBFormOptionPickerViewController *picker = [[SBFormOptionPickerViewController alloc]
			initWithTitle:@"日志级别"
			      options:[self logLevelOptions]
			selectedValue:self.settings.logLevel
			     onSelect:^(NSString *value) {
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (!strongSelf) return;
			strongSelf.settings.logLevel = value.length > 0 ? value : @"info";
			[strongSelf.tableView reloadData];
		}];
		[self.navigationController pushViewController:picker animated:YES];
		return;
	}
	if (indexPath.section == kSBSetSectionCore && indexPath.row == kSBSetCoreRowIPv6) {
		SBFormOptionPickerViewController *picker = [[SBFormOptionPickerViewController alloc]
			initWithTitle:@"IPv6 模式"
			      options:[self ipv6Options]
			selectedValue:self.settings.ipv6Mode
			     onSelect:^(NSString *value) {
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (!strongSelf) return;
			strongSelf.settings.ipv6Mode = value.length > 0 ? value : @"ipv4_only";
			[strongSelf.tableView reloadData];
		}];
		[self.navigationController pushViewController:picker animated:YES];
		return;
	}
	if (indexPath.section == kSBSetSectionSubscription && indexPath.row == kSBSetSubscriptionRowInterval) {
		SBFormOptionPickerViewController *picker = [[SBFormOptionPickerViewController alloc]
			initWithTitle:@"刷新间隔"
			      options:[self intervalOptions]
			selectedValue:[NSString stringWithFormat:@"%ld", (long)self.settings.subscriptionRefreshIntervalHours]
			     onSelect:^(NSString *value) {
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (!strongSelf) return;
			NSInteger hours = [value integerValue];
			if (hours != 6 && hours != 12 && hours != 24) {
				hours = 6;
			}
			strongSelf.settings.subscriptionRefreshIntervalHours = hours;
			[strongSelf.tableView reloadData];
		}];
		[self.navigationController pushViewController:picker animated:YES];
		return;
	}
	if (indexPath.section == kSBSetSectionReset && indexPath.row == 0) {
		[self confirmReset];
	}
}

#pragma mark - Actions

- (BOOL)parsePositiveInteger:(NSString *)text value:(NSInteger *)value {
	NSString *trimmed = [text stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	if (trimmed.length == 0) {
		return NO;
	}
	NSCharacterSet *nonDigits = [[NSCharacterSet decimalDigitCharacterSet] invertedSet];
	if ([trimmed rangeOfCharacterFromSet:nonDigits].location != NSNotFound) {
		return NO;
	}
	NSInteger parsed = [trimmed integerValue];
	if (parsed <= 0) {
		return NO;
	}
	if (value) {
		*value = parsed;
	}
	return YES;
}

- (void)saveTapped {
	[self.view endEditing:YES];
	if (!self.loaded || self.saving) {
		return;
	}
	NSInteger mtu = 0;
	NSInteger mixedPort = 0;
	NSInteger pingConcurrency = 0;
	NSString *invalidField = nil;
	if (![self parsePositiveInteger:self.mtuText value:&mtu]) {
		invalidField = @"mtu";
	} else if (![self parsePositiveInteger:self.mixedPortText value:&mixedPort]) {
		invalidField = @"mixed_port";
	} else if (![self parsePositiveInteger:self.pingText value:&pingConcurrency]) {
		invalidField = @"ping_concurrency";
	}
	if (invalidField != nil) {
		[self highlightField:invalidField];
		[self showAlertTitle:@"输入无效" message:@"MTU、混合端口与测速并发数需填写正整数。"];
		return;
	}
	SBSettingsModel *next = [SBSettingsModel fromDictionary:[self.settings dictionaryRepresentation]];
	next.mtu = mtu;
	next.mixedPort = mixedPort;
	next.pingConcurrency = pingConcurrency;
	self.saving = YES;
	self.navigationItem.rightBarButtonItem.enabled = NO;
	[self.tableView reloadData];
	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] saveSettings:next completion:^(SBSettingsModel * _Nullable saved, BOOL restartRequired, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		strongSelf.saving = NO;
		strongSelf.navigationItem.rightBarButtonItem.enabled = YES;
		if (error || !saved) {
			[strongSelf.tableView reloadData];
			NSString *field = [error.userInfo[SBDaemonErrorFieldKey] isKindOfClass:[NSString class]] ? error.userInfo[SBDaemonErrorFieldKey] : nil;
			[strongSelf highlightField:field];
			[self showAlertTitle:@"保存失败" message:error.localizedDescription ?: @"无法保存设置"];
			return;
		}
		[strongSelf applyLoadedSettings:saved restartRequired:restartRequired];
		NSString *message = restartRequired
			? @"部分改动需要手动重启内核后生效；未自动启动或重启内核。"
			: @"设置已保存，未自动启动或重启内核。";
		[strongSelf showAlertTitle:@"已保存" message:message];
	}];
}

- (void)confirmReset {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"恢复默认设置"
	                                                               message:@"仅重置设置项，不会删除节点、订阅或路由规则，也不会自动启动或重启内核。"
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	__weak typeof(self) weakSelf = self;
	[alert addAction:[UIAlertAction actionWithTitle:@"恢复默认" style:UIAlertActionStyleDestructive handler:^(UIAlertAction * _Nonnull action) {
		[weakSelf performReset];
	}]];
	[self presentViewController:alert animated:YES completion:nil];
}

- (void)performReset {
	if (self.saving) {
		return;
	}
	self.saving = YES;
	self.navigationItem.rightBarButtonItem.enabled = NO;
	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] resetSettingsWithCompletion:^(SBSettingsModel * _Nullable settings, BOOL restartRequired, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		strongSelf.saving = NO;
		strongSelf.navigationItem.rightBarButtonItem.enabled = YES;
		if (error || !settings) {
			[self showAlertTitle:@"恢复失败" message:error.localizedDescription ?: @"无法恢复默认设置"];
			return;
		}
		[strongSelf applyLoadedSettings:settings restartRequired:restartRequired];
		[strongSelf showAlertTitle:@"已恢复默认设置" message:@"未自动启动或重启内核。"];
	}];
}

- (void)showAlertTitle:(NSString *)title message:(NSString *)message {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:title message:message preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
	[self presentViewController:alert animated:YES completion:nil];
}

- (NSIndexPath *)indexPathForField:(NSString *)field {
	if (field.length == 0) return nil;
	NSInteger section = -1;
	NSInteger row = -1;
	if ([field isEqualToString:@"mtu"]) { section = kSBSetSectionCore; row = kSBSetCoreRowMTU; }
	else if ([field isEqualToString:@"log_level"]) { section = kSBSetSectionCore; row = kSBSetCoreRowLogLevel; }
	else if ([field isEqualToString:@"sniff_enabled"]) { section = kSBSetSectionCore; row = kSBSetCoreRowSniff; }
	else if ([field isEqualToString:@"bypass_lan"]) { section = kSBSetSectionCore; row = kSBSetCoreRowBypassLAN; }
	else if ([field isEqualToString:@"ipv6_mode"]) { section = kSBSetSectionCore; row = kSBSetCoreRowIPv6; }
	else if ([field isEqualToString:@"local_dns"]) { section = kSBSetSectionDNS; row = kSBSetDNSRowLocal; }
	else if ([field isEqualToString:@"remote_dns"]) { section = kSBSetSectionDNS; row = kSBSetDNSRowRemote; }
	else if ([field isEqualToString:@"fake_ip_enabled"]) { section = kSBSetSectionDNS; row = kSBSetDNSRowFakeIP; }
	else if ([field isEqualToString:@"mixed_enabled"]) { section = kSBSetSectionMixed; row = kSBSetMixedRowEnable; }
	else if ([field isEqualToString:@"mixed_port"]) { section = kSBSetSectionMixed; row = kSBSetMixedRowPort; }
	else if ([field isEqualToString:@"mixed_allow_lan"]) { section = kSBSetSectionMixed; row = kSBSetMixedRowAllowLAN; }
	else if ([field isEqualToString:@"ping_concurrency"]) { section = kSBSetSectionPing; row = 0; }
	else if ([field isEqualToString:@"network_self_heal"]) { section = kSBSetSectionSelfHeal; row = 0; }
	else if ([field isEqualToString:@"subscription_auto_refresh"]) { section = kSBSetSectionSubscription; row = kSBSetSubscriptionRowEnable; }
	else if ([field isEqualToString:@"subscription_refresh_interval_hours"]) { section = kSBSetSectionSubscription; row = kSBSetSubscriptionRowInterval; }
	if (section < 0 || !self.loaded) {
		return nil;
	}
	return [NSIndexPath indexPathForRow:row inSection:section];
}

- (void)highlightField:(NSString *)field {
	NSIndexPath *indexPath = [self indexPathForField:field];
	if (!indexPath) {
		return;
	}
	[self.tableView scrollToRowAtIndexPath:indexPath atScrollPosition:UITableViewScrollPositionMiddle animated:YES];
	__weak typeof(self) weakSelf = self;
	dispatch_async(dispatch_get_main_queue(), ^{
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) return;
		UITableViewCell *cell = [strongSelf.tableView cellForRowAtIndexPath:indexPath];
		if ([cell isKindOfClass:[SBFormTextCell class]]) {
			[(SBFormTextCell *)cell setErrorHighlight:YES];
		}
	});
}

@end
