package backsync

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

const (
	buttonNote = "Implemented: ui/Button.tsx\nProps: label: string, variant?: \"primary\"|\"ghost\""
	cardNote   = "Implemented: ui/Card.svelte\nProps: title: string, tone?: string"
)

func block(note string) string { return "[dendrite]\n" + note + "\n[/dendrite]" }

// run is a run that must not fail.
func run(t *testing.T, o Options) *Report {
	t.Helper()
	rep := Run(context.Background(), o)
	if rep == nil || len(rep.Failures) != 0 {
		t.Fatalf("report = %+v", rep)
	}
	return rep
}

func text(rep *Report) string {
	var out bytes.Buffer
	rep.WriteText(&out)
	return out.String()
}

// synced is a project whose design already shows the code.
func synced(t *testing.T) (project, *penpotServer) {
	t.Helper()
	p, server := newProject(t), newPenpot(t)
	run(t, p.options(server))
	server.calls = nil
	return p, server
}

func TestTheDesignShowsWhatIsImplementedAndKeepsEverythingElse(t *testing.T) {
	t.Parallel()
	p, server := newProject(t), newPenpot(t)
	want := newPenpot(t).components
	rep := run(t, p.options(server))

	testkit.Equal(t, "variant primary", server.annotation(primary), block(buttonNote))
	testkit.Equal(t, "variant ghost", server.annotation(ghost), block(buttonNote))
	testkit.Equal(t, "card", server.annotation(card), "Use it once per page.\n\n"+block(cardNote))
	for id, c := range server.components {
		c["annotation"] = want[id]["annotation"]
		if c["annotation"] == nil {
			delete(c, "annotation")
		}
	}
	if !reflect.DeepEqual(server.components, want) {
		t.Errorf("more than the annotation changed:\n%v\nwant\n%v", server.components, want)
	}
	testkit.Equal(t, "updates sent", server.count("update-file"), 1)
	if len(rep.Updates) != 2 || !rep.Written {
		t.Errorf("report = %+v", rep)
	}
	testkit.Contains(t, text(rep), "[+] Penpot shows in UI library, Forms/Button: Implemented: ui/Button.tsx Props: label", "Card: Implemented")
}

func TestASymbolChangeIsWrittenAndReformattingIsNot(t *testing.T) {
	t.Parallel()
	p, server := synced(t)

	run(t, p.options(server))
	testkit.Equal(t, "calls when no code changed", len(server.calls), 0)

	p.commit(map[string]string{"ui/Button.tsx": buttonReformatted})
	rep := run(t, p.options(server))
	if len(rep.Updates) != 0 || server.count("update-file") != 0 {
		t.Errorf("reformatting gave %+v and calls %v", rep, server.calls)
	}

	p.commit(map[string]string{"ui/Button.tsx": strings.Replace(buttonReformatted, "label: string;", "label: string;\n  size?: number;", 1)})
	rep = run(t, p.options(server))
	want := "Implemented: ui/Button.tsx\nProps: label: string, size?: number, variant?: \"primary\"|\"ghost\""
	if len(rep.Updates) != 1 || rep.Updates[0] != (Update{File: "UI library", Component: "Forms/Button", Note: want}) {
		t.Errorf("updates = %+v", rep.Updates)
	}
	testkit.Equal(t, "variant ghost", server.annotation(ghost), block(want))
}

func TestARemovedComponentLosesTheBlockOnly(t *testing.T) {
	t.Parallel()
	p, server := synced(t)
	p.commit(map[string]string{"ui/Card.svelte": "", "ui/Button.tsx": ""})
	server.components[ghost]["annotation"] = "Someone took the block away." // nothing to clear there
	rep := run(t, p.options(server))
	testkit.Equal(t, "card", server.annotation(card), "Use it once per page.")
	if _, there := server.components[primary]["annotation"]; there {
		t.Errorf("primary = %v", server.components[primary])
	}
	testkit.Equal(t, "ghost", server.annotation(ghost), "Someone took the block away.")
	testkit.Contains(t, text(rep), "Card: no code any more")
}

func TestADryRunWritesNothing(t *testing.T) {
	t.Parallel()
	p, server := newProject(t), newPenpot(t)
	o := p.options(server)
	o.Write = false
	rep := run(t, o)
	testkit.Equal(t, "updates sent", server.count("update-file"), 0)
	if _, err := os.Stat(o.StatePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a dry run left a state: %v", err)
	}
	if len(rep.Updates) != 2 {
		t.Errorf("updates = %+v", rep.Updates)
	}
	testkit.Contains(t, text(rep), "Penpot would show in UI library", "Dry run: nothing was written")
}

func TestAFileThatIsNotLinkedIsNeverTouched(t *testing.T) {
	t.Parallel()
	p, server := newProject(t), newPenpot(t)
	o := p.options(server)
	o.Links = nil
	if rep := Run(context.Background(), o); rep != nil {
		t.Errorf("report without links = %+v", rep)
	}
	testkit.Equal(t, "text without links", text(nil), "")

	client, _ := server.open()
	w := writer{client: client, links: []design.Link{{FileID: linked}}}
	if _, err := w.read(context.Background(), unlinked); !errors.Is(err, errNotLinked) {
		t.Errorf("read: %v", err)
	}
	if err := w.write(context.Background(), &document{design: design.File{ID: unlinked}}, []edit{{id: card}}); !errors.Is(err, errNotLinked) {
		t.Errorf("write: %v", err)
	}
	testkit.Equal(t, "calls", len(server.calls), 0)

	server.body[1] = `{"id":"` + unlinked + `","data":{}}`
	if _, err := w.read(context.Background(), linked); err == nil || !strings.Contains(err.Error(), "another file") {
		t.Errorf("an answer with another file: %v", err)
	}
}

// Each case breaks one run. The run reports it, and the next one does the work.
func TestAFailedUpdateIsReportedAndTriedAgain(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		breakIt func(s *penpotServer, o *Options)
		want    string
	}{
		"Penpot is down": {func(_ *penpotServer, o *Options) {
			o.Open = func() (*rpc.Client, error) { return rpc.New("http://127.0.0.1:1", "secret-token", nil) }
		}, "connection refused"},
		"no token":            {func(_ *penpotServer, o *Options) { o.Open = func() (*rpc.Client, error) { return nil, rpc.ErrNoToken } }, rpc.TokenEnv},
		"the read fails":      {func(s *penpotServer, _ *Options) { s.status["get-file"] = 500 }, "it is broken"},
		"the write fails":     {func(s *penpotServer, _ *Options) { s.status["update-file"] = 500 }, "it is broken"},
		"not a file":          {func(s *penpotServer, _ *Options) { s.body[1] = `[]` }, "not a Penpot file"},
		"odd components":      {func(s *penpotServer, _ *Options) { s.body[1] = `{"id":"` + linked + `","vern":"x","data":{}}` }, "not a Penpot file"},
		"no check afterwards": {func(s *penpotServer, _ *Options) { s.body[2] = `[]` }, "written, but not checked"},
		"another annotation": {func(s *penpotServer, _ *Options) {
			s.body[2] = `{"id":"` + linked + `","data":{"components":{}}}`
		}, "is not as it was written"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, server := newProject(t), newPenpot(t)
			o := p.options(server)
			c.breakIt(server, &o)
			rep := Run(context.Background(), o)
			if rep == nil || len(rep.Failures) != 1 || !strings.Contains(rep.Failures[0], c.want) || !strings.Contains(rep.Failures[0], "tried again on the next run") {
				t.Fatalf("report = %+v, want %q", rep, c.want)
			}
			testkit.Contains(t, text(rep), "[!] Penpot: design "+linked)

			server.status, server.body = map[string]int{}, map[int]string{}
			run(t, p.options(server))
			testkit.Equal(t, "ghost after the next run", server.annotation(ghost), block(buttonNote))
		})
	}
}

func TestWhatCannotBeWrittenSafelyIsNotWritten(t *testing.T) {
	t.Parallel()
	p, server := newProject(t), newPenpot(t)
	server.components[ghost]["newInPenpot"] = true
	rep := Run(context.Background(), p.options(server))
	if len(rep.Failures) != 1 || !strings.Contains(rep.Failures[0], `Button has the field "newInPenpot"`) || server.count("update-file") != 0 {
		t.Errorf("report = %+v, calls %v", rep, server.calls)
	}
}

func TestAnEditMadeMeanwhileIsReported(t *testing.T) {
	t.Parallel()
	p, server := newProject(t), newPenpot(t)
	server.meanwhile = func(*penpotServer) []rpc.Lagged {
		return []rpc.Lagged{{SessionID: "designer", Changes: []map[string]any{{"id": "a-board"}, {"type": "mod-component", "id": ghost}}}}
	}
	rep := Run(context.Background(), p.options(server))
	if len(rep.Failures) != 1 || !strings.Contains(rep.Failures[0], "someone edited Forms/Button") {
		t.Errorf("report = %+v", rep)
	}

	server.meanwhile = func(*penpotServer) []rpc.Lagged {
		return []rpc.Lagged{{SessionID: "designer", Changes: []map[string]any{{"id": "a-board"}}}}
	}
	p.commit(map[string]string{"ui/Card.svelte": strings.Replace(cardSource, "title: string", "title: number", 1)})
	run(t, p.options(server))
}

func TestNamesThatCannotBeToldApartAreLeftAlone(t *testing.T) {
	t.Parallel()
	p, server := newProject(t), newPenpot(t)
	p.commit(map[string]string{"ui/old/Card.svelte": cardSource, "ui/Chip.jsx": "export const Chip = ({ text }) => <b>{text}</b>;\n"})
	server.components["other"] = map[string]any{"id": "other", "name": "button", "path": "Nav"}
	rep := run(t, p.options(server))
	testkit.Equal(t, "updates sent", server.count("update-file"), 0)
	testkit.Contains(t, text(rep), "several files define it: Card (ui/Card.svelte, ui/old/Card.svelte)", "2 components of that name: Button")

	// Chip is not in the design yet, so it stays open until it is.
	server.components["chip"] = map[string]any{"id": "chip", "name": "chip-", "path": ""}
	run(t, p.options(server))
	testkit.Equal(t, "chip", server.annotation("chip"), block("Implemented: ui/Chip.jsx\nProps: text"))
}

func TestADesignersLongTextIsNeverCut(t *testing.T) {
	t.Parallel()
	p, server := newProject(t), newPenpot(t)
	long := strings.Repeat("é", 290)
	server.components[card]["annotation"] = long
	rep := run(t, p.options(server))
	testkit.Equal(t, "card", server.annotation(card), long)
	testkit.Contains(t, text(rep), "no room beside the designer's own annotation: Card")
}

func TestALibraryThatCannotBeReadIsReported(t *testing.T) {
	for name, c := range map[string]struct {
		breakIt func(t *testing.T, p project)
		want    string
	}{
		"not committed": {func(t *testing.T, p project) {
			testkit.WriteFile(t, filepath.Join(p.root, "ui", "Button.tsx"), "", 0o644)
		}, "not committed"},
		"no repository": {func(t *testing.T, p project) { testkit.Check(t, os.RemoveAll(filepath.Join(p.root, ".git"))) }, "git status"},
		"no sidecar":    {func(t *testing.T, _ project) { t.Setenv("DENDRITE_DENDRITE_RAG_BIN", "/nowhere/dendrite-rag") }, "dendrite-rag"},
		"an unreadable file": {func(t *testing.T, p project) {
			p.commit(map[string]string{"ui/Lost.svelte": "x"})
			testkit.Git(t, p.root, "update-index", "--assume-unchanged", "ui/Lost.svelte")
			testkit.Check(t, os.Remove(filepath.Join(p.root, "ui", "Lost.svelte")))
		}, "Lost.svelte"},
	} {
		t.Run(name, func(t *testing.T) {
			p, server := newProject(t), newPenpot(t)
			c.breakIt(t, p)
			rep := Run(context.Background(), p.options(server))
			if len(rep.Failures) != 1 || !strings.Contains(rep.Failures[0], c.want) || len(server.calls) != 0 {
				t.Errorf("report = %+v, want %q", rep, c.want)
			}
		})
	}
}

func TestAStateThatCannotBeUsedOnlyCostsTime(t *testing.T) {
	t.Parallel()
	p, server := synced(t)
	for _, damaged := range []string{"{", "null"} {
		testkit.WriteFile(t, p.statePath(), damaged, 0o644)
		run(t, p.options(server))
	}
	testkit.Equal(t, "updates sent", server.count("update-file"), 0)

	o := p.options(server)
	o.StatePath = filepath.Join(p.root, "ui", "Button.tsx", "state.json")
	rep := Run(context.Background(), o)
	if len(rep.Failures) != 1 || !strings.Contains(rep.Failures[0], "not remembered") {
		t.Errorf("report = %+v", rep)
	}
}
