package window

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// ErrNoWebView means Windows has no WebView2, which draws the window.
var ErrNoWebView = errors.New("the Microsoft Edge WebView2 Runtime is missing; install it from https://developer.microsoft.com/microsoft-edge/webview2/")

// Options describe one window.
type Options struct {
	Title         string
	HTML          string
	Data          string // folder for WebView2's own files
	Width, Height int    // at 100 % scaling
	MinW, MinH    int
	// Handle answers one request of the page. It runs on its own goroutine.
	Handle func(method, args string) (any, error)
}

var user32 = windows.NewLazySystemDLL("user32.dll")

// size scales the wanted window to the screen's DPI and keeps it on screen.
func size(w, h int) (width, height int, scale func(int) int) {
	dpi := 96
	if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
		if v, _, _ := p.Call(); v >= 96 {
			dpi = int(v)
		}
	}
	scale = func(n int) int { return n * dpi / 96 }
	width, height = scale(w), scale(h)
	var area windows.Rect
	const spiGetWorkArea = 0x30
	if ok, _, _ := user32.NewProc("SystemParametersInfoW").Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0); ok != 0 {
		width, height = min(width, int(area.Right-area.Left)), min(height, int(area.Bottom-area.Top))
	}
	return width, height, scale
}

// Run shows the window and returns when it is closed.
func Run(o Options) error {
	// The installer runs from your Downloads folder: take DLLs from Windows only,
	// so that a file planted next to it (WebView2Loader.dll) is never loaded.
	if err := windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32); err != nil {
		return err
	}
	if v, err := webviewloader.GetInstalledVersion(); err != nil || v == "" {
		return ErrNoWebView
	}
	width, height, scale := size(o.Width, o.Height)
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  o.Data,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title: o.Title, Width: uint(width), Height: uint(height), Center: true,
			IconId: iconID(),
		},
	})
	if w == nil {
		return errors.New("the window could not be opened")
	}
	defer w.Destroy()
	w.SetSize(min(scale(o.MinW), width), min(scale(o.MinH), height), webview2.HintMin)

	err := w.Bind("goCall", func(id int, method, args string) {
		if method == "close" {
			w.Dispatch(w.Terminate)
			return
		}
		go func() {
			reply := answer(o.Handle, method, args)
			// JSON is also valid JavaScript, and Marshal escapes < > and &.
			w.Dispatch(func() { w.Eval(fmt.Sprintf("window.hcReply(%d, %s)", id, reply)) })
		}()
	})
	if err != nil {
		return err
	}
	macFrame(w, w.Terminate)

	// A reply posted while Windows is dragging or resizing the window stays in
	// the queue until the next one; this makes sure there is a next one.
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(300 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				w.Dispatch(func() {})
			}
		}
	}()

	w.SetHtml(o.HTML)
	w.Run()
	return nil
}

func answer(handle func(string, string) (any, error), method, args string) (reply []byte) {
	fail := func(err error) []byte {
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		return b
	}
	defer func() {
		if p := recover(); p != nil {
			reply = fail(fmt.Errorf("internal error: %v", p))
		}
	}()
	result, err := handle(method, args)
	if err != nil {
		return fail(err)
	}
	b, err := json.Marshal(map[string]any{"ok": result})
	if err != nil {
		return fail(err)
	}
	return b
}

// iconID is the icon group in the program's resources, or 0 for none.
func iconID() uint {
	var module windows.Handle
	if windows.GetModuleHandleEx(0, nil, &module) != nil {
		return 0
	}
	find := windows.NewLazySystemDLL("kernel32.dll").NewProc("FindResourceW")
	const rtGroupIcon = 14
	for id := uintptr(1); id <= 8; id++ {
		if r, _, _ := find.Call(uintptr(module), id, rtGroupIcon); r != 0 {
			return uint(id)
		}
	}
	return 0
}

// Message shows a plain Windows message box, for when there is no window.
func Message(title, text string, question bool) (yes bool) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	style := uint32(windows.MB_ICONINFORMATION)
	if question {
		style = windows.MB_YESNO | windows.MB_ICONQUESTION
	}
	r, _ := windows.MessageBox(0, m, t, style)
	const idYes = 6
	return r == idYes
}
