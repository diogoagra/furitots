//go:build windows

package tray

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Available indica se há onde pôr o ícone nesta plataforma.
func Available() bool { return true }

// Todas são DLLs conhecidas do sistema: sempre carregadas de System32.
var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassEx          = user32.NewProc("RegisterClassExW")
	procCreateWindowEx           = user32.NewProc("CreateWindowExW")
	procDestroyWindow            = user32.NewProc("DestroyWindow")
	procDefWindowProc            = user32.NewProc("DefWindowProcW")
	procGetMessage               = user32.NewProc("GetMessageW")
	procDispatchMessage          = user32.NewProc("DispatchMessageW")
	procPostMessage              = user32.NewProc("PostMessageW")
	procPostQuitMessage          = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessage    = user32.NewProc("RegisterWindowMessageW")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenu               = user32.NewProc("AppendMenuW")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procShellNotifyIcon          = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandle          = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmNull      = 0x0000
	wmDestroy   = 0x0002
	wmLButtonUp = 0x0202
	wmRButtonUp = 0x0205
	wmApp       = 0x8000
	wmTray      = wmApp + 1 // o mouse no ícone
	wmUpdate    = wmApp + 2 // há um estado novo para mostrar
	wmStop      = wmApp + 3
	wmHint      = wmApp + 4

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2

	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04
	nifInfo    = 0x10

	mfString    = 0x0000
	mfGrayed    = 0x0001
	mfChecked   = 0x0008
	mfSeparator = 0x0800

	tpmRightButton = 0x0002
	tpmNoNotify    = 0x0080
	tpmReturnCmd   = 0x0100

	smCxSmIcon = 49
	iconVer    = 0x00030000 // a única versão que CreateIconFromResourceEx aceita
)

// notifyIconData é o NOTIFYICONDATAW.
type notifyIconData struct {
	size            uint32
	wnd             uintptr
	id              uint32
	flags           uint32
	callbackMessage uint32
	icon            uintptr
	tip             [128]uint16
	state           uint32
	stateMask       uint32
	info            [256]uint16
	version         uint32
	infoTitle       [64]uint16
	infoFlags       uint32
	guid            [16]byte
	balloonIcon     uintptr
}

// wndClassEx é o WNDCLASSEXW.
type wndClassEx struct {
	size, style         uint32
	wndProc             uintptr
	clsExtra, wndExtra  int32
	instance, icon      uintptr
	cursor, background  uintptr
	menuName, className *uint16
	iconSm              uintptr
}

type winPoint struct{ x, y int32 }

// winMsg é o MSG.
type winMsg struct {
	wnd            uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	pt             winPoint
	private        uint32
}

// O ícone vive numa janela própria, que nunca aparece, com a sua thread e o
// seu laço de mensagens: o Wails não deixa entrar nos dele.
var (
	hwnd   atomic.Uintptr // 0 = não está rodando
	added  atomic.Bool    // o Windows aceitou o ícone
	closed chan struct{}  // fecha quando a thread termina

	hintMu              sync.Mutex
	hintTitle, hintText string

	// Só a thread do ícone mexe nestes.
	icons           = map[Icon]uintptr{}
	taskbarCreated  uintptr
	wndProcCallback = syscall.NewCallback(wndProc)
)

func start(State) error {
	ready := make(chan error, 1)
	closed = make(chan struct{})
	go run(ready)
	return <-ready
}

func run(ready chan<- error) {
	runtime.LockOSThread() // a janela pertence à thread que a cria
	defer runtime.UnlockOSThread()
	defer close(closed)

	for _, p := range []*syscall.LazyProc{procShellNotifyIcon, procCreateIconFromResourceEx, procTrackPopupMenu} {
		if err := p.Find(); err != nil {
			ready <- err
			return
		}
	}
	instance, _, _ := procGetModuleHandle.Call(0)
	class := wstr("FuritoTSTray")
	wc := wndClassEx{wndProc: wndProcCallback, instance: instance, className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- fmt.Errorf("RegisterClassEx: %w", err)
		return
	}
	// O Explorer avisa por esta mensagem que a barra de tarefas foi recriada
	// (depois de uma pane dele): o ícone precisa ser posto de novo. Ela só
	// chega a janelas de verdade, não às "só de mensagens".
	taskbarCreated, _, _ = procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(wstr("TaskbarCreated"))))
	w, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(wstr("Furito TS"))), 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if w == 0 {
		ready <- fmt.Errorf("CreateWindowEx: %w", err)
		return
	}
	hwnd.Store(w)
	if show(w, nimAdd) {
		ready <- nil
	} else {
		ready <- errors.New("o Windows não aceitou o ícone na bandeja")
	}
	var m winMsg
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 { // 0 = encerrar; -1 = erro
			return
		}
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func wndProc(w, message, wParam, lParam uintptr) uintptr {
	switch message {
	case wmTray:
		switch lParam {
		case wmLButtonUp:
			dispatch(Open)
		case wmRButtonUp:
			popup(w)
		}
		return 0
	case wmUpdate:
		show(w, nimModify)
		return 0
	case wmHint:
		balloon(w)
		return 0
	case wmStop:
		data := notifyIconData{wnd: w, id: 1}
		data.size = uint32(unsafe.Sizeof(data))
		procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
		added.Store(false)
		procDestroyWindow.Call(w)
		return 0
	case wmDestroy:
		hwnd.Store(0)
		procPostQuitMessage.Call(0)
		return 0
	case taskbarCreated:
		if taskbarCreated != 0 {
			show(w, nimAdd)
			return 0
		}
	}
	r, _, _ := procDefWindowProc.Call(w, message, wParam, lParam)
	return r
}

// show põe (nimAdd) ou atualiza (nimModify) o ícone com o estado atual.
func show(w, op uintptr) bool {
	mu.Lock()
	s := current
	mu.Unlock()
	data := notifyIconData{wnd: w, id: 1, flags: nifMessage | nifIcon | nifTip, callbackMessage: wmTray, icon: iconHandle(s.Icon)}
	data.size = uint32(unsafe.Sizeof(data))
	fill(data.tip[:], tooltip(s))
	r, _, _ := procShellNotifyIcon.Call(op, uintptr(unsafe.Pointer(&data)))
	if op == nimAdd {
		added.Store(r != 0)
	}
	return r != 0
}

// iconHandle devolve o HICON de um estado, criado na primeira vez.
func iconHandle(i Icon) uintptr {
	if h, ok := icons[i]; ok {
		return h
	}
	size, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	if size == 0 {
		size = 16
	}
	res := iconResource(drawTile(i, int(size)))
	h, _, _ := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&res[0])), uintptr(len(res)), 1, iconVer, size, size, 0)
	if h != 0 {
		icons[i] = h
	}
	return h
}

func popup(w uintptr) {
	mu.Lock()
	s := current
	mu.Unlock()
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	for _, it := range menuItems(s) { // num menu do Windows, "&" sublinha a letra seguinte; "&&" é o próprio &
		if it.separator {
			procAppendMenu.Call(menu, mfSeparator, 0, 0)
			continue
		}
		flags := uintptr(mfString)
		if it.checked {
			flags |= mfChecked
		}
		if !it.enabled {
			flags |= mfGrayed
		}
		procAppendMenu.Call(menu, flags, uintptr(it.action), uintptr(unsafe.Pointer(wstr(strings.ReplaceAll(it.label, "&", "&&")))))
	}
	var at winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&at)))
	// Sem trazer a janela para a frente, o menu não fecha ao clicar fora dele;
	// a mensagem vazia no fim é a outra metade do mesmo remédio (está na
	// documentação do TrackPopupMenu).
	procSetForegroundWindow.Call(w)
	choice, _, _ := procTrackPopupMenu.Call(menu, tpmReturnCmd|tpmNoNotify|tpmRightButton, uintptr(at.x), uintptr(at.y), 0, w, 0)
	procPostMessage.Call(w, wmNull, 0, 0)
	if choice != 0 {
		dispatch(Action(choice))
	}
}

func update(State) {
	if w := hwnd.Load(); w != 0 {
		procPostMessage.Call(w, wmUpdate, 0, 0)
	}
}

func stop() {
	w := hwnd.Load()
	if w == 0 {
		return
	}
	procPostMessage.Call(w, wmStop, 0, 0)
	// Sem esperar, o app encerra antes e o ícone fica na bandeja, sem dono,
	// até alguém passar o mouse nele.
	select {
	case <-closed:
	case <-time.After(time.Second):
	}
}

// HideInstead diz se um pedido de fechar a janela deve só escondê-la: o ajuste
// está ligado e o ícone está mesmo na bandeja (sem ele não haveria como voltar).
func HideInstead() bool {
	mu.Lock()
	defer mu.Unlock()
	return current.CloseHides && added.Load()
}

// Hint mostra um aviso do Windows saindo do ícone.
func Hint(title, text string) {
	w := hwnd.Load()
	if w == 0 {
		return
	}
	hintMu.Lock()
	hintTitle, hintText = title, text
	hintMu.Unlock()
	procPostMessage.Call(w, wmHint, 0, 0)
}

func balloon(w uintptr) {
	hintMu.Lock()
	title, text := hintTitle, hintText
	hintMu.Unlock()
	data := notifyIconData{wnd: w, id: 1, flags: nifInfo}
	data.size = uint32(unsafe.Sizeof(data))
	fill(data.infoTitle[:], title)
	fill(data.info[:], text)
	procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&data)))
}

func wstr(s string) *uint16 { return &utf16z(s, len(s)+1)[0] }

// fill copia s para um campo de tamanho fixo.
func fill(dst []uint16, s string) { copy(dst, utf16z(s, len(dst))) }
