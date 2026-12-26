package system

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSystemAPIVersions(t *testing.T) {
	info := Information{VersionInfo: CurrentVersion(), Docker: DockerInformation{Version: "28.0"}, System: System{CPUThreads: 8, Architecture: "amd64", OSType: "linux", KernelVersion: "6.8"}}
	for _, v := range []string{"", "2", "unknown"} {
		t.Run("v="+v, func(t *testing.T) {
			b, err := json.Marshal(info.APIResponse(v))
			require.NoError(t, err)
			var got map[string]any
			require.NoError(t, json.Unmarshal(b, &got))
			require.Equal(t, "1.13.6-stacloud.2", got["version"])
			require.Equal(t, "STACloud", got["vendor"])
			require.Equal(t, "1.13.6", got["upstream_version"])
			require.Equal(t, float64(2), got["revision"])
			flags := got["capabilities"].(map[string]any)
			require.Len(t, flags, 15)
			for _, k := range []string{"archive_compress", "archive_decompress", "multi_download", "config_history", "file_trash"} {
				require.Equal(t, false, flags[k])
			}
			require.Equal(t, false, flags["resource_privacy"])
			require.Equal(t, true, flags["advanced_metrics"])
			if v == "2" {
				require.Equal(t, "28.0", got["docker"].(map[string]any)["version"])
				require.Equal(t, float64(8), got["system"].(map[string]any)["cpu_threads"])
				require.NotContains(t, got, "cpu_count")
			} else {
				require.Equal(t, float64(8), got["cpu_count"])
				require.Equal(t, "linux", got["os"])
				require.Equal(t, "amd64", got["architecture"])
				require.Equal(t, "6.8", got["kernel_version"])
				require.NotContains(t, got, "docker")
			}
		})
	}
}
