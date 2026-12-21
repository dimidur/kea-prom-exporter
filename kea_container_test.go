//go:build compat

package main

// The Kea the compatibility check runs against: the image KEA_IMAGE names,
// started in a container the test removes, and given a dropped packet to
// report. Why the test starts its own Kea is in docs/explanation/project.md,
// "Compatibility is checked against a real Kea".

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// keaConfig is the configuration the Kea under test runs: one subnet, and a
// control socket on 8001 that takes basic auth from files in /kea/config.
//
//go:embed testdata/kea-dhcp4.json
var keaConfig []byte

// keaUser is the control socket's user.
const keaUser = "exporter"

// startKea starts the Kea that KEA_IMAGE names, in a container removed when t
// ends, and returns the settings that reach its control socket. Before it
// returns, Kea has answered version-get and counted a dropped packet. Kea's
// log goes to t.ArtifactDir() as kea.log, and into t's log when t has failed.
func startKea(t *testing.T) kea.Settings {
	t.Helper()
	image := os.Getenv("KEA_IMAGE")
	if image == "" {
		t.Fatal("KEA_IMAGE is not set: set it to one of the images .github/workflows/compat.yml's matrix pins, and under sudo pass it on with --preserve-env=KEA_IMAGE")
	}
	// Taken before any cleanup is registered: without -artifacts the
	// directory is removed by a cleanup of its own, which must run after the
	// one that writes Kea's log into it.
	artifacts := t.ArtifactDir()
	password := rand.Text()
	ctx := t.Context()

	ready := wait.ForHTTP("/").
		WithPort("8001/tcp").
		WithMethod(http.MethodPost).
		WithHeaders(map[string]string{"Content-Type": "application/json"}).
		WithBody(strings.NewReader(`{"command":"version-get","service":["dhcp4"]}`)).
		WithBasicAuth(keaUser, password).
		WithStartupTimeout(30 * time.Second)
	container, err := testcontainers.Run(ctx, image,
		// Kea reads the control credentials from files: it refuses inline
		// ones.
		testcontainers.WithFiles(
			configFile("/kea/config/dhcp4.json", keaConfig),
			configFile("/kea/config/control-user", []byte(keaUser)),
			configFile("/kea/config/control-password", []byte(password)),
		),
		// The images keep kea-dhcp4 in different directories, both on PATH,
		// and start it differently; this starts both the same way.
		testcontainers.WithEntrypoint("kea-dhcp4"),
		testcontainers.WithCmd("-c", "/kea/config/dhcp4.json"),
		testcontainers.WithExposedPorts("8001/tcp", "67/udp"),
		testcontainers.WithWaitStrategy(ready),
	)
	// Registered before the error is checked, so a Kea that fails to start
	// is removed too. Cleanups run last first: the log is read while the
	// container still exists.
	testcontainers.CleanupContainer(t, container)
	t.Cleanup(func() { saveKeaLog(t, container, artifacts) })
	if err != nil {
		t.Fatalf("start Kea: %v", err)
	}

	endpoint, err := container.PortEndpoint(ctx, "8001/tcp", "http")
	if err != nil {
		t.Fatalf("find Kea's control socket: %v", err)
	}
	_, opts := parsedOptions(t,
		"--kea-url="+endpoint+"/",
		"--kea-user="+keaUser,
		"--kea-password="+password,
		"--kea-timeout=5s")
	settings, err := opts.keaSettings(os.ReadFile)
	if err != nil {
		t.Fatalf("the settings for Kea are refused: %v", err)
	}
	seedDrop(t, container, settings)
	return settings
}

// configFile is a file of content copied to path in the container before it
// starts.
func configFile(path string, content []byte) testcontainers.ContainerFile {
	return testcontainers.ContainerFile{
		Reader:            bytes.NewReader(content),
		ContainerFilePath: path,
		FileMode:          0o644,
	}
}

// seedDrop gives Kea a dropped packet to report. 240 zero bytes are a full
// DHCPv4 header with a zero magic cookie, which Kea counts as a parse
// failure; a datagram under 236 bytes is discarded before any counter moves.
// UDP can lose it, so it is sent again until Kea counts it, up to 10 times.
func seedDrop(t *testing.T, container *testcontainers.DockerContainer, settings kea.Settings) {
	t.Helper()
	ctx := t.Context()
	client := kea.NewClient(settings, nil)
	host, err := container.Host(ctx)
	if err != nil {
		t.Fatalf("find Kea's host: %v", err)
	}
	port, err := container.MappedPort(ctx, "67/udp")
	if err != nil {
		t.Fatalf("find Kea's DHCP port: %v", err)
	}
	conn, err := net.Dial("udp4", net.JoinHostPort(host, port.Port()))
	if err != nil {
		t.Fatalf("reach Kea's DHCP port: %v", err)
	}
	defer conn.Close()

	for range 10 {
		if _, err := conn.Write(make([]byte, 240)); err != nil {
			t.Fatalf("send Kea a malformed packet: %v", err)
		}
		if droppedPackets(t, client) > 0 {
			return
		}
		time.Sleep(time.Second)
	}
	t.Log("Kea reports no drop for the malformed packets")
}

// droppedPackets is Kea's pkt4-receive-drop statistic, read through client.
// The value is decoded here rather than by the exporter's statistics
// mapping, so an exporter bug cannot look like a lost datagram.
func droppedPackets(t *testing.T, client *kea.Client) float64 {
	t.Helper()
	arguments, err := client.Call(t.Context(), "statistic-get-all", nil)
	if err != nil {
		t.Fatalf("read Kea's statistics: %v", err)
	}
	var statistics struct {
		Drops [][]any `json:"pkt4-receive-drop"`
	}
	if err := json.Unmarshal(arguments, &statistics); err != nil {
		t.Fatalf("decode Kea's statistics: %v", err)
	}
	if len(statistics.Drops) == 0 || len(statistics.Drops[0]) == 0 {
		return 0
	}
	count, _ := statistics.Drops[0][0].(float64)
	return count
}

// saveKeaLog writes Kea's log to dir as kea.log, and to t's log when t has
// failed. It reads the log under a context of its own, so it works after t's
// context is cancelled.
func saveKeaLog(t *testing.T, container *testcontainers.DockerContainer, dir string) {
	if container == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	logs, err := container.Logs(ctx)
	if err != nil {
		t.Logf("read Kea's log: %v", err)
		return
	}
	defer logs.Close()
	text, err := io.ReadAll(logs)
	if err != nil {
		t.Logf("read Kea's log: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kea.log"), text, 0o644); err != nil {
		t.Errorf("save Kea's log: %v", err)
	}
	if t.Failed() {
		t.Logf("Kea's log:\n%s", text)
	}
}
