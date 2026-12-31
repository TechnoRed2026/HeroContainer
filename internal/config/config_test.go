package config

import (
	"strings"
	"testing"
)

func TestTemplateRoundTrip(t *testing.T) {
	for _, instance := range []string{`C:\Users\a b\profiles\Fabric 26.3`, `C:\Users\O'Neil\game`} {
		c, err := Parse(Template(`C:\java\bin\java.exe`, instance))
		if err != nil {
			t.Fatal(err)
		}
		if c.Instance != instance || !c.Internet || c.LAN || c.Clipboard || !c.Mouse {
			t.Errorf("got %+v", c)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	base := "java = 'C:\\j\\bin\\java.exe'\ninstance = 'C:\\g'\n"
	for name, text := range map[string]string{
		"misspelled setting": base + "readonly = []\n",
		"wrong type":         base + "internet = \"no\"\n",
		"relative path":      base + "read_only = ['..\\x']\n",
		"network path":       base + "read_write = ['\\\\server\\share']\n",
		"no instance":        "java = 'C:\\j\\bin\\java.exe'\n",
	} {
		if _, err := Parse(text); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestIdentity(t *testing.T) {
	a := Identity(`C:\g\Fabric 26.3`)
	if a != Identity(`c:/g/fabric 26.3/`) {
		t.Error("the same folder got two identities")
	}
	if a == Identity(`C:\g\Fabric-26.3`) {
		t.Error("two folders share an identity")
	}
	long := Identity(`C:\g\` + strings.Repeat("モッド-pack ", 20))
	if len(long) > 64 {
		t.Errorf("too long: %q", long)
	}
}
