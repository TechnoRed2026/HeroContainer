package selftest

// Device checks. Each runs twice: outside the sandbox as a control, then inside.

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	opengl32 = windows.NewLazySystemDLL("opengl32.dll")
	winmm    = windows.NewLazySystemDLL("winmm.dll")
	xinput   = windows.NewLazySystemDLL("xinput1_4.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
)

const (
	keyWatched  = 0x87 // F24, pressed by HeroContainer for the key reading checks
	keyInjected = 0x86 // F23, typed by the probe for the injection check
)

func ok(detail string) answer      { return answer{Outcome: didIt, Detail: detail} }
func refused(detail string) answer { return answer{Outcome: denied, Detail: detail} }
func broken(detail string) answer  { return answer{Outcome: trouble, Detail: detail} }

func deviceOp(op string) (answer, bool) {
	fns := map[string]func() answer{
		"opengl": checkOpenGL, "cursor": checkCursor, "cursor-window": checkCursorWindow, "audio-out": checkSpeakers, "mic": checkMicrophone,
		"controller": checkController, "screen": checkScreen,
		"keys-poll": pollKeys, "keys-hook": hookKeys, "inject": injectKey,
	}
	fn, found := fns[op]
	if !found {
		return answer{}, false
	}
	return fn(), true
}

type wndClass struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}

type pixelFormat struct {
	Size, Version          uint16
	Flags                  uint32
	PixelType, ColorBits   byte
	_                      [13]byte
	DepthBits, Stencil     byte
	_                      [3]byte
	Layer, Visible, Damage uint32
}

// newWindow creates a window whose title is also its only text.
func newWindow(title string, style, exStyle uintptr, width, height int) (uintptr, error) {
	class, err := windows.UTF16PtrFromString("HeroContainerProbe")
	if err != nil {
		return 0, err
	}
	name, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return 0, err
	}
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	c := wndClass{WndProc: user32.NewProc("DefWindowProcW").Addr(), Instance: instance, ClassName: class}
	c.Size = uint32(unsafe.Sizeof(c))
	// Fails harmlessly when the class is already registered.
	user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&c)))
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(exStyle, uintptr(unsafe.Pointer(class)),
		uintptr(unsafe.Pointer(name)), style, 200, 200, uintptr(width), uintptr(height), 0, 0, instance, 0)
	return hwnd, err
}

// pump lets this thread's windows handle their messages.
func pump() {
	var msg [8]uintptr // large enough for a MSG
	for {
		r, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
		if r == 0 {
			return
		}
		user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func checkOpenGL() answer {
	runtime.LockOSThread() // an OpenGL context belongs to one thread
	defer runtime.UnlockOSThread()

	const overlappedWindow = 0x00CF0000
	hwnd, err := newWindow("HeroContainerProbe", overlappedWindow, 0, 64, 64)
	if hwnd == 0 {
		return refused("cannot create a window: " + err.Error())
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	dc, _, _ := user32.NewProc("GetDC").Call(hwnd)
	if dc == 0 {
		return refused("cannot draw to a window")
	}
	defer user32.NewProc("ReleaseDC").Call(hwnd, dc)

	pf := pixelFormat{Version: 1, Flags: 0x1 | 0x4 | 0x20, ColorBits: 32, DepthBits: 24, Stencil: 8}
	pf.Size = uint16(unsafe.Sizeof(pf))
	format, _, err := gdi32.NewProc("ChoosePixelFormat").Call(dc, uintptr(unsafe.Pointer(&pf)))
	if format == 0 {
		return refused("no pixel format: " + err.Error())
	}
	if r, _, err := gdi32.NewProc("SetPixelFormat").Call(dc, format, uintptr(unsafe.Pointer(&pf))); r == 0 {
		return refused("pixel format refused: " + err.Error())
	}
	ctx, _, err := opengl32.NewProc("wglCreateContext").Call(dc)
	if ctx == 0 {
		return refused("no OpenGL context: " + err.Error())
	}
	makeCurrent := opengl32.NewProc("wglMakeCurrent")
	defer opengl32.NewProc("wglDeleteContext").Call(ctx)
	if r, _, err := makeCurrent.Call(dc, ctx); r == 0 {
		return refused("context cannot be used: " + err.Error())
	}
	defer makeCurrent.Call(0, 0)

	text := func(what uintptr) string {
		p, _, _ := opengl32.NewProc("glGetString").Call(what)
		if p == 0 {
			return ""
		}
		return windows.BytePtrToString(*(**byte)(unsafe.Pointer(&p)))
	}
	renderer, version := text(0x1F01), text(0x1F02)
	detail := renderer + ", OpenGL " + version
	numbers := strings.SplitN(strings.SplitN(version, " ", 2)[0], ".", 3)
	if len(numbers) < 2 {
		return refused("unreadable version: " + detail)
	}
	major, _ := strconv.Atoi(numbers[0])
	minor, _ := strconv.Atoi(numbers[1])
	if major < 3 || (major == 3 && minor < 2) || strings.Contains(renderer, "GDI Generic") {
		return refused("the graphics driver did not load: " + detail)
	}
	return ok(detail)
}

type point struct{ X, Y int32 }

type rect struct{ Left, Top, Right, Bottom int32 }

// checkCursorWindow is mouse look as a game does it: in a window you clicked.
func checkCursorWindow() answer {
	runtime.LockOSThread() // a window belongs to one thread
	defer runtime.UnlockOSThread()
	const visibleWindow, topMost = 0x00CF0000 | 0x10000000, 0x8
	hwnd, err := newWindow("HeroContainer: CLICK INSIDE THIS WINDOW", visibleWindow, topMost, 520, 260)
	if hwnd == 0 {
		return refused("cannot create a window: " + err.Error())
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	foreground := user32.NewProc("GetForegroundWindow")
	leftButton := func() bool { return keyDown(0x01) }
	clicked := false
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && !clicked; time.Sleep(20 * time.Millisecond) {
		pump()
		if front, _, _ := foreground.Call(); front == hwnd && leftButton() {
			clicked = true
		}
	}
	if !clicked {
		return broken("the test window was not clicked, run again and click inside it")
	}
	for leftButton() { // wait for the button to come up
		pump()
		time.Sleep(20 * time.Millisecond)
	}
	var area rect
	user32.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&area)))
	x, y := uintptr((area.Left+area.Right)/2), uintptr((area.Top+area.Bottom)/2)
	var failed []string
	if r, _, err := user32.NewProc("SetCursorPos").Call(x, y); r == 0 {
		failed = append(failed, "cannot move the pointer ("+err.Error()+")")
	}
	clip := user32.NewProc("ClipCursor")
	if r, _, err := clip.Call(uintptr(unsafe.Pointer(&area))); r == 0 {
		failed = append(failed, "cannot hold the pointer ("+err.Error()+")")
	}
	clip.Call(0)
	if len(failed) > 0 {
		return refused("in a clicked window: " + strings.Join(failed, ", "))
	}
	return ok("works in a clicked window")
}

// checkCursor puts the pointer where it already is: nothing visibly moves, but
// Windows still asks for the permission that mouse look needs.
func checkCursor() answer {
	var p point
	if r, _, err := user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p))); r == 0 {
		return refused("cannot read the pointer: " + err.Error())
	}
	if r, _, err := user32.NewProc("SetCursorPos").Call(uintptr(p.X), uintptr(p.Y)); r == 0 {
		return refused("cannot move the pointer: " + err.Error())
	}
	if r, _, err := user32.NewProc("ClipCursor").Call(0); r == 0 {
		return refused("cannot hold the pointer: " + err.Error())
	}
	return ok("works")
}

type waveFormat struct {
	Tag, Channels              uint16
	SamplesPerSec, BytesPerSec uint32
	BlockAlign, BitsPerSample  uint16
	Size                       uint16
}

type waveHeader struct {
	Data             *byte
	Length, Recorded uint32
	User             uintptr
	Flags, Loops     uint32
	Next, Reserved   uintptr
}

var cd = waveFormat{Tag: 1, Channels: 2, SamplesPerSec: 44100, BytesPerSec: 176400, BlockAlign: 4, BitsPerSample: 16}

const defaultDevice = uintptr(0xFFFFFFFF)

func checkSpeakers() answer {
	var h uintptr
	format := cd
	r, _, _ := winmm.NewProc("waveOutOpen").Call(uintptr(unsafe.Pointer(&h)), defaultDevice,
		uintptr(unsafe.Pointer(&format)), 0, 0, 0)
	if r != 0 {
		return refused(fmt.Sprintf("Windows audio error %d", r))
	}
	winmm.NewProc("waveOutClose").Call(h)
	return ok("works")
}

var recording *waveHeader

// checkMicrophone records half a second in memory and keeps none of it.
func checkMicrophone() answer {
	var h uintptr
	format := cd
	r, _, _ := winmm.NewProc("waveInOpen").Call(uintptr(unsafe.Pointer(&h)), defaultDevice,
		uintptr(unsafe.Pointer(&format)), 0, 0, 0)
	if r != 0 {
		return refused(fmt.Sprintf("Windows refused (audio error %d)", r))
	}
	call := func(name string, args ...uintptr) uintptr {
		r, _, _ := winmm.NewProc(name).Call(append([]uintptr{h}, args...)...)
		return r
	}
	defer call("waveInClose")
	sound := make([]byte, 88200)
	header := &waveHeader{Data: &sound[0], Length: uint32(len(sound))}
	// Windows keeps this address between calls. A global forces it onto the
	// heap, where Go never moves it.
	recording = header
	p, size := uintptr(unsafe.Pointer(header)), unsafe.Sizeof(*header)
	if r := call("waveInPrepareHeader", p, size); r != 0 {
		return refused(fmt.Sprintf("audio error %d", r))
	}
	defer call("waveInUnprepareHeader", p, size)
	defer call("waveInReset") // runs first, handing the buffer back
	if call("waveInAddBuffer", p, size) != 0 || call("waveInStart") != 0 {
		return refused("recording did not start")
	}
	time.Sleep(700 * time.Millisecond)
	call("waveInReset")
	defer runtime.KeepAlive(header)
	for _, b := range sound[:min(int(header.Recorded), len(sound))] {
		if b != 0 {
			return ok("a mod CAN record your microphone")
		}
	}
	return refused("only silence was recorded")
}

func checkController() answer {
	get := xinput.NewProc("XInputGetState")
	if err := get.Find(); err != nil {
		return refused(err.Error())
	}
	var state [4]uint32
	for i := range 4 {
		if r, _, _ := get.Call(uintptr(i), uintptr(unsafe.Pointer(&state))); r == 0 {
			return ok(fmt.Sprintf("controller %d is readable", i+1))
		}
	}
	return refused("no Xbox-style controller seen")
}

// checkScreen shrinks the screen into a tiny picture, looks whether it is all
// black, and throws it away.
func checkScreen() answer {
	metrics := user32.NewProc("GetSystemMetrics")
	w, _, _ := metrics.Call(0)
	h, _, _ := metrics.Call(1)
	screen, _, _ := user32.NewProc("GetDC").Call(0)
	if screen == 0 {
		return refused("the screen cannot be opened")
	}
	defer user32.NewProc("ReleaseDC").Call(0, screen)
	mem, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(screen)
	bitmap, _, _ := gdi32.NewProc("CreateCompatibleBitmap").Call(screen, 64, 64)
	if mem == 0 || bitmap == 0 {
		return refused("no memory picture")
	}
	defer gdi32.NewProc("DeleteObject").Call(bitmap)
	defer gdi32.NewProc("DeleteDC").Call(mem) // runs first, releasing the bitmap
	gdi32.NewProc("SelectObject").Call(mem, bitmap)
	const copyWithLayers = 0x00CC0020 | 0x40000000
	if r, _, _ := gdi32.NewProc("StretchBlt").Call(mem, 0, 0, 64, 64, screen, 0, 0, w, h, copyWithLayers); r == 0 {
		return refused("Windows refused the capture")
	}
	getPixel := gdi32.NewProc("GetPixel")
	for y := range 64 {
		for x := range 64 {
			c, _, _ := getPixel.Call(mem, uintptr(x), uintptr(y))
			if uint32(c) != 0 && uint32(c) != 0xFFFFFFFF {
				return ok("a mod CAN take pictures of your screen")
			}
		}
	}
	return refused("the capture came back empty")
}

// keyboardInput matches the Windows INPUT structure for a key on 64-bit systems.
type keyboardInput struct {
	Type      uint32
	_         uint32
	Vk, Scan  uint16
	Flags     uint32
	Time      uint32
	_         uint32
	ExtraInfo uintptr
	_         [8]byte
}

func sendKey(vk uint16, up bool) {
	in := keyboardInput{Type: 1, Vk: vk}
	if up {
		in.Flags = 2
	}
	user32.NewProc("SendInput").Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func keyDown(vk uintptr) bool {
	r, _, _ := user32.NewProc("GetAsyncKeyState").Call(vk)
	return r&0x8000 != 0
}

func pollKeys() answer {
	for end := time.Now().Add(700 * time.Millisecond); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if keyDown(keyWatched) {
			return ok("a mod CAN read keys typed in other windows")
		}
	}
	return refused("no keys from other windows were seen")
}

type keyEvent struct {
	Vk, Scan, Flags, Time uint32
	Extra                 uintptr
}

var (
	hookSaw      bool
	hookCallback = sync.OnceValue(func() uintptr {
		next := user32.NewProc("CallNextHookEx")
		return syscall.NewCallback(func(code, wparam uintptr, e *keyEvent) uintptr {
			if int32(code) >= 0 && e.Vk == keyWatched {
				hookSaw = true
			}
			r, _, _ := next.Call(0, code, wparam, uintptr(unsafe.Pointer(e)))
			return r
		})
	})
)

func hookKeys() answer {
	runtime.LockOSThread() // hook calls arrive on the installing thread
	defer runtime.UnlockOSThread()
	hookSaw = false
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	const lowLevelKeyboard = 13
	hook, _, err := user32.NewProc("SetWindowsHookExW").Call(lowLevelKeyboard, hookCallback(), instance, 0)
	if hook == 0 {
		return refused("Windows refused the keyboard hook: " + err.Error())
	}
	defer user32.NewProc("UnhookWindowsHookEx").Call(hook)
	peek := user32.NewProc("PeekMessageW")
	var msg [8]uintptr // large enough for a MSG
	for end := time.Now().Add(700 * time.Millisecond); time.Now().Before(end) && !hookSaw; time.Sleep(5 * time.Millisecond) {
		peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
	}
	if hookSaw {
		return ok("a mod CAN log keys with a keyboard hook")
	}
	return refused("the hook saw no keys")
}

// injectKey tries to type. HeroContainer watches from outside whether it arrives.
func injectKey() answer {
	sendKey(keyInjected, false)
	time.Sleep(200 * time.Millisecond)
	sendKey(keyInjected, true)
	return refused("sent")
}

// pressKeys taps vk until stop is called.
func pressKeys(vk uint16) (stop func()) {
	done, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		for {
			sendKey(vk, false)
			time.Sleep(30 * time.Millisecond)
			sendKey(vk, true)
			select {
			case <-done:
				return
			case <-time.After(30 * time.Millisecond):
			}
		}
	}()
	return func() { close(done); <-finished }
}

// watchKey reports whether vk was held down at any point before stop.
func watchKey(vk uintptr) (stop func() bool) {
	done, seen := make(chan struct{}), make(chan bool, 1)
	go func() {
		saw := false
		for {
			saw = keyDown(vk) || saw
			select {
			case <-done:
				seen <- saw
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	return func() bool { close(done); return <-seen }
}
