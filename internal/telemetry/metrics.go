package telemetry

import (
	"bufio"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/docker/docker/api/types/container"
)

type Metrics struct {
	Cache    *uint64 `json:"memory_cache_bytes"`
	Read     *uint64 `json:"io_read_bytes"`
	Write    *uint64 `json:"io_write_bytes"`
	Pids     *uint64 `json:"pids_current"`
	Inodes   *uint64 `json:"inode_count"`
	Restarts int     `json:"restart_count"`
	Model    *string `json:"cpu_model"`
}

var topology = regexp.MustCompile(`(?i)\b\d+[- ]+(?:core|thread|socket)s?\b|\b(?:quad|dual|octa)-core\b`)
var intelBrand = regexp.MustCompile(`(?i)\bintel(?:[(]r[)])? core(?:[(]tm[)])?\b`)
var private = regexp.MustCompile(`(?i)\b(?:cores?|threads?|sockets?|topology|ram|disk|logical|physical|[0-9]+c[0-9]+t)\b`)
var allowed = regexp.MustCompile(`^[a-zA-Z0-9 .()+@/_-]{1,120}$`)

func modelName(name string) *string {
	if strings.ContainsAny(name, "\r\n\x00") {
		return nil
	}
	name = strings.Join(strings.Fields(topology.ReplaceAllString(name, "")), " ")
	if private.MatchString(intelBrand.ReplaceAllString(name, "intel-brand")) || !allowed.MatchString(name) {
		return nil
	}
	return &name
}

var CPUModel = sync.OnceValue(func() *string {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		k, v, ok := strings.Cut(s.Text(), ":")
		if ok && strings.TrimSpace(k) == "model name" {
			return modelName(v)
		}
	}
	return nil
})

func Sample(v *container.StatsResponse) Metrics {
	m := Metrics{Model: CPUModel()}
	for _, k := range []string{"total_cache", "cache", "file"} {
		if n, ok := v.MemoryStats.Stats[k]; ok {
			m.Cache = &n
			break
		}
	}
	if n := v.PidsStats.Current; n > 0 {
		m.Pids = &n
	}
	var read, write uint64
	for _, b := range v.BlkioStats.IoServiceBytesRecursive {
		switch strings.ToLower(b.Op) {
		case "read":
			read += b.Value
			m.Read = &read
		case "write":
			write += b.Value
			m.Write = &write
		}
	}
	return m
}
