package distcodebase

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"Dendrite/pkg/projectid"
	"Dendrite/pkg/synapse"
)

// OwnedConfigFile names the file, under the Dendrite home, where a user lists their own repositories and
// libraries. Dendrite ships none: it is application-agnostic, so owned projects are always configuration.
const OwnedConfigFile = "distcodebase.toml"

// synapseSourceID is the owned source of the projects registered as synapse members.
const synapseSourceID = "src-own-synapses"

// ownedConfig is OwnedConfigFile:
//
//	[[source]]
//	id = "src-own-acme"
//	name = "acme-repositories"
//	url = "https://github.com/acme"
//	languages = ["rust", "go"]
//
//	[[library]]
//	name = "PixelLib"
//	source_id = "src-own-acme"
//	repository_url = "https://github.com/acme/pixel-lib"
//	language = "rust"
//	capabilities = ["pixels", "imaging"]
type ownedConfig struct {
	Sources []struct {
		ID          string   `toml:"id"`
		Name        string   `toml:"name"`
		URL         string   `toml:"url"`
		Languages   []string `toml:"languages"`
		Description string   `toml:"description"`
	} `toml:"source"`
	Libraries []struct {
		Name            string   `toml:"name"`
		SourceID        string   `toml:"source_id"`
		RepositoryURL   string   `toml:"repository_url"`
		RegistryPackage string   `toml:"registry_package"`
		Language        string   `toml:"language"`
		Description     string   `toml:"description"`
		Capabilities    []string `toml:"capabilities"`
		Version         string   `toml:"version"`
	} `toml:"library"`
}

// OwnedConfigPath is $DENDRITE_HOME/distcodebase.toml.
func OwnedConfigPath() string {
	home, _ := projectid.HomeDir()
	return filepath.Join(home, OwnedConfigFile)
}

// LoadOwned registers the owned sources and libraries listed in the TOML file at path, all at Priority 1. A
// missing file registers nothing.
func (r *Registry) LoadOwned(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var cfg ownedConfig
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	now := time.Now()
	for _, s := range cfg.Sources {
		if err := r.AddSource(CodebaseSource{ID: s.ID, Name: s.Name, Type: SourceTypeOwnRepo, Priority: 1, URL: s.URL,
			Languages: s.Languages, Description: s.Description, CreatedAt: now}); err != nil {
			return fmt.Errorf("%s: source %q: %w", path, s.ID, err)
		}
	}
	for _, l := range cfg.Libraries {
		_ = r.AddLibrary(LibraryEntry{Name: l.Name, SourceID: l.SourceID, RepositoryURL: l.RepositoryURL,
			RegistryPackage: l.RegistryPackage, Language: l.Language, Description: l.Description, IsOwned: true,
			Priority: 1, Capabilities: l.Capabilities, Version: l.Version})
	}
	return nil
}

// AddSynapseMembers registers every member of the synapses in store as an owned library (the user's own
// projects, linked by `dendrite synapse`), unless a library of that name is already registered.
func (r *Registry) AddSynapseMembers(store *synapse.Store) error {
	syns, err := store.List()
	if err != nil {
		return err
	}
	if len(syns) > 0 {
		_ = r.AddSource(CodebaseSource{ID: synapseSourceID, Name: "synapse-members", Type: SourceTypeOwnRepo, Priority: 1,
			Description: "Projects linked by dendrite synapse", CreatedAt: time.Now()})
	}
	for _, s := range syns {
		for _, m := range s.Members {
			if r.hasLibrary(m.Alias) {
				continue
			}
			_ = r.AddLibrary(LibraryEntry{Name: m.Alias, SourceID: synapseSourceID, RepositoryURL: m.Remote,
				RegistryPackage: m.Module, IsOwned: true, Priority: 1, Description: "Synapse " + s.Name + " member"})
		}
	}
	return nil
}

func (r *Registry) hasLibrary(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.libraries[strings.ToLower(name)]
	return ok
}
