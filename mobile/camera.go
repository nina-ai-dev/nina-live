package nina

// The phone's or tablet's camera for a plugin (nina-live wasmplug/camera.go, host `camera`): Nina Pocket's Sight is
// the motion watch (who is there, since when), and a still is taken with the same front camera (MainActivity's act
// camera.state, camera.shot: Sight.shot). Only a plugin the person installed and turned on asks; the picture goes to
// the file it names in its own data folder.

import (
	"errors"

	fmobile "github.com/nina-ai-dev/fsttm-live/pkg/mobile"

	"github.com/nina-ai-dev/nina-live/wasmplug"
)

func init() {
	wasmplug.CameraState = func() (bool, int64, int64) {
		out, err := fmobile.Act("camera.state", nil)
		if err != nil {
			return false, 0, 0
		}
		present, _ := out["present"].(bool)
		return present, num(out["seen_at"]), num(out["changed_at"])
	}
	wasmplug.CameraShot = func(path string) (int, int, int64, error) {
		out, err := fmobile.Act("camera.shot", map[string]any{"path": path})
		if err != nil {
			return 0, 0, 0, err
		}
		if e, _ := out["error"].(string); e != "" {
			return 0, 0, 0, errors.New(e)
		}
		return int(num(out["width"])), int(num(out["height"])), num(out["bytes"]), nil
	}
}

func num(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}
