#import <ControlCenterUIKit/CCUIContentModule-Protocol.h>
#import "SingBoxJBCCMenuViewController.h"

// 控制中心「代理」模块。
//
// 结构对齐系统 CCUIAppLauncherModule（NSObject <CCUIContentModule>）：
// 模块本身只负责提供 contentViewController 与图标点击入口，展开后的菜单、
// 节点列表、开关全部由 SingBoxJBCCMenuViewController 管理。
// 运行在 SpringBoard 进程内：这里不做任何同步网络或同步文件 I/O。
@interface SingBoxJBCCModule : NSObject <CCUIContentModule>

@property (nonatomic, strong, nullable) id contentModuleContext;

@end

@implementation SingBoxJBCCModule {
	SingBoxJBCCMenuViewController *_menuViewController;
}

#pragma mark - CCUIContentModule

- (UIViewController<CCUIContentModuleContentViewController> *)contentViewController {
	return (UIViewController<CCUIContentModuleContentViewController> *)[self menuViewController];
}

- (UIViewController<CCUIContentModuleContentViewController> *)contentViewControllerForContext:(id)context {
	return (UIViewController<CCUIContentModuleContentViewController> *)[self menuViewController];
}

- (UIViewController *)backgroundViewController {
	return nil;
}

- (UIViewController *)backgroundViewControllerForContext:(id)context {
	return nil;
}

- (void)setContentModuleContext:(id)context {
	_contentModuleContext = context;
}

#pragma mark - 图标

- (UIImage *)iconGlyph {
	UIImageSymbolConfiguration *config = [UIImageSymbolConfiguration configurationWithPointSize:22
	                                                                                    weight:UIImageSymbolWeightSemibold];
	UIImage *glyph = [UIImage systemImageNamed:@"shield.lefthalf.filled" withConfiguration:config];
	if (glyph == nil) {
		glyph = [UIImage systemImageNamed:@"bolt.fill" withConfiguration:config];
	}
	return glyph;
}

/// 部分容器直接对模块下发点按；与菜单 VC 的 buttonTapped: 共享 0.5s 防抖，
/// 两边同时收到也只触发一次开关。
- (void)handleTapWithTouchType:(long long)touchType {
	[[self menuViewController] toggleProxyFromIcon];
}

- (void)handleTouchDownWithTouchType:(long long)touchType {
	// 点按高亮由系统处理，这里不需要额外动作。
}

#pragma mark - Lazy

- (SingBoxJBCCMenuViewController *)menuViewController {
	if (_menuViewController == nil) {
		_menuViewController = [[SingBoxJBCCMenuViewController alloc] init];
	}
	return _menuViewController;
}

@end
