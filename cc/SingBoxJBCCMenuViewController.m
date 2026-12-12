#import "SingBoxJBCCMenuViewController.h"
#import "SBCCDaemonClient.h"

static const NSTimeInterval kCCStatusRefreshInterval = 2.0;
static const NSUInteger kCCMaxNodeItems = 30;
static const NSTimeInterval kCCToggleDebounce = 0.5;

#pragma mark - 轻量节点模型

@interface SBCCNodeItem : NSObject
@property (nonatomic, copy) NSString *identifier;
@property (nonatomic, copy) NSString *name;
@property (nonatomic, copy) NSString *type;
@property (nonatomic, copy, nullable) NSString *groupName;
@property (nonatomic, assign) NSInteger latencyMs;
+ (nullable instancetype)itemWithDictionary:(NSDictionary *)dict;
@end

@implementation SBCCNodeItem

+ (instancetype)itemWithDictionary:(NSDictionary *)dict {
	if (![dict isKindOfClass:[NSDictionary class]]) {
		return nil;
	}
	id identifier = dict[@"id"];
	id name = dict[@"name"];
	if (![identifier isKindOfClass:[NSString class]] || ![name isKindOfClass:[NSString class]]) {
		return nil;
	}
	SBCCNodeItem *item = [[SBCCNodeItem alloc] init];
	item.identifier = identifier;
	item.name = name;
	id type = dict[@"type"];
	item.type = [type isKindOfClass:[NSString class]] ? type : @"";
	id group = dict[@"group_name"];
	item.groupName = [group isKindOfClass:[NSString class]] ? group : nil;
	id latency = dict[@"latency_ms"];
	item.latencyMs = [latency isKindOfClass:[NSNumber class]] ? [latency integerValue] : 0;
	return item;
}

@end

#pragma mark - 菜单控制器

@implementation SingBoxJBCCMenuViewController {
	NSArray<SBCCNodeItem *> *_nodes;
	BOOL _nodesLoaded;
	BOOL _nodesLoadFailed;
	NSString *_mode;
	NSString *_selectedNodeID;
	NSString *_selectedNodeName;
	BOOL _running;
	BOOL _busy;
	BOOL _menuVisible;
	BOOL _nodesRequestInFlight;
	BOOL _statusRequestInFlight;
	NSTimeInterval _lastStatusRefresh;
	NSTimeInterval _lastToggleRequest;
}

- (instancetype)init {
	self = [super init];
	if (self) {
		_mode = @"rule";
		_running = NO;
		_nodes = @[];
		_nodesLoaded = NO;
		_nodesLoadFailed = NO;
		_selectedNodeID = nil;
		_selectedNodeName = nil;

		[self configureGlyph];
		[self setTitle:@"代理"];
		[self setUseTallLayout:YES];
		[self setUseTrailingCheckmarkLayout:YES];
		[self setVisibleMenuItems:6];
		[self setSelected:NO];

		// 构造可能发生在 SpringBoard 启动路径上：这里只挂一个延迟异步刷新，绝不做同步 I/O。
		__weak typeof(self) weakSelf = self;
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.5 * NSEC_PER_SEC)),
		               dispatch_get_main_queue(), ^{
			[weakSelf refreshStatusWithCompletion:nil];
		});
	}
	return self;
}

- (void)configureGlyph {
	UIImageSymbolConfiguration *config = [UIImageSymbolConfiguration configurationWithPointSize:22
	                                                                                    weight:UIImageSymbolWeightSemibold];
	UIImage *glyph = [UIImage systemImageNamed:@"shield.lefthalf.filled" withConfiguration:config];
	if (glyph == nil) {
		glyph = [UIImage systemImageNamed:@"bolt.fill" withConfiguration:config];
	}
	[self setGlyphImage:glyph];
	[self setSelectedGlyphImage:glyph];
	[self setGlyphColor:[UIColor whiteColor]];
	[self setSelectedGlyphColor:[UIColor systemGreenColor]];
}

#pragma mark - CCUIAppLauncher 式交互

/// 短按：拦截展开，直接开关代理。
- (BOOL)shouldExpandModuleOnTouch:(id)touch {
	return NO;
}

/// 长按：允许展开菜单。
- (BOOL)shouldBeginTransitionToExpandedContentModule {
	return YES;
}

- (void)willTransitionToExpandedContentMode:(BOOL)willTransition {
	[super willTransitionToExpandedContentMode:willTransition];
	_menuVisible = willTransition;
	if (!willTransition) {
		return;
	}
	// 先用内存缓存渲染，保证展开动画开始前高度和内容就是最终形态；
	// 网络刷新放到渲染之后，失败只保留缓存，不闪回、不跳高度。
	[self renderMenu];
	[self refreshNodesWithCompletion:nil];
}

/// 部分容器会把折叠状态的点击直接送到 contentViewController 的 buttonTapped:。
- (void)buttonTapped:(id)sender forEvent:(UIEvent *)event {
	if (!_menuVisible) {
		[self toggleProxyFromIcon];
	}
	// 展开态下的点按由菜单自身处理；不向 super 转发，避免依赖未确认的父类实现。
}

- (void)controlCenterWillPresent {
	// 不调用 super：该可选方法在 CCUIMenuModuleViewController 上是否存在未经实测，
	// 误发 unrecognized selector 会让整个 SpringBoard 崩溃。
	[self refreshStatusWithCompletion:nil];
	// 打开控制中心就预热节点缓存，首次长按展开时不必等网络。
	[self refreshNodesWithCompletion:nil];
}

#pragma mark - 开 / 关

- (void)toggleProxyFromIcon {
	NSTimeInterval now = [NSDate timeIntervalSinceReferenceDate];
	if (_busy || now - _lastToggleRequest < kCCToggleDebounce) {
		return;
	}
	_lastToggleRequest = now;

	BOOL desired = !_running;
	_busy = YES;
	_running = desired; // 乐观更新，失败再回弹
	[self setSelected:desired];
	if (_menuVisible) {
		// 在 footer 回调栈里同步替换 menuItems 不安全，延后一个 runloop 刷新。
		__weak typeof(self) weakSelf = self;
		dispatch_async(dispatch_get_main_queue(), ^{
			__strong typeof(weakSelf) strongSelf = weakSelf;
			if (strongSelf != nil && strongSelf->_menuVisible) {
				[strongSelf renderMenu];
			}
		});
	}

	__weak typeof(self) weakSelf = self;
	SBCCJSONCompletion completion = ^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (strongSelf == nil) {
			return;
		}
		strongSelf->_busy = NO;
		NSNumber *runningValue = json[@"running"];
		if ([runningValue isKindOfClass:[NSNumber class]]) {
			strongSelf->_running = runningValue.boolValue;
		} else if (error != nil) {
			strongSelf->_running = !desired;
		}
		[strongSelf setSelected:strongSelf->_running];
		if (strongSelf->_menuVisible) {
			[strongSelf renderMenu];
		}
	};

	if (desired) {
		[SBCCDaemonClient.sharedClient startProxy:completion];
	} else {
		[SBCCDaemonClient.sharedClient stopProxy:completion];
	}
}

#pragma mark - 菜单渲染（只读缓存）

- (void)renderMenu {
	NSMutableArray<CCUIMenuModuleItem *> *items = [NSMutableArray array];
	NSArray<SBCCNodeItem *> *visibleNodes = [self visibleNodeItems];

	if (visibleNodes.count == 0) {
		CCUIMenuModuleItem *placeholder = nil;
		if (_nodesLoadFailed) {
			__weak typeof(self) weakSelf = self;
			placeholder = [[CCUIMenuModuleItem alloc] initWithTitle:@"节点载入失败，点击重试"
			                                              identifier:@"retry"
			                                                 handler:^BOOL {
				__strong typeof(weakSelf) strongSelf = weakSelf;
				if (strongSelf != nil) {
					// 菜单项回调栈里不直接 setMenuItems，延后一个 runloop 重建。
					dispatch_async(dispatch_get_main_queue(), ^{
						[strongSelf retryLoadNodes];
					});
				}
				return NO;
			}];
		} else if (!_nodesLoaded) {
			placeholder = [[CCUIMenuModuleItem alloc] initWithTitle:@"正在载入节点…"
			                                              identifier:@"loading"
			                                                 handler:nil];
			placeholder.busy = YES;
		} else {
			placeholder = [[CCUIMenuModuleItem alloc] initWithTitle:@"暂无可用节点"
			                                              identifier:@"empty"
			                                                 handler:nil];
		}
		// 载入中/空列表是纯占位；「点击重试」必须保持可交互。
		placeholder.placeholder = !_nodesLoadFailed;
		[items addObject:placeholder];
	} else {
		__weak typeof(self) weakSelf = self;
		for (SBCCNodeItem *node in visibleNodes) {
			CCUIMenuModuleItem *item = [[CCUIMenuModuleItem alloc] initWithTitle:node.name
			                                                          identifier:node.identifier
			                                                             handler:^BOOL {
				__strong typeof(weakSelf) strongSelf = weakSelf;
				if (strongSelf == nil) {
					return NO;
				}
				return [strongSelf handleNodeSelection:node];
			}];
			item.subtitle = node.type.length > 0 ? node.type : nil;
			item.selected = [node.identifier isEqualToString:_selectedNodeID];
			[items addObject:item];
		}

		NSUInteger hiddenCount = _nodes.count > visibleNodes.count ? _nodes.count - visibleNodes.count : 0;
		if (hiddenCount > 0) {
			CCUIMenuModuleItem *overflow = [[CCUIMenuModuleItem alloc]
				initWithTitle:[NSString stringWithFormat:@"还有 %lu 个节点未显示", (unsigned long)hiddenCount]
				   identifier:@"overflow"
				      handler:nil];
			overflow.placeholder = YES;
			[items addObject:overflow];
		}
	}

	[self setMenuItems:items];
	[self setTitle:@"代理"];

	NSString *stateText = _running ? @"已开启" : @"未开启";
	NSString *nodeText = _selectedNodeName.length > 0 ? _selectedNodeName : @"未选择节点";
	[self setSubtitle:[NSString stringWithFormat:@"%@ · %@", stateText, nodeText]];
	[self updateFooterButton];
}

- (void)updateFooterButton {
	if (_busy) {
		// 处理中禁用实际动作，但保留一个空 handler，避免私有 API 对 nil 的处理差异。
		[self setFooterButtonTitle:@"处理中…" handler:^{
		}];
		return;
	}
	__weak typeof(self) weakSelf = self;
	if (_running) {
		[self setFooterButtonTitle:@"停止代理" handler:^{
			[weakSelf toggleProxyFromIcon];
		}];
	} else {
		[self setFooterButtonTitle:@"启动代理" handler:^{
			[weakSelf toggleProxyFromIcon];
		}];
	}
}

/// 菜单最多 30 个节点项：当前节点永远置顶，其余按分组、有效延迟升序排列；
/// 选中项不在前 30 时也强制保留，最后一项由 renderMenu 追加溢出提示。
- (NSArray<SBCCNodeItem *> *)visibleNodeItems {
	if (_nodes.count == 0) {
		return @[];
	}

	SBCCNodeItem *selected = nil;
	NSMutableArray<SBCCNodeItem *> *remaining = [NSMutableArray arrayWithCapacity:_nodes.count];
	for (SBCCNodeItem *node in _nodes) {
		if (selected == nil && [node.identifier isEqualToString:_selectedNodeID]) {
			selected = node;
		} else {
			[remaining addObject:node];
		}
	}

	[remaining sortUsingComparator:^NSComparisonResult(SBCCNodeItem *a, SBCCNodeItem *b) {
		// 无分组的节点排在最后；同组内有效延迟（>0）优先、升序，无效延迟排最后。
		if (a.groupName.length == 0 && b.groupName.length > 0) {
			return NSOrderedDescending;
		}
		if (a.groupName.length > 0 && b.groupName.length == 0) {
			return NSOrderedAscending;
		}
		if (a.groupName.length > 0 && b.groupName.length > 0) {
			NSComparisonResult groupOrder = [a.groupName localizedStandardCompare:b.groupName];
			if (groupOrder != NSOrderedSame) {
				return groupOrder;
			}
		}
		BOOL aValid = a.latencyMs > 0;
		BOOL bValid = b.latencyMs > 0;
		if (aValid != bValid) {
			return aValid ? NSOrderedAscending : NSOrderedDescending;
		}
		if (aValid && a.latencyMs != b.latencyMs) {
			return a.latencyMs < b.latencyMs ? NSOrderedAscending : NSOrderedDescending;
		}
		return [a.name localizedStandardCompare:b.name];
	}];

	NSMutableArray<SBCCNodeItem *> *visible = [NSMutableArray arrayWithCapacity:kCCMaxNodeItems];
	if (selected != nil) {
		[visible addObject:selected];
	}
	for (SBCCNodeItem *node in remaining) {
		if (visible.count >= kCCMaxNodeItems) {
			break;
		}
		[visible addObject:node];
	}
	return visible;
}

#pragma mark - 节点选择

- (BOOL)handleNodeSelection:(SBCCNodeItem *)node {
	if (_busy || node == nil || [node.identifier isEqualToString:_selectedNodeID]) {
		return NO;
	}

	NSString *previousID = _selectedNodeID;
	NSString *previousName = _selectedNodeName;
	// A 方案：运行中切节点才热重载；关闭态只改默认节点，绝不顺手启动。
	BOOL restartIfRunning = _running;
	NSString *mode = _mode.length > 0 ? _mode : @"rule";

	_busy = YES;
	_selectedNodeID = node.identifier;
	_selectedNodeName = node.name;
	[self renderMenuSoon];

	__weak typeof(self) weakSelf = self;
	[SBCCDaemonClient.sharedClient selectNode:node.identifier
	                                     mode:mode
	                        restartIfRunning:restartIfRunning
	                               completion:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (strongSelf == nil) {
			return;
		}
		strongSelf->_busy = NO;
		if (json != nil) {
			[strongSelf applySelectionResponse:json];
		} else {
			// 失败回弹到切换前的勾选，避免 UI 与 daemon 不一致。
			strongSelf->_selectedNodeID = previousID;
			strongSelf->_selectedNodeName = previousName;
			[strongSelf refreshStatusWithCompletion:nil];
		}
		if (strongSelf->_menuVisible) {
			[strongSelf renderMenu];
		}
		// 成功时同步 daemon 重新排序后的列表；失败时也能用缓存校正选中状态。
		[strongSelf refreshNodesWithCompletion:nil];
	}];

	// 保持菜单展开，让用户看到勾选与副标题就地刷新。
	return NO;
}

- (void)renderMenuSoon {
	__weak typeof(self) weakSelf = self;
	dispatch_async(dispatch_get_main_queue(), ^{
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (strongSelf != nil && strongSelf->_menuVisible) {
			[strongSelf renderMenu];
		}
	});
}

- (void)retryLoadNodes {
	if (_nodesRequestInFlight) {
		return;
	}
	_nodesLoadFailed = NO;
	[self renderMenu];
	[self refreshNodesWithCompletion:nil];
}

- (void)applySelectionResponse:(NSDictionary *)json {
	NSDictionary *status = json[@"status"];
	if (![status isKindOfClass:[NSDictionary class]]) {
		return;
	}
	NSNumber *runningValue = status[@"running"];
	if ([runningValue isKindOfClass:[NSNumber class]]) {
		_running = runningValue.boolValue;
		[self setSelected:_running];
	}
	NSString *modeValue = status[@"mode"];
	if ([modeValue isKindOfClass:[NSString class]] && modeValue.length > 0) {
		_mode = modeValue;
	}
	NSString *nodeID = status[@"selected_node_id"];
	if ([nodeID isKindOfClass:[NSString class]]) {
		_selectedNodeID = nodeID.length > 0 ? nodeID : nil;
	}
	NSString *nodeName = status[@"selected_node_name"];
	if ([nodeName isKindOfClass:[NSString class]]) {
		_selectedNodeName = nodeName.length > 0 ? nodeName : nil;
	}
}

#pragma mark - 后台刷新

- (void)refreshNodesWithCompletion:(void (^ _Nullable)(void))completion {
	if (_nodesRequestInFlight) {
		return;
	}
	_nodesRequestInFlight = YES;

	__weak typeof(self) weakSelf = self;
	[SBCCDaemonClient.sharedClient fetchNodes:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (strongSelf == nil) {
			return;
		}
		strongSelf->_nodesRequestInFlight = NO;

		BOOL applied = NO;
		if (json != nil) {
			applied = [strongSelf applyNodesPayload:json];
		}
		if (applied) {
			strongSelf->_nodesLoaded = YES;
			strongSelf->_nodesLoadFailed = NO;
		} else {
			// 守护进程过旧（没有 /api/nodes）、暂时不可达或返回格式异常：
			// 有缓存就继续用缓存；完全没缓存才把占位换成可点击重试。
			if (strongSelf->_nodes.count == 0) {
				strongSelf->_nodesLoadFailed = YES;
			}
			[strongSelf refreshStatusWithCompletion:nil];
		}
		if (strongSelf->_menuVisible) {
			[strongSelf renderMenu];
		}
		if (completion != nil) {
			completion();
		}
	}];
}

- (BOOL)applyNodesPayload:(NSDictionary *)json {
	id nodesValue = json[@"nodes"];
	if (![nodesValue isKindOfClass:[NSArray class]]) {
		return NO;
	}
	NSArray *rawNodes = (NSArray *)nodesValue;
	NSMutableArray<SBCCNodeItem *> *parsed = [NSMutableArray arrayWithCapacity:rawNodes.count];
	for (id raw in rawNodes) {
		SBCCNodeItem *item = [SBCCNodeItem itemWithDictionary:raw];
		if (item != nil) {
			[parsed addObject:item];
		}
	}
	// 有原始条目但一条都解析不出来，视为坏响应，保留旧缓存而不是清空菜单。
	if (parsed.count == 0 && rawNodes.count > 0) {
		return NO;
	}

	id runningValue = json[@"running"];
	if ([runningValue isKindOfClass:[NSNumber class]]) {
		_running = [runningValue boolValue];
		[self setSelected:_running];
	}
	id modeValue = json[@"mode"];
	if ([modeValue isKindOfClass:[NSString class]] && [modeValue length] > 0) {
		_mode = modeValue;
	}
	id selectedValue = json[@"selected_node_id"];
	if ([selectedValue isKindOfClass:[NSString class]]) {
		_selectedNodeID = [selectedValue length] > 0 ? selectedValue : nil;
	}

	// 空数组也是合法结果（daemon 里确实没有节点），需要清掉旧缓存并显示“暂无可用节点”。
	_nodes = parsed;
	_selectedNodeName = nil;
	for (SBCCNodeItem *node in parsed) {
		if ([node.identifier isEqualToString:_selectedNodeID]) {
			_selectedNodeName = node.name;
			break;
		}
	}
	return YES;
}

- (void)refreshStatusWithCompletion:(void (^ _Nullable)(void))completion {
	if (_statusRequestInFlight) {
		return;
	}
	NSTimeInterval now = [NSDate timeIntervalSinceReferenceDate];
	if (now - _lastStatusRefresh < kCCStatusRefreshInterval) {
		if (completion != nil) {
			completion();
		}
		return;
	}
	_lastStatusRefresh = now;
	_statusRequestInFlight = YES;

	__weak typeof(self) weakSelf = self;
	[SBCCDaemonClient.sharedClient fetchStatus:^(NSDictionary * _Nullable json, NSError * _Nullable error) {
		__strong typeof(weakSelf) strongSelf = weakSelf;
		if (strongSelf == nil) {
			return;
		}
		strongSelf->_statusRequestInFlight = NO;
		if (json != nil) {
			id runningValue = json[@"running"];
			if ([runningValue isKindOfClass:[NSNumber class]]) {
				strongSelf->_running = [runningValue boolValue];
				[strongSelf setSelected:strongSelf->_running];
			}
			id modeValue = json[@"mode"];
			if ([modeValue isKindOfClass:[NSString class]]) {
				strongSelf->_mode = modeValue;
			}
			id selectedValue = json[@"selected_node_id"];
			if ([selectedValue isKindOfClass:[NSString class]]) {
				strongSelf->_selectedNodeID = selectedValue;
			}
			id nameValue = json[@"selected_node_name"];
			if ([nameValue isKindOfClass:[NSString class]]) {
				strongSelf->_selectedNodeName = nameValue;
			}
			if (strongSelf->_menuVisible) {
				[strongSelf renderMenu];
			}
		}
		if (completion != nil) {
			completion();
		}
	}];
}


@end
