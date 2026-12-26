#include <AudioToolbox/AudioToolbox.h>
#include <CoreAudio/CoreAudio.h>
#include <dlfcn.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "vpio_darwin.h"
#include "_cgo_export.h"

#define FURITO_MAX_FRAMES 8192

struct FuritoVP {
    AudioUnit unit;
    uintptr_t handle;
    int16_t *capture;
};

// ---------------------------------------------------------------- dispositivos

static UInt32 u32Property(AudioObjectID dev, AudioObjectPropertySelector sel, AudioObjectPropertyScope scope) {
    AudioObjectPropertyAddress addr = {sel, scope, kAudioObjectPropertyElementMain};
    UInt32 value = 0, size = sizeof(value);
    if (AudioObjectGetPropertyData(dev, &addr, 0, NULL, &size, &value) != noErr) {
        return 0;
    }
    return value;
}

static void stringProperty(AudioObjectID dev, AudioObjectPropertySelector sel, char *out, size_t max) {
    AudioObjectPropertyAddress addr = {sel, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain};
    CFStringRef value = NULL;
    UInt32 size = sizeof(value);
    out[0] = 0;
    if (AudioObjectGetPropertyData(dev, &addr, 0, NULL, &size, &value) == noErr && value != NULL) {
        if (!CFStringGetCString(value, out, max, kCFStringEncodingUTF8)) {
            out[0] = 0;
        }
        CFRelease(value);
    }
}

static int isNamed(AudioObjectID dev, const char *name) {
    char other[256];
    stringProperty(dev, kAudioObjectPropertyName, other, sizeof(other));
    return strcmp(other, name) == 0;
}

static int isBuiltIn(AudioObjectID dev, const char *unused) {
    return u32Property(dev, kAudioDevicePropertyTransportType, kAudioObjectPropertyScopeGlobal) ==
           kAudioDeviceTransportTypeBuiltIn;
}

// Procura o primeiro dispositivo com entrada (ou saída) que passe em match.
static AudioObjectID findDevice(int (*match)(AudioObjectID, const char *), const char *arg,
                                AudioObjectPropertyScope scope) {
    AudioObjectPropertyAddress addr = {kAudioHardwarePropertyDevices, kAudioObjectPropertyScopeGlobal,
                                       kAudioObjectPropertyElementMain};
    UInt32 size = 0;
    if (AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &addr, 0, NULL, &size) != noErr || size == 0) {
        return 0;
    }
    AudioObjectID *ids = malloc(size);
    AudioObjectID found = 0;
    if (AudioObjectGetPropertyData(kAudioObjectSystemObject, &addr, 0, NULL, &size, ids) == noErr) {
        for (UInt32 i = 0; i < size / sizeof(ids[0]) && found == 0; i++) {
            if (!match(ids[i], arg)) {
                continue;
            }
            AudioObjectPropertyAddress streams = {kAudioDevicePropertyStreams, scope, kAudioObjectPropertyElementMain};
            UInt32 bytes = 0;
            if (AudioObjectGetPropertyDataSize(ids[i], &streams, 0, NULL, &bytes) == noErr && bytes > 0) {
                found = ids[i];
            }
        }
    }
    free(ids);
    return found;
}

// O microfone e o fone de um headset podem ser dois dispositivos com o mesmo nome.
static AudioObjectID deviceNamed(const char *name, AudioObjectPropertyScope scope) {
    if (name == NULL || name[0] == 0) {
        return 0;
    }
    return findDevice(isNamed, name, scope);
}

static AudioObjectID outputDevice(const char *name) {
    AudioObjectID dev = deviceNamed(name, kAudioObjectPropertyScopeOutput);
    if (dev == 0) {
        dev = u32Property(kAudioObjectSystemObject, kAudioHardwarePropertyDefaultOutputDevice,
                          kAudioObjectPropertyScopeGlobal);
    }
    return dev;
}

// A saída é um alto-falante? USB e Bluetooth tanto podem ser fone como caixa.
static int isSpeaker(AudioObjectID dev) {
    switch (u32Property(dev, kAudioDevicePropertyTransportType, kAudioObjectPropertyScopeGlobal)) {
    case kAudioDeviceTransportTypeBuiltIn:
        return u32Property(dev, kAudioDevicePropertyDataSource, kAudioObjectPropertyScopeOutput) != 'hdpn';
    case kAudioDeviceTransportTypeHDMI:
    case kAudioDeviceTransportTypeDisplayPort:
    case kAudioDeviceTransportTypeAirPlay:
        return 1; // monitor ou TV
    }
    return -1;
}

// Enquanto algum programa usa a unidade de voz do sistema, o microfone embutido
// dos Macs com Apple Silicon deixa de ser um canal só, já tratado, e aparece para
// todos os programas como os três microfones crus, bem mais baixos
// (https://bugzilla.mozilla.org/show_bug.cgi?id=1896938). Quem quiser a voz no
// volume certo precisa abri-lo pela unidade de voz também.
static int rawBuiltInMic(AudioObjectID dev) {
    if (!isBuiltIn(dev, NULL)) {
        return 0;
    }
    AudioObjectPropertyAddress addr = {kAudioDevicePropertyStreamConfiguration, kAudioObjectPropertyScopeInput,
                                       kAudioObjectPropertyElementMain};
    UInt32 size = 0, channels = 0;
    if (AudioObjectGetPropertyDataSize(dev, &addr, 0, NULL, &size) != noErr || size == 0) {
        return 0;
    }
    AudioBufferList *list = malloc(size);
    if (AudioObjectGetPropertyData(dev, &addr, 0, NULL, &size, list) == noErr) {
        for (UInt32 i = 0; i < list->mNumberBuffers; i++) {
            channels += list->mBuffers[i].mNumberChannels;
        }
    }
    free(list);
    return channels > 2; // o embutido dos Macs antigos pode ser estéreo
}

// Algum outro programa está gravando? O sistema só conta isso a partir do
// macOS 14.2.
static int micShared(void) {
    AudioObjectPropertyAddress addr = {kAudioHardwarePropertyProcessObjectList, kAudioObjectPropertyScopeGlobal,
                                       kAudioObjectPropertyElementMain};
    UInt32 size = 0;
    if (!AudioObjectHasProperty(kAudioObjectSystemObject, &addr) ||
        AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &addr, 0, NULL, &size) != noErr) {
        return -1;
    }
    if (size == 0) {
        return 0;
    }
    AudioObjectID *ids = malloc(size);
    int found = 0;
    if (AudioObjectGetPropertyData(kAudioObjectSystemObject, &addr, 0, NULL, &size, ids) != noErr) {
        found = -1;
        size = 0;
    }
    for (UInt32 i = 0; i < size / sizeof(ids[0]) && found == 0; i++) {
        found = u32Property(ids[i], kAudioProcessPropertyIsRunningInput, kAudioObjectPropertyScopeGlobal) != 0 &&
                u32Property(ids[i], kAudioProcessPropertyPID, kAudioObjectPropertyScopeGlobal) != (UInt32)getpid();
    }
    free(ids);
    return found;
}

// Com o microfone de um fone Bluetooth aberto, o fone inteiro passa ao modo de
// chamada: a voz sai, e o som chega, em qualidade de telefone (8 a 24 kHz). Os que
// fazem melhor que isso mostram uma taxa maior, e ficam de fora.
static int isPhoneQuality(AudioObjectID dev) {
    UInt32 transport = u32Property(dev, kAudioDevicePropertyTransportType, kAudioObjectPropertyScopeGlobal);
    if (transport != kAudioDeviceTransportTypeBluetooth && transport != kAudioDeviceTransportTypeBluetoothLE) {
        return 0;
    }
    AudioObjectPropertyAddress addr = {kAudioDevicePropertyNominalSampleRate, kAudioObjectPropertyScopeGlobal,
                                       kAudioObjectPropertyElementMain};
    Float64 rate = 0;
    UInt32 size = sizeof(rate);
    return AudioObjectGetPropertyData(dev, &addr, 0, NULL, &size, &rate) == noErr && rate > 0 && rate <= 24000;
}

void furito_route(const char *input, const char *output, FuritoRoute *route) {
    AudioObjectID in = deviceNamed(input, kAudioObjectPropertyScopeInput);
    if (in == 0) {
        in = u32Property(kAudioObjectSystemObject, kAudioHardwarePropertyDefaultInputDevice,
                         kAudioObjectPropertyScopeGlobal);
    }
    AudioObjectID out = outputDevice(output);
    stringProperty(in, kAudioDevicePropertyDeviceUID, route->input, sizeof(route->input));
    stringProperty(out, kAudioDevicePropertyDeviceUID, route->output, sizeof(route->output));
    route->speaker = out == 0 ? -1 : isSpeaker(out);
    route->rawMic = in != 0 && rawBuiltInMic(in);
    route->shared = route->rawMic ? micShared() : 0;
    route->better[0] = 0;
    AudioObjectID mac = isPhoneQuality(in) ? findDevice(isBuiltIn, NULL, kAudioObjectPropertyScopeInput) : 0;
    if (mac != 0) {
        stringProperty(mac, kAudioObjectPropertyName, route->better, sizeof(route->better));
    }
}

// Mesmo no mínimo, o sistema deixa os outros programas (jogo, música) uns 8 dB
// mais baixos enquanto a unidade de voz está ativa. O Chrome e o Safari desfazem
// isso com esta função do CoreAudio, que não está nos cabeçalhos públicos: se um
// dia ela sumir, o som deles só volta a ficar mais baixo.
static void unduck(AudioObjectID dev) {
    typedef OSStatus (*DuckFn)(AudioDeviceID, Float32, const AudioTimeStamp *, Float32);
    DuckFn duck = (DuckFn)dlsym(RTLD_DEFAULT, "AudioDeviceDuck");
    if (duck != NULL && dev != 0) {
        duck(dev, 1.0f, NULL, 0.2f);
    }
}

// ---------------------------------------------------------------- unidade de voz

// O sistema avisa que há áudio do microfone; buscamos já processado (sem eco).
static OSStatus onInput(void *ref, AudioUnitRenderActionFlags *flags, const AudioTimeStamp *ts,
                        UInt32 bus, UInt32 frames, AudioBufferList *ioData) {
    FuritoVP *vp = (FuritoVP *)ref;
    if (frames == 0 || frames > FURITO_MAX_FRAMES) {
        return noErr;
    }
    AudioBufferList list;
    list.mNumberBuffers = 1;
    list.mBuffers[0].mNumberChannels = 1;
    list.mBuffers[0].mDataByteSize = frames * sizeof(int16_t);
    list.mBuffers[0].mData = vp->capture;
    OSStatus st = AudioUnitRender(vp->unit, flags, ts, 1, frames, &list);
    if (st == noErr) {
        furitoVPCapture(vp->handle, vp->capture, (int)frames);
    }
    return st;
}

// O sistema pede áudio para tocar; o que entregamos aqui também serve de
// referência para o cancelamento de eco.
static OSStatus onRender(void *ref, AudioUnitRenderActionFlags *flags, const AudioTimeStamp *ts,
                         UInt32 bus, UInt32 frames, AudioBufferList *ioData) {
    FuritoVP *vp = (FuritoVP *)ref;
    if (ioData == NULL || ioData->mNumberBuffers < 1 || ioData->mBuffers[0].mData == NULL) {
        return noErr;
    }
    UInt32 n = ioData->mBuffers[0].mDataByteSize / sizeof(int16_t);
    if (n > frames) {
        n = frames;
    }
    furitoVPRender(vp->handle, (int16_t *)ioData->mBuffers[0].mData, (int)n);
    return noErr;
}

FuritoVP *furito_vp_start(uintptr_t handle, const char *input, const char *output, int *status) {
    AudioComponentDescription desc = {0};
    desc.componentType = kAudioUnitType_Output;
    desc.componentSubType = kAudioUnitSubType_VoiceProcessingIO;
    desc.componentManufacturer = kAudioUnitManufacturer_Apple;

    AudioComponent comp = AudioComponentFindNext(NULL, &desc);
    if (comp == NULL) {
        *status = -1;
        return NULL;
    }

    FuritoVP *vp = calloc(1, sizeof(FuritoVP));
    vp->handle = handle;
    vp->capture = malloc(FURITO_MAX_FRAMES * sizeof(int16_t));

    OSStatus st = AudioComponentInstanceNew(comp, &vp->unit);
    if (st != noErr) {
        goto fail;
    }

    UInt32 on = 1;
    st = AudioUnitSetProperty(vp->unit, kAudioOutputUnitProperty_EnableIO, kAudioUnitScope_Input, 1, &on, sizeof(on));
    if (st != noErr) goto dispose;
    st = AudioUnitSetProperty(vp->unit, kAudioOutputUnitProperty_EnableIO, kAudioUnitScope_Output, 0, &on, sizeof(on));
    if (st != noErr) goto dispose;

    // Sem escolha, a unidade segue os dispositivos padrão do sistema.
    AudioObjectID mic = deviceNamed(input, kAudioObjectPropertyScopeInput);
    if (mic != 0) {
        st = AudioUnitSetProperty(vp->unit, kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 1, &mic, sizeof(mic));
        if (st != noErr) goto dispose;
    }
    AudioObjectID speaker = deviceNamed(output, kAudioObjectPropertyScopeOutput);
    if (speaker != 0) {
        st = AudioUnitSetProperty(vp->unit, kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 0, &speaker, sizeof(speaker));
        if (st != noErr) goto dispose;
    }

    // 48 kHz mono 16 bits nas duas pontas; a unidade converte de/para o
    // formato do hardware.
    AudioStreamBasicDescription fmt = {0};
    fmt.mSampleRate = 48000;
    fmt.mFormatID = kAudioFormatLinearPCM;
    fmt.mFormatFlags = kAudioFormatFlagIsSignedInteger | kAudioFormatFlagIsPacked;
    fmt.mChannelsPerFrame = 1;
    fmt.mBitsPerChannel = 16;
    fmt.mBytesPerFrame = 2;
    fmt.mBytesPerPacket = 2;
    fmt.mFramesPerPacket = 1;
    st = AudioUnitSetProperty(vp->unit, kAudioUnitProperty_StreamFormat, kAudioUnitScope_Output, 1, &fmt, sizeof(fmt));
    if (st != noErr) goto dispose;
    st = AudioUnitSetProperty(vp->unit, kAudioUnitProperty_StreamFormat, kAudioUnitScope_Input, 0, &fmt, sizeof(fmt));
    if (st != noErr) goto dispose;

    // O ganho automático fica por conta do nosso próprio tratamento.
    UInt32 off = 0;
    AudioUnitSetProperty(vp->unit, kAUVoiceIOProperty_VoiceProcessingEnableAGC, kAudioUnitScope_Global, 1, &off, sizeof(off));

    // Por padrão o sistema abaixa uns 30 dB o volume dos outros apps (jogo,
    // música) enquanto a unidade de voz está ativa; pedimos o mínimo possível, e
    // unduck desfaz o que sobra.
    if (__builtin_available(macOS 14.0, *)) {
        AUVoiceIOOtherAudioDuckingConfiguration duck;
        duck.mEnableAdvancedDucking = false;
        duck.mDuckingLevel = kAUVoiceIOOtherAudioDuckingLevelMin;
        AudioUnitSetProperty(vp->unit, kAUVoiceIOProperty_OtherAudioDuckingConfiguration, kAudioUnitScope_Global, 0, &duck, sizeof(duck));
    }

    AURenderCallbackStruct capture = {onInput, vp};
    st = AudioUnitSetProperty(vp->unit, kAudioOutputUnitProperty_SetInputCallback, kAudioUnitScope_Global, 1, &capture, sizeof(capture));
    if (st != noErr) goto dispose;
    AURenderCallbackStruct render = {onRender, vp};
    st = AudioUnitSetProperty(vp->unit, kAudioUnitProperty_SetRenderCallback, kAudioUnitScope_Input, 0, &render, sizeof(render));
    if (st != noErr) goto dispose;

    st = AudioUnitInitialize(vp->unit);
    if (st != noErr) goto dispose;
    st = AudioOutputUnitStart(vp->unit);
    if (st != noErr) {
        AudioUnitUninitialize(vp->unit);
        goto dispose;
    }
    unduck(outputDevice(output)); // depois de abrir: o número do dispositivo pode ter mudado
    *status = 0;
    return vp;

dispose:
    AudioComponentInstanceDispose(vp->unit);
fail:
    *status = (int)st;
    free(vp->capture);
    free(vp);
    return NULL;
}

void furito_vp_stop(FuritoVP *vp) {
    if (vp == NULL) {
        return;
    }
    AudioOutputUnitStop(vp->unit);
    AudioUnitUninitialize(vp->unit);
    AudioComponentInstanceDispose(vp->unit);
    free(vp->capture);
    free(vp);
}
