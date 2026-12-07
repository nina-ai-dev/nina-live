package app

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// deviceSalt is this machine's salt for the keys of the devices people carry (core/seen.go): made once, kept beside
// her settings (~/.config/nina/device.salt, or under $NINA_PLUGIN_CONFIG in a SITL), never in a repo or her log.
// "" when it cannot be kept: then no device is kept either.
func deviceSalt() string {
	dir := expand("~/.config/nina")
	if d := os.Getenv("NINA_PLUGIN_CONFIG"); d != "" {
		dir = d
	}
	path := filepath.Join(dir, "device.salt")
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b))
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	salt := hex.EncodeToString(raw)
	if os.MkdirAll(dir, 0o700) != nil || os.WriteFile(path, []byte(salt+"\n"), 0o600) != nil {
		return ""
	}
	return salt
}
