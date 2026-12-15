#import "SBNodeFormViewController.h"
#import "SBDaemonClient.h"
#import "SBFormOptionPickerViewController.h"
#import "SBModels.h"
#import "SBNodeFormCells.h"
#import "SBNodeFormModels.h"
#import "SBNodeFormSchema.h"

static NSString *const kSBFormTextCellID = @"SBFormTextCell";
static NSString *const kSBFormToggleCellID = @"SBFormToggleCell";
static NSString *const kSBFormSelectCellID = @"SBFormSelectCell";
static NSString *const kSBFormMultilineCellID = @"SBFormMultilineCell";
static NSString *const kSBFormInfoCellID = @"SBFormInfoCell";
static NSString *const kSBFormDeleteCellID = @"SBFormDeleteCell";

@implementation SBNodeFormViewController {
	SBNodeFormProtocol *_protocol;
	NSString *_nodeID;
	NSMutableDictionary<NSString *, id> *_values;
	NSArray<SBNodeFormSection *> *_baseSections;
	NSArray<SBNodeFormSection *> *_visibleSections;
	UIActivityIndicatorView *_loadingIndicator;
	BOOL _loading;
	BOOL _saving;
	NSString *_fieldErrorKey;
}

- (instancetype)initWithProtocol:(SBNodeFormProtocol *)protocol {
	return [self initWithProtocol:protocol nodeID:nil];
}

- (instancetype)initWithProtocol:(SBNodeFormProtocol *)protocol nodeID:(NSString *)nodeID {
	self = [super initWithStyle:UITableViewStyleInsetGrouped];
	if (self) {
		_protocol = protocol;
		_nodeID = [nodeID copy];
		_values = [NSMutableDictionary dictionary];
		[self buildBaseSections];
		[self applyDefaultValues];
	}
	return self;
}

- (void)buildBaseSections {
	SBNodeFormField *name = [SBNodeFormField textFieldWithKey:@"name"
	                                                    title:@"名称"
	                                              placeholder:@"留空自动命名"
	                                               defaultVal:@""
	                                                 required:NO];
	SBNodeFormField *server = [SBNodeFormField textFieldWithKey:@"server"
	                                                     title:@"服务器"
	                                               placeholder:@"域名或 IP"
	                                                defaultVal:@""
	                                                  required:YES];
	SBNodeFormField *port = [SBNodeFormField numberFieldWithKey:@"port"
	                                                     title:@"端口"
	                                               placeholder:@"1-65535"
	                                                defaultVal:[NSString stringWithFormat:@"%ld", (long)_protocol.defaultPort]
	                                                  required:YES];
	SBNodeFormSection *common = [SBNodeFormSection sectionWithTitle:@"服务器"
	                                                         footer:[NSString stringWithFormat:@"协议：%@。保存前会由守护进程校验 sing-box 配置。", _protocol.title]
	                                                         fields:@[name, server, port]];

	NSMutableArray<SBNodeFormSection *> *sections = [NSMutableArray arrayWithObject:common];
	[sections addObjectsFromArray:_protocol.sections];
	if (_nodeID.length > 0) {
		SBNodeFormField *deleteField = [SBNodeFormField infoFieldWithText:@"删除节点"];
		deleteField.key = @"__delete__";
		[sections addObject:[SBNodeFormSection sectionWithTitle:nil footer:nil fields:@[deleteField]]];
	}
	_baseSections = sections;
}

- (void)applyDefaultValues {
	for (SBNodeFormSection *section in _baseSections) {
		for (SBNodeFormField *field in section.fields) {
			if (field.kind == SBNodeFormFieldKindInfo) {
				continue;
			}
			id value = field.defaultValue;
			if (value == nil) {
				value = field.kind == SBNodeFormFieldKindToggle ? @NO : @"";
			}
			_values[field.key] = value;
		}
	}
}

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = [NSString stringWithFormat:@"%@ %@", _nodeID.length > 0 ? @"编辑" : @"添加", _protocol.title];
	self.view.backgroundColor = [UIColor systemGroupedBackgroundColor];
	self.tableView.backgroundColor = [UIColor systemGroupedBackgroundColor];
	self.tableView.keyboardDismissMode = UIScrollViewKeyboardDismissModeInteractive;
	self.tableView.estimatedRowHeight = 48.0;
	self.tableView.rowHeight = UITableViewAutomaticDimension;

	[self.tableView registerClass:[SBFormTextCell class] forCellReuseIdentifier:kSBFormTextCellID];
	[self.tableView registerClass:[SBFormToggleCell class] forCellReuseIdentifier:kSBFormToggleCellID];
	[self.tableView registerClass:[SBFormSelectCell class] forCellReuseIdentifier:kSBFormSelectCellID];
	[self.tableView registerClass:[SBFormMultilineCell class] forCellReuseIdentifier:kSBFormMultilineCellID];
	[self.tableView registerClass:[SBFormInfoCell class] forCellReuseIdentifier:kSBFormInfoCellID];
	[self.tableView registerClass:[UITableViewCell class] forCellReuseIdentifier:kSBFormDeleteCellID];

	if (_nodeID.length == 0 && self.navigationController.viewControllers.count > 1) {
		// 新建节点由协议选择页 push 进入：左上角返回上一级，退出整个流程使用选择页的取消。
		self.navigationItem.leftBarButtonItem = [[UIBarButtonItem alloc] initWithTitle:@"返回"
	                                                                         style:UIBarButtonItemStylePlain
	                                                                        target:self
	                                                                        action:@selector(backTapped)];
	} else {
		self.navigationItem.leftBarButtonItem = [[UIBarButtonItem alloc] initWithTitle:@"取消"
	                                                                         style:UIBarButtonItemStylePlain
	                                                                        target:self
	                                                                        action:@selector(cancelTapped)];
	}
	self.navigationItem.rightBarButtonItem = [[UIBarButtonItem alloc] initWithTitle:@"保存"
	                                                                          style:UIBarButtonItemStyleDone
	                                                                         target:self
	                                                                         action:@selector(saveTapped)];

	UITapGestureRecognizer *tap = [[UITapGestureRecognizer alloc] initWithTarget:self action:@selector(dismissKeyboard)];
	tap.cancelsTouchesInView = NO;
	[self.tableView addGestureRecognizer:tap];

	[[NSNotificationCenter defaultCenter] addObserver:self
	                                         selector:@selector(keyboardWillChangeFrame:)
	                                             name:UIKeyboardWillChangeFrameNotification
	                                           object:nil];

	_loadingIndicator = [[UIActivityIndicatorView alloc] initWithActivityIndicatorStyle:UIActivityIndicatorViewStyleMedium];
	_loadingIndicator.translatesAutoresizingMaskIntoConstraints = NO;
	_loadingIndicator.hidesWhenStopped = YES;
	[self.view addSubview:_loadingIndicator];
	[NSLayoutConstraint activateConstraints:@[
		[_loadingIndicator.centerXAnchor constraintEqualToAnchor:self.view.centerXAnchor],
		[_loadingIndicator.centerYAnchor constraintEqualToAnchor:self.view.centerYAnchor],
	]];

	if (_nodeID.length > 0) {
		self.tableView.hidden = YES;
		[_loadingIndicator startAnimating];
		_loading = YES;
		[self loadDetail];
	} else {
		[self rebuildVisibleSections];
	}
}

- (void)dealloc {
	[[NSNotificationCenter defaultCenter] removeObserver:self];
}

- (void)loadDetail {
	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] fetchManualNodeDetailWithID:_nodeID completion:^(SBNodeModel * _Nullable node, NSDictionary * _Nullable fields, BOOL editable, NSArray<NSString *> * _Nullable unsupportedFields, NSError * _Nullable error) {
		__strong typeof(weakSelf) self = weakSelf;
		if (!self) {
			return;
		}
		self->_loading = NO;
		[self->_loadingIndicator stopAnimating];
		if (error || !node) {
			[self showAlertWithTitle:@"无法加载节点" message:error.localizedDescription ?: @"节点不存在" completion:^{
				[self dismissForm];
			}];
			return;
		}
		if (!editable) {
			NSString *detail = unsupportedFields.count > 0
				? [NSString stringWithFormat:@"该节点包含手动表单不支持的字段：%@，为避免丢失配置无法编辑。", [unsupportedFields componentsJoinedByString:@"、"]]
				: @"该节点包含手动表单不支持的字段，为避免丢失配置无法编辑。";
			[self showAlertWithTitle:@"无法编辑节点" message:detail completion:^{
				[self dismissForm];
			}];
			return;
		}
		[fields enumerateKeysAndObjectsUsingBlock:^(id key, id value, BOOL *stop) {
			if ([key isKindOfClass:[NSString class]] && value && ![value isKindOfClass:[NSNull class]]) {
				self->_values[key] = value;
			}
		}];
		[self->_values setObject:node.name ?: @"" forKey:@"name"];
		[self->_values setObject:node.server ?: @"" forKey:@"server"];
		[self->_values setObject:[NSString stringWithFormat:@"%ld", (long)node.port] forKey:@"port"];
		self.tableView.hidden = NO;
		[self rebuildVisibleSections];
	}];
}

- (void)rebuildVisibleSections {
	NSMutableArray<SBNodeFormSection *> *visible = [NSMutableArray array];
	for (SBNodeFormSection *section in _baseSections) {
		NSMutableArray<SBNodeFormField *> *fields = [NSMutableArray array];
		for (SBNodeFormField *field in section.fields) {
			if (field.visibleWhen == nil || field.visibleWhen(_values)) {
				[fields addObject:field];
			}
		}
		if (fields.count > 0) {
			[visible addObject:[SBNodeFormSection sectionWithTitle:section.title footer:section.footer fields:fields]];
		}
	}
	_visibleSections = visible;
	[self.tableView reloadData];
}

- (void)dismissKeyboard {
	[self.view endEditing:YES];
}

- (void)keyboardWillChangeFrame:(NSNotification *)note {
	CGRect frame = [note.userInfo[UIKeyboardFrameEndUserInfoKey] CGRectValue];
	CGRect converted = [self.view convertRect:frame fromView:nil];
	CGFloat overlap = MAX(0.0, CGRectGetMaxY(self.view.bounds) - CGRectGetMinY(converted));
	UIEdgeInsets inset = self.tableView.contentInset;
	inset.bottom = overlap;
	self.tableView.contentInset = inset;
	self.tableView.scrollIndicatorInsets = inset;
}

- (NSString *)stringForValue:(id)value {
	if ([value isKindOfClass:[NSString class]]) {
		return value;
	}
	if ([value isKindOfClass:[NSNumber class]]) {
		return [(NSNumber *)value stringValue];
	}
	return @"";
}

- (NSString *)optionTitleForField:(SBNodeFormField *)field value:(id)value {
	NSString *stringValue = [self stringForValue:value];
	for (SBNodeFormOption *option in field.options) {
		if ([option.value isEqualToString:stringValue]) {
			return option.title;
		}
	}
	return stringValue;
}

- (NSInteger)numberOfSectionsInTableView:(UITableView *)tableView {
	return (NSInteger)_visibleSections.count;
}

- (NSInteger)tableView:(UITableView *)tableView numberOfRowsInSection:(NSInteger)section {
	return (NSInteger)_visibleSections[section].fields.count;
}

- (NSString *)tableView:(UITableView *)tableView titleForHeaderInSection:(NSInteger)section {
	return _visibleSections[section].title;
}

- (NSString *)tableView:(UITableView *)tableView titleForFooterInSection:(NSInteger)section {
	return _visibleSections[section].footer;
}

- (UITableViewCell *)tableView:(UITableView *)tableView cellForRowAtIndexPath:(NSIndexPath *)indexPath {
	SBNodeFormField *field = _visibleSections[indexPath.section].fields[indexPath.row];
	if ([field.key isEqualToString:@"__delete__"]) {
		UITableViewCell *cell = [tableView dequeueReusableCellWithIdentifier:kSBFormDeleteCellID forIndexPath:indexPath];
		cell.textLabel.text = field.title;
		cell.textLabel.textColor = [UIColor systemRedColor];
		cell.textLabel.textAlignment = NSTextAlignmentCenter;
		cell.accessoryType = UITableViewCellAccessoryNone;
		cell.selectionStyle = UITableViewCellSelectionStyleDefault;
		return cell;
	}

	__weak typeof(self) weakSelf = self;
	NSString *key = field.key;

	switch (field.kind) {
		case SBNodeFormFieldKindText:
		case SBNodeFormFieldKindSecret:
		case SBNodeFormFieldKindNumber: {
			SBFormTextCell *cell = [tableView dequeueReusableCellWithIdentifier:kSBFormTextCellID forIndexPath:indexPath];
			[cell configureWithTitle:field.title
			                   value:[self stringForValue:_values[key]]
			             placeholder:field.placeholder ?: @""
			                  secure:field.kind == SBNodeFormFieldKindSecret
			                  number:field.kind == SBNodeFormFieldKindNumber];
			[cell setErrorHighlight:[key isEqualToString:_fieldErrorKey]];
			cell.onTextChanged = ^(NSString *text) {
				__strong typeof(weakSelf) strongSelf = weakSelf;
				strongSelf->_values[key] = text ?: @"";
			};
			return cell;
		}
		case SBNodeFormFieldKindToggle: {
			SBFormToggleCell *cell = [tableView dequeueReusableCellWithIdentifier:kSBFormToggleCellID forIndexPath:indexPath];
			[cell configureWithTitle:field.title on:[_values[key] boolValue]];
			cell.onToggleChanged = ^(BOOL on) {
				__strong typeof(weakSelf) strongSelf = weakSelf;
				strongSelf->_values[key] = @(on);
				dispatch_async(dispatch_get_main_queue(), ^{
					[strongSelf rebuildVisibleSections];
				});
			};
			return cell;
		}
		case SBNodeFormFieldKindSelect: {
			SBFormSelectCell *cell = [tableView dequeueReusableCellWithIdentifier:kSBFormSelectCellID forIndexPath:indexPath];
			[cell configureWithTitle:field.title valueText:[self optionTitleForField:field value:_values[key]]];
			return cell;
		}
		case SBNodeFormFieldKindMultiline: {
			SBFormMultilineCell *cell = [tableView dequeueReusableCellWithIdentifier:kSBFormMultilineCellID forIndexPath:indexPath];
			[cell configureWithTitle:field.title value:[self stringForValue:_values[key]] placeholder:field.placeholder ?: @""];
			cell.onTextChanged = ^(NSString *text) {
				__strong typeof(weakSelf) strongSelf = weakSelf;
				strongSelf->_values[key] = text ?: @"";
			};
			return cell;
		}
		case SBNodeFormFieldKindInfo: {
			SBFormInfoCell *cell = [tableView dequeueReusableCellWithIdentifier:kSBFormInfoCellID forIndexPath:indexPath];
			[cell configureWithText:field.title];
			return cell;
		}
	}
	return [[UITableViewCell alloc] initWithStyle:UITableViewCellStyleDefault reuseIdentifier:nil];
}

- (void)tableView:(UITableView *)tableView didSelectRowAtIndexPath:(NSIndexPath *)indexPath {
	[tableView deselectRowAtIndexPath:indexPath animated:YES];
	SBNodeFormField *field = _visibleSections[indexPath.section].fields[indexPath.row];
	if ([field.key isEqualToString:@"__delete__"]) {
		[self confirmDelete];
		return;
	}
	if (field.kind != SBNodeFormFieldKindSelect) {
		return;
	}
	__weak typeof(self) weakSelf = self;
	NSString *current = [self stringForValue:_values[field.key]];
	SBFormOptionPickerViewController *picker = [[SBFormOptionPickerViewController alloc]
		initWithTitle:field.title
		      options:field.options
		selectedValue:current
		     onSelect:^(NSString *value) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		strongSelf->_values[field.key] = value ?: @"";
		[strongSelf rebuildVisibleSections];
	}];
	[self.navigationController pushViewController:picker animated:YES];
}

- (SBNodeFormField *)fieldForKey:(NSString *)key {
	for (SBNodeFormSection *section in _visibleSections) {
		for (SBNodeFormField *field in section.fields) {
			if ([field.key isEqualToString:key]) {
				return field;
			}
		}
	}
	return nil;
}

- (BOOL)validateValues:(NSString * _Nullable * _Nullable)errorKey message:(NSString * _Nullable * _Nullable)message {
	NSString *server = [[self stringForValue:_values[@"server"]] stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	if (server.length == 0) {
		if (errorKey) *errorKey = @"server";
		if (message) *message = @"服务器地址不能为空";
		return NO;
	}
	NSString *portText = [[self stringForValue:_values[@"port"]] stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	NSInteger port = portText.integerValue;
	if (port < 1 || port > 65535) {
		if (errorKey) *errorKey = @"port";
		if (message) *message = @"端口必须在 1-65535 之间";
		return NO;
	}
	for (SBNodeFormSection *section in _visibleSections) {
		for (SBNodeFormField *field in section.fields) {
			if (field.kind == SBNodeFormFieldKindInfo || !field.required) {
				continue;
			}
			NSString *value = [[self stringForValue:_values[field.key]] stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
			if (value.length == 0) {
				if (errorKey) *errorKey = field.key;
				if (message) *message = [NSString stringWithFormat:@"%@不能为空", field.title];
				return NO;
			}
		}
	}
	return YES;
}

- (NSDictionary *)collectFields {
	NSMutableDictionary *fields = [NSMutableDictionary dictionary];
	for (SBNodeFormSection *section in _visibleSections) {
		for (SBNodeFormField *field in section.fields) {
			if (field.kind == SBNodeFormFieldKindInfo || [field.key isEqualToString:@"name"] ||
			    [field.key isEqualToString:@"server"] || [field.key isEqualToString:@"port"]) {
				continue;
			}
			id raw = _values[field.key];
			switch (field.kind) {
				case SBNodeFormFieldKindToggle:
					fields[field.key] = @([raw boolValue]);
					break;
				case SBNodeFormFieldKindNumber: {
					NSString *text = [[self stringForValue:raw] stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
					if (text.length > 0) {
						fields[field.key] = @([text longLongValue]);
					}
					break;
				}
				case SBNodeFormFieldKindText:
				case SBNodeFormFieldKindMultiline: {
					NSString *text = [[self stringForValue:raw] stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
					if (text.length > 0) {
						fields[field.key] = text;
					}
					break;
				}
				case SBNodeFormFieldKindSecret: {
					NSString *text = [self stringForValue:raw];
					if (text.length > 0) {
						fields[field.key] = text;
					}
					break;
				}
				case SBNodeFormFieldKindSelect: {
					NSString *text = [self stringForValue:raw];
					if (text.length > 0) {
						fields[field.key] = text;
					}
					break;
				}
				case SBNodeFormFieldKindInfo:
					break;
			}
		}
	}
	return fields;
}

- (void)saveTapped {
	if (_saving || _loading) {
		return;
	}
	[self dismissKeyboard];
	NSString *errorKey = nil;
	NSString *message = nil;
	if (![self validateValues:&errorKey message:&message]) {
		[self showFieldError:errorKey message:message];
		return;
	}
	_saving = YES;
	self.navigationItem.rightBarButtonItem.enabled = NO;
	self.navigationItem.rightBarButtonItem.title = @"保存中…";

	NSString *name = [[self stringForValue:_values[@"name"]] stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	NSString *server = [[self stringForValue:_values[@"server"]] stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
	NSInteger port = [[self stringForValue:_values[@"port"]] integerValue];
	NSDictionary *fields = [self collectFields];

	__weak typeof(self) weakSelf = self;
	[[SBDaemonClient sharedClient] saveManualNodeWithID:_nodeID
	                                               type:_protocol.type
	                                               name:name
	                                             server:server
	                                               port:port
	                                             fields:fields
	                                         completion:^(SBProfileStateModel * _Nullable state, BOOL saved, BOOL restarted, NSString * _Nullable warning, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (!strongSelf) {
			return;
		}
		strongSelf->_saving = NO;
		strongSelf.navigationItem.rightBarButtonItem.enabled = YES;
		strongSelf.navigationItem.rightBarButtonItem.title = @"保存";
		if (saved) {
			NSString *notice = warning.length > 0 ? warning : nil;
			if (notice.length > 0) {
				[strongSelf showAlertWithTitle:@"已保存" message:notice completion:^{
					[strongSelf finishSaved];
				}];
			} else {
				[strongSelf finishSaved];
			}
			return;
		}
		NSString *key = [error.userInfo[SBDaemonErrorFieldKey] isKindOfClass:[NSString class]] ? error.userInfo[SBDaemonErrorFieldKey] : nil;
		[strongSelf showFieldError:key message:error.localizedDescription ?: @"保存失败"];
	}];
}

- (void)finishSaved {
	if (self.onSaved) {
		self.onSaved();
	}
	[self dismissForm];
}

- (void)dismissForm {
	UINavigationController *nav = self.navigationController;
	if (nav.presentingViewController) {
		[nav dismissViewControllerAnimated:YES completion:nil];
	} else {
		[self dismissViewControllerAnimated:YES completion:nil];
	}
}

- (void)backTapped {
	[self.navigationController popViewControllerAnimated:YES];
}

- (void)cancelTapped {
	[self dismissForm];
}

- (void)confirmDelete {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:@"删除节点"
	                                                               message:@"删除后不可恢复；若它是当前选中且代理正在运行，会先停止代理。"
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"删除" style:UIAlertActionStyleDestructive handler:^(UIAlertAction * _Nonnull action) {
		__weak typeof(self) weakSelf = self;
		[[SBDaemonClient sharedClient] deleteNodeWithID:self->_nodeID completion:^(SBProfileStateModel * _Nullable state, NSError * _Nullable error) {
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (!strongSelf) {
				return;
			}
			if (error) {
				[strongSelf showAlertWithTitle:@"删除失败" message:error.localizedDescription completion:nil];
				return;
			}
			[strongSelf finishSaved];
		}];
	}]];
	[alert addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	[self presentViewController:alert animated:YES completion:nil];
}

- (void)showFieldError:(NSString *)key message:(NSString *)message {
	NSString *title = @"配置错误";
	SBNodeFormField *field = key.length > 0 ? [self fieldForKey:key] : nil;
	if (field) {
		title = field.title;
	}
	_fieldErrorKey = key;
	[self rebuildVisibleSections];
	[self scrollToFieldKey:key];
	NSString *alertMessage = title.length > 0 ? [NSString stringWithFormat:@"「%@」%@", title, message] : message;
	[self showAlertWithTitle:@"无法保存" message:alertMessage completion:nil];
}

- (void)scrollToFieldKey:(NSString *)key {
	if (key.length == 0) {
		return;
	}
	NSInteger sectionIndex = NSNotFound;
	NSInteger rowIndex = NSNotFound;
	for (NSUInteger s = 0; s < _visibleSections.count; s++) {
		NSArray<SBNodeFormField *> *fields = _visibleSections[s].fields;
		for (NSUInteger r = 0; r < fields.count; r++) {
			if ([fields[r].key isEqualToString:key]) {
				sectionIndex = (NSInteger)s;
				rowIndex = (NSInteger)r;
				break;
			}
		}
		if (sectionIndex != NSNotFound) {
			break;
		}
	}
	if (sectionIndex == NSNotFound || rowIndex == NSNotFound) {
		return;
	}
	dispatch_async(dispatch_get_main_queue(), ^{
		NSIndexPath *indexPath = [NSIndexPath indexPathForRow:rowIndex inSection:sectionIndex];
		[self.tableView scrollToRowAtIndexPath:indexPath atScrollPosition:UITableViewScrollPositionMiddle animated:YES];
	});
}

- (void)showAlertWithTitle:(NSString *)title message:(NSString *)message completion:(void (^ _Nullable)(void))completion {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:title
	                                                               message:message
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:^(UIAlertAction * _Nonnull action) {
		if (completion) {
			completion();
		}
	}]];
	[self presentViewController:alert animated:YES completion:nil];
}

@end
