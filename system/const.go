package system

import "fmt"

// Version remains the numeric Wings version used by the CLI and release tags.
var Version = "1.13.6"

const Revision = 2

type VersionInfo struct {
	Capabilities    map[string]bool `json:"capabilities"`
	Version         string          `json:"version"`
	Vendor          string          `json:"vendor"`
	UpstreamVersion string          `json:"upstream_version"`
	Revision        int             `json:"revision"`
}

func CurrentVersion() VersionInfo {
	return VersionInfo{
		Capabilities: map[string]bool{
			"protected_archives": true, "crash_diagnostics": true, "advanced_metrics": true,
			"resource_alerts": false, "archive_progress": false, "background_tasks": true,
			"file_search": true, "disk_analyzer": true, "archive_preview": true,
			"archive_compress": false, "archive_decompress": false, "multi_download": false, "file_trash": false, "config_history": false, "resource_privacy": false,
		},
		Version:         fmt.Sprintf("%s-stacloud.%d", Version, Revision),
		Vendor:          "STACloud",
		UpstreamVersion: Version,
		Revision:        Revision,
	}
}
