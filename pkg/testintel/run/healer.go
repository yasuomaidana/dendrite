package run

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// assertion matches one assertion of a TypeScript, Go or Rust test.
var assertion = regexp.MustCompile(`\bexpect\s*\(|\bassert\w*!?\s*\(|\.toHave\w*\(|\.toBe\w*\(|\bt\.(Error|Errorf|Fatal|Fatalf)\(`)

// weakening matches what a heal may never add: skipped or "fixme" tests, "only" (it stops every other test from
// running) and longer timeouts.
var weakening = regexp.MustCompile(`\.(skip|fixme|only)\s*\(|\btest\.(skip|fixme)\b|\bt\.Skip\w*\(|#\[ignore\b|setTimeout\s*\(|\btimeout\s*:`)

// CheckHeal accepts a heal patch (a unified diff) only when, in every file, it removes no assertion without
// adding one back and adds no skip, fixme, only or timeout. A healer may fix selectors and waits; it may never make
// a test pass by testing less.
func CheckHeal(diff string) error {
	removed, added := map[string]int{}, map[string]int{}
	var weakened []string
	file := ""
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++ "):
			file = strings.TrimPrefix(strings.TrimPrefix(line, "+++ "), "b/")
		case strings.HasPrefix(line, "--- "):
		case strings.HasPrefix(line, "-"):
			removed[file] += assertions(line[1:])
		case strings.HasPrefix(line, "+"):
			added[file] += assertions(line[1:])
			if weakening.MatchString(line) {
				weakened = append(weakened, file+": "+strings.TrimSpace(line[1:]))
			}
		}
	}
	problems := weakened
	for f, n := range removed {
		if n > added[f] {
			problems = append(problems, fmt.Sprintf("%s: %d assertion(s) removed, %d added", f, n, added[f]))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	sort.Strings(problems)
	return fmt.Errorf("the heal weakens the tests: %s", strings.Join(problems, "; "))
}

// assertions counts the assertions a line of code runs; a commented-out one checks nothing.
func assertions(code string) int {
	code = strings.TrimSpace(code)
	if strings.HasPrefix(code, "//") || strings.HasPrefix(code, "/*") {
		return 0
	}
	return len(assertion.FindAllString(code, -1))
}
