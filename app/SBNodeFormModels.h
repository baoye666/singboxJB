#import <Foundation/Foundation.h>

NS_ASSUME_NONNULL_BEGIN

typedef NS_ENUM(NSInteger, SBNodeFormFieldKind) {
	SBNodeFormFieldKindText = 0,
	SBNodeFormFieldKindSecret,
	SBNodeFormFieldKindNumber,
	SBNodeFormFieldKindToggle,
	SBNodeFormFieldKindSelect,
	SBNodeFormFieldKindMultiline,
	SBNodeFormFieldKindInfo,
};

/// 下拉选项：title 展示，value 提交给后端（空字符串表示不设置）。
@interface SBNodeFormOption : NSObject
@property (nonatomic, copy) NSString *title;
@property (nonatomic, copy) NSString *value;
+ (instancetype)optionWithTitle:(NSString *)title value:(NSString *)value;
@end

/// 单个表单字段。visibleWhen 为 nil 表示始终显示，否则按当前字段值动态显隐。
@interface SBNodeFormField : NSObject
@property (nonatomic, copy) NSString *key;
@property (nonatomic, copy) NSString *title;
@property (nonatomic, copy) NSString *placeholder;
@property (nonatomic, copy, nullable) NSString *footer;
@property (nonatomic, assign) SBNodeFormFieldKind kind;
@property (nonatomic, copy) NSArray<SBNodeFormOption *> *options;
@property (nonatomic, strong, nullable) id defaultValue;
@property (nonatomic, assign) BOOL required;
@property (nonatomic, copy, nullable) BOOL (^visibleWhen)(NSDictionary<NSString *, id> *values);

+ (instancetype)textFieldWithKey:(NSString *)key
                           title:(NSString *)title
                     placeholder:(NSString *)placeholder
                      defaultVal:(nullable id)defaultVal
                        required:(BOOL)required;
+ (instancetype)secretFieldWithKey:(NSString *)key
                             title:(NSString *)title
                       placeholder:(NSString *)placeholder
                          required:(BOOL)required;
+ (instancetype)numberFieldWithKey:(NSString *)key
                             title:(NSString *)title
                       placeholder:(NSString *)placeholder
                        defaultVal:(nullable id)defaultVal
                          required:(BOOL)required;
+ (instancetype)toggleFieldWithKey:(NSString *)key
                             title:(NSString *)title
                        defaultVal:(BOOL)defaultVal;
+ (instancetype)selectFieldWithKey:(NSString *)key
                             title:(NSString *)title
                           options:(NSArray<SBNodeFormOption *> *)options
                        defaultVal:(nullable NSString *)defaultVal;
+ (instancetype)multilineFieldWithKey:(NSString *)key
                                title:(NSString *)title
                          placeholder:(NSString *)placeholder;
+ (instancetype)infoFieldWithText:(NSString *)text;
@end

@interface SBNodeFormSection : NSObject
@property (nonatomic, copy, nullable) NSString *title;
@property (nonatomic, copy, nullable) NSString *footer;
@property (nonatomic, copy) NSArray<SBNodeFormField *> *fields;
+ (instancetype)sectionWithTitle:(nullable NSString *)title
                          footer:(nullable NSString *)footer
                          fields:(NSArray<SBNodeFormField *> *)fields;
@end

/// 一种协议对应的完整表单描述。
@interface SBNodeFormProtocol : NSObject
@property (nonatomic, copy) NSString *type;
@property (nonatomic, copy) NSString *title;
@property (nonatomic, copy) NSString *subtitle;
@property (nonatomic, assign) NSInteger defaultPort;
@property (nonatomic, assign) BOOL common;
@property (nonatomic, copy) NSArray<SBNodeFormSection *> *sections;
@end

NS_ASSUME_NONNULL_END
