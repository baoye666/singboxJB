#import "SBNodeFormCells.h"

@implementation SBFormTextCell {
	UILabel *_titleLabel;
	UITextField *_textField;
}

- (instancetype)initWithStyle:(UITableViewCellStyle)style reuseIdentifier:(NSString *)reuseIdentifier {
	self = [super initWithStyle:style reuseIdentifier:reuseIdentifier];
	if (self) {
		self.selectionStyle = UITableViewCellSelectionStyleNone;

		_titleLabel = [[UILabel alloc] init];
		_titleLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_titleLabel.font = [UIFont systemFontOfSize:14.5];
		_titleLabel.textColor = [UIColor labelColor];
		[_titleLabel setContentCompressionResistancePriority:UILayoutPriorityRequired forAxis:UILayoutConstraintAxisHorizontal];
		[self.contentView addSubview:_titleLabel];

		_textField = [[UITextField alloc] init];
		_textField.translatesAutoresizingMaskIntoConstraints = NO;
		_textField.font = [UIFont systemFontOfSize:14.5];
		_textField.textAlignment = NSTextAlignmentRight;
		_textField.autocapitalizationType = UITextAutocapitalizationTypeNone;
		_textField.autocorrectionType = UITextAutocorrectionTypeNo;
		_textField.spellCheckingType = UITextSpellCheckingTypeNo;
		_textField.smartQuotesType = UITextSmartQuotesTypeNo;
		_textField.smartDashesType = UITextSmartDashesTypeNo;
		_textField.clearButtonMode = UITextFieldViewModeWhileEditing;
		_textField.delegate = self;
		[_textField addTarget:self action:@selector(textChanged:) forControlEvents:UIControlEventEditingChanged];
		[self.contentView addSubview:_textField];

		[NSLayoutConstraint activateConstraints:@[
			[_titleLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:16.0],
			[_titleLabel.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],
			[_titleLabel.widthAnchor constraintGreaterThanOrEqualToConstant:96.0],

			[_textField.leadingAnchor constraintEqualToAnchor:_titleLabel.trailingAnchor constant:12.0],
			[_textField.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-16.0],
			[_textField.topAnchor constraintEqualToAnchor:self.contentView.topAnchor constant:7.0],
			[_textField.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-7.0],
			[_textField.heightAnchor constraintGreaterThanOrEqualToConstant:32.0],
		]];
	}
	return self;
}

- (void)configureWithTitle:(NSString *)title
                     value:(NSString *)value
               placeholder:(NSString *)placeholder
                    secure:(BOOL)secure
                    number:(BOOL)number {
	_titleLabel.text = title;
	_textField.secureTextEntry = secure;
	_textField.text = value ?: @"";
	_textField.placeholder = placeholder;
	_textField.keyboardType = number ? UIKeyboardTypeNumberPad : UIKeyboardTypeDefault;
	_textField.returnKeyType = number ? UIReturnKeyDone : UIReturnKeyNext;
	[self setErrorHighlight:NO];
}

- (void)setErrorHighlight:(BOOL)highlighted {
	_textField.layer.cornerRadius = 6.0;
	_textField.layer.borderWidth = highlighted ? 1.0 : 0.0;
	_textField.layer.borderColor = highlighted ? [UIColor systemRedColor].CGColor : [UIColor clearColor].CGColor;
}

- (void)textChanged:(UITextField *)sender {
	if (self.onTextChanged) {
		self.onTextChanged(sender.text ?: @"");
	}
}

- (BOOL)textFieldShouldReturn:(UITextField *)textField {
	[textField resignFirstResponder];
	return YES;
}

- (void)prepareForReuse {
	[super prepareForReuse];
	self.onTextChanged = nil;
	_textField.text = @"";
	_textField.secureTextEntry = NO;
	[self setErrorHighlight:NO];
}

@end

@implementation SBFormToggleCell {
	UILabel *_titleLabel;
	UISwitch *_toggle;
	BOOL _suppressCallback;
}

- (instancetype)initWithStyle:(UITableViewCellStyle)style reuseIdentifier:(NSString *)reuseIdentifier {
	self = [super initWithStyle:style reuseIdentifier:reuseIdentifier];
	if (self) {
		self.selectionStyle = UITableViewCellSelectionStyleNone;

		_titleLabel = [[UILabel alloc] init];
		_titleLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_titleLabel.font = [UIFont systemFontOfSize:14.5];
		[self.contentView addSubview:_titleLabel];

		_toggle = [[UISwitch alloc] init];
		_toggle.translatesAutoresizingMaskIntoConstraints = NO;
		[_toggle addTarget:self action:@selector(toggleChanged:) forControlEvents:UIControlEventValueChanged];
		[self.contentView addSubview:_toggle];

		[NSLayoutConstraint activateConstraints:@[
			[_titleLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:16.0],
			[_titleLabel.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],
			[_titleLabel.trailingAnchor constraintLessThanOrEqualToAnchor:_toggle.leadingAnchor constant:-12.0],

			[_toggle.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-16.0],
			[_toggle.topAnchor constraintEqualToAnchor:self.contentView.topAnchor constant:8.0],
			[_toggle.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-8.0],
		]];
	}
	return self;
}

- (void)configureWithTitle:(NSString *)title on:(BOOL)on {
	_titleLabel.text = title;
	_suppressCallback = YES;
	_toggle.on = on;
	_suppressCallback = NO;
}

- (void)toggleChanged:(UISwitch *)sender {
	if (_suppressCallback) {
		return;
	}
	if (self.onToggleChanged) {
		self.onToggleChanged(sender.isOn);
	}
}

- (void)prepareForReuse {
	[super prepareForReuse];
	self.onToggleChanged = nil;
}

@end

@implementation SBFormSelectCell {
	UILabel *_titleLabel;
	UILabel *_valueLabel;
	UIImageView *_chevron;
}

- (instancetype)initWithStyle:(UITableViewCellStyle)style reuseIdentifier:(NSString *)reuseIdentifier {
	self = [super initWithStyle:style reuseIdentifier:reuseIdentifier];
	if (self) {
		self.accessoryType = UITableViewCellAccessoryNone;

		_titleLabel = [[UILabel alloc] init];
		_titleLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_titleLabel.font = [UIFont systemFontOfSize:14.5];
		[_titleLabel setContentCompressionResistancePriority:UILayoutPriorityRequired forAxis:UILayoutConstraintAxisHorizontal];
		[self.contentView addSubview:_titleLabel];

		_valueLabel = [[UILabel alloc] init];
		_valueLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_valueLabel.font = [UIFont systemFontOfSize:14.5];
		_valueLabel.textColor = [UIColor secondaryLabelColor];
		_valueLabel.textAlignment = NSTextAlignmentRight;
		_valueLabel.lineBreakMode = NSLineBreakByTruncatingMiddle;
		[self.contentView addSubview:_valueLabel];

		_chevron = [[UIImageView alloc] initWithImage:[UIImage systemImageNamed:@"chevron.right"]];
		_chevron.translatesAutoresizingMaskIntoConstraints = NO;
		_chevron.tintColor = [UIColor tertiaryLabelColor];
		[self.contentView addSubview:_chevron];

		[NSLayoutConstraint activateConstraints:@[
			[_titleLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:16.0],
			[_titleLabel.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],

			[_valueLabel.leadingAnchor constraintGreaterThanOrEqualToAnchor:_titleLabel.trailingAnchor constant:8.0],
			[_valueLabel.trailingAnchor constraintEqualToAnchor:_chevron.leadingAnchor constant:-6.0],
			[_valueLabel.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],

			[_chevron.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-15.0],
			[_chevron.centerYAnchor constraintEqualToAnchor:self.contentView.centerYAnchor],
			[_chevron.widthAnchor constraintEqualToConstant:8.0],
			[_chevron.heightAnchor constraintEqualToConstant:13.0],

			[self.contentView.heightAnchor constraintGreaterThanOrEqualToConstant:44.0],
		]];
	}
	return self;
}

- (void)configureWithTitle:(NSString *)title valueText:(NSString *)valueText {
	_titleLabel.text = title;
	_valueLabel.text = valueText.length > 0 ? valueText : @"未设置";
}

@end

@implementation SBFormMultilineCell {
	UILabel *_titleLabel;
	UITextView *_textView;
	NSString *_placeholder;
	BOOL _showingPlaceholder;
}

- (instancetype)initWithStyle:(UITableViewCellStyle)style reuseIdentifier:(NSString *)reuseIdentifier {
	self = [super initWithStyle:style reuseIdentifier:reuseIdentifier];
	if (self) {
		self.selectionStyle = UITableViewCellSelectionStyleNone;

		_titleLabel = [[UILabel alloc] init];
		_titleLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_titleLabel.font = [UIFont systemFontOfSize:14.5];
		[self.contentView addSubview:_titleLabel];

		_textView = [[UITextView alloc] init];
		_textView.translatesAutoresizingMaskIntoConstraints = NO;
		_textView.font = [UIFont monospacedSystemFontOfSize:12.5 weight:UIFontWeightRegular];
		_textView.autocapitalizationType = UITextAutocapitalizationTypeNone;
		_textView.autocorrectionType = UITextAutocorrectionTypeNo;
		_textView.backgroundColor = [UIColor secondarySystemBackgroundColor];
		_textView.layer.cornerRadius = 8.0;
		_textView.textContainerInset = UIEdgeInsetsMake(8, 8, 8, 8);
		_textView.delegate = self;
		[self.contentView addSubview:_textView];

		[NSLayoutConstraint activateConstraints:@[
			[_titleLabel.topAnchor constraintEqualToAnchor:self.contentView.topAnchor constant:12.0],
			[_titleLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:16.0],
			[_titleLabel.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-16.0],

			[_textView.topAnchor constraintEqualToAnchor:_titleLabel.bottomAnchor constant:8.0],
			[_textView.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:12.0],
			[_textView.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-12.0],
			[_textView.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-10.0],
			[_textView.heightAnchor constraintEqualToConstant:112.0],
		]];
	}
	return self;
}

- (void)configureWithTitle:(NSString *)title value:(NSString *)value placeholder:(NSString *)placeholder {
	_titleLabel.text = title;
	_placeholder = placeholder ?: @"";
	_showingPlaceholder = value.length == 0;
	_textView.text = _showingPlaceholder ? _placeholder : value;
	_textView.textColor = _showingPlaceholder ? [UIColor tertiaryLabelColor] : [UIColor labelColor];
}

- (void)textViewDidBeginEditing:(UITextView *)textView {
	if (_showingPlaceholder) {
		_showingPlaceholder = NO;
		textView.text = @"";
		textView.textColor = [UIColor labelColor];
	}
}

- (void)textViewDidChange:(UITextView *)textView {
	if (_showingPlaceholder) {
		return;
	}
	if (self.onTextChanged) {
		self.onTextChanged(textView.text ?: @"");
	}
}

- (void)textViewDidEndEditing:(UITextView *)textView {
	if (textView.text.length == 0) {
		_showingPlaceholder = YES;
		textView.text = _placeholder ?: @"";
		textView.textColor = [UIColor tertiaryLabelColor];
	}
}

- (void)prepareForReuse {
	[super prepareForReuse];
	self.onTextChanged = nil;
	_textView.text = @"";
	_showingPlaceholder = NO;
}

@end

@implementation SBFormInfoCell {
	UILabel *_infoLabel;
}

- (instancetype)initWithStyle:(UITableViewCellStyle)style reuseIdentifier:(NSString *)reuseIdentifier {
	self = [super initWithStyle:style reuseIdentifier:reuseIdentifier];
	if (self) {
		self.selectionStyle = UITableViewCellSelectionStyleNone;
		_infoLabel = [[UILabel alloc] init];
		_infoLabel.translatesAutoresizingMaskIntoConstraints = NO;
		_infoLabel.font = [UIFont systemFontOfSize:12.5];
		_infoLabel.textColor = [UIColor secondaryLabelColor];
		_infoLabel.numberOfLines = 0;
		[self.contentView addSubview:_infoLabel];
		[NSLayoutConstraint activateConstraints:@[
			[_infoLabel.leadingAnchor constraintEqualToAnchor:self.contentView.leadingAnchor constant:16.0],
			[_infoLabel.trailingAnchor constraintEqualToAnchor:self.contentView.trailingAnchor constant:-16.0],
			[_infoLabel.topAnchor constraintEqualToAnchor:self.contentView.topAnchor constant:6.0],
			[_infoLabel.bottomAnchor constraintEqualToAnchor:self.contentView.bottomAnchor constant:-6.0],
		]];
	}
	return self;
}

- (void)configureWithText:(NSString *)text {
	_infoLabel.text = text;
}

@end
