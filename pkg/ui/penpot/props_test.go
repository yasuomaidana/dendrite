package penpot

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/sidecar"
)

// parseWithCore parses a component file with the real dendrite-core sidecar. Where the sidecar is not
// installed the parse must fail with ErrBinaryMissing, and ok is false; nothing is skipped silently.
func parseWithCore(t *testing.T, file, source string) (spec *ComponentSpec, ok bool) {
	t.Helper()
	path := filepath.Join(t.TempDir(), file)
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, err := NewParser().ParseFile(path)
	if errors.Is(err, coreclient.ErrBinaryMissing) {
		return nil, false
	}
	if err != nil {
		t.Fatalf("ParseFile(%s): %v", file, err)
	}
	return spec, true
}

// The props the old regexes lost or misread: object defaults with braces, renames, rest collectors,
// callback-typed members and Props types declared apart from the destructuring.
func TestParserReadsPropsFromTheSyntaxTree(t *testing.T) {
	cases := []struct {
		name, file, source string
		want               []string
	}{
		{"svelte 5 nested-brace default, rename, rest", "A.svelte", `<script>
  let { a = { x: { y: 1 } }, b: renamed, onClick = () => {}, ...rest } = $props();
</script>
<div class="p-2"></div>`, []string{"a", "b", "onClick"}},
		{"svelte 5 with a Props interface", "B.svelte", `<script lang="ts">
  interface Props { label: string; onSelect: (item: { id: number }) => void; size?: number }
  let { label, onSelect }: Props = $props();
</script>
<button>{label}</button>`, []string{"label", "onSelect", "size"}},
		{"svelte legacy export let", "C.svelte", `<script>
  export let label = "Submit";
  export let variant = "primary";
</script>`, []string{"label", "variant"}},
		{"react interface with nested braces and callbacks", "D.tsx", `interface ButtonProps {
  style?: { color: string; margin: { top: number } };
  onClick: (e: { x: number }) => void;
  label: string;
}
export function Button({ style, onClick, label }: ButtonProps) {
  return <button style={style} onClick={onClick}>{label}</button>;
}`, []string{"label", "onClick", "style"}},
		{"react without a props type", "E.jsx", `export const Tag = ({ text, tone = "info" }) => <span className={tone}>{text}</span>;`, []string{"text", "tone"}},
		{"no props", "F.svelte", `<p class="text-sm">static</p>`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spec, ok := parseWithCore(t, c.file, c.source)
			if ok && !slices.Equal(spec.Props, c.want) {
				t.Fatalf("props = %v, want %v", spec.Props, c.want)
			}
		})
	}
}

func TestParserFailsClearlyWithoutTheSidecar(t *testing.T) {
	t.Setenv(sidecar.EnvVar(coreclient.BinaryName), "")
	missing := coreclient.New(sidecar.Locator{
		Home:     t.TempDir(),
		UserHome: t.TempDir(),
		LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
	})
	t.Cleanup(coreclient.SetDefault(missing))
	t.Cleanup(func() { _ = missing.Close() })
	path := filepath.Join(t.TempDir(), "A.svelte")
	if err := os.WriteFile(path, []byte(`<script>let { a } = $props();</script>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewParser().ParseFile(path); !errors.Is(err, coreclient.ErrBinaryMissing) {
		t.Fatalf("want ErrBinaryMissing, got %v", err)
	}
	// A file with no grammar needs no sidecar.
	vue := filepath.Join(t.TempDir(), "M.vue")
	if err := os.WriteFile(vue, []byte(`<template><div class="p-4"></div></template>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if spec, err := NewParser().ParseFile(vue); err != nil || len(spec.Props) != 0 {
		t.Fatalf("vue = %+v, %v", spec, err)
	}
}

// Where a prop may exist that Props does not list, a missing one proves nothing.
func TestParserSaysWhetherPropsAreAllThereAre(t *testing.T) {
	const local = "interface P { label: string } type T = { label: string };\n"
	for _, c := range []struct {
		name, file, source string
		open               bool
	}{
		{"destructured", "A.tsx", `export function A({ label }: Imported) { return <b>{label}</b>; }`, false},
		{"destructured arrow of a typed const", "A.tsx", `export const A: React.FC<P> = ({ label }) => <b>{label}</b>;`, false},
		{"exported by name at the end", "A.tsx", "const A = ({ label }) => <b>{label}</b>;\nexport default A;", false},
		{"an interface of the file", "A.tsx", local + `export function A(props: P) { return <b/>; }`, false},
		{"a type of the file", "A.tsx", local + `export const A = (props: T) => <b/>;`, false},
		{"an imported type", "A.tsx", local + `export function A(props: Imported) { return <b/>; }`, true},
		{"an imported type beside a readable component", "A.tsx", `const I = ({ name }) => <i>{name}</i>; export const A = (p: Imported) => <b/>;`, true},
		{"an interface that extends another", "A.tsx", `interface P extends Base { label: string } export function A(props: P) { return <b/>; }`, true},
		{"a type joined with another", "A.tsx", `type P = { label: string } & Base; export function A(props: P) { return <b/>; }`, true},
		{"a type joined with another in the signature", "A.tsx", local + `export function A(props: P & Base) { return <b/>; }`, true},
		{"props without a type", "A.jsx", `const I = ({ name }) => <i>{name}</i>; export function A(props) { return <b>{props.x}</b>; }`, true},
		{"rest", "A.tsx", `export function A({ label, ...rest }: P) { return <b {...rest}/>; }`, true},
		{"forwardRef", "A.tsx", `const I = ({ name }) => <i>{name}</i>; export const A = forwardRef<X, P>(({ label }, ref) => <b/>);`, true},
		{"default export of a wrapper", "A.tsx", `const I = ({ name }) => <i>{name}</i>; export default memo(({ label }) => <b/>);`, true},
		{"a class", "A.tsx", `const I = ({ name }) => <i>{name}</i>; export class A extends React.Component<P> {}`, true},
		{"a re-export", "A.tsx", `const I = ({ name }) => <i>{name}</i>; export { A } from "./B";`, true},
		{"nothing read", "A.tsx", `export {}`, true},
		{"svelte without props", "A.svelte", `<p>static</p>`, false},
		{"svelte destructured", "A.svelte", `<script lang="ts">let { a }: Imported = $props();</script>`, false},
		{"svelte type of the file", "A.svelte", `<script lang="ts">interface P { a: string } let props: P = $props();</script>`, false},
		{"svelte imported type", "A.svelte", `<script lang="ts">let props: Imported = $props();</script>`, true},
		{"svelte rest", "A.svelte", `<script>let { a, ...rest } = $props();</script>`, true},
		{"svelte legacy rest", "A.svelte", `<script>export let a;</script><b {...$$restProps}/>`, true},
		{"svelte renamed export", "A.svelte", `<script>let k; export { k as variant };</script>`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			spec, ok := parseWithCore(t, c.file, c.source)
			if ok && spec.OpenProps != c.open {
				t.Fatalf("open = %v, want %v (props %v)", spec.OpenProps, c.open, spec.Props)
			}
		})
	}
}
