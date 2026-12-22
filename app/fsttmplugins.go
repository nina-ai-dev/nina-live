package app

// fsttm-live's plugins that her dialogue starts (StartPlugins): pkg/dialogue registers none of its own since fsttm-live
// 6fa7ab8 (nina-split step 5). A plugin is there only when the program imports it. nina-live's programs (cmd/nina, and
// the app's library through mobile) start her panel, web (HTTP), and the buttons, gpio; each goes through this
// package. A config naming one that is not imported is refused at start ("plugins.web: no such plugin").
import (
	_ "github.com/nina-ai-dev/fsttm-live/pkg/plugins/gpio"
	_ "github.com/nina-ai-dev/fsttm-live/pkg/plugins/web"
)

// FsttmPlugins are the fsttm-live plugin packages this package imports (a test holds it to its imports).
var FsttmPlugins = []string{"github.com/nina-ai-dev/fsttm-live/pkg/plugins/gpio", "github.com/nina-ai-dev/fsttm-live/pkg/plugins/web"}
