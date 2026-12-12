#import "SBCCDaemonClient.h"

static NSString *const kCCDaemonBaseURL = @"http://127.0.0.1:19099";

@interface SBCCDaemonClient ()
@property (nonatomic, strong) NSURLSession *session;
@end

@implementation SBCCDaemonClient

+ (instancetype)sharedClient {
	static SBCCDaemonClient *instance = nil;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		instance = [[SBCCDaemonClient alloc] init];
	});
	return instance;
}

- (instancetype)init {
	self = [super init];
	if (self) {
		NSURLSessionConfiguration *cfg = [NSURLSessionConfiguration ephemeralSessionConfiguration];
		cfg.timeoutIntervalForRequest = 3.0;
		cfg.timeoutIntervalForResource = 20.0;
		cfg.allowsCellularAccess = NO;
		_session = [NSURLSession sessionWithConfiguration:cfg];
	}
	return self;
}

- (void)fetchStatus:(SBCCJSONCompletion)completion {
	[self requestPath:@"/api/status" method:@"GET" body:nil timeout:2.0 completion:completion];
}

- (void)fetchNodes:(SBCCJSONCompletion)completion {
	[self requestPath:@"/api/nodes" method:@"GET" body:nil timeout:2.0 completion:completion];
}

- (void)selectNode:(NSString *)nodeID
              mode:(NSString *)mode
  restartIfRunning:(BOOL)restartIfRunning
         completion:(SBCCJSONCompletion)completion {
	NSDictionary *body = @{
		@"mode": mode.length > 0 ? mode : @"rule",
		@"node_id": nodeID,
		@"restart_if_running": @(restartIfRunning),
	};
	[self requestPath:@"/api/selection" method:@"POST" body:body timeout:20.0 completion:completion];
}

- (void)startProxy:(SBCCJSONCompletion)completion {
	[self requestPath:@"/api/start" method:@"POST" body:@{@"force": @(NO)} timeout:20.0 completion:completion];
}

- (void)stopProxy:(SBCCJSONCompletion)completion {
	[self requestPath:@"/api/stop" method:@"POST" body:@{} timeout:12.0 completion:completion];
}

- (void)requestPath:(NSString *)path
             method:(NSString *)method
               body:(NSDictionary * _Nullable)body
            timeout:(NSTimeInterval)timeout
         completion:(SBCCJSONCompletion)completion {
	NSURL *url = [NSURL URLWithString:[kCCDaemonBaseURL stringByAppendingString:path]];
	if (url == nil) {
		[self deliverJSON:nil error:[self errorWithCode:-1 message:@"无效的守护进程地址"] completion:completion];
		return;
	}
	NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:url
	                                                   cachePolicy:NSURLRequestReloadIgnoringLocalCacheData
	                                               timeoutInterval:timeout];
	req.HTTPMethod = method;
	if (body != nil) {
		NSError *encodeErr = nil;
		NSData *payload = [NSJSONSerialization dataWithJSONObject:body options:0 error:&encodeErr];
		if (payload == nil) {
			[self deliverJSON:nil error:[self errorWithCode:-1 message:@"请求编码失败"] completion:completion];
			return;
		}
		req.HTTPBody = payload;
		[req setValue:@"application/json" forHTTPHeaderField:@"Content-Type"];
	}

	NSURLSessionDataTask *task = [self.session dataTaskWithRequest:req
	                                            completionHandler:^(NSData * _Nullable data, NSURLResponse * _Nullable response, NSError * _Nullable error) {
		if (error != nil) {
			[self deliverJSON:nil error:error completion:completion];
			return;
		}
		NSHTTPURLResponse *httpResp = [response isKindOfClass:[NSHTTPURLResponse class]] ? (NSHTTPURLResponse *)response : nil;
		NSDictionary *dict = nil;
		if (data.length > 0) {
			id obj = [NSJSONSerialization JSONObjectWithData:data options:0 error:NULL];
			if ([obj isKindOfClass:[NSDictionary class]]) {
				dict = (NSDictionary *)obj;
			}
		}
		if (httpResp != nil && httpResp.statusCode >= 400) {
			id apiMessage = dict[@"error"];
			NSString *message = [apiMessage isKindOfClass:[NSString class]]
				? (NSString *)apiMessage
				: [NSString stringWithFormat:@"HTTP %ld", (long)httpResp.statusCode];
			NSMutableDictionary *info = [NSMutableDictionary dictionary];
			info[NSLocalizedDescriptionKey] = message;
			id code = dict[@"code"];
			if ([code isKindOfClass:[NSString class]]) {
				info[@"code"] = code;
			}
			NSError *apiErr = [NSError errorWithDomain:@"SingBoxJBCC"
			                                      code:httpResp.statusCode
			                                  userInfo:info];
			[self deliverJSON:nil error:apiErr completion:completion];
			return;
		}
		if (dict == nil) {
			[self deliverJSON:nil error:[self errorWithCode:-1 message:@"守护进程返回格式错误"] completion:completion];
			return;
		}
		[self deliverJSON:dict error:nil completion:completion];
	}];
	[task resume];
}

- (NSError *)errorWithCode:(NSInteger)code message:(NSString *)message {
	return [NSError errorWithDomain:@"SingBoxJBCC"
	                           code:code
	                       userInfo:@{NSLocalizedDescriptionKey: message}];
}

- (void)deliverJSON:(NSDictionary * _Nullable)json
              error:(NSError * _Nullable)error
         completion:(SBCCJSONCompletion)completion {
	if (completion == nil) {
		return;
	}
	dispatch_async(dispatch_get_main_queue(), ^{
		completion(json, error);
	});
}

@end
