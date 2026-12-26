package environment

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pterodactyl/wings/config"
)

// Loopback bindings are removed when ISPN is enabled, including a port that is
// listed more than once.
func TestDockerBindingsIspnHandlesRepeatedLoopbackPort(t *testing.T) {
	cfg, err := config.NewAtPath(filepath.Join(t.TempDir(), "config.yml"))
	require.NoError(t, err)
	cfg.AuthenticationToken = "test-token"
	cfg.Docker.Network.ISPN = true
	config.Set(cfg)

	a := Allocations{Mappings: map[string][]int{"127.0.0.1": {25565, 25565}}}
	require.NotPanics(t, func() {
		out := a.DockerBindings()
		assert.Empty(t, out["25565/tcp"])
		assert.Empty(t, out["25565/udp"])
	})
}

// Without ISPN, loopback bindings use the Docker network interface and other
// bindings are kept.
func TestDockerBindingsReplaceLoopbackAddress(t *testing.T) {
	cfg, err := config.NewAtPath(filepath.Join(t.TempDir(), "config.yml"))
	require.NoError(t, err)
	cfg.AuthenticationToken = "test-token"
	cfg.Docker.Network.Interface = "172.18.0.1"
	config.Set(cfg)

	a := Allocations{Mappings: map[string][]int{"127.0.0.1": {25565}, "10.0.0.5": {25565}}}
	out := a.DockerBindings()
	var ips []string
	for _, b := range out["25565/tcp"] {
		ips = append(ips, b.HostIP)
	}
	assert.ElementsMatch(t, []string{"172.18.0.1", "10.0.0.5"}, ips)
}

func TestMobyPortBindingsAndDNS(t *testing.T) {
	cfg, err := config.NewAtPath(filepath.Join(t.TempDir(), "config.yml"))
	require.NoError(t, err)
	cfg.AuthenticationToken = "test-token"
	cfg.Docker.Network.Interface = "172.18.0.1"
	config.Set(cfg)
	a := Allocations{Mappings: map[string][]int{"127.0.0.1": {25565}, "2001:db8::2": {25565}}}
	bindings, exposed, err := a.ContainerPorts()
	require.NoError(t, err)
	require.Len(t, exposed, 2)
	require.Len(t, bindings, 2)
	for p, list := range bindings {
		require.Contains(t, exposed, p)
		require.Len(t, list, 2)
		require.ElementsMatch(t, []string{"172.18.0.1", "2001:db8::2"}, []string{list[0].HostIP.String(), list[1].HostIP.String()})
	}
	a.Mappings = map[string][]int{"invalid": {8080}}
	_, _, err = a.ContainerPorts()
	require.Error(t, err)
	dns, err := DockerDNS([]string{"1.1.1.1", "2606:4700:4700::1111"})
	require.NoError(t, err)
	require.Len(t, dns, 2)
	_, err = DockerDNS([]string{"bad"})
	require.Error(t, err)
}
