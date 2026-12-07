package metainfo

func init() {
	if BuildTime == "" {
		BuildTime = "unknown"
	}
}

var (
	Version   = "dev-build"
	BuildTime = ""
	ShaVer    = "undefined"
)
