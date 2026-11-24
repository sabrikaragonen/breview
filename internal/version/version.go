// Package version holds build information injected with -ldflags -X.
package version

import "fmt"

// Set at build time, e.g.
//
//	-X github.com/sabrikaragonen/breview/internal/version.Version=1.2.3
var (
	Version = "dev"
	Commit  = "dev"
	Date    = "dev"
)

// String renders the --version output.
func String() string {
	return fmt.Sprintf("breview %s (commit %s, built %s)", Version, Commit, Date)
}
