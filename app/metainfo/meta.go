// Package metainfo holds the build information of the binary, set by the release build with -ldflags -X.
package metainfo

func init() {
	if BuildTime == "" {
		BuildTime = "unknown"
	}
}

// The build information; .goreleaser.yaml and .goreleaser-darwin.yaml set each with -ldflags -X, a plain go build
// keeps the defaults.
var (
	// Version is the release version.
	Version = "dev-build"
	// BuildTime is the build date; "unknown" when the build does not set it.
	BuildTime = ""
	// ShaVer is the git commit the binary was built from.
	ShaVer = "undefined"
)
