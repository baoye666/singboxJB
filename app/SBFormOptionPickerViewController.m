#import "SBFormOptionPickerViewController.h"

@implementation SBFormOptionPickerViewController {
	NSString *_pickerTitle;
	NSArray<SBNodeFormOption *> *_options;
	NSString *_selectedValue;
	void (^_onSelect)(NSString *);
}

- (instancetype)initWithTitle:(NSString *)title
                      options:(NSArray<SBNodeFormOption *> *)options
                selectedValue:(NSString *)selectedValue
                     onSelect:(void (^)(NSString *value))onSelect {
	self = [super initWithStyle:UITableViewStyleInsetGrouped];
	if (self) {
		_pickerTitle = [title copy];
		_options = [options copy];
		_selectedValue = [selectedValue copy] ?: @"";
		_onSelect = [onSelect copy];
	}
	return self;
}

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = _pickerTitle;
	self.tableView.backgroundColor = [UIColor systemGroupedBackgroundColor];
}

- (NSInteger)tableView:(UITableView *)tableView numberOfRowsInSection:(NSInteger)section {
	return (NSInteger)_options.count;
}

- (UITableViewCell *)tableView:(UITableView *)tableView cellForRowAtIndexPath:(NSIndexPath *)indexPath {
	static NSString *cellID = @"OptionCell";
	UITableViewCell *cell = [tableView dequeueReusableCellWithIdentifier:cellID];
	if (!cell) {
		cell = [[UITableViewCell alloc] initWithStyle:UITableViewCellStyleDefault reuseIdentifier:cellID];
	}
	SBNodeFormOption *o = _options[indexPath.row];
	cell.textLabel.text = o.title;
	cell.textLabel.numberOfLines = 0;
	cell.accessoryType = [o.value isEqualToString:_selectedValue] ? UITableViewCellAccessoryCheckmark : UITableViewCellAccessoryNone;
	return cell;
}

- (void)tableView:(UITableView *)tableView didSelectRowAtIndexPath:(NSIndexPath *)indexPath {
	[tableView deselectRowAtIndexPath:indexPath animated:YES];
	SBNodeFormOption *o = _options[indexPath.row];
	if (_onSelect) {
		_onSelect(o.value);
	}
	if (self.navigationController.viewControllers.count > 1) {
		[self.navigationController popViewControllerAnimated:YES];
	} else {
		[self dismissViewControllerAnimated:YES completion:nil];
	}
}

@end
