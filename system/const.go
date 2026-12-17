package system

import "fmt"

// Version remains the numeric Wings version used by the CLI and release tags.
var Version = "1.13.6"

const Revision = 1

type VersionInfo struct {
	Version         string `json:"version"`
	Vendor          string `json:"vendor"`
	UpstreamVersion string `json:"upstream_version"`
	Revision        int    `json:"revision"`
}

func CurrentVersion() VersionInfo {
	return VersionInfo{
		Version:         fmt.Sprintf("%s-stacloud.%d", Version, Revision),
		Vendor:          "STACloud",
		UpstreamVersion: Version,
		Revision:        Revision,
	}
}
