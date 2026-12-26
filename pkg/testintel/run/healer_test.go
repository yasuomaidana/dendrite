package run

import (
	"strings"
	"testing"
)

func diff(file string, lines ...string) string {
	return "--- a/" + file + "\n+++ b/" + file + "\n@@ -1,3 +1,3 @@\n" + strings.Join(lines, "\n")
}

func TestCheckHeal(t *testing.T) {
	tests := []struct {
		name    string
		diff    string
		problem string // "" when the heal is accepted
	}{
		{"selector fix", diff("e2e/login.spec.ts", "-  await page.click('#old')", "+  await page.click('#new')", "   await expect(page).toHaveURL('/home')"), ""},
		{"assertion rewritten", diff("e2e/login.spec.ts", "-  await expect(page.locator('#a')).toBeVisible()", "+  await expect(page.locator('#b')).toBeVisible()"), ""},
		{"expect removed", diff("e2e/login.spec.ts", "-  await expect(page).toHaveURL('/home')", "   await page.click('#go')"), "e2e/login.spec.ts: 2 assertion(s) removed, 0 added"},
		{"test skipped", diff("e2e/login.spec.ts", "+test.skip('logs in', async () => {})"), "e2e/login.spec.ts: test.skip('logs in', async () => {})"},
		{"only one test left", diff("e2e/login.spec.ts", "-test('logs in', async () => {", "+test.only('logs in', async () => {"), "test.only('logs in'"},
		{"only one it left", diff("e2e/login.spec.ts", "+it.only('logs in', async () => {"), "it.only('logs in'"},
		{"only one group left", diff("e2e/login.spec.ts", "+test.describe.only('login', () => {"), "test.describe.only('login'"},
		{"timeout raised", diff("e2e/login.spec.ts", "-  await page.waitFor('#a')", "+  await page.waitFor('#a', { timeout: 60000 })"), "timeout: 60000"},
		{"go assertion removed", diff("pkg/a/a_test.go", "-\tt.Errorf(\"got %v\", got)"), "pkg/a/a_test.go: 1 assertion(s) removed"},
		{"rust ignore added", diff("tests/login.rs", "+#[ignore]"), "#[ignore]"},
		{"rust ignore with a reason", diff("tests/login.rs", "+#[ignore = \"flaky\"]"), "#[ignore = \"flaky\"]"},
		{"assertion commented out", diff("e2e/login.spec.ts", "-  await expect(page).toHaveURL('/home')", "+  // await expect(page).toHaveURL('/home')"), "2 assertion(s) removed, 0 added"},
		{"assertion in a block comment", diff("e2e/login.spec.ts", "-  await expect(page).toHaveURL('/home')", "+  /* await expect(page).toHaveURL('/home') */"), "2 assertion(s) removed, 0 added"},
		{"comment naming an assertion removed", diff("e2e/login.spec.ts", "-  // expect(page) is checked below"), ""},
		{"rust assert removed", diff("tests/login.rs", "-    assert_eq!(a, b);"), "tests/login.rs: 1 assertion(s) removed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckHeal(tt.diff)
			if tt.problem == "" {
				if err != nil {
					t.Errorf("rejected a safe heal: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.problem) {
				t.Errorf("err = %v, want %q", err, tt.problem)
			}
		})
	}
}
