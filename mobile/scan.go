package nina

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	fmobile "github.com/nina-ai-dev/fsttm-live/pkg/mobile"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// A plugin's look for the local network's services (host "scan TYPE", wasmplug/scan.go) is the app's on a phone:
// Android's NsdManager, through the app's act "app.scan" (MainActivity.scan). The app holds Wi-Fi's multicast lock only
// while it looks, and asks the person for a permission the network needs only when a plugin first scans: never at its
// start (the maintainer, 2026-12-16: "we provision permissions but ask for permission when plugin asks for scan").
func init() {
	wasmplug.Browse = func(ctx context.Context, typ string, found func(wasmplug.Service)) error {
		secs := 6
		if d, ok := ctx.Deadline(); ok {
			if s := int(time.Until(d).Seconds()) - 1; s < secs {
				secs = max(1, s)
			}
		}
		out, err := fmobile.Act("app.scan", map[string]any{"type": typ, "seconds": secs})
		if err != nil {
			return err
		}
		if why, _ := out["error"].(string); why != "" {
			return errors.New(why)
		}
		b, _ := json.Marshal(out["found"])
		var vs []wasmplug.Service
		if err := json.Unmarshal(b, &vs); err != nil {
			return errors.New("the app's answer: " + err.Error())
		}
		for _, v := range vs {
			if v.Name != "" {
				found(v)
			}
		}
		return nil
	}
}
