package window

// The Mac-style window, as in HeroSSH: Windows' own title bar is taken away and the page draws the three
// buttons itself. The sides and the bottom keep their native resize borders; moving the window
// and resizing from the top are asked for by the page.

import (
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

var (
	frameUser32    = windows.NewLazySystemDLL("user32.dll")
	procCallProc   = frameUser32.NewProc("CallWindowProcW")
	procZoomed     = frameUser32.NewProc("IsZoomed")
	procShow       = frameUser32.NewProc("ShowWindow")
	procPost       = frameUser32.NewProc("PostMessageW")
	procRelease    = frameUser32.NewProc("ReleaseCapture")
	procSetPos     = frameUser32.NewProc("SetWindowPos")
	procDpiFor     = frameUser32.NewProc("GetDpiForWindow")
	procMetricsDpi = frameUser32.NewProc("GetSystemMetricsForDpi")

	// the window procedure that was there before ours; each program has one window
	framePrevProc uintptr
)

func zoomed(hwnd uintptr) bool {
	r, _, _ := procZoomed.Call(hwnd)
	return r != 0
}

func frameProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	const wmNCCalcSize = 0x0083
	if msg == wmNCCalcSize && wparam != 0 {
		// lparam points to NCCALCSIZE_PARAMS, which starts with the proposed window rectangle
		rect := *(**windows.Rect)(unsafe.Pointer(&lparam))
		top := rect.Top
		r, _, _ := procCallProc.Call(framePrevProc, hwnd, msg, wparam, lparam)
		rect.Top = top // no title bar: the page starts at the top edge
		if zoomed(hwnd) {
			// a maximized window hangs over the screen by the width of its frame
			dpi, _, _ := procDpiFor.Call(hwnd)
			frame, _, _ := procMetricsDpi.Call(33, dpi)   // SM_CYSIZEFRAME
			padding, _, _ := procMetricsDpi.Call(92, dpi) // SM_CXPADDEDBORDER
			rect.Top += int32(frame + padding)
		}
		return r
	}
	r, _, _ := procCallProc.Call(framePrevProc, hwnd, msg, wparam, lparam)
	return r
}

// macFrame removes the title bar and lets the page control the window through goWindow. When
// this Windows cannot do it, the window stays as it was and the page shows no buttons of its own.
func macFrame(w webview2.WebView, quit func()) {
	// both came with Windows 10 1607, the oldest release WebView2 still runs well on
	if procDpiFor.Find() != nil || procMetricsDpi.Find() != nil {
		return
	}
	hwnd := uintptr(w.Window())
	name := "SetWindowLongPtrW"
	if unsafe.Sizeof(uintptr(0)) == 4 {
		name = "SetWindowLongW" // 32-bit Windows has only this one
	}
	setLong := frameUser32.NewProc(name)
	if setLong.Find() != nil {
		return
	}
	action := func(what string) bool {
		const wmNCLButtonDown = 0x00A1
		press := func(hit uintptr) {
			// after this call returns, so that the window's own move loop does not run inside it
			w.Dispatch(func() {
				_, _, _ = procRelease.Call()
				_, _, _ = procPost.Call(hwnd, wmNCLButtonDown, hit, 0)
			})
		}
		switch what {
		case "drag":
			press(2) // HTCAPTION
		case "resize-top":
			press(12) // HTTOP
		case "resize-topleft":
			press(13) // HTTOPLEFT
		case "resize-topright":
			press(14) // HTTOPRIGHT
		case "minimize":
			_, _, _ = procShow.Call(hwnd, 6) // SW_MINIMIZE
		case "zoom":
			show := uintptr(3) // SW_MAXIMIZE
			if zoomed(hwnd) {
				show = 9 // SW_RESTORE
			}
			_, _, _ = procShow.Call(hwnd, show)
		case "close":
			quit()
		}
		return zoomed(hwnd)
	}
	// GWLP_WNDPROC is -4
	prev, _, _ := setLong.Call(hwnd, ^uintptr(3), windows.NewCallback(frameProc))
	if prev == 0 {
		return
	}
	framePrevProc = prev
	// the page shows its buttons only when goWindow exists
	if w.Bind("goWindow", action) != nil {
		return // the frame is not measured again, so the title bar stays
	}
	// SWP_NOSIZE | SWP_NOMOVE | SWP_NOZORDER | SWP_FRAMECHANGED: measure the frame again
	_, _, _ = procSetPos.Call(hwnd, 0, 0, 0, 0, 0, 0x0001|0x0002|0x0004|0x0020)
}
