#import <UIKit/UIKit.h>

NS_ASSUME_NONNULL_BEGIN

/// 控制中心菜单模块的私有 API 声明。
///
/// Theos 的 ControlCenterUIKit 头文件里只有 CCUIToggleModule，没有菜单相关的
/// VC/Item，因此这里按 iOS 16.0.2 实测结果补齐本模块真正用到的最小接口。
///
/// 关键点：CCUIMenuModuleViewController 在运行时占 1136 字节，而编译器按本
/// 头文件只能算出 896 字节（UIViewController）。这里刻意不写任何占位 ivar：
/// ObjC 2.0 的 non-fragile ivar ABI 会在镜像加载时按真机父类的实际
/// instanceSize 平移子类 ivar 偏移，因此子类字段会自动从 1136 开始，不绑定
/// 具体 iOS 版本。该平移由 mstest 的 class_getInstanceSize / ivar_getOffset
/// 实测校验；禁止直接实例化 CCUIMenuModuleViewController。
@interface CCUIButtonModuleViewController : UIViewController

@property (nonatomic, strong, nullable) UIImage *glyphImage;
@property (nonatomic, strong, nullable) UIImage *selectedGlyphImage;
@property (nonatomic, strong, nullable) UIColor *glyphColor;
@property (nonatomic, strong, nullable) UIColor *selectedGlyphColor;
@property (nonatomic, getter=isSelected) BOOL selected;

- (void)setSelected:(BOOL)selected;

@end

@interface CCUIMenuModuleItem : NSObject

- (instancetype)initWithTitle:(NSString *)title
                   identifier:(NSString *)identifier
                      handler:(BOOL (^ _Nullable)(void))handler;

@property (nonatomic, copy, nullable) NSString *subtitle;
@property (nonatomic, getter=isSelected) BOOL selected;
@property (nonatomic, getter=isBusy) BOOL busy;
@property (nonatomic, getter=isPlaceholder) BOOL placeholder;

- (void)setSelected:(BOOL)selected;

@end

@interface CCUIMenuModuleViewController : CCUIButtonModuleViewController

@property (nonatomic, copy, nullable) NSString *subtitle;
@property (nonatomic, readonly) BOOL hasFooterButton;
@property (nonatomic, getter=isBusy) BOOL busy;
@property (nonatomic) BOOL useTallLayout;
@property (nonatomic) BOOL useTrailingCheckmarkLayout;
@property (nonatomic) BOOL hideGlyphInHeader;
@property (nonatomic) unsigned long long indentation;
@property (nonatomic) double visibleMenuItems;

- (void)setSubtitle:(nullable NSString *)subtitle;
- (void)setMenuItems:(NSArray<CCUIMenuModuleItem *> *)items;
- (void)setFooterButtonTitle:(nullable NSString *)title handler:(void (^ _Nullable)(void))handler;
- (void)removeFooterButton;
- (void)setBusy:(BOOL)busy;
- (void)setUseTallLayout:(BOOL)useTallLayout;
- (void)setUseTrailingCheckmarkLayout:(BOOL)useTrailingCheckmarkLayout;
- (void)setHideGlyphInHeader:(BOOL)hideGlyphInHeader;
- (void)setIndentation:(unsigned long long)indentation;
- (void)setMinimumMenuItems:(unsigned long long)minimumMenuItems;
- (void)setVisibleMenuItems:(double)visibleMenuItems;
- (void)scrollToTop:(BOOL)animated;

// 子类需要调用 super 的交互/生命周期方法（iOS 16.0.2 实测存在）。
- (BOOL)shouldBeginTransitionToExpandedContentModule;
- (void)willTransitionToExpandedContentMode:(BOOL)willTransition;
- (void)didTransitionToExpandedContentMode:(BOOL)didTransition;
- (void)buttonTapped:(id)sender forEvent:(nullable UIEvent *)event;
- (void)buttonTouchDown:(id)sender forEvent:(nullable UIEvent *)event;
- (void)controlCenterWillPresent;
- (void)controlCenterDidDismiss;

@end

NS_ASSUME_NONNULL_END
