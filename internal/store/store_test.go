package store

import (
	"os"
	"testing"
)

func TestSettings(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	c, err := s.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if e := c.For("x"); !e.Internet || !e.Mouse || e.LAN || e.Clipboard {
		t.Errorf("unsafe or unusable defaults: %+v", e)
	}
	if err := c.Set("", "internet", false); err != nil {
		t.Fatal(err)
	}
	if err := c.Set("My Pack", "lan", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSettings(c); err != nil {
		t.Fatal(err)
	}
	if c, err = s.Settings(); err != nil {
		t.Fatal(err)
	}
	if e := c.For("MY PACK"); e.Internet || !e.LAN {
		t.Errorf("%+v", e)
	}
	if e := c.For("other"); e.Internet || e.LAN {
		t.Errorf("%+v", e)
	}
	if err := c.Set("", "microphone", false); err == nil {
		t.Error("accepted a setting that does nothing")
	}
	os.WriteFile(s.SettingsFile(), []byte("clipbord = true\n"), 0o600)
	if _, err := s.Settings(); err == nil {
		t.Error("a misspelled setting was ignored")
	}
}

func TestRecords(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.SaveRecord(Record{Identity: "../x"}); err == nil {
		t.Error("an identity left the folder")
	}
	if err := s.SaveRecord(Record{Identity: "hc.a.1", Instance: "A"}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Records()
	if err != nil || len(r) != 1 || r[0].Instance != "A" {
		t.Fatal(r, err)
	}
}
