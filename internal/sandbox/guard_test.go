package sandbox

import "testing"

func TestCheckFolders(t *testing.T) {
	protected := ProtectedPaths(`C:\Users\me`)
	own := []string{`C:\Tools\HeroContainer\herocontainer.exe`}
	rw := func(p string) []Folder { return []Folder{{Path: p, Access: ReadWrite}} }
	ro := func(p string) []Folder { return []Folder{{Path: p, Access: ReadOnly}} }

	refused := map[string][]Folder{
		"drive root":            ro(`C:\`),
		"bare drive":            ro(`D:`),
		"network share":         ro(`\\nas\share`),
		"whole profile":         ro(`C:\Users\me`),
		"all users":             ro(`C:\Users`),
		"ssh":                   ro(`C:\Users\me\.ssh`),
		"ssh, other case":       ro(`c:\users\ME\.SSH\keys`),
		"ssh via dot-dot":       ro(`C:\Users\me\games\..\.ssh`),
		"AppData":               rw(`C:\Users\me\AppData`),
		"Roaming":               rw(`C:\Users\me\AppData\Roaming`),
		"Modrinth root":         ro(`C:\Users\me\AppData\Roaming\ModrinthApp`),
		"Chrome profile":        ro(`C:\Users\me\AppData\Local\Google\Chrome\User Data`),
		"own program writable":  rw(`C:\Tools\HeroContainer`),
		"read-only inside rw":   {{Path: `D:\game`, Access: ReadWrite}, {Path: `D:\game\libs`, Access: ReadOnly}},
		"same folder both ways": {{Path: `D:\game`, Access: ReadWrite}, {Path: `D:\game`, Access: ReadOnly}},
	}
	for name, folders := range refused {
		if err := CheckFolders(folders, protected, own); err == nil {
			t.Errorf("%s: allowed, want refused", name)
		}
	}

	allowed := map[string][]Folder{
		"Modrinth instance":  rw(`C:\Users\me\AppData\Roaming\ModrinthApp\profiles\Survival`),
		"Modrinth libraries": ro(`C:\Users\me\AppData\Roaming\ModrinthApp\meta\libraries`),
		"similar name":       ro(`C:\Users\me\.sshx`),
		"rw inside ro":       {{Path: `D:\game`, Access: ReadOnly}, {Path: `D:\game\saves`, Access: ReadWrite}},
	}
	for name, folders := range allowed {
		if err := CheckFolders(folders, protected, own); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
