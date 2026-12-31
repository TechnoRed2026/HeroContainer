package sandbox

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// helperArg starts HeroContainer's second stage, which already runs inside the
// sandbox. It swaps in the isolated folders and then starts the real program.
// Windows needs the real APPDATA while it creates the first sandboxed process,
// so the swap cannot happen any earlier.
const helperArg = "__inside"

// envAllow is every variable copied from your environment.
var envAllow = []string{
	"SystemRoot", "windir", "SystemDrive", "OS",
	"NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "PROCESSOR_IDENTIFIER",
}

func lookupEnv(env []string, name string) (string, bool) {
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, name) {
			return v, true
		}
	}
	return "", false
}

func baseEnv(env []string) []string {
	var out []string
	for _, name := range envAllow {
		if v, ok := lookupEnv(env, name); ok {
			out = append(out, name+"="+v)
		}
	}
	root, _ := lookupEnv(env, "SystemRoot")
	return append(out, "PATH="+root+`\System32;`+root)
}

func isolatedEnv(home string) []string {
	roaming := filepath.Join(home, "AppData", "Roaming")
	local := filepath.Join(home, "AppData", "Local")
	temp := filepath.Join(home, "Temp")
	return []string{
		"HOME=" + home, "USERPROFILE=" + home,
		"HOMEDRIVE=" + filepath.VolumeName(home),
		"HOMEPATH=" + strings.TrimPrefix(home, filepath.VolumeName(home)),
		"APPDATA=" + roaming, "LOCALAPPDATA=" + local,
		"TEMP=" + temp, "TMP=" + temp,
	}
}

// HandleHelper runs the second stage when args ask for it.
func HandleHelper(args []string) (handled bool, code int) {
	if len(args) == 3 && args[0] == janitorArg {
		return true, runJanitor(args[1], args[2])
	}
	if len(args) < 4 || args[0] != helperArg || args[2] != "--" {
		return false, 0
	}
	code, err := runHelper(args[1], args[3], args[4:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "herocontainer (inside sandbox):", err)
		return true, 125
	}
	return true, code
}

func runHelper(home, program string, args []string) (int, error) {
	// Refuse to do anything if someone runs this stage by hand, unsandboxed.
	inside, err := isAppContainer(windows.GetCurrentProcessToken())
	if err != nil {
		return 0, err
	}
	if !inside {
		return 0, errors.New("not inside a sandbox")
	}
	env := isolatedEnv(home)
	for _, dir := range []string{"AppData/Roaming", "AppData/Local", "Temp"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			return 0, err
		}
	}
	cmd := exec.Command(program, args...)
	cmd.Env = append(baseEnv(os.Environ()), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return 0, err
}
