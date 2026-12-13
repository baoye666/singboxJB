#import "SBNodeFormModels.h"

@implementation SBNodeFormOption
+ (instancetype)optionWithTitle:(NSString *)title value:(NSString *)value {
	SBNodeFormOption *o = [[SBNodeFormOption alloc] init];
	o.title = title;
	o.value = value;
	return o;
}
@end

@implementation SBNodeFormField
+ (instancetype)baseFieldWithKey:(NSString *)key title:(NSString *)title kind:(SBNodeFormFieldKind)kind {
	SBNodeFormField *f = [[SBNodeFormField alloc] init];
	f.key = key;
	f.title = title;
	f.kind = kind;
	f.options = @[];
	return f;
}

+ (instancetype)textFieldWithKey:(NSString *)key
                           title:(NSString *)title
                     placeholder:(NSString *)placeholder
                      defaultVal:(id)defaultVal
                        required:(BOOL)required {
	SBNodeFormField *f = [self baseFieldWithKey:key title:title kind:SBNodeFormFieldKindText];
	f.placeholder = placeholder;
	f.defaultValue = defaultVal ?: @"";
	f.required = required;
	return f;
}

+ (instancetype)secretFieldWithKey:(NSString *)key
                             title:(NSString *)title
                       placeholder:(NSString *)placeholder
                          required:(BOOL)required {
	SBNodeFormField *f = [self baseFieldWithKey:key title:title kind:SBNodeFormFieldKindSecret];
	f.placeholder = placeholder;
	f.defaultValue = @"";
	f.required = required;
	return f;
}

+ (instancetype)numberFieldWithKey:(NSString *)key
                             title:(NSString *)title
                       placeholder:(NSString *)placeholder
                        defaultVal:(id)defaultVal
                          required:(BOOL)required {
	SBNodeFormField *f = [self baseFieldWithKey:key title:title kind:SBNodeFormFieldKindNumber];
	f.placeholder = placeholder;
	f.defaultValue = defaultVal ?: @"";
	f.required = required;
	return f;
}

+ (instancetype)toggleFieldWithKey:(NSString *)key
                             title:(NSString *)title
                        defaultVal:(BOOL)defaultVal {
	SBNodeFormField *f = [self baseFieldWithKey:key title:title kind:SBNodeFormFieldKindToggle];
	f.defaultValue = @(defaultVal);
	return f;
}

+ (instancetype)selectFieldWithKey:(NSString *)key
                             title:(NSString *)title
                           options:(NSArray<SBNodeFormOption *> *)options
                        defaultVal:(NSString *)defaultVal {
	SBNodeFormField *f = [self baseFieldWithKey:key title:title kind:SBNodeFormFieldKindSelect];
	f.options = options ?: @[];
	f.defaultValue = defaultVal ?: @"";
	return f;
}

+ (instancetype)multilineFieldWithKey:(NSString *)key
                                title:(NSString *)title
                          placeholder:(NSString *)placeholder {
	SBNodeFormField *f = [self baseFieldWithKey:key title:title kind:SBNodeFormFieldKindMultiline];
	f.placeholder = placeholder;
	f.defaultValue = @"";
	return f;
}

+ (instancetype)infoFieldWithText:(NSString *)text {
	SBNodeFormField *f = [self baseFieldWithKey:@"__info__" title:text kind:SBNodeFormFieldKindInfo];
	return f;
}
@end

@implementation SBNodeFormSection
+ (instancetype)sectionWithTitle:(NSString *)title
                          footer:(NSString *)footer
                          fields:(NSArray<SBNodeFormField *> *)fields {
	SBNodeFormSection *s = [[SBNodeFormSection alloc] init];
	s.title = title;
	s.footer = footer;
	s.fields = fields ?: @[];
	return s;
}
@end

@implementation SBNodeFormProtocol
@end
