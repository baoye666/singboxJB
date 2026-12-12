#import <ControlCenterUIKit/CCUIToggleModule.h>
#import "SBCCDaemonClient.h"
#import "SBCCDebugTrace.h"

// 控制中心「代理」开关。
// 运行在 SpringBoard 进程内：这里只做状态查询与启停请求，
// 任何网络失败都收敛为「回弹到真实状态」，不弹窗、不抛异常。
static const NSTimeInterval kCCStatusRefreshInterval = 2.0;

@interface SingBoxJBCCModule : CCUIToggleModule
@end

@implementation SingBoxJBCCModule {
	BOOL _running;
	BOOL _busy;
	BOOL _refreshScheduled;
	NSTimeInterval _lastStatusCheck;
}

- (instancetype)init {
	SBCCMark("init: entered");
	self = [super init];
	SBCCMark("init: super returned");
	if (self) {
		_running = NO;
		_busy = NO;
		_refreshScheduled = NO;
		_lastStatusCheck = 0;
		// 本方法可能在 SpringBoard 启动路径上被调用，这里绝不做同步网络请求。
		__weak typeof(self) weakSelf = self;
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.5 * NSEC_PER_SEC)),
		               dispatch_get_main_queue(), ^{
			SBCCMark("init: delayed refresh fired");
			[weakSelf refreshFromDaemonIfNeeded];
		});
	}
	SBCCMark("init: done");
	return self;
}

#pragma mark - CCUIToggleModule

- (UIImage *)iconGlyph {
	SBCCMark("iconGlyph");
	UIImageSymbolConfiguration *config = [UIImageSymbolConfiguration configurationWithPointSize:22
	                                                                                    weight:UIImageSymbolWeightSemibold];
	UIImage *glyph = [UIImage systemImageNamed:@"shield.lefthalf.filled" withConfiguration:config];
	if (glyph == nil) {
		glyph = [UIImage systemImageNamed:@"bolt.fill" withConfiguration:config];
	}
	return glyph;
}

- (UIColor *)selectedColor {
	return [UIColor systemGreenColor];
}

- (BOOL)isSelected {
	SBCCMark("isSelected");
	[self refreshFromDaemonIfNeeded];
	return _running;
}

- (void)setSelected:(BOOL)selected {
	SBCCMark(selected ? "setSelected:YES" : "setSelected:NO");
	if (_busy) {
		// 上一次操作还没结束：忽略本次点击，只把界面拉回真实状态
		[self scheduleRefreshState];
		return;
	}

	_busy = YES;
	_running = selected;
	_lastStatusCheck = [NSDate timeIntervalSinceReferenceDate];
	[self scheduleRefreshState];

	__weak typeof(self) weakSelf = self;
	SBCCJSONCompletion completion = ^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (strongSelf == nil) {
			return;
		}
		strongSelf->_busy = NO;
		strongSelf->_lastStatusCheck = [NSDate timeIntervalSinceReferenceDate];
		NSNumber *runningValue = json[@"running"];
		if ([runningValue isKindOfClass:[NSNumber class]]) {
			strongSelf->_running = runningValue.boolValue;
		} else if (error != nil) {
			// 启停失败（守护进程不可达、外部 VPN 冲突等）：回弹
			strongSelf->_running = !selected;
		}
		[strongSelf scheduleRefreshState];
	};

	if (selected) {
		[SBCCDaemonClient.sharedClient startProxy:completion];
	} else {
		[SBCCDaemonClient.sharedClient stopProxy:completion];
	}
}

#pragma mark - State

/// 异步刷新控制中心显示。
/// 不用同步 refreshState：万一 CC 内部把 refreshState 回灌成 setSelected:/isSelected，
/// 同步调用会在 SpringBoard 主线程上自递归把进程挂死，这里合并成一次主队列异步回调，天然打断重入。
- (void)scheduleRefreshState {
	if (_refreshScheduled) {
		return;
	}
	_refreshScheduled = YES;
	__weak typeof(self) weakSelf = self;
	dispatch_async(dispatch_get_main_queue(), ^{
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (strongSelf == nil) {
			return;
		}
		strongSelf->_refreshScheduled = NO;
		SBCCMark("scheduleRefreshState: calling refreshState");
		[strongSelf refreshState];
		SBCCMark("scheduleRefreshState: refreshState returned");
	});
}

/// 控制中心每次布局都会调用 isSelected，这里做节流，避免高频请求守护进程。
- (void)refreshFromDaemonIfNeeded {
	if (_busy) {
		return;
	}
	NSTimeInterval now = [NSDate timeIntervalSinceReferenceDate];
	if (now - _lastStatusCheck < kCCStatusRefreshInterval) {
		return;
	}
	_lastStatusCheck = now;

	__weak typeof(self) weakSelf = self;
	[SBCCDaemonClient.sharedClient fetchStatus:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (strongSelf == nil || json == nil) {
			// 守护进程不可达：保留上一次状态，不覆盖
			return;
		}
		BOOL running = [json[@"running"] boolValue];
		if (running != strongSelf->_running) {
			strongSelf->_running = running;
			[strongSelf scheduleRefreshState];
		}
	}];
}

@end
