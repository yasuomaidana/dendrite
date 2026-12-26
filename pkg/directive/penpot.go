package directive

import (
	"errors"
	"path/filepath"
)

// Penpot says whether, and from where, the state of the UI components is written to the linked designs.
type Penpot struct {
	// Sync lets the post-merge hook write; without it the hook only shows what it would write.
	Sync bool `toml:"sync"`
	// Library is the directory of the UI library, relative to the repository; empty is the whole repository.
	Library string `toml:"library"`
}

func (p Penpot) validate() error {
	if p.Library != "" && !filepath.IsLocal(p.Library) {
		return errors.New("penpot.library must be a directory inside the repository")
	}
	return nil
}
