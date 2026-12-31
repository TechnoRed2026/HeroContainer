package main

import "golang.org/x/sys/windows"

// showError tells the person why the game did not start. Modrinth only shows
// that it ended, so the reason needs a window of its own.
func showError(text string) {
	body, err1 := windows.UTF16PtrFromString(text)
	title, err2 := windows.UTF16PtrFromString("HeroContainer")
	if err1 != nil || err2 != nil {
		return
	}
	const iconError, setForeground = 0x10, 0x10000
	windows.MessageBox(0, body, title, iconError|setForeground)
}
