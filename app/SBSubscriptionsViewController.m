#import "SBSubscriptionsViewController.h"
#import "SBDaemonClient.h"
#import "SBModels.h"
#import "SBQRScannerViewController.h"

@interface SBSubTableCell : UITableViewCell
@property (nonatomic, strong) UILabel *titleLabel;
@property (nonatomic, strong) UILabel *urlLabel;
@property (nonatomic, strong) UILabel *metaLabel;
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
			[_metaLabel.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-10.0],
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
	self.tableView.estimatedRowHeight = 76.0;
	[self.tableView registerClass:[SBSubTableCell class] forCellReuseIdentifier:@"SubCell"];
	[self.view addSubview:self.tableView];

	self.refreshControl = [[UIRefreshControl alloc] init];
	[self.refreshControl addTarget:self action:@selector(updateAllTapped) forControlEvents:UIControlEventValueChanged];
	self.tableView.refreshControl = self.refreshControl;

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

- (void)viewWillAppear:(BOOL)animated {
	[super viewWillAppear:animated];
	[self loadSubscriptions];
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
				[self showAlertTitle:@"已保存，但拉取订阅失败" message:warning];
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
	[[SBDaemonClient sharedClient] updateSubscriptionID:nil completion:^(SBProfileStateModel * _Nullable state, NSString * _Nullable warning, NSError * _Nullable error) {
		[self.refreshControl endRefreshing];
		if (state) {
			self.subscriptions = state.subscriptions ?: @[];
			self.emptyLabel.hidden = self.subscriptions.count > 0;
			[self.tableView reloadData];
		}
		if (error) {
			[self showAlertTitle:@"更新失败" message:error.localizedDescription];
		} else if (warning.length > 0) {
			[self showAlertTitle:@"部分订阅更新失败" message:warning];
		}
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

@end
