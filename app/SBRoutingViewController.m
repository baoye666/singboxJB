#import "SBRoutingViewController.h"
#import "SBDaemonClient.h"
#import "SBModels.h"

#pragma mark - 规则编辑页（支持常用 Loyalsoldier 预设与完全自定义规则）

@interface SBRuleEditorViewController : UIViewController
@property (nonatomic, strong, nullable) SBRoutingRuleModel *existingRule;
@property (nonatomic, copy) NSArray<SBRulePresetModel *> *presets;
@property (nonatomic, copy) void (^onSave)(SBRoutingRuleModel *rule);
@end

@interface SBRuleEditorViewController ()
@property (nonatomic, strong) UIScrollView *scrollView;
@property (nonatomic, strong) UISegmentedControl *typeControl;
@property (nonatomic, strong) UITextField *valueField;
@property (nonatomic, strong) UILabel *typeHintLabel;
@property (nonatomic, strong) UISegmentedControl *actionControl;
@property (nonatomic, strong) UITextField *noteField;
@property (nonatomic, strong) UISwitch *enabledSwitch;
@property (nonatomic, strong) NSArray<NSString *> *matchTypes;
@end

@implementation SBRuleEditorViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = self.existingRule ? @"编辑路由规则" : @"添加自定义规则";
	self.view.backgroundColor = [UIColor systemGroupedBackgroundColor];
	_matchTypes = @[@"geosite", @"geoip", @"domain_suffix", @"domain_keyword", @"domain", @"domain_regex", @"ip_cidr"];

	self.navigationItem.leftBarButtonItem = [[UIBarButtonItem alloc] initWithTitle:@"取消"
	                                                                         style:UIBarButtonItemStylePlain
	                                                                        target:self
	                                                                        action:@selector(cancelTapped)];
	self.navigationItem.rightBarButtonItem = [[UIBarButtonItem alloc] initWithTitle:@"保存"
	                                                                          style:UIBarButtonItemStyleDone
	                                                                         target:self
	                                                                         action:@selector(saveTapped)];

	[self setupForm];
	[self populateInitialValues];
}

- (void)setupForm {
	self.scrollView = [[UIScrollView alloc] init];
	self.scrollView.translatesAutoresizingMaskIntoConstraints = NO;
	self.scrollView.keyboardDismissMode = UIScrollViewKeyboardDismissModeOnDrag;
	[self.view addSubview:self.scrollView];

	UIStackView *stack = [[UIStackView alloc] init];
	stack.translatesAutoresizingMaskIntoConstraints = NO;
	stack.axis = UILayoutConstraintAxisVertical;
	stack.spacing = 14.0;
	[self.scrollView addSubview:stack];

	UILayoutGuide *safe = self.view.safeAreaLayoutGuide;
	[NSLayoutConstraint activateConstraints:@[
		[self.scrollView.topAnchor constraintEqualToAnchor:safe.topAnchor],
		[self.scrollView.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor],
		[self.scrollView.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor],
		[self.scrollView.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor],

		[stack.topAnchor constraintEqualToAnchor:self.scrollView.topAnchor constant:16.0],
		[stack.leadingAnchor constraintEqualToAnchor:self.scrollView.leadingAnchor constant:16.0],
		[stack.trailingAnchor constraintEqualToAnchor:self.scrollView.trailingAnchor constant:-16.0],
		[stack.bottomAnchor constraintEqualToAnchor:self.scrollView.bottomAnchor constant:-24.0],
		[stack.widthAnchor constraintEqualToAnchor:self.scrollView.widthAnchor constant:-32.0],
	]];

	if (self.presets.count > 0) {
		UIButton *presetBtn = [UIButton buttonWithType:UIButtonTypeSystem];
		UIButtonConfiguration *cfg = [UIButtonConfiguration tintedButtonConfiguration];
		cfg.title = @"从 Loyalsoldier 常用分类快捷填入";
		cfg.image = [UIImage systemImageNamed:@"list.bullet.rectangle"];
		cfg.imagePadding = 6.0;
		cfg.cornerStyle = UIButtonConfigurationCornerStyleMedium;
		presetBtn.configuration = cfg;
		[presetBtn addTarget:self action:@selector(choosePresetTapped) forControlEvents:UIControlEventTouchUpInside];
		[stack addArrangedSubview:presetBtn];
	}

	[stack addArrangedSubview:[self makeSectionLabel:@"匹配类型"]];
	self.typeControl = [[UISegmentedControl alloc] initWithItems:@[@"GeoSite", @"GeoIP", @"后缀", @"关键词", @"精确", @"正则", @"CIDR"]];
	self.typeControl.apportionsSegmentWidthsByContent = YES;
	[self.typeControl addTarget:self action:@selector(typeChanged) forControlEvents:UIControlEventValueChanged];
	UIScrollView *typeScroll = [[UIScrollView alloc] init];
	typeScroll.showsHorizontalScrollIndicator = NO;
	self.typeControl.translatesAutoresizingMaskIntoConstraints = NO;
	[typeScroll addSubview:self.typeControl];
	[NSLayoutConstraint activateConstraints:@[
		[typeScroll.heightAnchor constraintEqualToConstant:34.0],
		[self.typeControl.topAnchor constraintEqualToAnchor:typeScroll.topAnchor],
		[self.typeControl.bottomAnchor constraintEqualToAnchor:typeScroll.bottomAnchor],
		[self.typeControl.leadingAnchor constraintEqualToAnchor:typeScroll.leadingAnchor],
		[self.typeControl.trailingAnchor constraintEqualToAnchor:typeScroll.trailingAnchor],
		[self.typeControl.heightAnchor constraintEqualToAnchor:typeScroll.heightAnchor],
	]];
	[stack addArrangedSubview:typeScroll];

	self.typeHintLabel = [[UILabel alloc] init];
	self.typeHintLabel.font = [UIFont systemFontOfSize:12.0];
	self.typeHintLabel.textColor = [UIColor secondaryLabelColor];
	self.typeHintLabel.numberOfLines = 0;
	[stack addArrangedSubview:self.typeHintLabel];

	[stack addArrangedSubview:[self makeSectionLabel:@"匹配值（多个自定义值可用英文逗号分隔）"]];
	self.valueField = [self makeTextFieldWithPlaceholder:@"例如 cn / category-ads-all / openai.com"];
	[stack addArrangedSubview:self.valueField];

	[stack addArrangedSubview:[self makeSectionLabel:@"命中后动作"]];
	self.actionControl = [[UISegmentedControl alloc] initWithItems:@[@"直连 (Direct)", @"代理 (Proxy)", @"拦截 (Reject)"]];
	[stack addArrangedSubview:self.actionControl];

	[stack addArrangedSubview:[self makeSectionLabel:@"备注名称（可选）"]];
	self.noteField = [self makeTextFieldWithPlaceholder:@"例如 拦截广告 / 公司内网 / OpenAI"];
	self.noteField.autocapitalizationType = UITextAutocapitalizationTypeSentences;
	[stack addArrangedSubview:self.noteField];

	UIView *switchRow = [[UIView alloc] init];
	switchRow.backgroundColor = [UIColor secondarySystemGroupedBackgroundColor];
	switchRow.layer.cornerRadius = 10.0;
	UILabel *switchTitle = [[UILabel alloc] init];
	switchTitle.translatesAutoresizingMaskIntoConstraints = NO;
	switchTitle.text = @"启用此规则";
	switchTitle.font = [UIFont systemFontOfSize:15.5];
	self.enabledSwitch = [[UISwitch alloc] init];
	self.enabledSwitch.translatesAutoresizingMaskIntoConstraints = NO;
	[switchRow addSubview:switchTitle];
	[switchRow addSubview:self.enabledSwitch];
	[NSLayoutConstraint activateConstraints:@[
		[switchRow.heightAnchor constraintEqualToConstant:48.0],
		[switchTitle.leadingAnchor constraintEqualToAnchor:switchRow.leadingAnchor constant:14.0],
		[switchTitle.centerYAnchor constraintEqualToAnchor:switchRow.centerYAnchor],
		[self.enabledSwitch.trailingAnchor constraintEqualToAnchor:switchRow.trailingAnchor constant:-14.0],
		[self.enabledSwitch.centerYAnchor constraintEqualToAnchor:switchRow.centerYAnchor],
	]];
	[stack addArrangedSubview:switchRow];
}

- (UILabel *)makeSectionLabel:(NSString *)text {
	UILabel *lbl = [[UILabel alloc] init];
	lbl.font = [UIFont systemFontOfSize:13.0 weight:UIFontWeightSemibold];
	lbl.textColor = [UIColor secondaryLabelColor];
	lbl.text = text;
	return lbl;
}

- (UITextField *)makeTextFieldWithPlaceholder:(NSString *)placeholder {
	UITextField *tf = [[UITextField alloc] init];
	tf.placeholder = placeholder;
	tf.font = [UIFont monospacedSystemFontOfSize:14.0 weight:UIFontWeightRegular];
	tf.backgroundColor = [UIColor secondarySystemGroupedBackgroundColor];
	tf.layer.cornerRadius = 10.0;
	tf.autocapitalizationType = UITextAutocapitalizationTypeNone;
	tf.autocorrectionType = UITextAutocorrectionTypeNo;
	tf.leftView = [[UIView alloc] initWithFrame:CGRectMake(0, 0, 12, 42)];
	tf.leftViewMode = UITextFieldViewModeAlways;
	tf.rightView = [[UIView alloc] initWithFrame:CGRectMake(0, 0, 12, 42)];
	tf.rightViewMode = UITextFieldViewModeAlways;
	[tf.heightAnchor constraintEqualToConstant:44.0].active = YES;
	return tf;
}

- (void)populateInitialValues {
	if (self.existingRule) {
		NSUInteger typeIdx = [self.matchTypes indexOfObject:self.existingRule.matchType];
		self.typeControl.selectedSegmentIndex = (typeIdx != NSNotFound) ? (NSInteger)typeIdx : 0;
		self.valueField.text = self.existingRule.value;
		if ([self.existingRule.action isEqualToString:@"direct"]) {
			self.actionControl.selectedSegmentIndex = 0;
		} else if ([self.existingRule.action isEqualToString:@"reject"]) {
			self.actionControl.selectedSegmentIndex = 2;
		} else {
			self.actionControl.selectedSegmentIndex = 1;
		}
		self.noteField.text = self.existingRule.note;
		self.enabledSwitch.on = self.existingRule.enabled;
	} else {
		self.typeControl.selectedSegmentIndex = 2; // 默认新增自定义后缀规则或用户自切
		self.actionControl.selectedSegmentIndex = 1;
		self.enabledSwitch.on = YES;
	}
	[self typeChanged];
}

- (void)typeChanged {
	NSString *type = self.matchTypes[self.typeControl.selectedSegmentIndex];
	if ([type isEqualToString:@"geosite"]) {
		self.typeHintLabel.text = @"填写 Loyalsoldier geosite 分类名，如 apple、cn、geolocation-!cn、category-ads-all、openai";
		self.valueField.placeholder = @"如 apple / category-ads-all / cn";
	} else if ([type isEqualToString:@"geoip"]) {
		self.typeHintLabel.text = @"填写 Loyalsoldier geoip 国家或服务分类，如 cn、private、telegram、google";
		self.valueField.placeholder = @"如 cn / private / telegram";
	} else if ([type isEqualToString:@"domain_suffix"]) {
		self.typeHintLabel.text = @"域名后缀匹配（含子域名），多个值用英文逗号分隔";
		self.valueField.placeholder = @"如 openai.com,github.com";
	} else if ([type isEqualToString:@"domain_keyword"]) {
		self.typeHintLabel.text = @"域名关键词匹配，多个关键词用英文逗号分隔";
		self.valueField.placeholder = @"如 tracker,analytics";
	} else if ([type isEqualToString:@"domain"]) {
		self.typeHintLabel.text = @"完整域名精确匹配，多个域名用英文逗号分隔";
		self.valueField.placeholder = @"如 api.example.com";
	} else if ([type isEqualToString:@"domain_regex"]) {
		self.typeHintLabel.text = @"Go 正则表达式匹配域名";
		self.valueField.placeholder = @"如 ^ad[0-9]+\\.";
	} else {
		self.typeHintLabel.text = @"目标 IP 或 CIDR 网段（未写掩码将自动补全 /32 或 /128）";
		self.valueField.placeholder = @"如 1.1.1.1/32,10.0.0.0/8";
	}
}

- (void)choosePresetTapped {
	UIAlertController *sheet = [UIAlertController alertControllerWithTitle:@"选择 Loyalsoldier 分类预设"
	                                                               message:nil
	                                                        preferredStyle:UIAlertControllerStyleActionSheet];
	for (SBRulePresetModel *p in self.presets) {
		[sheet addAction:[UIAlertAction actionWithTitle:p.label style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
			NSUInteger idx = [self.matchTypes indexOfObject:p.matchType];
			if (idx != NSNotFound) {
				self.typeControl.selectedSegmentIndex = (NSInteger)idx;
			}
			self.valueField.text = p.value;
			if ([p.action isEqualToString:@"direct"]) {
				self.actionControl.selectedSegmentIndex = 0;
			} else if ([p.action isEqualToString:@"reject"]) {
				self.actionControl.selectedSegmentIndex = 2;
			} else {
				self.actionControl.selectedSegmentIndex = 1;
			}
			if (self.noteField.text.length == 0) {
				self.noteField.text = p.label;
			}
			[self typeChanged];
		}]];
	}
	[sheet addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	if (sheet.popoverPresentationController) {
		sheet.popoverPresentationController.sourceView = self.view;
		sheet.popoverPresentationController.sourceRect = CGRectMake(self.view.bounds.size.width * 0.5, 100, 1, 1);
	}
	[self presentViewController:sheet animated:YES completion:nil];
}

- (void)cancelTapped {
	[self dismissViewControllerAnimated:YES completion:nil];
}

- (void)saveTapped {
	NSString *val = [self.valueField.text stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]] ?: @"";
	if (val.length == 0) {
		UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"请输入匹配值"
		                                                               message:@"规则匹配值不能为空"
		                                                        preferredStyle:UIAlertControllerStyleAlert];
		[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
		[self presentViewController:alert animated:YES completion:nil];
		return;
	}

	SBRoutingRuleModel *rule = [[SBRoutingRuleModel alloc] init];
	rule.ruleID = self.existingRule.ruleID ?: @"";
	rule.enabled = self.enabledSwitch.on;
	rule.matchType = self.matchTypes[self.typeControl.selectedSegmentIndex];
	rule.value = val;
	switch (self.actionControl.selectedSegmentIndex) {
		case 0: rule.action = @"direct"; break;
		case 2: rule.action = @"reject"; break;
		default: rule.action = @"proxy"; break;
	}
	rule.note = [self.noteField.text stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]] ?: @"";

	void (^cb)(SBRoutingRuleModel *) = [self.onSave copy];
	[self dismissViewControllerAnimated:YES completion:^{
		if (cb) {
			cb(rule);
		}
	}];
}

@end

#pragma mark - 规则列表 Cell

@interface SBRuleTableCell : UITableViewCell
@property (nonatomic, strong) UILabel *typeBadgeLabel;
@property (nonatomic, strong) UILabel *valueLabel;
@property (nonatomic, strong) UILabel *noteLabel;
@property (nonatomic, strong) UILabel *actionBadgeLabel;
@property (nonatomic, strong) UISwitch *enableSwitch;
@property (nonatomic, copy) void (^onToggle)(BOOL enabled);
@end

@implementation SBRuleTableCell

- (instancetype)initWithStyle:(UITableViewCellStyle)style reuseIdentifier:(NSString *)reuseIdentifier {
	self = [super initWithStyle:style reuseIdentifier:reuseIdentifier];
	if (self) {
		_typeBadgeLabel = [[UILabel alloc] init];
		_typeBadgeLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_typeBadgeLabel.font = [UIFont monospacedSystemFontOfSize:10.0 weight:UIFontWeightBold];
		_typeBadgeLabel.textColor = [UIColor whiteColor];
		_typeBadgeLabel.textAlignment = NSTextAlignmentCenter;
		_typeBadgeLabel.layer.cornerRadius = 5.0;
		_typeBadgeLabel.layer.masksToBounds = YES;
		[self.contentView addSubview:_typeBadgeLabel];

		_valueLabel = [[UILabel alloc] init];
		_valueLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_valueLabel.font = [UIFont monospacedSystemFontOfSize:14.0 weight:UIFontWeightSemibold];
		_valueLabel.lineBreakMode = NSLineBreakByTruncatingTail;
		[self.contentView addSubview:_valueLabel];

		_noteLabel = [[UILabel alloc] init];
		_noteLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_noteLabel.font = [UIFont systemFontOfSize:12.0];
		_noteLabel.textColor = [UIColor secondaryLabelColor];
		_noteLabel.lineBreakMode = NSLineBreakByTruncatingTail;
		[self.contentView addSubview:_noteLabel];

		_actionBadgeLabel = [[UILabel alloc] init];
		_actionBadgeLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_actionBadgeLabel.font = [UIFont systemFontOfSize:11.0 weight:UIFontWeightSemibold];
		_actionBadgeLabel.textColor = [UIColor whiteColor];
		_actionBadgeLabel.textAlignment = NSTextAlignmentCenter;
		_actionBadgeLabel.layer.cornerRadius = 5.0;
		_actionBadgeLabel.layer.masksToBounds = YES;
		[self.contentView addSubview:_actionBadgeLabel];

		_enableSwitch = [[UISwitch alloc] init];
		_enableSwitch.translatesAutoresizingMaskIntoConstraints = NO;
		_enableSwitch.transform = CGAffineTransformMakeScale(0.82, 0.82);
		[_enableSwitch addTarget:self action:@selector(switchChanged:) forControlEvents:UIControlEventValueChanged];
		[self.contentView addSubview:_enableSwitch];

		[NSLayoutConstraint activateConstraints:@[
			[_typeBadgeLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:14.0],
			[_typeBadgeLabel.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],
			[_typeBadgeLabel.widthAnchor constraintEqualToConstant:58.0],
			[_typeBadgeLabel.heightAnchor constraintEqualToConstant:22.0],

			[_enableSwitch.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-12.0],
			[_enableSwitch.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],

			[_actionBadgeLabel.trailingAnchor constraintEqualToAnchor:_enableSwitch.leadingAnchor constant:-6.0],
			[_actionBadgeLabel.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],
			[_actionBadgeLabel.widthAnchor constraintEqualToConstant:40.0],
			[_actionBadgeLabel.heightAnchor constraintEqualToConstant:22.0],

			[_valueLabel.topAnchor constraintEqualToAnchor:self.contentView.topAnchor constant:10.0],
			[_valueLabel.leadingAnchor constraintEqualToAnchor:_typeBadgeLabel.trailingAnchor constant:10.0],
			[_valueLabel.trailingAnchor constraintLessThanOrEqualToAnchor:_actionBadgeLabel.leadingAnchor constant:-8.0],

			[_noteLabel.topAnchor constraintEqualToAnchor:_valueLabel.bottomAnchor constant:3.0],
			[_noteLabel.leadingAnchor constraintEqualToAnchor:_valueLabel.leadingAnchor],
			[_noteLabel.trailingAnchor constraintLessThanOrEqualToAnchor:_actionBadgeLabel.leadingAnchor constant:-8.0],
			[_noteLabel.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-10.0],
		]];
	}
	return self;
}

- (void)switchChanged:(UISwitch *)sender {
	if (self.onToggle) {
		self.onToggle(sender.on);
	}
}

- (void)configureWithRule:(SBRoutingRuleModel *)rule index:(NSInteger)idx {
	self.typeBadgeLabel.text = [self displayType:rule.matchType];
	self.typeBadgeLabel.backgroundColor = [self colorForMatchType:rule.matchType];
	self.valueLabel.text = rule.value;
	self.noteLabel.text = rule.note.length > 0 ? rule.note : [NSString stringWithFormat:@"优先级 #%ld · 点击编辑", (long)(idx + 1)];

	if ([rule.action isEqualToString:@"reject"]) {
		self.actionBadgeLabel.text = @"拦截";
		self.actionBadgeLabel.backgroundColor = [UIColor systemRedColor];
	} else if ([rule.action isEqualToString:@"direct"]) {
		self.actionBadgeLabel.text = @"直连";
		self.actionBadgeLabel.backgroundColor = [UIColor systemGreenColor];
	} else {
		self.actionBadgeLabel.text = @"代理";
		self.actionBadgeLabel.backgroundColor = [UIColor systemBlueColor];
	}

	self.enableSwitch.on = rule.enabled;
	self.valueLabel.alpha = rule.enabled ? 1.0 : 0.45;
	self.noteLabel.alpha = rule.enabled ? 1.0 : 0.45;
	self.typeBadgeLabel.alpha = rule.enabled ? 1.0 : 0.5;
	self.actionBadgeLabel.alpha = rule.enabled ? 1.0 : 0.5;
}

- (NSString *)displayType:(NSString *)matchType {
	if ([matchType isEqualToString:@"geosite"]) return @"GEOSITE";
	if ([matchType isEqualToString:@"geoip"]) return @"GEOIP";
	if ([matchType isEqualToString:@"domain_suffix"]) return @"后缀";
	if ([matchType isEqualToString:@"domain_keyword"]) return @"关键词";
	if ([matchType isEqualToString:@"domain"]) return @"精确域";
	if ([matchType isEqualToString:@"domain_regex"]) return @"正则";
	if ([matchType isEqualToString:@"ip_cidr"]) return @"CIDR";
	return matchType.uppercaseString;
}

- (UIColor *)colorForMatchType:(NSString *)matchType {
	if ([matchType isEqualToString:@"geosite"]) return [UIColor systemBlueColor];
	if ([matchType isEqualToString:@"geoip"]) return [UIColor systemPurpleColor];
	if ([matchType isEqualToString:@"ip_cidr"]) return [UIColor systemTealColor];
	return [UIColor systemOrangeColor];
}

@end

#pragma mark - 路由规则主控制器

@interface SBRoutingViewController () <UITableViewDataSource, UITableViewDelegate>
@property (nonatomic, strong) UIView *resourceCard;
@property (nonatomic, strong) UIView *resourceDot;
@property (nonatomic, strong) UILabel *resourceTitleLabel;
@property (nonatomic, strong) UILabel *resourceDetailLabel;
@property (nonatomic, strong) UIButton *updateResourceButton;
@property (nonatomic, strong) UIButton *detailResourceButton;
@property (nonatomic, strong) UIActivityIndicatorView *updateSpinner;

@property (nonatomic, strong) UITableView *tableView;
@property (nonatomic, strong) NSMutableArray<SBRoutingRuleModel *> *rules;
@property (nonatomic, copy) NSArray<SBRulePresetModel *> *presets;
@property (nonatomic, strong) SBRoutingResourceStatusModel *resourceStatus;
@property (nonatomic, assign) BOOL isUpdatingResources;
@end

@implementation SBRoutingViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"路由规则";
	self.view.backgroundColor = [UIColor systemGroupedBackgroundColor];
	_rules = [NSMutableArray array];
	_presets = @[];

	[self setupNavigationBar];
	[self setupUI];
	[self loadRoutingData];
}

- (void)viewWillAppear:(BOOL)animated {
	[super viewWillAppear:animated];
	[self loadRoutingData];
}

- (void)setupNavigationBar {
	UIBarButtonItem *sortItem = [[UIBarButtonItem alloc] initWithTitle:@"排序"
	                                                             style:UIBarButtonItemStylePlain
	                                                            target:self
	                                                            action:@selector(toggleSortTapped)];
	self.navigationItem.leftBarButtonItem = sortItem;

	UIBarButtonItem *addItem = [[UIBarButtonItem alloc] initWithBarButtonSystemItem:UIBarButtonSystemItemAdd
	                                                                         target:self
	                                                                         action:@selector(addRuleTapped)];
	UIBarButtonItem *resetItem = [[UIBarButtonItem alloc] initWithTitle:@"重置"
	                                                              style:UIBarButtonItemStylePlain
	                                                             target:self
	                                                             action:@selector(resetRulesTapped)];
	self.navigationItem.rightBarButtonItems = @[addItem, resetItem];
}

- (void)setupUI {
	UILayoutGuide *safe = self.view.safeAreaLayoutGuide;

	self.resourceCard = [[UIView alloc] init];
	self.resourceCard.translatesAutoresizingMaskIntoConstraints = NO;
	self.resourceCard.backgroundColor = [UIColor secondarySystemGroupedBackgroundColor];
	self.resourceCard.layer.cornerRadius = 14.0;
	[self.view addSubview:self.resourceCard];

	self.resourceDot = [[UIView alloc] init];
	self.resourceDot.translatesAutoresizingMaskIntoConstraints = NO;
	self.resourceDot.layer.cornerRadius = 5.0;
	self.resourceDot.backgroundColor = [UIColor systemGrayColor];
	[self.resourceCard addSubview:self.resourceDot];

	self.resourceTitleLabel = [[UILabel alloc] init];
	self.resourceTitleLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.resourceTitleLabel.font = [UIFont systemFontOfSize:15.5 weight:UIFontWeightSemibold];
	self.resourceTitleLabel.text = @"Loyalsoldier 路由资源";
	[self.resourceCard addSubview:self.resourceTitleLabel];

	self.detailResourceButton = [UIButton buttonWithType:UIButtonTypeSystem];
	self.detailResourceButton.translatesAutoresizingMaskIntoConstraints = NO;
	self.detailResourceButton.titleLabel.font = [UIFont systemFontOfSize:12.5 weight:UIFontWeightMedium];
	[self.detailResourceButton setTitle:@"资源详情" forState:UIControlStateNormal];
	[self.detailResourceButton addTarget:self action:@selector(showResourceDetailTapped) forControlEvents:UIControlEventTouchUpInside];
	[self.resourceCard addSubview:self.detailResourceButton];

	self.resourceDetailLabel = [[UILabel alloc] init];
	self.resourceDetailLabel.translatesAutoresizingMaskIntoConstraints = NO;
	self.resourceDetailLabel.font = [UIFont systemFontOfSize:12.0];
	self.resourceDetailLabel.textColor = [UIColor secondaryLabelColor];
	self.resourceDetailLabel.numberOfLines = 3;
	self.resourceDetailLabel.text = @"正在读取本地路由资源状态...";
	[self.resourceCard addSubview:self.resourceDetailLabel];

	self.updateResourceButton = [UIButton buttonWithType:UIButtonTypeSystem];
	self.updateResourceButton.translatesAutoresizingMaskIntoConstraints = NO;
	self.updateResourceButton.layer.cornerRadius = 9.0;
	self.updateResourceButton.backgroundColor = [UIColor systemBlueColor];
	self.updateResourceButton.titleLabel.font = [UIFont systemFontOfSize:14.5 weight:UIFontWeightSemibold];
	[self.updateResourceButton setTitle:@"更新路由资源 (Loyalsoldier)" forState:UIControlStateNormal];
	[self.updateResourceButton setTitleColor:[UIColor whiteColor] forState:UIControlStateNormal];
	[self.updateResourceButton addTarget:self action:@selector(updateResourcesTapped) forControlEvents:UIControlEventTouchUpInside];
	[self.resourceCard addSubview:self.updateResourceButton];

	self.updateSpinner = [[UIActivityIndicatorView alloc] initWithActivityIndicatorStyle:UIActivityIndicatorViewStyleMedium];
	self.updateSpinner.translatesAutoresizingMaskIntoConstraints = NO;
	self.updateSpinner.color = [UIColor whiteColor];
	self.updateSpinner.hidesWhenStopped = YES;
	[self.updateResourceButton addSubview:self.updateSpinner];

	self.tableView = [[UITableView alloc] initWithFrame:CGRectZero style:UITableViewStyleInsetGrouped];
	self.tableView.translatesAutoresizingMaskIntoConstraints = NO;
	self.tableView.dataSource = self;
	self.tableView.delegate = self;
	self.tableView.rowHeight = UITableViewAutomaticDimension;
	self.tableView.estimatedRowHeight = 56.0;
	[self.tableView registerClass:[SBRuleTableCell class] forCellReuseIdentifier:@"RuleCell"];
	[self.view addSubview:self.tableView];

	[NSLayoutConstraint activateConstraints:@[
		[self.resourceCard.topAnchor constraintEqualToAnchor:safe.topAnchor constant:10.0],
		[self.resourceCard.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14.0],
		[self.resourceCard.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14.0],

		[self.resourceDot.leadingAnchor constraintEqualToAnchor:self.resourceCard.leadingAnchor constant:14.0],
		[self.resourceDot.centerYAnchor constraintEqualToAnchor:self.resourceTitleLabel.centerYAnchor],
		[self.resourceDot.widthAnchor constraintEqualToConstant:10.0],
		[self.resourceDot.heightAnchor constraintEqualToConstant:10.0],

		[self.resourceTitleLabel.topAnchor constraintEqualToAnchor:self.resourceCard.topAnchor constant:12.0],
		[self.resourceTitleLabel.leadingAnchor constraintEqualToAnchor:self.resourceDot.trailingAnchor constant:8.0],
		[self.resourceTitleLabel.trailingAnchor constraintLessThanOrEqualToAnchor:self.detailResourceButton.leadingAnchor constant:-8.0],

		[self.detailResourceButton.centerYAnchor constraintEqualToAnchor:self.resourceTitleLabel.centerYAnchor],
		[self.detailResourceButton.trailingAnchor constraintEqualToAnchor:self.resourceCard.trailingAnchor constant:-14.0],

		[self.resourceDetailLabel.topAnchor constraintEqualToAnchor:self.resourceTitleLabel.bottomAnchor constant:5.0],
		[self.resourceDetailLabel.leadingAnchor constraintEqualToAnchor:self.resourceCard.leadingAnchor constant:14.0],
		[self.resourceDetailLabel.trailingAnchor constraintEqualToAnchor:self.resourceCard.trailingAnchor constant:-14.0],

		[self.updateResourceButton.topAnchor constraintEqualToAnchor:self.resourceDetailLabel.bottomAnchor constant:10.0],
		[self.updateResourceButton.leadingAnchor constraintEqualToAnchor:self.resourceCard.leadingAnchor constant:14.0],
		[self.updateResourceButton.trailingAnchor constraintEqualToAnchor:self.resourceCard.trailingAnchor constant:-14.0],
		[self.updateResourceButton.heightAnchor constraintEqualToConstant:38.0],
		[self.updateResourceButton.bottomAnchor constraintEqualToAnchor:self.resourceCard.bottomAnchor constant:-12.0],

		[self.updateSpinner.trailingAnchor constraintEqualToAnchor:self.updateResourceButton.trailingAnchor constant:-12.0],
		[self.updateSpinner.centerYAnchor constraintEqualToAnchor:self.updateResourceButton.centerYAnchor],

		[self.tableView.topAnchor constraintEqualToAnchor:self.resourceCard.bottomAnchor constant:6.0],
		[self.tableView.leadingAnchor constraintEqualToAnchor:self.view.leadingAnchor],
		[self.tableView.trailingAnchor constraintEqualToAnchor:self.view.trailingAnchor],
		[self.tableView.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor],
	]];
}

- (void)loadRoutingData {
	[[SBDaemonClient sharedClient] fetchRoutingWithCompletion:^(NSArray<SBRoutingRuleModel *> * _Nullable rules, NSArray<SBRulePresetModel *> * _Nullable presets, SBRoutingResourceStatusModel * _Nullable resources, SBProfileStateModel * _Nullable state, NSError * _Nullable error) {
		if (error) {
			self.resourceDot.backgroundColor = [UIColor systemRedColor];
			self.resourceDetailLabel.text = error.localizedDescription;
			return;
		}
		if (rules) {
			self.rules = [rules mutableCopy];
			[self.tableView reloadData];
		}
		if (presets) {
			self.presets = presets;
		}
		if (resources) {
			self.resourceStatus = resources;
			[self applyResourceStatus:resources];
		}
	}];
}

- (void)applyResourceStatus:(SBRoutingResourceStatusModel *)res {
	self.resourceStatus = res;
	if (res.lastError.length > 0 && !res.ready) {
		self.resourceDot.backgroundColor = [UIColor systemRedColor];
		self.resourceDetailLabel.textColor = [UIColor systemRedColor];
		self.resourceDetailLabel.text = [NSString stringWithFormat:@"更新出错: %@", res.lastError];
	} else if (res.ready) {
		self.resourceDot.backgroundColor = [UIColor systemGreenColor];
		self.resourceDetailLabel.textColor = [UIColor secondaryLabelColor];
		self.resourceDetailLabel.text = [NSString stringWithFormat:@"已就绪 · 更新: %@\n已加载 %lu 个 .srs 规则集 (共 %lld KB) · 来源: %@",
			res.updatedAt.length > 0 ? res.updatedAt : @"本地缓存",
			(unsigned long)res.compiledSets.count,
			(long long)(res.totalSRSBytes / 1024),
			res.source];
	} else if (res.missingSets.count > 0) {
		self.resourceDot.backgroundColor = [UIColor systemOrangeColor];
		self.resourceDetailLabel.textColor = [UIColor systemOrangeColor];
		self.resourceDetailLabel.text = [NSString stringWithFormat:@"待更新 · 缺少本地规则集: %@\n请点击下方按钮从 Loyalsoldier 下载并编译 .srs",
			[res.missingSets componentsJoinedByString:@", "]];
	} else {
		self.resourceDot.backgroundColor = [UIColor systemOrangeColor];
		self.resourceDetailLabel.textColor = [UIColor secondaryLabelColor];
		self.resourceDetailLabel.text = @"尚未下载 Loyalsoldier 路由资源\n当前“规则”模式使用基础直连后缀兜底，建议点击下方更新";
	}
}

- (void)updateResourcesTapped {
	if (self.isUpdatingResources) {
		return;
	}
	self.isUpdatingResources = YES;
	self.updateResourceButton.enabled = NO;
	self.updateResourceButton.alpha = 0.72;
	[self.updateResourceButton setTitle:@"正在拉取 Loyalsoldier 资源..." forState:UIControlStateNormal];
	[self.updateSpinner startAnimating];

	[[SBDaemonClient sharedClient] updateRoutingResourcesWithCompletion:^(SBRoutingResourceStatusModel * _Nullable resources, SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error) {
		self.isUpdatingResources = NO;
		self.updateResourceButton.enabled = YES;
		self.updateResourceButton.alpha = 1.0;
		[self.updateResourceButton setTitle:@"更新路由资源 (Loyalsoldier)" forState:UIControlStateNormal];
		[self.updateSpinner stopAnimating];

		if (resources) {
			[self applyResourceStatus:resources];
		}
		if (error) {
			[self showAlertTitle:@"更新路由资源失败" message:error.localizedDescription];
			return;
		}
		[self showToast:[NSString stringWithFormat:@"路由资源更新完成 (%lu 个 .srs)", (unsigned long)resources.compiledSets.count]];
	}];
}

- (void)showResourceDetailTapped {
	SBRoutingResourceStatusModel *res = self.resourceStatus;
	if (!res) {
		return;
	}
	NSMutableString *msg = [NSMutableString stringWithFormat:@"来源: %@\n更新: %@\ngeosite.dat: %@\ngeoip.dat: %@\n",
		res.source ?: @"Loyalsoldier",
		res.updatedAt.length > 0 ? res.updatedAt : @"未更新",
		res.geositeCached ? [NSString stringWithFormat:@"%.2f MB", res.geositeBytes / (1024.0 * 1024.0)] : @"未缓存",
		res.geoipCached ? [NSString stringWithFormat:@"%.2f MB", res.geoipBytes / (1024.0 * 1024.0)] : @"按需直接拉取 .srs"];

	if (res.compiledSets.count > 0) {
		[msg appendString:@"\n已编译 .srs 规则集:"];
		for (NSDictionary *d in res.compiledSets) {
			NSString *tag = [d[@"tag"] isKindOfClass:[NSString class]] ? d[@"tag"] : @"";
			long long sz = [d[@"size_bytes"] longLongValue];
			[msg appendFormat:@"\n· %@.srs (%lld KB)", tag, MAX(1LL, sz / 1024)];
		}
	}
	[self showAlertTitle:@"Loyalsoldier 资源明细" message:msg];
}

- (void)toggleSortTapped {
	BOOL nextEditing = !self.tableView.editing;
	[self.tableView setEditing:nextEditing animated:YES];
	self.navigationItem.leftBarButtonItem.title = nextEditing ? @"完成" : @"排序";
}

- (void)addRuleTapped {
	SBRuleEditorViewController *editor = [[SBRuleEditorViewController alloc] init];
	editor.presets = self.presets;
	__weak typeof(self) weakSelf = self;
	editor.onSave = ^(SBRoutingRuleModel * _Nonnull newRule) {
		NSMutableArray<SBRoutingRuleModel *> *candidate = [weakSelf.rules mutableCopy];
		// 新增规则默认放在顶部更高优先级（但在用户调整顺序时也自由移动），或插在首位
		[candidate insertObject:newRule atIndex:0];
		[weakSelf persistRules:candidate reset:NO];
	};
	UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:editor];
	[self presentViewController:nav animated:YES completion:nil];
}

- (void)resetRulesTapped {
	UIAlertController *confirm = [UIAlertController alertControllerWithTitle:@"恢复默认路由规则？"
	                                                                 message:@"将恢复默认 Loyalsoldier 广告拦截、国内直连与海外代理规则列表。"
	                                                          preferredStyle:UIAlertControllerStyleAlert];
	[confirm addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	[confirm addAction:[UIAlertAction actionWithTitle:@"恢复默认" style:UIAlertActionStyleDestructive handler:^(UIAlertAction * _Nonnull action) {
		[self persistRules:@[] reset:YES];
	}]];
	[self presentViewController:confirm animated:YES completion:nil];
}

- (void)persistRules:(NSArray<SBRoutingRuleModel *> *)candidateRules reset:(BOOL)reset {
	[[SBDaemonClient sharedClient] saveRoutingRules:candidateRules reset:reset restartIfRunning:YES completion:^(NSArray<SBRoutingRuleModel *> * _Nullable rules, SBRoutingResourceStatusModel * _Nullable resources, SBProfileStateModel * _Nullable state, SBStatusModel * _Nullable status, NSError * _Nullable error) {
		if (rules) {
			self.rules = [rules mutableCopy];
			[self.tableView reloadData];
		}
		if (resources) {
			[self applyResourceStatus:resources];
		}
		if (error) {
			[self showAlertTitle:@"保存规则失败" message:error.localizedDescription];
		}
	}];
}

#pragma mark - UITableViewDataSource & Delegate

- (NSInteger)tableView:(UITableView *)tableView numberOfRowsInSection:(NSInteger)section {
	return self.rules.count;
}

- (NSString *)tableView:(UITableView *)tableView titleForHeaderInSection:(NSInteger)section {
	return @"规则模式导流顺序（从上至下优先匹配 · 其余走 proxy）";
}

- (UITableViewCell *)tableView:(UITableView *)tableView cellForRowAtIndexPath:(NSIndexPath *)indexPath {
	SBRuleTableCell *cell = [tableView dequeueReusableCellWithIdentifier:@"RuleCell" forIndexPath:indexPath];
	SBRoutingRuleModel *rule = self.rules[indexPath.row];
	[cell configureWithRule:rule index:indexPath.row];
	__weak typeof(self) weakSelf = self;
	__weak typeof(rule) weakRule = rule;
	cell.onToggle = ^(BOOL enabled) {
		weakRule.enabled = enabled;
		[weakSelf persistRules:weakSelf.rules reset:NO];
	};
	return cell;
}

- (void)tableView:(UITableView *)tableView didSelectRowAtIndexPath:(NSIndexPath *)indexPath {
	[tableView deselectRowAtIndexPath:indexPath animated:YES];
	if (tableView.editing) {
		return;
	}
	SBRoutingRuleModel *rule = self.rules[indexPath.row];
	SBRuleEditorViewController *editor = [[SBRuleEditorViewController alloc] init];
	editor.existingRule = rule;
	editor.presets = self.presets;
	__weak typeof(self) weakSelf = self;
	editor.onSave = ^(SBRoutingRuleModel * _Nonnull updated) {
		NSMutableArray<SBRoutingRuleModel *> *candidate = [weakSelf.rules mutableCopy];
		if ((NSUInteger)indexPath.row < candidate.count) {
			candidate[indexPath.row] = updated;
			[weakSelf persistRules:candidate reset:NO];
		}
	};
	UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:editor];
	[self presentViewController:nav animated:YES completion:nil];
}

- (BOOL)tableView:(UITableView *)tableView canMoveRowAtIndexPath:(NSIndexPath *)indexPath {
	return YES;
}

- (void)tableView:(UITableView *)tableView moveRowAtIndexPath:(NSIndexPath *)sourceIndexPath toIndexPath:(NSIndexPath *)destinationIndexPath {
	if (sourceIndexPath.row == destinationIndexPath.row) {
		return;
	}
	SBRoutingRuleModel *moved = self.rules[sourceIndexPath.row];
	[self.rules removeObjectAtIndex:sourceIndexPath.row];
	[self.rules insertObject:moved atIndex:destinationIndexPath.row];
	[self persistRules:self.rules reset:NO];
}

- (UISwipeActionsConfiguration *)tableView:(UITableView *)tableView trailingSwipeActionsConfigurationForRowAtIndexPath:(NSIndexPath *)indexPath {
	UIContextualAction *deleteAction = [UIContextualAction contextualActionWithStyle:UIContextualActionStyleDestructive
	                                                                           title:@"删除"
	                                                                         handler:^(UIContextualAction * _Nonnull action, UIView * _Nonnull sourceView, void (^ _Nonnull completionHandler)(BOOL)) {
		NSMutableArray<SBRoutingRuleModel *> *candidate = [self.rules mutableCopy];
		[candidate removeObjectAtIndex:indexPath.row];
		[self persistRules:candidate reset:NO];
		completionHandler(YES);
	}];
	return [UISwipeActionsConfiguration configurationWithActions:@[deleteAction]];
}

- (void)showToast:(NSString *)message {
	UIAlertController *toast = [UIAlertController alertControllerWithTitle:nil message:message preferredStyle:UIAlertControllerStyleAlert];
	[self presentViewController:toast animated:YES completion:^{
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.1 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
			[toast dismissViewControllerAnimated:YES completion:nil];
		});
	}];
}

- (void)showAlertTitle:(NSString *)title message:(NSString *)message {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:title message:message preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
	[self presentViewController:alert animated:YES completion:nil];
}

@end
