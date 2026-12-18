#import "SBAppDelegate.h"
#import "SBNodesViewController.h"
#import "SBSubscriptionsViewController.h"
#import "SBRoutingViewController.h"
#import "SBMainViewController.h"
#import "SBConnectionsViewController.h"

@implementation SBAppDelegate

- (void)applicationWillEnterForeground:(UIApplication *)application {
	[SBSubscriptionsViewController performAutoRefreshIfDue];
}

- (BOOL)application:(UIApplication *)application didFinishLaunchingWithOptions:(NSDictionary *)launchOptions {
	self.window = [[UIWindow alloc] initWithFrame:[UIScreen mainScreen].bounds];

	SBNodesViewController *nodesVC = [[SBNodesViewController alloc] init];
	UINavigationController *nodesNav = [[UINavigationController alloc] initWithRootViewController:nodesVC];
	nodesNav.tabBarItem = [[UITabBarItem alloc] initWithTitle:@"节点"
	                                                     image:[UIImage systemImageNamed:@"globe"]
	                                                       tag:0];

	SBSubscriptionsViewController *subsVC = [[SBSubscriptionsViewController alloc] init];
	UINavigationController *subsNav = [[UINavigationController alloc] initWithRootViewController:subsVC];
	subsNav.tabBarItem = [[UITabBarItem alloc] initWithTitle:@"订阅"
	                                                    image:[UIImage systemImageNamed:@"tray.full"]
	                                                      tag:1];

	SBRoutingViewController *routingVC = [[SBRoutingViewController alloc] init];
	UINavigationController *routingNav = [[UINavigationController alloc] initWithRootViewController:routingVC];
	routingNav.tabBarItem = [[UITabBarItem alloc] initWithTitle:@"规则"
	                                                       image:[UIImage systemImageNamed:@"arrow.triangle.branch"]
	                                                         tag:2];

	SBMainViewController *logsVC = [[SBMainViewController alloc] init];
	UINavigationController *logsNav = [[UINavigationController alloc] initWithRootViewController:logsVC];
	logsNav.tabBarItem = [[UITabBarItem alloc] initWithTitle:@"日志"
	                                                    image:[UIImage systemImageNamed:@"terminal"]
	                                                      tag:3];

	SBConnectionsViewController *connectionsVC = [[SBConnectionsViewController alloc] init];
	UINavigationController *connectionsNav = [[UINavigationController alloc] initWithRootViewController:connectionsVC];
	connectionsNav.tabBarItem = [[UITabBarItem alloc] initWithTitle:@"连接"
	                                                          image:[UIImage systemImageNamed:@"network"]
	                                                            tag:4];

	UITabBarController *tabBar = [[UITabBarController alloc] init];
	tabBar.viewControllers = @[nodesNav, subsNav, routingNav, logsNav, connectionsNav];
	self.window.rootViewController = tabBar;
	[self.window makeKeyAndVisible];
	[[NSNotificationCenter defaultCenter] addObserver:self
	                                         selector:@selector(applicationWillEnterForeground:)
	                                             name:UIApplicationWillEnterForegroundNotification
	                                           object:nil];
	[SBSubscriptionsViewController performAutoRefreshIfDue];
	return YES;
}

- (void)dealloc {
	[[NSNotificationCenter defaultCenter] removeObserver:self];
}

@end
