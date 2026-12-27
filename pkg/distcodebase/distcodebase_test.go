package distcodebase

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/rea"
	"Dendrite/pkg/tracker/plane"
	"Dendrite/pkg/workspace"
)

func TestRegistry_OwnedSourceComesFirst(t *testing.T) {
	reg := ownedRegistry(t)
	sources := reg.ListSources()
	if len(sources) < 7 || len(reg.ListLibraries()) < 7 {
		t.Fatalf("expected at least 7 sources and libraries, got %d and %d", len(sources), len(reg.ListLibraries()))
	}
	if sources[0].Priority != 1 || sources[0].ID != "src-own-acme" {
		t.Errorf("expected Priority 1 own source first, got ID=%s Priority=%d", sources[0].ID, sources[0].Priority)
	}
}

// hasLibrary reports whether libs holds a library named name, case-insensitively.
func hasLibrary(libs []LibraryEntry, name string) bool {
	for _, l := range libs {
		if strings.EqualFold(l.Name, name) {
			return true
		}
	}
	return false
}

func TestRegistry_CatalogHoldsCuratedAndOwnedLibraries(t *testing.T) {
	libs := ownedRegistry(t).ListLibraries()
	for _, name := range []string{"wgpu", "turso", "diesel", "diesel-cte-ext", "DocsEngine", "GraphLib", "PixelLib"} {
		if !hasLibrary(libs, name) {
			t.Errorf("required library %s missing from catalog", name)
		}
	}
}

func TestRegistry_ResolvesCapabilitiesInPriorityOrder(t *testing.T) {
	reg := ownedRegistry(t)
	tests := []struct {
		capability, want string
		owned            bool
	}{
		{"gpu-rendering", "wgpu", false},
		{"cte", "diesel-cte-ext", false},
		{"edge-db", "turso", false},
		{"pixels", "PixelLib", true},
	}
	for _, tt := range tests {
		lib, found := reg.ResolveCapability(tt.capability, "rust")
		if !found || lib.Name != tt.want || lib.IsOwned != tt.owned {
			t.Errorf("%s: got %+v (found=%t), want %s (owned=%t)", tt.capability, lib, found, tt.want, tt.owned)
		}
	}
}

func TestRegistry_IsOwnedLibrary(t *testing.T) {
	reg := ownedRegistry(t)
	for name, want := range map[string]bool{"PixelLib": true, "DocsEngine": true, "wgpu": false, "unknown-lib": false} {
		if got := reg.IsOwnedLibrary(name); got != want {
			t.Errorf("IsOwnedLibrary(%s) = %t, want %t", name, got, want)
		}
	}
}

func TestRegistry_AddSourceAndErrorCases(t *testing.T) {
	reg := NewRegistry()

	// Error on invalid priority <= 0
	err := reg.AddSource(CodebaseSource{
		ID:       "invalid",
		Priority: 0,
	})
	if err != ErrInvalidPriority {
		t.Errorf("expected ErrInvalidPriority, got %v", err)
	}

	// Success
	err = reg.AddSource(CodebaseSource{
		ID:       "custom-git",
		Priority: 1,
		URL:      "git://internal.server/repo",
	})
	if err != nil {
		t.Fatalf("unexpected error adding source: %v", err)
	}

	// Error on duplicate
	err = reg.AddSource(CodebaseSource{
		ID:       "custom-git",
		Priority: 1,
	})
	if err != ErrDuplicateSource {
		t.Errorf("expected ErrDuplicateSource, got %v", err)
	}

	// GetSource success and error
	src, err := reg.GetSource("custom-git")
	if err != nil || src.ID != "custom-git" {
		t.Errorf("failed to get source: %v", err)
	}
	_, err = reg.GetSource("non-existent")
	if err != ErrSourceNotFound {
		t.Errorf("expected ErrSourceNotFound, got %v", err)
	}

	// Add Library with inherited priority
	err = reg.AddLibrary(LibraryEntry{
		Name:         "custom-util",
		SourceID:     "custom-git",
		Language:     "rust",
		Capabilities: []string{"custom-computation"},
	})
	if err != nil {
		t.Fatalf("failed to add library: %v", err)
	}

	foundLib, found := reg.ResolveCapability("custom-computation", "rust")
	if !found || foundLib.Priority != 1 {
		t.Errorf("expected custom-util with Priority 1, got %+v", foundLib)
	}

	// Non-matching capability returns false
	_, found = reg.ResolveCapability("non-existent-capability-12345", "rust")
	if found {
		t.Error("expected false for nonexistent capability")
	}
}

func TestDecomposer_ForcedModularAndScenarios(t *testing.T) {
	reg := ownedRegistry(t)
	decomposer := NewDecomposer(reg)

	// Scenario 1: Monolithic project is forcibly divided by default
	req := DecomposeRequest{
		ProjectName: "QuantumEngine",
		Language:    "rust",
		RequestedModules: []string{
			"render-pipeline",
			"storage-engine",
			"hierarchical-query",
			"pixel-processor",
			"custom-kernel",
		},
		UserCustomOverrides: []string{"custom-kernel"},
		TechnicalBenefits: map[string]string{
			"storage-engine": "Proprietary zero-allocation ring buffer required for < 500ns writes",
		},
	}

	plan, err := decomposer.DecomposeProject(req)
	if err != nil {
		t.Fatalf("failed to decompose project: %v", err)
	}
	if !plan.ForcedModular || plan.TotalModules != 5 {
		t.Fatalf("expected a forced modular plan of 5 modules, got forced=%t modules=%d", plan.ForcedModular, plan.TotalModules)
	}
	checkReuse(t, plan.Modules[0], "wgpu")
	checkCustom(t, plan.Modules[1], false, "zero-allocation")
	checkReuse(t, plan.Modules[2], "diesel-cte-ext")
	checkReuse(t, plan.Modules[3], "PixelLib")
	checkCustom(t, plan.Modules[4], true, "")
	if _, err := decomposer.DecomposeProject(DecomposeRequest{ProjectName: ""}); err != ErrEmptyProjectName {
		t.Errorf("expected ErrEmptyProjectName, got %v", err)
	}
}

// checkReuse requires the module to reuse the library named lib.
func checkReuse(t *testing.T, m ModuleDefinition, lib string) {
	t.Helper()
	if m.Strategy != StrategyReuseLibrary || m.MatchedLibrary == nil || m.MatchedLibrary.Name != lib {
		t.Errorf("%s expected to reuse %s, got: %+v", m.Name, lib, m)
	}
}

// checkCustom requires the module to be developed in-house, at the user's request or for a stated reason.
func checkCustom(t *testing.T, m ModuleDefinition, userRequested bool, reason string) {
	t.Helper()
	if m.Strategy != StrategyDevelopCustom || m.UserRequestedCustom != userRequested || !strings.Contains(m.DevelopCustomReason, reason) {
		t.Errorf("%s expected custom development (user=%t, reason %q), got: %+v", m.Name, userRequested, reason, m)
	}
}

func TestDecomposer_REAEvidenceIntegration(t *testing.T) {
	decomposer := NewDecomposer(nil)

	bundle := rea.NewEvidenceBundle(
		"legacy_app.bin",
		rea.FormatMachO,
		"init_renderer",
		"void init_renderer() { wgpu_render_pass(); execute_sql_table(); simd_pixel_blend(); }",
		"mov rax, rbx\nsyscall",
		[]string{"table_cte_recurse", "wgpu_swapchain"},
		[]string{"SELECT * FROM hierarchy", "RGBA_SIMD"},
	)

	plan, err := decomposer.DecomposeREAEvidence(bundle, []string{})
	if err != nil {
		t.Fatalf("expected REA decomposition success, got %v", err)
	}

	if plan.TotalModules == 0 {
		t.Fatal("expected at least 1 decomposed module from REA bundle")
	}

	// Nil bundle error
	_, err = decomposer.DecomposeREAEvidence(nil, nil)
	if err == nil {
		t.Error("expected error on nil bundle")
	}
}

func TestInteropCoordinator_FullLifecycle(t *testing.T) {
	coordinator := NewInteropCoordinator(ownedRegistry(t))
	// DocsEngine depends on PixelLib, which lacks blend_modes_simd. PixelLib is owned (Priority 1), so the
	// coordinator files an interop request and unblocks DocsEngine with a fallback.
	coord, err := coordinator.CoordinateFeature(InteropRequest{RequesterProject: "DocsEngine", DependencyProject: "PixelLib",
		FeatureRequested: "blend_modes_simd", AllowFallback: true})
	if err != nil {
		t.Fatalf("failed to coordinate feature: %v", err)
	}
	checkCoordinated(t, coordinator, coord)
	if done, err := coordinator.CompleteDependencyFeature(coord.ID); err != nil || done.State != InteropDependencyCompleted {
		t.Fatalf("complete dependency feature = %+v, %v; want state %s", done, err, InteropDependencyCompleted)
	}
	reconciled, err := coordinator.ReconcileProject(coord.ID)
	if err != nil || reconciled.Status != "successfully_reconciled" || !strings.Contains(reconciled.PatchGenerated, "use pixellib::blend_modes_simd;") {
		t.Errorf("unexpected reconciliation: %+v, %v", reconciled, err)
	}
	if retrieved, err := coordinator.GetCoordination(coord.ID); err != nil || retrieved.State != InteropIntegrated {
		t.Errorf("failed to retrieve coordination: %v", err)
	}
	if n := len(coordinator.ListCoordinations()); n != 1 {
		t.Errorf("expected 1 coordination, got %d", n)
	}
}

// checkCoordinated requires an owned dependency, a fallback with its TODO and a prompt naming both projects.
func checkCoordinated(t *testing.T, coordinator *InteropCoordinator, coord *InteropCoordination) {
	t.Helper()
	if !coord.DependencyIsOwned || coord.State != InteropUnblockedWithFallback || !strings.Contains(coord.FallbackTODO, "TODO(interop:PixelLib)") {
		t.Errorf("unexpected coordination: %+v", coord)
	}
	if prompt := coordinator.FormatLocalLLMPrompt(coord); !strings.Contains(prompt, "DocsEngine") || !strings.Contains(prompt, "PixelLib") {
		t.Errorf("malformed local LLM prompt: %s", prompt)
	}
}

func TestInteropCoordinator_Errors(t *testing.T) {
	coordinator := NewInteropCoordinator(ownedRegistry(t))
	if _, err := coordinator.GetCoordination("non-existent"); err != ErrCoordinationNotFound {
		t.Errorf("expected ErrCoordinationNotFound, got %v", err)
	}
	if _, err := coordinator.CoordinateFeature(InteropRequest{}); err != ErrEmptyProjectName {
		t.Errorf("expected ErrEmptyProjectName, got %v", err)
	}
}

func TestProjectSpawner_SpawnAndParallel(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "dendrite_spawner_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Mock Plane server for Scenario 4
	planeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/projects/") {
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			proj := plane.PlaneProject{
				ID:          "plane-proj-carla-sensor",
				Name:        body["name"].(string),
				Identifier:  body["identifier"].(string),
				Description: body["description"].(string),
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(proj)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer planeServer.Close()

	planeClient, err := plane.NewClient(plane.Config{
		BaseURL:       planeServer.URL,
		WorkspaceSlug: "dendrite-ws",
		ProjectID:     "main-proj",
		DirectToken:   "dummy-token",
	}, nil)
	if err != nil {
		t.Fatalf("failed to construct plane client: %v", err)
	}

	wsConfigPath := filepath.Join(tempDir, "workspace_config.json")
	wsBaseDir := filepath.Join(tempDir, "workspaces")
	wsReg, err := workspace.NewRegistry(wsConfigPath, wsBaseDir)
	if err != nil {
		t.Fatalf("failed to construct workspace registry: %v", err)
	}

	spawner := NewProjectSpawner(planeClient, wsReg)

	// Scenario 4: A project generates another one (e.g. Carla in Rust generates Carla-Sensor-RS side-project and Plane project)
	rustTarget := filepath.Join(tempDir, "carla-sensor-rs")
	res, err := spawner.Spawn(context.Background(), SpawnRequest{
		ProjectName:        "carla-sensor-rs",
		Identifier:         "CSEN",
		TargetDir:          rustTarget,
		Language:           "rust",
		IsSatellite:        true,
		CreatePlaneProject: true,
		InitGit:            true,
		Description:        "Dedicated sensor suite for 100% Rust Carla rewrite",
	})
	if err != nil {
		t.Fatalf("failed to spawn rust project: %v", err)
	}

	if res.PlaneProjectID != "plane-proj-carla-sensor" {
		t.Errorf("expected PlaneProjectID plane-proj-carla-sensor, got %s", res.PlaneProjectID)
	}
	if !res.GitInitialized {
		t.Error("expected git to be initialized")
	}

	// Verify generated scaffolding files
	if _, err := os.Stat(filepath.Join(rustTarget, "Cargo.toml")); err != nil {
		t.Errorf("Cargo.toml missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rustTarget, "src", "lib.rs")); err != nil {
		t.Errorf("src/lib.rs missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rustTarget, "README.md")); err != nil {
		t.Errorf("README.md missing: %v", err)
	}

	// Verify workspace registered in Dendrite
	regProj, err := wsReg.GetProject("carla-sensor-rs")
	if err != nil || regProj == nil {
		t.Errorf("project not registered in workspace: %v", err)
	}

	// Test parallel spawning (Scenario 2)
	p1 := filepath.Join(tempDir, "parallel-mod-a")
	p2 := filepath.Join(tempDir, "parallel-mod-b")
	requests := []SpawnRequest{
		{
			ProjectName: "parallel-mod-a",
			TargetDir:   p1,
			Language:    "go",
			InitGit:     false,
		},
		{
			ProjectName: "parallel-mod-b",
			TargetDir:   p2,
			Language:    "typescript",
			InitGit:     false,
		},
	}

	parallelResults, err := spawner.SpawnParallel(context.Background(), requests)
	if err != nil {
		t.Fatalf("failed parallel spawning: %v", err)
	}
	if len(parallelResults) != 2 {
		t.Fatalf("expected 2 results, got %d", len(parallelResults))
	}

	// Verify Go scaffolding
	if _, err := os.Stat(filepath.Join(p1, "go.mod")); err != nil {
		t.Errorf("go.mod missing in parallel-mod-a: %v", err)
	}
	// Verify TS scaffolding
	if _, err := os.Stat(filepath.Join(p2, "package.json")); err != nil {
		t.Errorf("package.json missing in parallel-mod-b: %v", err)
	}

	// Error test: directory already exists
	_, err = spawner.Spawn(context.Background(), SpawnRequest{
		ProjectName: "carla-sensor-rs",
		TargetDir:   rustTarget,
	})
	if err != ErrProjectDirExists {
		t.Errorf("expected ErrProjectDirExists, got %v", err)
	}
}
