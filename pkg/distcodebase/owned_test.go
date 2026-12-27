package distcodebase

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/synapse"
)

// ownedConfigFixture lists the owned projects the registry tests use: a docs engine, a graph library and an
// imaging library under one organization.
const ownedConfigFixture = `
[[source]]
id = "src-own-acme"
name = "acme-repositories"
url = "https://example.com/acme"
languages = ["rust", "go", "typescript", "python"]
description = "The user's own repositories"

[[library]]
name = "DocsEngine"
source_id = "src-own-acme"
repository_url = "https://example.com/acme/docs-engine"
registry_package = "docs-engine"
language = "rust"
capabilities = ["docs", "ast", "markdown", "rust-translation", "polyglot"]
version = "0.4.0"

[[library]]
name = "GraphLib"
source_id = "src-own-acme"
repository_url = "https://example.com/acme/graph-lib"
language = "rust"
capabilities = ["dag", "graph", "dependency-graph", "semantics", "ast-dag"]

[[library]]
name = "PixelLib"
source_id = "src-own-acme"
repository_url = "https://example.com/acme/pixel-lib"
language = "rust"
capabilities = ["graphics", "pixels", "imaging", "rendering", "simd", "raster"]
`

// ownedRegistry is the default registry of a home whose distcodebase.toml holds ownedConfigFixture.
func ownedRegistry(t *testing.T) *Registry {
	t.Helper()
	home := t.TempDir()
	t.Setenv("DENDRITE_HOME", home)
	if err := os.WriteFile(filepath.Join(home, OwnedConfigFile), []byte(ownedConfigFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	return NewDefaultRegistry()
}

func TestDefaultRegistryShipsNoOwnedProject(t *testing.T) {
	t.Setenv("DENDRITE_HOME", t.TempDir())
	reg := NewDefaultRegistry()
	for _, l := range reg.ListLibraries() {
		if l.IsOwned {
			t.Errorf("a fresh home has no owned library, got %s", l.Name)
		}
	}
	for _, s := range reg.ListSources() {
		if s.Type == SourceTypeOwnRepo {
			t.Errorf("a fresh home has no owned source, got %s", s.ID)
		}
	}
}

func TestLoadOwnedFailures(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tests := []struct {
		name, path, want string
	}{
		{"not toml", write("bad.toml", "[[source]\n"), "bad.toml"},
		{"value of the wrong type", write("type.toml", "[[library]]\nname = \"a\"\ncapabilities = \"x\"\n"), "whole file is left out: line 3"},
		{"duplicate source", write("dup.toml", "[[source]]\nid = \"a\"\n[[source]]\nid = \"a\"\n"), `source "a"`},
		{"a directory", dir, "is a directory"},
		{"source without an id", write("noid.toml", "[[source]]\nname = \"a\"\n"), "source without an id"},
		{"library without a name", write("noname.toml", "[[library]]\nlanguage = \"go\"\n"), "library without a name"},
		{"misspelled key", write("typo.toml", "[[library]]\nname = \"a\"\ncapabilites = [\"x\"]\n"), "capabilites"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := NewRegistry().LoadOwned(tt.path); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("LoadOwned = %v, want %q", err, tt.want)
			}
		})
	}
	if err := NewRegistry().LoadOwned(filepath.Join(dir, "missing.toml")); err != nil {
		t.Errorf("a missing file registers nothing: %v", err)
	}
}

func TestSynapseMembersAreOwned(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DENDRITE_HOME", home)
	st, err := synapse.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	s := &synapse.Synapse{ID: "syn-1", Name: "mesh", Members: []synapse.Member{
		{ProjectID: "p1", Alias: "service-a", Role: synapse.RoleProducer, Module: "example.com/service-a", Remote: "https://example.com/service-a.git"},
		{ProjectID: "p2", Alias: "wgpu", Role: synapse.RoleConsumer},
	}}
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	reg := NewDefaultRegistry()
	if !reg.IsOwnedLibrary("service-a") {
		t.Error("a synapse member must be an owned library")
	}
	if reg.IsOwnedLibrary("wgpu") {
		t.Error("a member named like a catalogue library keeps the catalogue entry")
	}
	if _, err := reg.GetSource(synapseSourceID); err != nil {
		t.Errorf("synapse source: %v", err)
	}
}

func TestAddSynapseMembersReportsAnUnreadableStore(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := NewRegistry().AddSynapseMembers(synapse.NewStore(filepath.Join(f, "sub"))); err == nil {
		t.Error("a store under a file must be reported")
	}
}

// brokenHome is a Dendrite home with the given files.
func brokenHome(t *testing.T, files map[string]string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("DENDRITE_HOME", home)
	for name, body := range files {
		p := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDefaultRegistrySaysWhatItCouldNotLoad(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"broken owned file", map[string]string{OwnedConfigFile: "[[source]\n"}, OwnedConfigFile},
		{"broken synapse file", map[string]string{synapse.DirName + "/broken.toml": "[[member]\n"}, "no synapse member is loaded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			brokenHome(t, tt.files)
			reg := NewDefaultRegistry()
			if err := reg.LoadErr(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("LoadErr = %v, want it to name %q", err, tt.want)
			}
			if _, ok := reg.ResolveCapability("webgpu", ""); !ok {
				t.Error("the catalogue must stay usable")
			}
		})
	}
	t.Run("nothing to report", func(t *testing.T) {
		if err := ownedRegistry(t).LoadErr(); err != nil {
			t.Errorf("LoadErr = %v, want none", err)
		}
	})
}

func TestABadSourceDoesNotLoseTheLibraries(t *testing.T) {
	brokenHome(t, map[string]string{OwnedConfigFile: ownedConfigFixture + "\n[[source]]\nid = \"src-own-acme\"\n"})
	reg := NewDefaultRegistry()
	if reg.LoadErr() == nil {
		t.Error("the repeated source must be reported")
	}
	if !reg.IsOwnedLibrary("PixelLib") {
		t.Error("the libraries of the file must still be registered")
	}
}

func TestWithoutAHomeNoFileOfTheCurrentDirectoryIsRead(t *testing.T) {
	t.Setenv("DENDRITE_HOME", "")
	t.Setenv("HOME", "")
	t.Chdir(t.TempDir())
	if err := os.WriteFile(OwnedConfigFile, []byte(ownedConfigFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := NewDefaultRegistry()
	if reg.IsOwnedLibrary("PixelLib") {
		t.Error("a file in the current directory must not be read")
	}
	if reg.LoadErr() == nil {
		t.Error("the missing home must be reported")
	}
}
