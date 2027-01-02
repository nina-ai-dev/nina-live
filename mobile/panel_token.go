package nina

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Her panel's token on the phone (CH-IF-002 1.0, the application's local control port): a token made once per
// installation, in her files (mode 0600), that every call to her panel on 127.0.0.1:8770 carries. Her own pages get it
// once in their address (the panel sets its cookie and sends them on without it); the app's own calls send it as
// "Authorization: Bearer" (PanelToken). Another application on the phone has none and is refused on every path.
// nina.yaml's web token_file is this file.

const panelTokenFile = ".config/nina/panel-token"

var panelToken struct {
	mu sync.Mutex
	t  string
}

// ensurePanelToken reads her panel's token, or makes it at the first start.
func ensurePanelToken(files string) (string, error) {
	path := filepath.Join(files, panelTokenFile)
	if b, err := os.ReadFile(path); err == nil {
		if t := strings.TrimSpace(string(b)); len(t) >= 32 {
			return t, nil
		}
	}
	var k [24]byte
	if _, err := rand.Read(k[:]); err != nil {
		return "", err
	}
	t := hex.EncodeToString(k[:])
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(t+"\n"), 0o600); err != nil {
		return "", err
	}
	if b, _ := os.ReadFile(path); strings.TrimSpace(string(b)) != t {
		return "", errors.New("her panel's token was not kept")
	}
	return t, nil
}

// PanelToken is her panel's token for the app's own calls (Java: Nina.panelToken(), sent as "Authorization: Bearer");
// empty before she starts.
func PanelToken() string {
	panelToken.mu.Lock()
	defer panelToken.mu.Unlock()
	return panelToken.t
}

func setPanelToken(t string) {
	panelToken.mu.Lock()
	panelToken.t = t
	panelToken.mu.Unlock()
}
