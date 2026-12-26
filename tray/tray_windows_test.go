//go:build windows && (amd64 || arm64)

package tray

import "unsafe"

// O Windows confere o tamanho das estruturas; um campo fora do lugar não
// compila aqui.
var (
	_ [976]byte = [unsafe.Sizeof(notifyIconData{})]byte{}
	_ [80]byte  = [unsafe.Sizeof(wndClassEx{})]byte{}
	_ [48]byte  = [unsafe.Sizeof(winMsg{})]byte{}
	_ [40]byte  = [unsafe.Offsetof(notifyIconData{}.tip)]byte{}
	_ [952]byte = [unsafe.Offsetof(notifyIconData{}.guid)]byte{}
)
