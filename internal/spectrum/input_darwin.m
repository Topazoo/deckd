//go:build darwin && cgo

#import <AVFoundation/AVFoundation.h>
#import <AudioToolbox/AudioToolbox.h>
#import <CoreAudio/CoreAudio.h>
#include <os/lock.h>
#include <stdatomic.h>

// Request once from the explicit Start path. The completion never starts
// capture: Stop while the system prompt is open permanently cancels that run.
const char *spectrum_permission(bool prompt) {
    @autoreleasepool {
        id usage = [[NSBundle mainBundle] objectForInfoDictionaryKey:@"NSMicrophoneUsageDescription"];
        if (![usage isKindOfClass:[NSString class]] || ![usage length]) return "Missing usage";
        switch ([AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio]) {
        case AVAuthorizationStatusAuthorized:
            return "";
        case AVAuthorizationStatusNotDetermined:
            if (prompt) {
                [AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio
                                        completionHandler:^(BOOL granted) { (void)granted; }];
            }
            return "Allow mic";
        case AVAuthorizationStatusDenied:
            return "Mic denied";
        default:
            return "Mic unavailable";
        }
    }
}

typedef struct spectrum_input {
    AudioQueueRef queue;
    os_unfair_lock lock;
    atomic_bool closing;
    int size, next, filled;
    bool fresh;
    float ring[];
} spectrum_input;

// Never block or allocate on the callback thread. The ring contains only the
// most recent analysis window and is independent of the Go heap.
static void receive(void *ref, AudioQueueRef queue, AudioQueueBufferRef buffer,
                    const AudioTimeStamp *time, UInt32 packets,
                    const AudioStreamPacketDescription *desc) {
    spectrum_input *in = ref;
    if (atomic_load(&in->closing)) return;
    if (os_unfair_lock_trylock(&in->lock)) {
        const float *data = buffer->mAudioData;
        UInt32 frames = buffer->mAudioDataByteSize / sizeof(float);
        for (UInt32 i = 0; i < frames; i++) {
            in->ring[in->next++] = data[i];
            if (in->next == in->size) in->next = 0;
            if (in->filled < in->size) in->filled++;
        }
        if (frames && in->filled == in->size) in->fresh = true;
        os_unfair_lock_unlock(&in->lock);
    }
    if (!atomic_load(&in->closing)) AudioQueueEnqueueBuffer(queue, buffer, 0, NULL);
}

bool spectrum_read(spectrum_input *in, float *samples) {
    os_unfair_lock_lock(&in->lock);
    bool fresh = in->fresh;
    if (fresh) {
        int first = in->size - in->next;
        memcpy(samples, in->ring + in->next, first * sizeof(float));
        memcpy(samples + first, in->ring, in->next * sizeof(float));
        in->fresh = false;
    }
    os_unfair_lock_unlock(&in->lock);
    return fresh;
}

void spectrum_close(spectrum_input *in) {
    atomic_store(&in->closing, true);
    if (in->queue) {
        AudioQueueStop(in->queue, true);
        AudioQueueDispose(in->queue, true);
    }
    memset_s(in->ring, in->size * sizeof(float), 0, in->size * sizeof(float));
    free(in);
}

spectrum_input *spectrum_open(int rate, int size) {
    if (spectrum_permission(false)[0]) return NULL;
    spectrum_input *in = calloc(1, sizeof(*in) + size * sizeof(float));
    if (!in) return NULL;
    atomic_init(&in->closing, false);
    in->lock = (os_unfair_lock)OS_UNFAIR_LOCK_INIT;
    in->size = size;
    AudioStreamBasicDescription format = {
        .mSampleRate = rate,
        .mFormatID = kAudioFormatLinearPCM,
        .mFormatFlags = kAudioFormatFlagsNativeFloatPacked,
        .mBytesPerPacket = sizeof(float),
        .mFramesPerPacket = 1,
        .mBytesPerFrame = sizeof(float),
        .mChannelsPerFrame = 1,
        .mBitsPerChannel = 32,
    };
    if (AudioQueueNewInput(&format, receive, in, NULL, NULL, 0, &in->queue) != noErr) goto fail;
    for (int i = 0; i < 3; i++) {
        AudioQueueBufferRef buffer;
        if (AudioQueueAllocateBuffer(in->queue, 512 * sizeof(float), &buffer) != noErr ||
            AudioQueueEnqueueBuffer(in->queue, buffer, 0, NULL) != noErr) goto fail;
    }
    return in;
fail:
    spectrum_close(in);
    return NULL;
}

bool spectrum_start(spectrum_input *in) {
    return AudioQueueStart(in->queue, NULL) == noErr;
}

// Audio Queue follows the default device; refresh its label independently.
void spectrum_device(char *name, int length) {
    AudioObjectPropertyAddress a = {kAudioHardwarePropertyDefaultInputDevice,
                                    kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
    AudioDeviceID device = kAudioObjectUnknown;
    UInt32 n = sizeof(device);
    if (AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &n, &device) != noErr ||
        device == kAudioObjectUnknown) return;
    a.mSelector = kAudioObjectPropertyName;
    CFStringRef label = NULL;
    n = sizeof(label);
    if (AudioObjectGetPropertyData(device, &a, 0, NULL, &n, &label) != noErr || !label) return;
    if (!CFStringGetCString(label, name, length, kCFStringEncodingUTF8)) name[0] = 0;
    CFRelease(label);
}
