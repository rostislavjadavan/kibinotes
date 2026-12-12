package skills

import _ "embed"

// KibinotesSkill is the canonical agent skill / guide Markdown embedded from
// skills/kibinotes/SKILL.md and served via GET /skill.md and MCP.
//
//go:embed kibinotes/SKILL.md
var KibinotesSkill string
