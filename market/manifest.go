package market

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Manifest reads a plugin's plugin.yaml (in dir) into v, as yaml.Unmarshal of the file would. The file is parsed once
// while it stays the same (its time and size): her settings are drawn again at each change of a plugin's state, and
// each drawing asks several things of every plugin's file (on a Fire 7 that was seconds of her start).
func Manifest(dir string, v any) error {
	path := filepath.Join(dir, "plugin.yaml")
	st, err := os.Stat(path)
	if err != nil {
		manifests.Delete(path)
		return err
	}
	if c, ok := manifests.Load(path); ok {
		if c := c.(parsed); c.size == st.Size() && c.mod.Equal(st.ModTime()) {
			return c.into(v)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	c := parsed{size: st.Size(), mod: st.ModTime()}
	if err := yaml.Unmarshal(b, &c.doc); err != nil {
		return err
	}
	// one written just now may be written again within its time's resolution, at the same size: not kept yet
	if time.Since(c.mod) > 2*time.Second {
		manifests.Store(path, c)
	}
	return c.into(v)
}

var manifests sync.Map // plugin.yaml's path → parsed

type parsed struct {
	size int64
	mod  time.Time
	doc  yaml.Node
}

func (c parsed) into(v any) error {
	if c.doc.Kind == 0 { // an empty file: nothing in it
		return nil
	}
	return c.doc.Decode(v)
}
