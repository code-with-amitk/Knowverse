// Package buildinfo exposes build metadata injected at link time.
package buildinfo

import "fmt"

var (
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = "unknown"
)

func String() string {
	return fmt.Sprintf("knowverse %s (commit=%s, built=%s)", Version, Commit, BuildTime)
}
