//go:build darwin && cgo

#import <AppKit/AppKit.h>

// Read only the installed app's Finder icon. The deck does not redistribute it.
void *desk_browser_icon(const char *name, int *size) {
    @autoreleasepool {
        NSString *app=[NSString stringWithUTF8String:name];
        if (!app || [app containsString:@"/"] || [app containsString:@".."]) return NULL;
        NSString *path=[@"/Applications" stringByAppendingPathComponent:[app stringByAppendingString:@".app"]];
        if (![[NSFileManager defaultManager] fileExistsAtPath:path]) return NULL;
        NSImage *icon=[[NSWorkspace sharedWorkspace] iconForFile:path];
        NSRect rect=NSMakeRect(0,0,96,96);
        CGImageRef cg=[icon CGImageForProposedRect:&rect context:nil hints:nil];
        if (!cg) return NULL;
        NSBitmapImageRep *rep=[[NSBitmapImageRep alloc] initWithCGImage:cg];
        NSData *data=[rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        [rep release];
        if (!data || data.length>8*1024*1024) return NULL;
        void *buf=malloc(data.length);
        if (buf) { *size=(int)data.length; memcpy(buf,data.bytes,data.length); }
        return buf;
    }
}
