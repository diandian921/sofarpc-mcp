// Package skills embeds the agent skills shipped inside the binary.
package skills

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
)

const Name = "using-sofarpc"

// Digest is the resource identifier used by both skills/list and the local CLI.
func Digest(body []byte) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(body))
}

// UsingSofaRPC is the SKILL.md of the using-sofarpc skill.
//
//go:embed using-sofarpc/SKILL.md
var UsingSofaRPC []byte
