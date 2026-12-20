//go:build darwin && cgo

#import <Cocoa/Cocoa.h>
extern void KDLaunch(char *value);
@interface KDApp : NSObject <NSApplicationDelegate>
@property(nonatomic) NSInteger active;
@property(nonatomic) BOOL requested;
@end

@implementation KDApp
- (void)settings {
    self.active++;
    KDLaunch(NULL);
}
- (void)applicationDidFinishLaunching:(NSNotification *)note {
    if (!self.requested) [self settings];
}
- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)flag {
    [self settings];
    return NO;
}
- (void)application:(NSApplication *)app openURLs:(NSArray<NSURL *> *)urls {
    self.requested = YES;
    for (NSURL *url in urls) {
        self.active++;
        NSURLComponents *parts = [NSURLComponents componentsWithURL:url resolvingAgainstBaseURL:NO];
        NSString *action = parts.host;
        for (NSURLQueryItem *part in parts.queryItems)
            if ([part.name isEqual:@"aktion"] || [part.name isEqual:@"action"]) action = part.value;
        if (!action.length || [action isEqual:@"record"]) {
            [NSApp activateIgnoringOtherApps:YES];
            if (@available(macOS 14.0, *)) [NSApp yieldActivationToApplicationWithBundleIdentifier:@"de.kienzledoku.record.window"];
        }
        KDLaunch((char *)url.absoluteString.UTF8String);
    }
}
@end

static KDApp *delegate;
int KDRun(void) {
    @autoreleasepool {
        if (![NSBundle.mainBundle.bundleIdentifier isEqualToString:@"de.kienzledoku.connect.unified"]) return 0;
        [NSApplication sharedApplication];
        delegate = [KDApp new];
        NSApp.delegate = delegate;
        [NSApp run];
        return 1;
    }
}

void KDFinish(const char *error) {
    @autoreleasepool {
        NSString *message = error ? [NSString stringWithUTF8String:error] : nil;
        dispatch_async(dispatch_get_main_queue(), ^{
            if (message) {
                NSAlert *alert = [[NSAlert alloc] init];
                alert.messageText = @"KienzleDoku Connect";
                alert.informativeText = message;
                [NSApp activateIgnoringOtherApps:YES];
                [alert runModal];
                [alert release];
            }
            delegate.active -= 1;
            if (delegate.active == 0) [NSApp terminate:nil];
        });
    }
}
