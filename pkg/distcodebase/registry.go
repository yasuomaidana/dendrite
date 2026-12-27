package distcodebase

import (
	"Dendrite/pkg/synapse"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Registry manages distributed codebase sources, library catalogs, and priority resolution.
type Registry struct {
	mu        sync.RWMutex
	sources   map[string]CodebaseSource
	libraries map[string]LibraryEntry
	loadErr   error
}

// NewRegistry initializes an empty distributed codebase registry.
func NewRegistry() *Registry {
	return &Registry{
		sources:   make(map[string]CodebaseSource),
		libraries: make(map[string]LibraryEntry),
	}
}

// NewDefaultRegistry creates a registry with the curated open-source catalogue, plus the user's own projects:
// those listed in OwnedConfigPath() and the members of their synapses. Dendrite ships no owned project. What
// cannot be read is left out, and LoadErr says what and why.
func NewDefaultRegistry() *Registry {
	r := NewRegistry()
	r.initDefaults()
	r.loadErr = r.loadUserProjects()
	return r
}

// LoadErr says which of the user's own projects NewDefaultRegistry could not load, nil when it loaded them all.
func (r *Registry) LoadErr() error { return r.loadErr }

func (r *Registry) loadUserProjects() error {
	path, err := OwnedConfigPath()
	if err != nil {
		return err
	}
	st, err := synapse.DefaultStore()
	if err != nil {
		return err
	}
	owned := r.LoadOwned(path)
	if err := r.AddSynapseMembers(st); err != nil {
		return errors.Join(owned, fmt.Errorf("no synapse member is loaded from %s: %w", st.Dir(), err))
	}
	return owned
}

func (r *Registry) initDefaults() {
	now := time.Now()

	// Priority 2: Curated & High-Performance Open Source Libraries
	curatedSources := []struct {
		source CodebaseSource
		lib    LibraryEntry
	}{
		{
			source: CodebaseSource{
				ID:          "src-oss-wgpu",
				Name:        "wgpu-ecosystem",
				Type:        SourceTypeCuratedOSS,
				Priority:    2,
				URL:         "https://github.com/gfx-rs/wgpu",
				Languages:   []string{"rust"},
				Description: "Cross-platform portable graphics abstraction library",
				CreatedAt:   now,
			},
			lib: LibraryEntry{
				Name:            "wgpu",
				SourceID:        "src-oss-wgpu",
				RepositoryURL:   "https://github.com/gfx-rs/wgpu",
				RegistryPackage: "wgpu",
				Language:        "rust",
				Description:     "Safe and portable GPU abstraction in Rust (Vulkan, Metal, DX12, WebGPU)",
				IsOwned:         false,
				Priority:        2,
				Capabilities:    []string{"gpu-rendering", "vulkan", "metal", "dx12", "webgpu", "shaders", "graphics"},
				Version:         "0.20.0",
			},
		},
		{
			source: CodebaseSource{
				ID:          "src-oss-turso",
				Name:        "turso-libsql",
				Type:        SourceTypeCuratedOSS,
				Priority:    2,
				URL:         "https://github.com/tursodatabase/libsql",
				Languages:   []string{"rust", "c"},
				Description: "Edge database engine and SQLite open fork",
				CreatedAt:   now,
			},
			lib: LibraryEntry{
				Name:            "turso",
				SourceID:        "src-oss-turso",
				RepositoryURL:   "https://github.com/tursodatabase/libsql",
				RegistryPackage: "libsql",
				Language:        "rust",
				Description:     "Open-source SQLite-compatible distributed edge database engine",
				IsOwned:         false,
				Priority:        2,
				Capabilities:    []string{"database", "libsql", "edge-db", "sqlite-compatible", "embedded-db", "storage"},
				Version:         "0.6.0",
			},
		},
		{
			source: CodebaseSource{
				ID:          "src-oss-diesel",
				Name:        "diesel-orm",
				Type:        SourceTypeCuratedOSS,
				Priority:    2,
				URL:         "https://github.com/diesel-rs/diesel",
				Languages:   []string{"rust"},
				Description: "Extensible query builder and relational ORM for Rust",
				CreatedAt:   now,
			},
			lib: LibraryEntry{
				Name:            "diesel",
				SourceID:        "src-oss-diesel",
				RepositoryURL:   "https://github.com/diesel-rs/diesel",
				RegistryPackage: "diesel",
				Language:        "rust",
				Description:     "Safe, extensible ORM and Query Builder for Rust",
				IsOwned:         false,
				Priority:        2,
				Capabilities:    []string{"orm", "query-builder", "sql", "postgres", "sqlite", "relational-db"},
				Version:         "2.2.0",
			},
		},
		{
			source: CodebaseSource{
				ID:          "src-oss-diesel-cte-ext",
				Name:        "diesel-cte-ext",
				Type:        SourceTypeCuratedOSS,
				Priority:    2,
				URL:         "https://github.com/leynos/diesel-cte-ext",
				Languages:   []string{"rust"},
				Description: "CTE (Common Table Expressions) and recursive query extension for Diesel",
				CreatedAt:   now,
			},
			lib: LibraryEntry{
				Name:            "diesel-cte-ext",
				SourceID:        "src-oss-diesel-cte-ext",
				RepositoryURL:   "https://github.com/leynos/diesel-cte-ext",
				RegistryPackage: "diesel-cte-ext",
				Language:        "rust",
				Description:     "Extensions to Diesel for Common Table Expressions (WITH / RECURSIVE)",
				IsOwned:         false,
				Priority:        2,
				Capabilities:    []string{"cte", "common-table-expressions", "recursive-queries", "hierarchical-sql", "diesel-extension"},
				Version:         "0.1.0",
			},
		},
	}

	for _, item := range curatedSources {
		_ = r.AddSource(item.source)
		_ = r.AddLibrary(item.lib)
	}

	// Priority 3: Well-known Public Registries
	registries := []CodebaseSource{
		{
			ID:          "src-reg-crates",
			Name:        "crates.io",
			Type:        SourceTypeRegistry,
			Priority:    3,
			URL:         "https://crates.io",
			Languages:   []string{"rust"},
			Description: "Rust Community Package Registry",
			CreatedAt:   now,
		},
		{
			ID:          "src-reg-npm",
			Name:        "npm-registry",
			Type:        SourceTypeRegistry,
			Priority:    3,
			URL:         "https://registry.npmjs.org",
			Languages:   []string{"typescript", "javascript"},
			Description: "Node and TypeScript Package Registry",
			CreatedAt:   now,
		},
		{
			ID:          "src-reg-maven",
			Name:        "maven-central",
			Type:        SourceTypeRegistry,
			Priority:    3,
			URL:         "https://repo1.maven.org/maven2",
			Languages:   []string{"java", "kotlin", "scala"},
			Description: "Apache Maven Central Repository",
			CreatedAt:   now,
		},
		{
			ID:          "src-reg-pypi",
			Name:        "pypi-registry",
			Type:        SourceTypeRegistry,
			Priority:    3,
			URL:         "https://pypi.org",
			Languages:   []string{"python"},
			Description: "Python Package Index",
			CreatedAt:   now,
		},
		{
			ID:          "src-reg-goproxy",
			Name:        "go-proxy",
			Type:        SourceTypeRegistry,
			Priority:    3,
			URL:         "https://proxy.golang.org",
			Languages:   []string{"go"},
			Description: "Go Module Mirror and Checksum Database",
			CreatedAt:   now,
		},
	}

	for _, reg := range registries {
		_ = r.AddSource(reg)
	}
}

// AddSource registers a new codebase host or registry.
func (r *Registry) AddSource(source CodebaseSource) error {
	if source.Priority <= 0 {
		return ErrInvalidPriority
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.sources[source.ID]; exists {
		return ErrDuplicateSource
	}
	if source.CreatedAt.IsZero() {
		source.CreatedAt = time.Now()
	}
	r.sources[source.ID] = source
	return nil
}

// GetSource retrieves a source by its unique ID.
func (r *Registry) GetSource(id string) (*CodebaseSource, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	s, ok := r.sources[id]
	if !ok {
		return nil, ErrSourceNotFound
	}
	return &s, nil
}

// ListSources returns all registered codebase sources sorted by priority ascending (1 = highest).
func (r *Registry) ListSources() []CodebaseSource {
	r.mu.RLock()
	defer r.mu.RUnlock()

	list := make([]CodebaseSource, 0, len(r.sources))
	for _, s := range r.sources {
		list = append(list, s)
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].Priority != list[j].Priority {
			return list[i].Priority < list[j].Priority
		}
		return list[i].ID < list[j].ID
	})
	return list
}

// AddLibrary registers a library or repository entry into the catalog.
func (r *Registry) AddLibrary(lib LibraryEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if lib.Priority <= 0 {
		if src, ok := r.sources[lib.SourceID]; ok {
			lib.Priority = src.Priority
		} else {
			lib.Priority = 3
		}
	}
	r.libraries[strings.ToLower(lib.Name)] = lib
	return nil
}

// ListLibraries returns all registered library entries sorted by priority ascending.
func (r *Registry) ListLibraries() []LibraryEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()

	list := make([]LibraryEntry, 0, len(r.libraries))
	for _, l := range r.libraries {
		list = append(list, l)
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].Priority != list[j].Priority {
			return list[i].Priority < list[j].Priority
		}
		return list[i].Name < list[j].Name
	})
	return list
}

type capabilityMatch struct {
	lib   LibraryEntry
	exact bool
}

// ResolveCapability searches the library catalog for a capability matching language and returns the highest priority match.
func (r *Registry) ResolveCapability(capability string, lang string) (*LibraryEntry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	capLower := strings.ToLower(strings.TrimSpace(capability))
	langLower := strings.ToLower(strings.TrimSpace(lang))

	var candidates []capabilityMatch
	for _, lib := range r.libraries {
		if langLower != "" && strings.ToLower(lib.Language) != langLower {
			continue
		}
		if matched, exact := matchCapability(lib.Capabilities, capLower); matched {
			candidates = append(candidates, capabilityMatch{lib: lib, exact: exact})
		}
	}
	if len(candidates) == 0 {
		return nil, false
	}
	sort.Slice(candidates, func(i, j int) bool { return betterMatch(candidates[i], candidates[j]) })
	best := candidates[0].lib
	return &best, true
}

// matchCapability reports whether one of caps matches capLower: exactly, or as a substring either way.
func matchCapability(caps []string, capLower string) (matched, exact bool) {
	for _, c := range caps {
		cLower := strings.ToLower(c)
		if cLower == capLower {
			return true, true
		}
		matched = matched || strings.Contains(cLower, capLower) || strings.Contains(capLower, cLower)
	}
	return matched, false
}

// betterMatch orders candidates: an exact capability match first (e.g. "gpu-rendering" on wgpu before
// "rendering" on an imaging library), then priority ascending (1 first), then name.
func betterMatch(a, b capabilityMatch) bool {
	if a.exact != b.exact {
		return a.exact
	}
	if a.lib.Priority != b.lib.Priority {
		return a.lib.Priority < b.lib.Priority
	}
	return a.lib.Name < b.lib.Name
}

// IsOwnedLibrary checks whether a given library name is owned by the user (Priority 1).
func (r *Registry) IsOwnedLibrary(libName string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	lib, ok := r.libraries[strings.ToLower(strings.TrimSpace(libName))]
	if !ok {
		return false
	}
	return lib.IsOwned || lib.Priority == 1
}
