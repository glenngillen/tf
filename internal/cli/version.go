// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
)

// Release metadata. Release builds set these with -ldflags "-X tf/internal/cli.version=... -X tf/internal/cli.commit=...".
var (
	version = "dev"
	commit  = ""
)

func wrapperVersion() (string, string) {
	rev := commit
	if rev == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			modified := false
			for _, setting := range info.Settings {
				switch setting.Key {
				case "vcs.revision":
					rev = setting.Value
				case "vcs.modified":
					modified = setting.Value == "true"
				}
			}
			if rev != "" && modified {
				rev += "-dirty"
			}
		}
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	return version, rev
}

func writeWrapperVersion(w io.Writer) {
	v, rev := wrapperVersion()
	if rev != "" {
		fmt.Fprintf(w, "tf %s (%s) %s/%s\n", v, rev, runtime.GOOS, runtime.GOARCH)
		return
	}
	fmt.Fprintf(w, "tf %s %s/%s\n", v, runtime.GOOS, runtime.GOARCH)
}
