package backsync

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

const wrapped = "export const Button = memo(({ label }: { label: string }) => <button>{label}</button>);\n"

// dendrite-rag lists no component for any of these, but the code still has it: the design must not say otherwise.
func TestAComponentThatIsOnlyWrittenAnotherWayKeepsItsBlock(t *testing.T) {
	t.Parallel()
	for name, files := range map[string]map[string]string{
		"memo":                {"ui/Button.tsx": wrapped},
		"forwardRef":          {"ui/Button.tsx": "export const Button = React.forwardRef<HTMLButtonElement, Props>(({ label }, ref) => <button ref={ref}>{label}</button>);\n"},
		"exported later":      {"ui/Button.tsx": "const Button = memo(() => <b />);\nconst Row = memo(() => <i />);\nexport {\n  Row,\n  Button,\n};\n"},
		"exported under it":   {"ui/Button.tsx": "const Inner = memo(() => <b />);\nexport { Inner as Button };\n"},
		"wrapped default":     {"ui/Button.tsx": "function Button() { return <b />; }\nexport default memo(\n  Button,\n);\n"},
		"default of its file": {"ui/Button.tsx": "export default memo(() => <b />);\n"},
		"default of its dir":  {"ui/Button.tsx": "", "ui/button/index.tsx": "export default memo(() => <b />);\n"},
		"CommonJS":            {"ui/Button.tsx": "", "ui/button.js": "module.exports = { Button: memo(() => null) };\n"},
		"destructured":        {"ui/Button.tsx": "export const { Button, Row } = createKit();\n"},
		"moved and wrapped":   {"ui/Button.tsx": "", "ui/forms/Controls.tsx": wrapped},
		"out of the library":  {"ui/Button.tsx": "", "kit/Button.tsx": buttonSource},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, server := synced(t)
			p.commit(files)
			for range 2 { // it is not forgotten either
				rep := run(t, p.options(server))
				testkit.Equal(t, "updates", len(rep.Updates), 0)
				testkit.Contains(t, text(rep), "Button is still in the code", "its block stays")
				testkit.Equal(t, "button", server.annotation(primary), block(buttonNote))
				testkit.Equal(t, "calls", len(server.calls), 0)
			}
			p.commit(map[string]string{"ui/Button.tsx": strings.Replace(buttonSource, "label: string", "label: number", 1), "kit/Button.tsx": "// moved back\n", "ui/forms/Controls.tsx": "// moved back\n"})
			run(t, p.options(server))
			testkit.Contains(t, server.annotation(primary), "label: number")
		})
	}
}

// What only uses the name, or only tests it, does not keep the block.
func TestAComponentWhoseNameIsGoneLosesItsBlock(t *testing.T) {
	t.Parallel()
	for name, files := range map[string]map[string]string{
		"the file is gone": {"ui/Button.tsx": "", "ui/Button.test.tsx": wrapped,
			"app/Page.tsx": "import { Button } from 'elsewhere';\nexport default function Page() { return <Button />; }\nexport const useButton = () => Button;\n"},
		"renamed in its file": {"ui/Button.tsx": strings.ReplaceAll(buttonSource, "function Button", "function Action")},
		"kept to itself":      {"ui/Button.tsx": "const Button = () => <b />;\nexport const Row = () => <Button />;\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, server := synced(t)
			p.commit(files)
			rep := run(t, p.options(server))
			testkit.Contains(t, text(rep), "Button: no code any more")
			testkit.Equal(t, "button", server.annotation(primary), "")
			testkit.Equal(t, "card", server.annotation(card), "Use it once per page.\n\n"+block(cardNote))
		})
	}
}

func TestAComponentIsNotCalledGoneWhenTheCodeCannotBeRead(t *testing.T) {
	t.Parallel()
	p, server := synced(t)
	p.commit(map[string]string{"ui/Button.tsx": "", "app/Lost.ts": "x"})
	testkit.Check(t, os.Remove(filepath.Join(p.root, "app", "Lost.ts")))
	rep := Run(context.Background(), p.options(server))
	if len(rep.Failures) != 1 || !strings.Contains(rep.Failures[0], "Lost.ts") || len(server.calls) != 0 {
		t.Errorf("report = %+v, calls %v", rep, server.calls)
	}

	testkit.Check(t, os.RemoveAll(filepath.Join(p.root, ".git")))
	if _, err := stillExported(context.Background(), p.root, "Button"); err == nil {
		t.Error("the files of a directory without git were listed")
	}
}

// The state is saved after the write. A run that dies in between leaves the old state beside the new design.
func TestARunThatDiedBeforeItsStateWasSavedIsMadeGood(t *testing.T) {
	t.Parallel()
	p, server := synced(t)
	before, err := os.ReadFile(p.statePath())
	testkit.Check(t, err)
	p.commit(map[string]string{"ui/Card.svelte": "", "ui/Button.tsx": strings.Replace(buttonSource, "label: string", "label: number", 1)})
	run(t, p.options(server))
	after, err := os.ReadFile(p.statePath())
	testkit.Check(t, err)
	shown := server.annotation(primary)

	testkit.WriteFile(t, p.statePath(), string(before), 0o644)
	server.calls = nil
	rep := run(t, p.options(server))
	testkit.Equal(t, "updates", len(rep.Updates)+server.count("update-file"), 0)
	testkit.Equal(t, "button", server.annotation(primary), shown)
	testkit.Equal(t, "card", server.annotation(card), "Use it once per page.")
	again, err := os.ReadFile(p.statePath())
	testkit.Check(t, err)
	testkit.Equal(t, "state", string(again), string(after))
}

// A stopped container may still accept connections. The merge waits once, and not once for each design.
func TestAPenpotThatDoesNotAnswerHoldsTheMergeUpOnce(t *testing.T) {
	t.Parallel()
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	testkit.Check(t, err)
	t.Cleanup(func() { _ = silent.Close() })
	p, server := newProject(t), newPenpot(t)
	o := p.options(server)
	opened := 0
	o.Open = func() (*rpc.Client, error) {
		opened++
		return rpc.New("http://"+silent.Addr().String(), "secret-token", nil)
	}
	o.Links = append(o.Links, design.Link{FileID: unlinked})
	o.AnswerLimit = 200 * time.Millisecond
	rep := Run(context.Background(), o)
	if len(rep.Failures) != 2 || opened != 1 {
		t.Fatalf("opened %d times, report = %+v", opened, rep)
	}
	for _, f := range rep.Failures {
		testkit.Contains(t, f, "Penpot did not answer within 200ms", "next run")
	}
}

// Penpot has a copy of the component. Which one the block belongs to is not known, so neither is touched.
func TestAGoneComponentTheDesignHasTwiceIsLeftAlone(t *testing.T) {
	t.Parallel()
	p, server := synced(t)
	server.components["copy"] = map[string]any{"id": "copy", "name": "card", "path": "Old", "annotation": block(cardNote)}
	p.commit(map[string]string{"ui/Card.svelte": ""})
	for range 2 { // it is not forgotten either
		rep := run(t, p.options(server))
		testkit.Equal(t, "updates", len(rep.Updates)+server.count("update-file"), 0)
		testkit.Contains(t, text(rep), "left alone, the design has 2 components of that name: Card")
	}
	delete(server.components, "copy")
	run(t, p.options(server))
	testkit.Equal(t, "card", server.annotation(card), "Use it once per page.")
}

func TestNumbersInNamesAreToldApart(t *testing.T) {
	t.Parallel()
	p, server := newProject(t), newPenpot(t)
	p.commit(map[string]string{"ui/Grid15.svelte": cardSource, "ui/Grid-1-5.svelte": "<p>static</p>\n"})
	server.components["fifteen"] = map[string]any{"id": "fifteen", "name": "Grid 15", "path": ""}
	server.components["steps"] = map[string]any{"id": "steps", "name": "Grid 1.5", "path": ""}
	run(t, p.options(server))
	testkit.Contains(t, server.annotation("fifteen"), "ui/Grid15.svelte")
	testkit.Contains(t, server.annotation("steps"), "ui/Grid-1-5.svelte")

	// A state from before names with numbers were told apart has the component under its old key.
	data, err := os.ReadFile(p.statePath())
	testkit.Check(t, err)
	testkit.WriteFile(t, p.statePath(), strings.Replace(string(data), `"grid1-5"`, `"grid1.5"`, 1), 0o644)
	server.calls = nil
	rep := run(t, p.options(server))
	testkit.Equal(t, "nothing to say", text(rep), "")
	testkit.Equal(t, "calls to Penpot", len(server.calls), 0) // the state still knows both, so Penpot is not even asked
}
