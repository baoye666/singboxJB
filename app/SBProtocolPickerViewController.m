#import "SBProtocolPickerViewController.h"
#import "SBNodeFormModels.h"
#import "SBNodeFormSchema.h"

@implementation SBProtocolPickerViewController {
	NSArray<SBNodeFormProtocol *> *_common;
	NSArray<SBNodeFormProtocol *> *_other;
}

- (instancetype)init {
	self = [super initWithStyle:UITableViewStyleInsetGrouped];
	if (self) {
		_common = [SBNodeFormSchema commonProtocols];
		_other = [SBNodeFormSchema otherProtocols];
	}
	return self;
}

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"选择协议";
	self.tableView.backgroundColor = [UIColor systemGroupedBackgroundColor];
	self.navigationItem.leftBarButtonItem = [[UIBarButtonItem alloc] initWithTitle:@"取消"
	                                                                         style:UIBarButtonItemStylePlain
	                                                                        target:self
	                                                                        action:@selector(closeTapped)];
}

- (void)closeTapped {
	[self dismissViewControllerAnimated:YES completion:nil];
}

- (NSInteger)numberOfSectionsInTableView:(UITableView *)tableView {
	return 2;
}

- (NSString *)tableView:(UITableView *)tableView titleForHeaderInSection:(NSInteger)section {
	return section == 0 ? @"常用协议" : @"其他协议";
}

- (NSString *)tableView:(UITableView *)tableView titleForFooterInSection:(NSInteger)section {
	return section == 0 ? @"支持 VLESS / VMess / Trojan / Shadowsocks / Hysteria2 / TUIC。" : nil;
}

- (NSInteger)tableView:(UITableView *)tableView numberOfRowsInSection:(NSInteger)section {
	return section == 0 ? (NSInteger)_common.count : (NSInteger)_other.count;
}

- (UITableViewCell *)tableView:(UITableView *)tableView cellForRowAtIndexPath:(NSIndexPath *)indexPath {
	static NSString *cellID = @"ProtocolCell";
	UITableViewCell *cell = [tableView dequeueReusableCellWithIdentifier:cellID];
	if (!cell) {
		cell = [[UITableViewCell alloc] initWithStyle:UITableViewCellStyleSubtitle reuseIdentifier:cellID];
	}
	SBNodeFormProtocol *p = indexPath.section == 0 ? _common[indexPath.row] : _other[indexPath.row];
	cell.textLabel.text = p.title;
	cell.detailTextLabel.text = p.subtitle;
	cell.detailTextLabel.textColor = [UIColor secondaryLabelColor];
	cell.detailTextLabel.numberOfLines = 2;
	cell.accessoryType = UITableViewCellAccessoryDisclosureIndicator;
	return cell;
}

- (void)tableView:(UITableView *)tableView didSelectRowAtIndexPath:(NSIndexPath *)indexPath {
	[tableView deselectRowAtIndexPath:indexPath animated:YES];
	SBNodeFormProtocol *p = indexPath.section == 0 ? _common[indexPath.row] : _other[indexPath.row];
	if (self.onProtocolSelected) {
		self.onProtocolSelected(p);
	}
}

@end
