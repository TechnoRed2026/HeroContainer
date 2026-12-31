package install

import (
	"encoding/json"
	"errors"
)

// The requests of the setup and uninstall pages.

type pageRequest struct {
	Value bool   `json:"value"`
	Text  string `json:"text"`

	Desktop bool `json:"desktop"`
	Command bool `json:"command"`
	Updates bool `json:"updates"`
}

func parse(args string) (r pageRequest, err error) {
	if args != "" {
		err = json.Unmarshal([]byte(args), &r)
	}
	return r, err
}

var errUnknown = errors.New("unknown request")
