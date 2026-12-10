#import "SBWidgetDaemonClient.h"

static NSString *const kWidgetDaemonBaseURL = @"http://127.0.0.1:19099";

@interface SBWidgetDaemonClient ()
@property (nonatomic, strong) NSURLSession *session;
@end

@implementation SBWidgetDaemonClient

+ (instancetype)sharedClient {
	static SBWidgetDaemonClient *instance = nil;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		instance = [[SBWidgetDaemonClient alloc] init];
	});
	return instance;
}

- (instancetype)init {
	self = [super init];
	if (self) {
		NSURLSessionConfiguration *cfg = [NSURLSessionConfiguration ephemeralSessionConfiguration];
		cfg.timeoutIntervalForRequest = 2.0;
		cfg.timeoutIntervalForResource = 2.5;
		_session = [NSURLSession sessionWithConfiguration:cfg];
	}
	return self;
}

- (void)fetchStatus:(SBWidgetJSONCompletion)completion {
	[self fetchPath:@"/api/status" timeout:1.5 completion:completion];
}

- (void)fetchTraffic:(SBWidgetJSONCompletion)completion {
	[self fetchPath:@"/api/traffic" timeout:1.2 completion:completion];
}

- (void)fetchPath:(NSString *)path timeout:(NSTimeInterval)timeout completion:(SBWidgetJSONCompletion)completion {
	NSURL *url = [NSURL URLWithString:[kWidgetDaemonBaseURL stringByAppendingString:path]];
	NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:url
	                                                   cachePolicy:NSURLRequestReloadIgnoringLocalCacheData
	                                               timeoutInterval:timeout];
	req.HTTPMethod = @"GET";
	NSURLSessionDataTask *task = [self.session dataTaskWithRequest:req
	                                            completionHandler:^(NSData * _Nullable data, NSURLResponse * _Nullable response, NSError * _Nullable error) {
		if (error != nil) {
			dispatch_async(dispatch_get_main_queue(), ^{
				completion(nil, error);
			});
			return;
		}
		NSHTTPURLResponse *httpResp = (NSHTTPURLResponse *)response;
		if (httpResp.statusCode >= 400) {
			NSError *apiErr = [NSError errorWithDomain:@"SingBoxJBWidget"
			                                      code:httpResp.statusCode
			                                  userInfo:@{NSLocalizedDescriptionKey: [NSString stringWithFormat:@"HTTP %ld", (long)httpResp.statusCode]}];
			dispatch_async(dispatch_get_main_queue(), ^{
				completion(nil, apiErr);
			});
			return;
		}
		id obj = nil;
		if (data.length > 0) {
			obj = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL];
		}
		NSDictionary *dict = [obj isKindOfClass:[NSDictionary class]] ? (NSDictionary *)obj : nil;
		if (dict == nil) {
			NSError *parseErr = [NSError errorWithDomain:@"SingBoxJBWidget"
			                                        code:-1
			                                    userInfo:@{NSLocalizedDescriptionKey: @"守护进程返回格式错误"}];
			dispatch_async(dispatch_get_main_queue(), ^{
				completion(nil, parseErr);
			});
			return;
		}
		dispatch_async(dispatch_get_main_queue(), ^{
			completion(dict, nil);
		});
	}];
	[task resume];
}

@end
