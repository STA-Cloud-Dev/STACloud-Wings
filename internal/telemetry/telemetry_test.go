package telemetry

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/require"
)

func TestExitSignals(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		code           uint32
		oom, manual    bool
		detail, reason string
	}{
		{137, false, false, "", "unknown"}, {137, true, false, "", "oom"}, {137, true, true, "", "stopped"}, {1, false, false, "listen /host/private: address already in use", "port_conflict"}, {1, false, false, "no space left on device", "disk_full"}, {1, false, false, "", "runtime"},
	} {
		var h History
		h.Stop(now, tc.manual, tc.code, tc.oom, tc.detail, nil)
		e, n := h.Snapshot(now)
		require.Equal(t, tc.reason, e.Reason)
		require.Zero(t, n)
		data, err := json.Marshal(e)
		require.NoError(t, err)
		require.NotContains(t, string(data), "/host")
	}
	var h History
	h.Stop(now, false, 0, false, "", errors.New("hidden"))
	e, _ := h.Snapshot(now)
	require.Nil(t, e.Code)
	require.Nil(t, e.OOM)
	for i := 0; i < 3; i++ {
		h.Start(now)
		h.Start(now)
		h.Stop(now, false, 1, false, "", nil)
	}
	e, n := h.Snapshot(now)
	require.Equal(t, 3, n)
	require.Equal(t, "crash_loop", e.Reason)
	_, n = h.Snapshot(now.Add(10 * time.Minute))
	require.Zero(t, n)
	h.DiskStop()
	h.Stop(now, true, 0, false, "", nil)
	e, _ = h.Snapshot(now)
	require.Equal(t, "disk_full", e.Reason)
}

func TestSample(t *testing.T) {
	var v container.StatsResponse
	empty := Sample(&v)
	require.Nil(t, empty.Cache)
	require.Nil(t, empty.Pids)
	require.Nil(t, empty.Read)
	v.MemoryStats.Stats = map[string]uint64{"file": 34}
	v.PidsStats.Current = 50
	v.BlkioStats.IoServiceBytesRecursive = []container.BlkioStatEntry{{Op: "Read", Value: 10}, {Op: "read", Value: 23}, {Op: "Write", Value: 20}, {Op: "Total", Value: 53}}
	m := Sample(&v)
	require.EqualValues(t, 34, *m.Cache)
	require.EqualValues(t, 33, *m.Read)
	require.EqualValues(t, 20, *m.Write)
	require.EqualValues(t, 50, *m.Pids)
	require.Equal(t, "AMD EPYC Processor", *modelName("AMD EPYC 64-Core Processor"))
	require.Nil(t, modelName("secret:host"))
	require.Equal(t, "12th Gen Intel(R) Core(TM) i5-12500H", *modelName("12th Gen Intel(R) Core(TM) i5-12500H"))
	require.Nil(t, modelName("AMD 16C32T"))
	require.Nil(t, modelName("CPU RAM 64GB"))
}
func BenchmarkSample(b *testing.B) {
	var v container.StatsResponse
	v.PidsStats.Current = 13
	for b.Loop() {
		Sample(&v)
	}
}
