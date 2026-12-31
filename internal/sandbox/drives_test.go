package sandbox

import "testing"

func TestUseDrives(t *testing.T) {
	drives := []drive{
		{`C:\Users\Tëst\app`, "Z:"},
		{`C:\Users\Tëst\app\inner`, "Y:"},
	}
	for in, want := range map[string]string{
		`C:\Users\Tëst\app`:                         `Z:\`,
		`c:\users\Tëst\APP\x.jar`:                   `Z:\x.jar`,
		`C:\Users\Tëst\app\inner\y`:                 `Y:\y`,
		`-Duser.home=C:\Users\Tëst\app`:             `-Duser.home=Z:\`,
		`C:\Users\Tëst\app\a.jar;C:\Users\Tëst\app`: `Z:\a.jar;Z:\`,
		`C:\Users\Tëst\application\x`:               `C:\Users\Tëst\application\x`,
		`C:\Users\Tëst\secret.txt`:                  `C:\Users\Tëst\secret.txt`,
		"HcProbe":                                   "HcProbe",
		`C:/Users/Tëst/app/lib/a.jar`:               `Z:/lib/a.jar`,
	} {
		if got := useDrives(in, drives); got != want {
			t.Errorf("useDrives(%q) = %q, want %q", in, got, want)
		}
	}
}
