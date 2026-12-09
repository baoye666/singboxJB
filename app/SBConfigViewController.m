#import "SBConfigViewController.h"
#import "SBDaemonClient.h"

@interface SBConfigViewController ()
@property (nonatomic, strong) UITextView *textView;
@property (nonatomic, strong) NSLayoutConstraint *bottomConstraint;
@property (nonatomic, strong) UIActivityIndicatorView *spinner;
@end

@implementation SBConfigViewController

- (void)viewDidLoad {
	[super viewDidLoad];
	self.title = @"utun 配置 (JSON)";
	self.view.backgroundColor = [UIColor systemBackgroundColor];

	UIBarButtonItem *closeItem = [[UIBarButtonItem alloc] initWithTitle:@"关闭"
	                                                              style:UIBarButtonItemStylePlain
	                                                             target:self
	                                                             action:@selector(closeTapped)];
	UIBarButtonItem *resetItem = [[UIBarButtonItem alloc] initWithTitle:@"默认"
	                                                              style:UIBarButtonItemStylePlain
	                                                             target:self
	                                                             action:@selector(resetTapped)];
	UIBarButtonItem *saveItem = [[UIBarButtonItem alloc] initWithTitle:@"保存"
	                                                             style:UIBarButtonItemStyleDone
	                                                            target:self
	                                                            action:@selector(saveTapped)];
	self.navigationItem.leftBarButtonItem = closeItem;
	self.navigationItem.rightBarButtonItems = @[saveItem, resetItem];

	self.textView = [[UITextView alloc] init];
	self.textView.translatesAutoresizingMaskIntoConstraints = NO;
	self.textView.font = [UIFont monospacedSystemFontOfSize:12.0 weight:UIFontWeightRegular];
	self.textView.autocapitalizationType = UITextAutocapitalizationTypeNone;
	self.textView.autocorrectionType = UITextAutocorrectionTypeNo;
	self.textView.smartQuotesType = UITextSmartQuotesTypeNo;
	self.textView.smartDashesType = UITextSmartDashesTypeNo;
	self.textView.backgroundColor = [UIColor secondarySystemBackgroundColor];
	self.textView.layer.cornerRadius = 10.0;
	self.textView.textContainerInset = UIEdgeInsetsMake(12, 10, 12, 10);
	[self.view addSubview:self.textView];

	self.spinner = [[UIActivityIndicatorView alloc] initWithActivityIndicatorStyle:UIActivityIndicatorViewStyleMedium];
	self.spinner.translatesAutoresizingMaskIntoConstraints = NO;
	self.spinner.hidesWhenStopped = YES;
	[self.view addSubview:self.spinner];

	UILayoutGuide *safe = self.view.safeAreaLayoutGuide;
	self.bottomConstraint = [self.textView.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor constant:-12.0];
	[NSLayoutConstraint activateConstraints:@[
		[self.textView.topAnchor constraintEqualToAnchor:safe.topAnchor constant:12.0],
		[self.textView.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:12.0],
		[self.textView.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-12.0],
		self.bottomConstraint,
		[self.spinner.centerXAnchor constraintEqualToAnchor:self.view.centerXAnchor],
		[self.spinner.centerYAnchor constraintEqualToAnchor:self.view.centerYAnchor],
	]];

	[[NSNotificationCenter defaultCenter] addObserver:self
	                                         selector:@selector(keyboardChanged:)
	                                             name:UIKeyboardWillChangeFrameNotification
	                                           object:nil];

	[self loadConfig];
}

- (void)dealloc {
	[[NSNotificationCenter defaultCenter] removeObserver:self];
}

- (void)keyboardChanged:(NSNotification *)note {
	CGRect endFrame = [note.userInfo[UIKeyboardFrameEndUserInfoKey] CGRectValue];
	CGRect localFrame = [self.view convertRect:endFrame fromView:nil];
	CGFloat overlap = MAX(0.0, CGRectGetMaxY(self.view.safeAreaLayoutGuide.layoutFrame) - CGRectGetMinY(localFrame));
	self.bottomConstraint.constant = -(12.0 + overlap);
	[UIView animateWithDuration:0.25 animations:^{
		[self.view layoutIfNeeded];
	}];
}

- (void)loadConfig {
	[self.spinner startAnimating];
	[[SBDaemonClient sharedClient] fetchConfigWithCompletion:^(NSString * _Nullable configJSON, NSError * _Nullable error) {
		[self.spinner stopAnimating];
		if (error) {
			[self showAlertTitle:@"读取失败" message:error.localizedDescription];
			return;
		}
		self.textView.text = configJSON ?: @"";
	}];
}

- (void)saveTapped {
	[self.view endEditing:YES];
	[self.spinner startAnimating];
	[[SBDaemonClient sharedClient] saveConfig:self.textView.text completion:^(NSString * _Nullable savedJSON, NSError * _Nullable error) {
		[self.spinner stopAnimating];
		if (error) {
			[self showAlertTitle:@"配置校验失败" message:error.localizedDescription];
			return;
		}
		if (savedJSON) {
			self.textView.text = savedJSON;
		}
		if (self.onConfigSaved) {
			self.onConfigSaved();
		}
		[self dismissViewControllerAnimated:YES completion:nil];
	}];
}

- (void)resetTapped {
	UIAlertController *confirm = [UIAlertController alertControllerWithTitle:@"恢复默认配置？"
	                                                                 message:@"将覆盖当前 config.json 为默认 utun 测试配置。"
	                                                          preferredStyle:UIAlertControllerStyleAlert];
	[confirm addAction:[UIAlertAction actionWithTitle:@"取消" style:UIAlertActionStyleCancel handler:nil]];
	[confirm addAction:[UIAlertAction actionWithTitle:@"恢复" style:UIAlertActionStyleDestructive handler:^(UIAlertAction * _Nonnull action) {
		[self.spinner startAnimating];
		[[SBDaemonClient sharedClient] resetConfigWithCompletion:^(NSString * _Nullable savedJSON, NSError * _Nullable error) {
			[self.spinner stopAnimating];
			if (error) {
				[self showAlertTitle:@"重置失败" message:error.localizedDescription];
				return;
			}
			self.textView.text = savedJSON ?: @"";
		}];
	}]];
	[self presentViewController:confirm animated:YES completion:nil];
}

- (void)closeTapped {
	[self dismissViewControllerAnimated:YES completion:nil];
}

- (void)showAlertTitle:(NSString *)title message:(NSString *)message {
	UIAlertController *alert = [UIAlertController alertControllerWithTitle:title
	                                                               message:message
	                                                        preferredStyle:UIAlertControllerStyleAlert];
	[alert addAction:[UIAlertAction actionWithTitle:@"确定" style:UIAlertActionStyleDefault handler:nil]];
	[self presentViewController:alert animated:YES completion:nil];
}

@end
