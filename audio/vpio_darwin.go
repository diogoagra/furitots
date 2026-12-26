//go:build darwin

package audio

/*
#cgo LDFLAGS: -framework AudioToolbox -framework CoreAudio -framework AVFoundation -framework Foundation
#include <stdlib.h>
#include "vpio_darwin.h"
*/
import "C"

import (
	"fmt"
	"runtime/cgo"
	"unsafe"
)

const vpAvailable = true

// vpUnit é a unidade de processamento de voz do macOS em execução.
type vpUnit struct {
	ptr    *C.FuritoVP
	handle cgo.Handle
}

// startVP abre a unidade nos dispositivos com os nomes dados ("" = o padrão).
func startVP(e *Engine, input, output string) (*vpUnit, error) {
	in, out := C.CString(input), C.CString(output)
	defer C.free(unsafe.Pointer(in))
	defer C.free(unsafe.Pointer(out))
	h := cgo.NewHandle(e)
	var status C.int
	ptr := C.furito_vp_start(C.uintptr_t(h), in, out, &status)
	if ptr == nil {
		h.Delete()
		return nil, fmt.Errorf("o macOS recusou iniciar o processamento de voz (código %d)", int(status))
	}
	return &vpUnit{ptr: ptr, handle: h}, nil
}

func (v *vpUnit) stop() {
	C.furito_vp_stop(v.ptr) // só retorna depois do último callback
	v.handle.Delete()
}

// currentRoute diz quais dispositivos valem agora para os nomes escolhidos, e em
// que estado está o microfone.
func currentRoute(input, output string) (audioRoute, micState) {
	in, out := C.CString(input), C.CString(output)
	defer C.free(unsafe.Pointer(in))
	defer C.free(unsafe.Pointer(out))
	var r C.FuritoRoute
	C.furito_route(in, out, &r)
	route := audioRoute{input: C.GoString(&r.input[0]), output: C.GoString(&r.output[0]), betterMic: C.GoString(&r.better[0])}
	switch r.speaker {
	case 1:
		route.kind = outputSpeaker
	case 0:
		route.kind = outputHeadphones
	}
	return route, micState{raw: r.rawMic != 0, shared: r.shared != 0}
}

//export furitoVPCapture
func furitoVPCapture(h C.uintptr_t, samples *C.int16_t, frames C.int) {
	e := cgo.Handle(h).Value().(*Engine)
	e.feedCapture(unsafe.Slice((*int16)(unsafe.Pointer(samples)), int(frames)))
}

//export furitoVPRender
func furitoVPRender(h C.uintptr_t, samples *C.int16_t, frames C.int) {
	e := cgo.Handle(h).Value().(*Engine)
	e.fillPlayback(unsafe.Slice((*int16)(unsafe.Pointer(samples)), int(frames)))
}

// MicrophoneMode devolve o "Modo do Microfone" ativo no macOS: "standard",
// "wide" (espectro amplo) ou "isolation" (isolamento de voz). Só tem efeito
// enquanto o processamento de voz do sistema está em uso.
func MicrophoneMode() string {
	switch int(C.furito_mic_mode()) {
	case 0:
		return "standard"
	case 1:
		return "wide"
	case 2:
		return "isolation"
	}
	return ""
}

// ShowMicrophoneModes abre o seletor de modo do microfone do sistema.
func ShowMicrophoneModes() { C.furito_show_mic_modes() }
