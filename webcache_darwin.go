//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework WebKit
#import <WebKit/WebKit.h>

static void clearWebCache(void) {
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
		NSSet *kinds = [NSSet setWithObjects:WKWebsiteDataTypeDiskCache, WKWebsiteDataTypeMemoryCache, nil];
		[[WKWebsiteDataStore defaultDataStore] removeDataOfTypes:kinds
			modifiedSince:[NSDate dateWithTimeIntervalSince1970:0]
			completionHandler:^{ dispatch_semaphore_signal(done); }];
	});
	dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC));
}
*/
import "C"

import "context"

// clearWebCache drops the copies of pages, scripts and styles the web view
// kept, so the side panel shows what is running now. See webcache_windows.go.
func clearWebCache(context.Context) { C.clearWebCache() }
