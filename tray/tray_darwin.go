//go:build darwin

package tray

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
#include "tray_darwin.h"
*/
import "C"

import (
	"bytes"
	"image/png"
	"sync"
	"unsafe"
)

// Available indica se há onde pôr o ícone nesta plataforma.
func Available() bool { return true }

var (
	shownMu sync.Mutex // uma atualização por vez, na ordem em que chegam
	shown   bool
	pngs    = map[Icon][2][]byte{} // o desenho de cada estado, em 18 e 36 pixels
)

func start(s State) error {
	shownMu.Lock()
	shown = true
	shownMu.Unlock()
	update(s)
	return nil
}

func update(s State) {
	shownMu.Lock()
	defer shownMu.Unlock()
	if !shown {
		return
	}
	images, ok := pngs[s.Icon]
	if !ok {
		for i, size := range []int{grid, 2 * grid} {
			var buf bytes.Buffer
			if err := png.Encode(&buf, drawTemplate(s.Icon, size)); err != nil {
				return
			}
			images[i] = buf.Bytes()
		}
		pngs[s.Icon] = images
	}

	var held []unsafe.Pointer
	defer func() {
		for _, p := range held {
			C.free(p)
		}
	}()
	str := func(s string) *C.char {
		p := C.CString(s)
		held = append(held, unsafe.Pointer(p))
		return p
	}
	image := func(data []byte) C.furito_tray_png {
		p := C.CBytes(data)
		held = append(held, p)
		return C.furito_tray_png{data: p, len: C.int(len(data))}
	}
	flag := func(b bool) C.int {
		if b {
			return 1
		}
		return 0
	}
	lines := menuItems(s)
	items := make([]C.furito_tray_item, len(lines))
	for i, l := range lines {
		items[i] = C.furito_tray_item{separator: flag(l.separator), action: C.int(l.action), label: str(l.label), checked: flag(l.checked), enabled: flag(l.enabled)}
	}
	ptr := (*C.furito_tray_item)(C.CBytes(unsafe.Slice((*byte)(unsafe.Pointer(&items[0])), len(items)*C.sizeof_furito_tray_item)))
	held = append(held, unsafe.Pointer(ptr))
	C.furito_tray_show(image(images[0]), image(images[1]), str(tooltip(s)), ptr, C.int(len(items)))
	C.furito_tray_close_hides(flag(s.CloseHides))
}

func stop() {
	shownMu.Lock()
	defer shownMu.Unlock()
	if shown {
		shown = false
		C.furito_tray_remove()
	}
}

//export furitoTrayAction
func furitoTrayAction(action C.int) { dispatch(Action(action)) }

// HideInstead: no macOS a própria janela se esconde ao ser fechada (ver
// furito_tray_close_hides), e um pedido de encerrar é sempre para encerrar.
func HideInstead() bool { return false }

// Hint não é preciso no macOS: com a janela fechada o app continua no Dock.
func Hint(title, text string) {}
