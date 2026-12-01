package core

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// specialists are the packages the composition at root links: the only ones she may have hosts and tools for.
func specialists(root string) ([]string, error) {
	var c struct {
		Specialists []string `yaml:"specialists"`
	}
	f := filepath.Join(root, "domains", "composition.yaml")
	b, err := os.ReadFile(f)
	if err != nil {
		return nil, fmt.Errorf("the composition: %w", err)
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", f, err)
	}
	if len(c.Specialists) == 0 {
		return nil, fmt.Errorf("%s: it links no specialists", f)
	}
	return c.Specialists, nil
}
