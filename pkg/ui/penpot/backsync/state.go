package backsync

import (
	"encoding/json"

	"Dendrite/pkg/fsutil"
)

// shown is a component a design already shows: its name in the code and the signature of that code.
type shown struct {
	Name string `json:"name"`
	Sign string `json:"sign"`
}

// state is what Penpot already shows, by design file and key of the component.
// Only a successful write enters it, so whatever failed is found again by the next run.
type state map[string]map[string]shown

// loadState reads the state. Without a usable one everything is compared with Penpot again, which is only slower.
func loadState(path string) state {
	s := state{}
	data, _, err := fsutil.ReadIfPresent(path)
	if err != nil || json.Unmarshal(data, &s) != nil || s == nil {
		return state{}
	}
	return s
}

func (s state) save(path string) error {
	data, _ := json.MarshalIndent(s, "", "  ") // maps of strings always marshal
	return fsutil.WriteFileAtomic(path, data)
}
