package immune

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
)

// DecisionShipped marks a held scan that Dendrite's own list of reviewed skills accepts.
const DecisionShipped = "shipped"

// ShippedSkill is the approval of one exact text of a skill that Dendrite itself writes into
// projects: a person reviewed the findings of its scan once, for every repository.
type ShippedSkill struct {
	Name string
	// Digest is the content that was reviewed (see Digest).
	Digest string
	// Findings are the scanner's findings that were accepted. Any other finding holds the skill again.
	Findings []Issue
	// Reason says why the findings are acceptable; ApprovedBy and ApprovedOn say who decided and when.
	Reason, ApprovedBy, ApprovedOn string
}

// shippedSkills is the whole list. It changes only here, in a pull request that a person reviews: no
// command, flag, environment variable, directive or file of a repository adds to it. A new text of a
// listed skill needs a new review and a new entry.
var shippedSkills = []ShippedSkill{{
	Name:   "dendrite-design",
	Digest: "ecb6913ec636f4a60e8bb81c97a25fbe5fb5589c8dbd08aac2be3ae5bfc3b706",
	Findings: []Issue{
		{ID: "PE3", Category: "Privilege Escalation", Pattern: "Credential Access", Severity: "HIGH", File: "SKILL.md", Line: 17},
		{ID: "EA2", Category: "Excessive Agency", Pattern: "Autonomous Decision Making", Severity: "MEDIUM", File: "SKILL.md", Line: 35},
		{ID: "PE3", Category: "Privilege Escalation", Pattern: "Credential Access", Severity: "HIGH", File: "SKILL.md", Line: 39},
	},
	Reason: "false alarms: line 17 forbids printing the token and gives its owner the command to store it, " +
		"line 35 forbids installing without asking, line 39 only says the exporter refuses tokens",
	ApprovedBy: "yasuomaidana",
	ApprovedOn: "2026-12-25",
}}

// ShippedSkills returns a copy of the list.
func ShippedSkills() []ShippedSkill {
	list := slices.Clone(shippedSkills)
	for i := range list {
		list[i].Findings = slices.Clone(list[i].Findings)
	}
	return list
}

// decision is the reason a scan report and the ledger show.
func (s ShippedSkill) decision() string {
	return fmt.Sprintf("%s (approved by %s on %s)", s.Reason, s.ApprovedBy, s.ApprovedOn)
}

// accepts reports whether every finding is one that was reviewed. A held scan without any finding
// does not say why it is held, so it is not accepted.
func (s ShippedSkill) accepts(findings []Issue) bool {
	return len(findings) > 0 && !slices.ContainsFunc(findings, func(i Issue) bool {
		i.Remediation = "" // advice, not part of what was found
		return !slices.Contains(s.Findings, i)
	})
}

// shippedApproval finds the list's entry for the skill in dir, given its latest scan e. The scan must
// be held, never quarantined; the directory, the scanned name and the content must be the entry's; and
// the scan may hold no finding outside it. A score above Dendrite's own hold band is refused even when
// the scan was given wider bands (`--hold-max`, immune.hold_max), which would call it held.
func shippedApproval(dir string, e Entry, findings []Issue) (ShippedSkill, bool) {
	if e.Verdict != Hold || e.Score > DefaultThresholds.HoldMax || filepath.Base(dir) != e.Skill || !onlyRegularFiles(dir) {
		return ShippedSkill{}, false
	}
	for _, s := range shippedSkills {
		if s.Name == e.Skill && s.Digest == e.Digest && s.accepts(findings) {
			return s, true
		}
	}
	return ShippedSkill{}, false
}

// onlyRegularFiles reports whether dir holds nothing that Digest leaves out: a link, a device or a
// .git entry would be content that nobody reviewed.
func onlyRegularFiles(dir string) bool {
	return filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && (d.Name() == ".git" || !d.IsDir() && !d.Type().IsRegular()) {
			return errors.New("not covered by the digest")
		}
		return err
	}) == nil
}
