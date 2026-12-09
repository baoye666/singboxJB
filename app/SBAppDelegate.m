#import "SBAppDelegate.h"
#import "SBMainViewController.h"

@implementation SBAppDelegate

- (BOOL)application:(UIApplication *)application didFinishLaunchingWithOptions:(NSDictionary *)launchOptions {
	self.window = [[UIWindow alloc] initWithFrame:[UIScreen mainScreen].bounds];
	SBMainViewController *rootVC = [[SBMainViewController alloc] init];
	UINavigationController *nav = [[UINavigationController alloc] initWithRootViewController:rootVC];
	nav.navigationBar.prefersLargeTitles = NO;
	self.window.rootViewController = nav;
	[self.window makeKeyAndVisible];
	return YES;
}

@end
