// Package skills holds the text of managed agent skills that are the same in every project.
package skills

import _ "embed"

// Design is the skill that tells every agent family how to build UI from a Penpot design.
const Design = "dendrite-design"

// DesignText is the SKILL.md of Design.
//
//go:embed design.md
var DesignText string
