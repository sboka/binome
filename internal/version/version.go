// Package version exposes build metadata injected at link time.
//
//	go build -ldflags "-X binome/internal/version.Version=1.2.3 -X binome/internal/version.Commit=abc123"
package version

var (
	// Version is the semantic version of the running binary ("dev" for local builds).
	Version = "dev"
	// Commit is the short git commit hash the binary was built from.
	Commit = ""
)

// String returns a human readable version string.
func String() string {
	if Commit != "" {
		return Version + " (" + Commit + ")"
	}
	return Version
}
