//go:build darwin

package app

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>
#include <math.h>

static NSRect karsaRestoreFrame;
static BOOL karsaHasRestoreFrame = NO;
static NSTimer *karsaFrameAnimationTimer = nil;
static BOOL karsaTrafficLightObserversInstalled = NO;
static const CGFloat karsaFrameTolerance = 2.0;
static const NSTimeInterval karsaAnimationDuration = 0.24;
static const NSTimeInterval karsaAnimationInterval = 1.0 / 60.0;

static void karsaAlignTrafficLightsForWindow(NSWindow *window);
static void karsaAlignTrafficLightsOnMain(void);
static void karsaScheduleTrafficLightAlignment(void);

@interface KarsaFrameAnimation : NSObject
@property (assign) NSWindow *window;
@property (assign) NSRect fromFrame;
@property (assign) NSRect toFrame;
@property (assign) NSTimeInterval startTime;
@end

@implementation KarsaFrameAnimation
@end

static BOOL karsaFrameMatches(NSRect left, NSRect right) {
	return fabs(left.origin.x - right.origin.x) <= karsaFrameTolerance &&
		fabs(left.origin.y - right.origin.y) <= karsaFrameTolerance &&
		fabs(left.size.width - right.size.width) <= karsaFrameTolerance &&
		fabs(left.size.height - right.size.height) <= karsaFrameTolerance;
}

static CGFloat karsaEaseInOutCubic(CGFloat progress) {
	if (progress < 0.5) {
		return 4.0 * progress * progress * progress;
	}
	return 1.0 - pow(-2.0 * progress + 2.0, 3.0) / 2.0;
}

static CGFloat karsaInterpolate(CGFloat from, CGFloat to, CGFloat progress) {
	return from + (to - from) * progress;
}

static NSRect karsaInterpolateFrame(NSRect fromFrame, NSRect toFrame, CGFloat progress) {
	return NSMakeRect(
		karsaInterpolate(fromFrame.origin.x, toFrame.origin.x, progress),
		karsaInterpolate(fromFrame.origin.y, toFrame.origin.y, progress),
		karsaInterpolate(fromFrame.size.width, toFrame.size.width, progress),
		karsaInterpolate(fromFrame.size.height, toFrame.size.height, progress)
	);
}

static void karsaStopFrameAnimation(void) {
	if (karsaFrameAnimationTimer != nil) {
		[karsaFrameAnimationTimer invalidate];
		karsaFrameAnimationTimer = nil;
	}
}

static void karsaFrameAnimationTick(NSTimer *timer) {
	KarsaFrameAnimation *animation = [timer userInfo];
	if (animation == nil || animation.window == nil) {
		karsaStopFrameAnimation();
		return;
	}

	NSTimeInterval elapsed = [NSDate timeIntervalSinceReferenceDate] - animation.startTime;
	CGFloat progress = MIN(MAX(elapsed / karsaAnimationDuration, 0.0), 1.0);
	NSRect nextFrame = karsaInterpolateFrame(animation.fromFrame, animation.toFrame, karsaEaseInOutCubic(progress));

	[animation.window setFrame:nextFrame display:YES animate:NO];
	karsaAlignTrafficLightsForWindow(animation.window);

	if (progress >= 1.0) {
		[animation.window setFrame:animation.toFrame display:YES animate:NO];
		karsaAlignTrafficLightsForWindow(animation.window);
		karsaStopFrameAnimation();
	}
}

static void karsaSetFrameAnimated(NSWindow *window, NSRect targetFrame) {
	karsaStopFrameAnimation();

	KarsaFrameAnimation *animation = [KarsaFrameAnimation new];
	animation.window = window;
	animation.fromFrame = [window frame];
	animation.toFrame = targetFrame;
	animation.startTime = [NSDate timeIntervalSinceReferenceDate];

	karsaFrameAnimationTimer = [NSTimer scheduledTimerWithTimeInterval:karsaAnimationInterval
		target:[NSBlockOperation blockOperationWithBlock:^{
			karsaFrameAnimationTick(karsaFrameAnimationTimer);
		}]
		selector:@selector(main)
		userInfo:animation
		repeats:YES];
	[animation release];
}

static NSWindow* karsaCurrentWindow(void) {
	NSWindow *window = [NSApp keyWindow];
	if (window == nil) {
		window = [NSApp mainWindow];
	}
	if (window == nil && [[NSApp windows] count] > 0) {
		window = [[NSApp windows] objectAtIndex:0];
	}
	return window;
}

static void karsaAlignTrafficLightsForWindow(NSWindow *window) {
	if (window == nil) {
		return;
	}

	NSButton *closeButton = [window standardWindowButton:NSWindowCloseButton];
	NSButton *minimizeButton = [window standardWindowButton:NSWindowMiniaturizeButton];
	NSButton *zoomButton = [window standardWindowButton:NSWindowZoomButton];
	if (closeButton == nil || minimizeButton == nil || zoomButton == nil) {
		return;
	}

	// Keep the system traffic lights visually centered in the 44px app header.
	const CGFloat targetCenterFromTop = 22.0;
	NSArray *buttons = @[closeButton, minimizeButton, zoomButton];
	for (NSButton *button in buttons) {
		NSRect frame = [button frame];
		NSView *superview = [button superview];
		CGFloat containerHeight = superview == nil ? 44.0 : NSHeight([superview bounds]);
		frame.origin.y = containerHeight - targetCenterFromTop - (frame.size.height / 2.0);
		[button setFrame:frame];
	}
}

static void karsaAlignTrafficLightsOnMain(void) {
	karsaAlignTrafficLightsForWindow(karsaCurrentWindow());
}

static void karsaScheduleTrafficLightAlignment(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		karsaAlignTrafficLightsOnMain();
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.2 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
			karsaAlignTrafficLightsOnMain();
		});
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.5 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
			karsaAlignTrafficLightsOnMain();
		});
	});
}

static void karsaInstallTrafficLightObservers(void) {
	if (karsaTrafficLightObserversInstalled) {
		return;
	}
	karsaTrafficLightObserversInstalled = YES;

	NSNotificationCenter *center = [NSNotificationCenter defaultCenter];
	NSArray *names = @[
		NSWindowDidEnterFullScreenNotification,
		NSWindowDidExitFullScreenNotification,
		NSWindowDidResizeNotification,
		NSWindowDidBecomeKeyNotification
	];
	for (NSNotificationName name in names) {
		[center addObserverForName:name
			object:nil
			queue:[NSOperationQueue mainQueue]
			usingBlock:^(__unused NSNotification *notification) {
				karsaScheduleTrafficLightAlignment();
			}];
	}
}

static void karsaAlignTrafficLights(void) {
	karsaInstallTrafficLightObservers();
	karsaScheduleTrafficLightAlignment();
}

static int karsaToggleTitlebarMaximiseOnMain(void) {
	NSWindow *window = karsaCurrentWindow();
	if (window == nil) {
		return 0;
	}

	NSScreen *screen = [window screen];
	if (screen == nil) {
		screen = [NSScreen mainScreen];
	}
	if (screen == nil) {
		return 0;
	}

	NSRect currentFrame = [window frame];
	NSRect targetFrame = [screen visibleFrame];

	if (karsaFrameMatches(currentFrame, targetFrame)) {
		if (!karsaHasRestoreFrame) {
			return 1;
		}
		karsaSetFrameAnimated(window, karsaRestoreFrame);
		karsaHasRestoreFrame = NO;
		return 1;
	}

	karsaRestoreFrame = currentFrame;
	karsaHasRestoreFrame = YES;
	karsaSetFrameAnimated(window, targetFrame);
	return 1;
}

static int karsaToggleTitlebarMaximise(void) {
	if ([NSThread isMainThread]) {
		return karsaToggleTitlebarMaximiseOnMain();
	}

	__block int ok = 0;
	dispatch_sync(dispatch_get_main_queue(), ^{
		ok = karsaToggleTitlebarMaximiseOnMain();
	});
	return ok;
}
*/
import "C"

import wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

func (a *App) AlignTrafficLights() {
	C.karsaAlignTrafficLights()
}

func (a *App) ToggleTitlebarMaximise() {
	if C.karsaToggleTitlebarMaximise() == 1 {
		return
	}
	if a.ctx != nil {
		wailsRuntime.WindowToggleMaximise(a.ctx)
	}
}
