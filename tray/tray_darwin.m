#import <Cocoa/Cocoa.h>

#include "tray_darwin.h"
#include "_cgo_export.h"

@interface FuritoTrayTarget : NSObject
- (void)choose:(NSMenuItem *)sender;
@end

@implementation FuritoTrayTarget
- (void)choose:(NSMenuItem *)sender {
	furitoTrayAction((int)sender.tag);
}
@end

// Só a thread principal mexe nestes.
static NSStatusItem *statusItem;
static FuritoTrayTarget *target;

static NSImage *image_from(furito_tray_png small, furito_tray_png large) {
	NSImage *image = [[NSImage alloc] initWithSize:NSMakeSize(18, 18)];
	furito_tray_png pngs[] = {small, large};
	for (int i = 0; i < 2; i++) {
		NSBitmapImageRep *rep = [NSBitmapImageRep imageRepWithData:[NSData dataWithBytes:pngs[i].data length:pngs[i].len]];
		if (rep == nil) continue;
		rep.size = image.size; // a de 36 pixels é a das telas Retina
		[image addRepresentation:rep];
	}
	image.template = YES;
	return image;
}

void furito_tray_show(furito_tray_png small, furito_tray_png large, const char *tooltip, const furito_tray_item *items, int count) {
	@autoreleasepool {
		NSImage *image = image_from(small, large);
		NSString *tip = @(tooltip);
		NSMutableArray<NSDictionary *> *lines = [NSMutableArray arrayWithCapacity:count];
		for (int i = 0; i < count; i++) {
			[lines addObject:@{
				@"separator" : @(items[i].separator != 0),
				@"label" : @(items[i].label),
				@"action" : @(items[i].action),
				@"checked" : @(items[i].checked != 0),
				@"enabled" : @(items[i].enabled != 0),
			}];
		}
		dispatch_async(dispatch_get_main_queue(), ^{
			if (statusItem == nil) {
				target = [FuritoTrayTarget new];
				statusItem = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
				statusItem.menu = [NSMenu new];
				statusItem.menu.autoenablesItems = NO;
			}
			statusItem.button.image = image;
			statusItem.button.toolTip = tip;
			statusItem.button.accessibilityLabel = tip;

			// As linhas são trocadas no lugar: o menu pode estar aberto.
			NSMenu *menu = statusItem.menu;
			if (menu.numberOfItems != (NSInteger)lines.count) {
				[menu removeAllItems];
				for (NSDictionary *line in lines) {
					if ([line[@"separator"] boolValue]) {
						[menu addItem:NSMenuItem.separatorItem];
						continue;
					}
					NSInteger tag = [line[@"action"] integerValue];
					NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:@"" action:tag ? @selector(choose:) : nil keyEquivalent:@""];
					item.target = target;
					item.tag = tag;
					[menu addItem:item];
				}
			}
			[lines enumerateObjectsUsingBlock:^(NSDictionary *line, NSUInteger i, BOOL *stop) {
				if ([line[@"separator"] boolValue]) return;
				NSMenuItem *item = [menu itemAtIndex:(NSInteger)i];
				item.title = line[@"label"];
				item.state = [line[@"checked"] boolValue] ? NSControlStateValueOn : NSControlStateValueOff;
				item.enabled = [line[@"enabled"] boolValue];
			}];
		});
	}
}

void furito_tray_close_hides(int on) {
	dispatch_async(dispatch_get_main_queue(), ^{
		// O Wails só deixa escolher isto antes de criar a janela
		// (HideWindowOnClose), mas quem decide na hora é esta propriedade do
		// delegate dela. Se uma versão futura não a tiver, fechar a janela
		// volta a encerrar o app.
		for (NSWindow *window in NSApp.windows) {
			NSObject *delegate = (NSObject *)window.delegate;
			if ([delegate respondsToSelector:NSSelectorFromString(@"setHideOnClose:")]) {
				[delegate setValue:@(on != 0) forKey:@"hideOnClose"];
			}
		}
	});
}

void furito_tray_remove(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (statusItem == nil) return;
		[NSStatusBar.systemStatusBar removeStatusItem:statusItem];
		statusItem = nil;
	});
}
