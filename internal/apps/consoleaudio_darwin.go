//go:build darwin && cgo

package apps

/*
#include <CoreAudio/CoreAudio.h>
#include <AudioToolbox/AudioHardwareService.h>
#include <CoreFoundation/CoreFoundation.h>
#include <CommonCrypto/CommonDigest.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

static int read_property(AudioObjectID id, AudioObjectPropertySelector property,
                         AudioObjectPropertyScope scope, UInt32 bytes, void *result) {
    AudioObjectPropertyAddress address = {property, scope, kAudioObjectPropertyElementMain};
    UInt32 actual = bytes;
    return AudioObjectGetPropertyData(id, &address, 0, NULL, &actual, result) == noErr && actual == bytes;
}

static AudioObjectID default_device(AudioObjectPropertySelector property) {
    AudioObjectID id = kAudioObjectUnknown;
    if (!read_property(kAudioObjectSystemObject, property, kAudioObjectPropertyScopeGlobal, sizeof(id), &id))
        return kAudioObjectUnknown;
    return id;
}

static const char *mute_switch(AudioObjectID id, AudioObjectPropertyScope scope) {
    UInt32 value;
    return id && read_property(id, kAudioDevicePropertyMute, scope, sizeof(value), &value)
               ? (value ? "on" : "off") : "";
}

static int output_level(AudioObjectID id) {
    Float32 level = 0;
    if (!id || (!read_property(id, kAudioHardwareServiceDeviceProperty_VirtualMainVolume,
                              kAudioDevicePropertyScopeOutput, sizeof(level), &level) &&
                !read_property(id, kAudioDevicePropertyVolumeScalar,
                              kAudioDevicePropertyScopeOutput, sizeof(level), &level))) return -1;
    if (!isfinite(level) || level < 0 || level > 1) return -1;
    return level == 0 ? 0 : (int)fmax(1, round(level * 100));
}

typedef struct {
    AudioObjectID device;
    char token[96];
    int level, muteWritable, gainWritable;
    const char *mute;
} Input;

static int writable_input(AudioObjectID id, AudioObjectPropertySelector property) {
    AudioObjectPropertyAddress address = {property, kAudioDevicePropertyScopeInput, kAudioObjectPropertyElementMain};
    Boolean writable = false;
    return AudioObjectIsPropertySettable(id, &address, &writable) == noErr && writable;
}

static Input input_state(void) {
    Input in = {.level = -1, .mute = ""};
    in.device = default_device(kAudioHardwarePropertyDefaultInputDevice);
    if (!in.device) return in;
    in.mute = mute_switch(in.device, kAudioDevicePropertyScopeInput);
    in.muteWritable = in.mute[0] && writable_input(in.device, kAudioDevicePropertyMute);
    Float32 level;
    if (read_property(in.device, kAudioDevicePropertyVolumeScalar, kAudioDevicePropertyScopeInput,
                      sizeof(level), &level) && isfinite(level) && level >= 0 && level <= 1) {
        in.level = level == 0 ? 0 : (int)fmax(1, round(level * 100));
        in.gainWritable = writable_input(in.device, kAudioDevicePropertyVolumeScalar);
    }
    if (!in.muteWritable && !in.gainWritable) return in;
    CFStringRef uid = NULL;
    if (!read_property(in.device, kAudioDevicePropertyDeviceUID, kAudioObjectPropertyScopeGlobal, sizeof(uid), &uid) || !uid) return in;
    CFDataRef data = CFStringCreateExternalRepresentation(NULL, uid, kCFStringEncodingUTF8, 0);
    CFRelease(uid);
    if (!data) return in;
    if (CFDataGetLength(data) <= 0) { CFRelease(data); return in; }
    unsigned char hash[CC_SHA256_DIGEST_LENGTH];
    CC_SHA256(CFDataGetBytePtr(data), (CC_LONG)CFDataGetLength(data), hash);
    CFRelease(data);
    int offset = snprintf(in.token, sizeof(in.token), "%u-", in.device);
    for (size_t i = 0; i < sizeof(hash); ++i) snprintf(in.token + offset + 2*i, 3, "%02x", hash[i]);
    return in;
}

static void deviceName(AudioObjectID id, char *text, size_t n) {
    CFStringRef name = NULL;
    if (id && read_property(id,kAudioObjectPropertyName,kAudioObjectPropertyScopeGlobal,sizeof(name),&name) && name) {
      if(!CFStringGetCString(name,text,n,kCFStringEncodingUTF8)) text[0]=0;
      CFRelease(name);
    }
}

typedef struct {
    Input in;
    char inputName[512], outputName[512];
    int outputLevel;
    const char *outputMute;
} ConsoleAudio;

enum { ReadAudio, SetGain, RestoreMutedGain, MuteInput, UnmuteInput };

static const char *console_audio(const char *expected, int change, int want, ConsoleAudio *out) {
    Input in = input_state();
    if (change != ReadAudio) {
        if (!in.token[0] || strcmp(in.token,expected) ||
            default_device(kAudioHardwarePropertyDefaultInputDevice) != in.device) return "INPUT CHANGED";
        int useSwitch = change == MuteInput || change == UnmuteInput;
        int muted = !strcmp(in.mute,"on");
        if (useSwitch) {
            if (!in.muteWritable) return "READ ONLY";
            if (in.level != want || muted == (change == MuteInput)) return "INPUT CHANGED";
            UInt32 value = change == MuteInput;
            AudioObjectPropertyAddress sw = {kAudioDevicePropertyMute,kAudioDevicePropertyScopeInput,kAudioObjectPropertyElementMain};
            if (AudioObjectSetPropertyData(in.device,&sw,0,NULL,sizeof(value),&value) != noErr) return "CHECK MUTE";
        } else {
            // Only an explicit restore can touch gain while muted, and the
            // mute bit must still be writable for the subsequent unmute.
            if (!in.gainWritable || (muted && !in.muteWritable)) return "READ ONLY";
            if (muted != (change == RestoreMutedGain) || (in.level > 0) != (want == 0) ||
                (want == 0 && in.muteWritable)) return "INPUT CHANGED";
            Float32 value = (Float32)want / 100;
            AudioObjectPropertyAddress gain = {kAudioDevicePropertyVolumeScalar,kAudioDevicePropertyScopeInput,kAudioObjectPropertyElementMain};
            if (AudioObjectSetPropertyData(in.device,&gain,0,NULL,sizeof(value),&value) != noErr) return "CHECK LEVEL";
        }
        // Some inputs publish their new property asynchronously. Only read
        // during this short wait, never issue a second write.
        for (int attempt = 0; ; ++attempt) {
            in = input_state();
            if (strcmp(in.token,expected)) return "INPUT CHANGED";
            if (useSwitch) {
                if (!strcmp(in.mute,change == MuteInput ? "on" : "off")) break;
            } else {
                if (muted != !strcmp(in.mute,"on")) return "CHECK MUTE";
                if (in.level == want) break;
            }
            if (attempt >= 12) return useSwitch ? "CHECK MUTE" : "CHECK LEVEL";
            usleep(10000);
        }
    }
    AudioObjectID dev=default_device(kAudioHardwarePropertyDefaultOutputDevice);
    out->outputMute=mute_switch(dev,kAudioDevicePropertyScopeOutput);
    out->outputLevel=output_level(dev);
    deviceName(dev,out->outputName,sizeof(out->outputName));
    deviceName(in.device,out->inputName,sizeof(out->inputName));
    if(dev!=default_device(kAudioHardwarePropertyDefaultOutputDevice)){
        out->outputLevel=-1; out->outputMute=""; out->outputName[0]=0;
    }
    if(in.device!=default_device(kAudioHardwarePropertyDefaultInputDevice))return "INPUT CHANGED";
    out->in=in;
    return NULL;
}
*/
import "C"
import (
	"errors"
	"unsafe"
)

// Core Audio levels are percentages, with -1 reserved for a toggle.
func coreAudioLevel(level int) (C.int, bool) {
	if level < -1 || level > 100 {
		return 0, false
	}
	return C.int(int32(level)), true
}

// SystemAudio is read-only unless the caller supplies the identity and direction
// of a displayed device. The write revalidates them and reads the same device back.
func SystemAudio(token, op string, level int) (MacMic, error) {
	gain, valid := coreAudioLevel(level)
	if !valid || !validAudioRequest(token, op, level) {
		return MacMic{}, errors.New("CHECK INPUT")
	}
	var change C.int
	switch op {
	case "mute":
		change = C.MuteInput
	case "unmute":
		change = C.UnmuteInput
	case "restore":
		change = C.RestoreMutedGain
	case "on", "off":
		change = C.SetGain
	}
	expected := C.CString(token)
	defer C.free(unsafe.Pointer(expected))
	var r C.ConsoleAudio
	if reason := C.console_audio(expected, change, gain, &r); reason != nil {
		return MacMic{}, errors.New(C.GoString(reason))
	}
	return MacMic{
		Known: r.in.level >= 0, Volume: max(0, int(r.in.level)), DeviceID: C.GoString(&r.in.token[0]),
		MuteWritable: r.in.muteWritable != 0, GainWritable: r.in.gainWritable != 0,
		InputMute: C.GoString(r.in.mute), OutputMute: C.GoString(r.outputMute),
		InputName: C.GoString(&r.inputName[0]), OutputName: C.GoString(&r.outputName[0]),
		OutputKnown: r.outputLevel >= 0, OutputVolume: max(0, int(r.outputLevel)),
	}, nil
}
