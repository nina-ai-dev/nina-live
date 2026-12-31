package wasmplug

// The device's camera for a plugin (ABI.md: host `camera`): what the motion watch sees (who is there, since when),
// and a still taken into the plugin's own data folder. The picture never passes through the module's memory: a
// request takes it as its body with the header Nina-Body-File (http.go's bodyFile), so a camera plugin sends it to
// a model that tells the scene in words and keeps it only where the person said (its album).
//
//	camera          {"here": true, "present": bool, "seen_at": unix ms, "changed_at": unix ms}: the motion watch
//	camera shot F   a still (JPEG) taken now as its data file F: {"file", "bytes", "width", "height"}
//	camera keep F G its data file F renamed G (a still kept in its album): {"file": G}
//	camera drop F   its data file F removed (a still not kept): {"file": F}

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// CameraState is the motion watch's state (nil: this machine has none for plugins).
var CameraState func() (present bool, seenAt, changedAt int64)

// CameraShot takes a still into path (a JPEG), its size (nil: no camera for plugins here).
var CameraShot func(path string) (width, height int, bytes int64, err error)

func (p *Plugin) camera(op string) ([]byte, error) {
	switch {
	case op == "":
		if CameraState == nil {
			return json.Marshal(map[string]any{"here": false})
		}
		present, seen, changed := CameraState()
		return json.Marshal(map[string]any{"here": true, "present": present, "seen_at": seen, "changed_at": changed})
	case strings.HasPrefix(op, "shot "):
		if CameraShot == nil {
			return nil, errors.New("this device has no camera for plugins")
		}
		f, err := p.dataFile(strings.TrimSpace(strings.TrimPrefix(op, "shot ")))
		if err != nil {
			return nil, err
		}
		w, h, n, err := CameraShot(f)
		if err != nil {
			return nil, err
		}
		name := f[strings.LastIndexByte(f, '/')+1:]
		return json.Marshal(map[string]any{"file": name, "bytes": n, "width": w, "height": h})
	case strings.HasPrefix(op, "keep "):
		a, b, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(op, "keep ")), " ")
		fa, err := p.dataFile(a)
		if err != nil {
			return nil, err
		}
		fb, err := p.dataFile(strings.TrimSpace(b))
		if err != nil {
			return nil, err
		}
		if err := os.Rename(fa, fb); err != nil {
			return nil, errors.New("not renamed: " + plainFileErr(err))
		}
		return json.Marshal(map[string]any{"file": strings.TrimSpace(b)})
	case strings.HasPrefix(op, "drop "):
		name := strings.TrimSpace(strings.TrimPrefix(op, "drop "))
		f, err := p.dataFile(name)
		if err != nil {
			return nil, err
		}
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("not removed: " + plainFileErr(err))
		}
		return json.Marshal(map[string]any{"file": name})
	case strings.HasPrefix(op+" ", "show "):
		return p.show(strings.TrimSpace(strings.TrimPrefix(op, "show")))
	}
	return nil, errors.New("it answers camera, camera shot FILE, camera keep FILE NEW, camera drop FILE, camera show [FILE]")
}

// show: a photo of its data folder on her screens (its card's <img>): copied as the one picture it shows, NAME.jpg
// in her shown folder (Config.Shown: served to her household's screens, never to a guest's); none named, that one
// taken away. Her events and her log never carry the picture.
func (p *Plugin) show(name string) ([]byte, error) {
	if p.c.Shown == "" {
		return nil, errors.New("her screens show no plugin's picture here")
	}
	to := filepath.Join(p.c.Shown, p.c.Name+".jpg")
	if name == "" {
		if err := os.Remove(to); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("not taken away: " + plainFileErr(err))
		}
		return json.Marshal(map[string]any{"shown": ""})
	}
	f, err := p.dataFile(name)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return nil, errors.New("not shown: " + plainFileErr(err))
	}
	if err := os.MkdirAll(p.c.Shown, 0o700); err != nil {
		return nil, errors.New("not shown: " + plainFileErr(err))
	}
	if err := p.write(to, b); err != nil {
		return nil, errors.New("not shown: " + plainFileErr(err))
	}
	return json.Marshal(map[string]any{"shown": "/plugin-shown/" + p.c.Name + ".jpg"})
}
