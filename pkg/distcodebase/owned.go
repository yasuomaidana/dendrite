package distcodebase

import (
	"bytes"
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
func OwnedConfigPath() (string, error) {
	home, err := projectid.HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, OwnedConfigFile), nil
}

// LoadOwned registers the owned sources and libraries listed in the TOML file at path, all at Priority 1. A
// missing file registers nothing. An unknown key, a source without an id or with a used one, and a library without
// a name are reported and left out; the others stay. A syntax error or a value of the wrong type leaves out the file.
func (r *Registry) LoadOwned(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var cfg ownedConfig
	problems := decodeOwned(data, &cfg)
	var unknown *toml.StrictMissingError
	if problems != nil && !errors.As(problems, &unknown) {
		return fmt.Errorf("%s: the whole file is left out: %w", path, atLine(problems))
	}
	if err := errors.Join(problems, r.addOwnedSources(cfg), r.addOwnedLibraries(cfg)); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// decodeOwned decodes data into cfg. The error for keys that ownedConfig does not have names them, and cfg
// then holds everything else.
func decodeOwned(data []byte, cfg *ownedConfig) error {
	err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(cfg)
	var unknown *toml.StrictMissingError
	if !errors.As(err, &unknown) {
		return err
	}
	var keys []string
	for _, e := range unknown.Errors {
		keys = append(keys, strings.Join(e.Key(), "."))
	}
	return fmt.Errorf("unknown key %s: %w", strings.Join(keys, ", "), err)
}

// atLine puts the line of a syntax error or of a value of the wrong type in front of err.
func atLine(err error) error {
	var de *toml.DecodeError
	if !errors.As(err, &de) {
		return err
	}
	line, _ := de.Position()
	return fmt.Errorf("line %d: %w", line, err)
}

func (r *Registry) addOwnedSources(cfg ownedConfig) error {
	var problems []error
	for _, s := range cfg.Sources {
		if strings.TrimSpace(s.ID) == "" {
			problems = append(problems, fmt.Errorf("source without an id (name %q)", s.Name))
			continue
		}
		if err := r.AddSource(CodebaseSource{ID: s.ID, Name: s.Name, Type: SourceTypeOwnRepo, Priority: 1, URL: s.URL,
			Languages: s.Languages, Description: s.Description, CreatedAt: time.Now()}); err != nil {
			problems = append(problems, fmt.Errorf("source %q: %w", s.ID, err))
		}
	}
	return errors.Join(problems...)
}

func (r *Registry) addOwnedLibraries(cfg ownedConfig) error {
	var problems []error
	for _, l := range cfg.Libraries {
		if strings.TrimSpace(l.Name) == "" {
			problems = append(problems, fmt.Errorf("library without a name (repository_url %q)", l.RepositoryURL))
			continue
		}
		_ = r.AddLibrary(LibraryEntry{Name: l.Name, SourceID: l.SourceID, RepositoryURL: l.RepositoryURL,
			RegistryPackage: l.RegistryPackage, Language: l.Language, Description: l.Description, IsOwned: true,
			Priority: 1, Capabilities: l.Capabilities, Version: l.Version})
	}
	return errors.Join(problems...)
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
