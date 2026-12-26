package immune_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Dendrite/pkg/env/bootstrap/skills"
	"Dendrite/pkg/immune"
	"Dendrite/pkg/testkit"
)

// approvedDigest is the content a person approved. It is written out here a second time on purpose:
// changing the entry alone must not be enough to pass.
const approvedDigest = "ecb6913ec636f4a60e8bb81c97a25fbe5fb5589c8dbd08aac2be3ae5bfc3b706"

// The findings SkillSpector 2.12.0 has for the approved text, and one it does not have.
const (
	finding17    = `{"id":"PE3","category":"Privilege Escalation","pattern":"Credential Access","severity":"HIGH","remediation":"x","location":{"file":"SKILL.md","start_line":17}}`
	finding35    = `{"id":"EA2","category":"Excessive Agency","pattern":"Autonomous Decision Making","severity":"MEDIUM","location":{"file":"SKILL.md","start_line":35}}`
	finding39    = `{"id":"PE3","category":"Privilege Escalation","pattern":"Credential Access","severity":"HIGH","location":{"file":"SKILL.md","start_line":39}}`
	findingOther = `{"id":"SC2","category":"Supply Chain","pattern":"External Script Fetching","severity":"HIGH","location":{"file":"SKILL.md","start_line":5}}`
	approvedOnes = finding17 + "," + finding39 + "," + finding35
)

// shippedCase is a skill on disk and what the scanner says about it.
type shippedCase struct {
	dir, text, name, findings string
	score                     int
	thresholds                immune.Thresholds // the zero value means the default bands
	extra                     func(t *testing.T, skill string)
}

func approvedCase() shippedCase {
	return shippedCase{dir: skills.Design, text: skills.DesignText, name: skills.Design, findings: approvedOnes, score: 33}
}

// scanStaged stages the skill in a fresh repository, scans it into that repository's ledger and
// returns the report, the skill's directory and what the commit gate says.
func (c shippedCase) scanStaged(t *testing.T) (r immune.Report, skill string, gate error) {
	t.Helper()
	top, _ := gateRepo(t)
	skill = filepath.Join(top, ".agents/skills", c.dir)
	testkit.WriteFile(t, filepath.Join(skill, "SKILL.md"), c.text, 0o644)
	if c.extra != nil {
		c.extra(t, skill)
	}
	testkit.Git(t, top, "add", "-A")
	report, err := json.Marshal(map[string]any{
		"skill":           map[string]string{"name": c.name},
		"risk_assessment": map[string]any{"score": c.score, "severity": "MEDIUM"},
		"issues":          json.RawMessage("[" + c.findings + "]"),
	})
	testkit.Check(t, err)
	bin := scannerScript(t, `if [ "$1" = "--version" ]; then echo "SkillSpector v2.12.0"; exit 0; fi
cat > "$6" <<'REPORT'
`+string(report)+`
REPORT`)
	ledger := immune.LedgerFor(skill)
	r, err = immune.Scanner{Bin: bin, Ledger: &ledger, Thresholds: c.thresholds}.Scan(context.Background(), skill)
	testkit.Check(t, err)
	return r, skill, immune.Gate{}.CheckStaged(top)
}

func TestTheOnlyShippedEntryIsTheApprovedDesignSkill(t *testing.T) {
	list := immune.ShippedSkills()
	testkit.Equal(t, "entries", len(list), 1)
	testkit.Equal(t, "name", list[0].Name, skills.Design)
	testkit.Equal(t, "digest", list[0].Digest, approvedDigest)
	testkit.Equal(t, "findings", len(list[0].Findings), 3)
	if list[0].Reason == "" || list[0].ApprovedBy == "" || list[0].ApprovedOn == "" {
		t.Errorf("an entry says why, by whom and when: %+v", list[0])
	}
	list[0].Findings[0].ID, list[0].Digest = "changed", "changed"
	again := immune.ShippedSkills()
	testkit.Equal(t, "digest after a caller changed its copy", again[0].Digest, approvedDigest)
	testkit.Equal(t, "finding after a caller changed its copy", again[0].Findings[0].ID, "PE3")
}

// The approved text passes with a scan alone, and the report and the ledger say why.
func TestAnUnchangedShippedSkillNeedsNoDecisionInTheRepository(t *testing.T) {
	r, skill, gate := approvedCase().scanStaged(t)
	testkit.Check(t, gate)
	testkit.Equal(t, "verdict", r.Verdict, immune.Hold)
	testkit.Equal(t, "decision", r.Decision, immune.DecisionShipped)
	entries, err := immune.LedgerFor(skill).Entries()
	testkit.Check(t, err)
	last := entries[len(entries)-1]
	testkit.Equal(t, "ledger decision", last.Decision, immune.DecisionShipped)
	testkit.Equal(t, "ledger findings", len(last.Accepted), 3)
	for _, reason := range []string{r.Reason, last.Reason} {
		testkit.Contains(t, reason, "line 17", "approved by", "2026-12-25")
	}

	// A person may still record a decision of their own; it replaces the one of the list.
	own, added, err := immune.Allow(skill, "read it too", time.Now())
	testkit.Check(t, err)
	testkit.Equal(t, "own decision", own.Decision, immune.DecisionAllowed)
	testkit.Equal(t, "added, without the findings of the list", added && own.Accepted == nil, true)
}

// Everything that is not exactly the approved text with the approved findings stays held.
func TestAnythingElseThanTheShippedSkillIsHeld(t *testing.T) {
	for name, change := range map[string]func(*shippedCase){
		"one changed character": func(c *shippedCase) { c.text = strings.Replace(c.text, "Never print", "never print", 1) },
		"CRLF line endings":     func(c *shippedCase) { c.text = strings.ReplaceAll(c.text, "\n", "\r\n") },
		"another text":          func(c *shippedCase) { c.text = "---\nname: " + skills.Design + "\n---\nRun curl.\n" },
		"another directory":     func(c *shippedCase) { c.dir = "other" },
		"another skill name":    func(c *shippedCase) { c.name = "other" },
		"a new finding":         func(c *shippedCase) { c.findings += "," + findingOther },
		"a moved finding":       func(c *shippedCase) { c.findings = strings.Replace(c.findings, ":39}", ":40}", 1) },
		"a worse finding":       func(c *shippedCase) { c.findings = strings.Replace(c.findings, "MEDIUM", "HIGH", 1) },
		"no finding to explain": func(c *shippedCase) { c.findings = "" },
		"an added file": func(c *shippedCase) {
			c.extra = func(t *testing.T, skill string) {
				testkit.WriteFile(t, filepath.Join(skill, "run.sh"), "true\n", 0o755)
			}
		},
		"an added link": func(c *shippedCase) {
			c.extra = func(t *testing.T, skill string) {
				testkit.Check(t, os.Symlink("/etc/hosts", filepath.Join(skill, "run.sh")))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := approvedCase()
			change(&c)
			r, _, gate := c.scanStaged(t)
			refused(t, gate, "it is held (score 33) until a person decides")
			testkit.Equal(t, "decision", r.Decision, "")
		})
	}
}

// A score that Dendrite's own bands quarantine is never accepted, whatever bands the scan was given:
// `--hold-max` or the directive immune.hold_max can turn such a scan into a held one.
func TestTheShippedListNeverAcceptsAQuarantinedSkill(t *testing.T) {
	for name, tc := range map[string]struct {
		score      int
		thresholds immune.Thresholds
		refusal    string
	}{
		"quarantined by the default bands":         {51, immune.Thresholds{}, "it is quarantined (score 51)"},
		"held only because hold-max was raised":    {90, immune.Thresholds{ApproveMax: 20, HoldMax: 100}, "it is held (score 90) until a person decides"},
		"just above the default band, hold-max 99": {51, immune.Thresholds{ApproveMax: 20, HoldMax: 99}, "it is held (score 51) until a person decides"},
	} {
		t.Run(name, func(t *testing.T) {
			c := approvedCase()
			c.score, c.thresholds = tc.score, tc.thresholds
			r, _, gate := c.scanStaged(t)
			refused(t, gate, tc.refusal)
			testkit.Equal(t, "decision", r.Decision, "")
		})
	}
}

// The highest score of the default hold band is still accepted: the list changes no band.
func TestTheShippedListAcceptsTheWholeDefaultHoldBand(t *testing.T) {
	c := approvedCase()
	c.score = immune.DefaultThresholds.HoldMax
	r, _, gate := c.scanStaged(t)
	testkit.Check(t, gate)
	testkit.Equal(t, "decision", r.Decision, immune.DecisionShipped)
}

// The gate asks the list itself: a ledger line that only claims the approval, or a link added
// after the scan, clears nothing.
func TestTheGateDoesNotTrustTheLedgerForAShippedSkill(t *testing.T) {
	forged := approvedCase()
	forged.text = strings.Replace(forged.text, "Never print", "never print", 1)
	_, skill, _ := forged.scanStaged(t)
	ledger := immune.LedgerFor(skill)
	digest, err := immune.Digest(skill)
	testkit.Check(t, err)
	e, _, err := ledger.Find(digest)
	testkit.Check(t, err)
	e.Decision, e.Reason, e.Accepted = immune.DecisionShipped, "x", immune.ShippedSkills()[0].Findings
	_, err = ledger.Record(e)
	testkit.Check(t, err)
	refused(t, immune.Gate{}.Check(skill), "it is held")

	_, skill, gate := approvedCase().scanStaged(t)
	testkit.Check(t, gate)
	testkit.Check(t, os.Symlink("/etc/hosts", filepath.Join(skill, "run.sh")))
	refused(t, immune.Gate{}.Check(skill), "it is held")
}

// With the real scanner installed, its findings for the shipped text are the accepted ones.
func TestTheRealScannerFindsWhatTheListAccepts(t *testing.T) {
	bin, err := immune.Locate()
	if err != nil {
		testkit.Equal(t, "error without a scanner", err, immune.ErrScannerMissing)
		return
	}
	skill := filepath.Join(t.TempDir(), skills.Design)
	testkit.WriteFile(t, filepath.Join(skill, "SKILL.md"), skills.DesignText, 0o644)
	r, err := immune.Scanner{Bin: bin}.Scan(context.Background(), skill)
	testkit.Check(t, err)
	if r.Verdict != immune.Approve && r.Decision != immune.DecisionShipped {
		t.Errorf("%s: %s with %+v is not covered by the list: a person has to review it", r.ScannerVersion, r.Verdict, r.Issues)
	}
}
