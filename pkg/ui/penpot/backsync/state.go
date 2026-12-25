package backsync

import (
	"encoding/json"

	"Dendrite/pkg/fsutil"
)

// state is what Penpot already shows: by design file and component, the signature of the code it was made from.
// Only a successful write enters it, so whatever failed is found again by the next run.
type state map[string]map[string]string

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
	data, _ := json.MarshalIndent(s, "", "  ") // a map of strings always marshals
	return fsutil.WriteFileAtomic(path, data)
}
