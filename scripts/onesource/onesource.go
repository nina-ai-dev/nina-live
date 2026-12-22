// Package onesource keeps nina-core the one source of the common part of Nina (nina-split step 6, 2026-12-22):
// nina-live pins nina-core and has no copy of its packages or its data.
package onesource

import (
	"os"
	"path/filepath"

	"github.com/nina-ai-dev/nina-core/seam"
)

// Copies are the directories under ROOT that nina-core holds (seam.Packages and seam.Data): each one is a copy.
func Copies(root string) []string {
	var out []string
	for _, d := range append(append([]string{}, seam.Packages...), seam.Data...) {
		if _, err := os.Stat(filepath.Join(root, d)); err == nil {
			out = append(out, d)
		}
	}
	return out
}
