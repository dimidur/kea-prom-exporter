//go:build compat

package main

// The Kea the compatibility check runs against: the image KEA_IMAGE names,
// started in a container the test removes, given a dropped packet to report,
// leases to page through and the subnet_cmds hook, or started bare, or with
// a hook more. Why the test starts its own Kea is in
// docs/explanation/project.md, "Compatibility is checked against a real
// Kea".

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// keaConfig is the configuration the Kea under test runs: two subnets of
// their own, one with a user context, a shared network of two more, the
// lease_cmds hook, and a control socket on 8001 that takes basic auth from
// files in /kea/config.
//
//go:embed testdata/kea-dhcp4.json
var keaConfig []byte

// keaUser is the control socket's user.
const keaUser = "exporter"

// seededLease is the arguments of the lease4-add that adds one lease.
type seededLease struct {
	Address     string         `json:"ip-address"`
	MAC         string         `json:"hw-address"`
	ClientID    string         `json:"client-id,omitempty"`
	Hostname    string         `json:"hostname,omitempty"`
	State       int            `json:"state,omitempty"`
	UserContext map[string]any `json:"user-context,omitempty"`
}

// seededLeases are the leases startKea adds, in this order, which is not
// their address order: one in each state lease4-add accepts, 0 to 4, the one
// in state 0 with a hostname, a client identifier and a user context.
var seededLeases = []seededLease{
	{Address: "192.0.2.13", MAC: "02:00:00:00:00:13", State: 3},
	{
		Address: "192.0.2.10", MAC: "02:00:00:00:00:10", ClientID: "01:02:00:00:00:00:10",
		Hostname: "compat-a.example", UserContext: map[string]any{"seeded-by": "compat"},
	},
	{Address: "192.0.2.14", MAC: "02:00:00:00:00:14", State: 4},
	{Address: "192.0.2.11", MAC: "02:00:00:00:00:11", State: 1},
	{Address: "192.0.2.12", MAC: "02:00:00:00:00:12", State: 2},
}

// bulkLeaseCount is how many leases in use startKea adds besides
// seededLeases: enough for pages of collect.MinLeasePageSize leases to come
// to two full pages and a short one.
const bulkLeaseCount = 2500

// bulkLease returns the bulk lease of the given number, in use, in the
// second subnet, 198.18.0.0/20, from RFC 2544's range for benchmarks.
func bulkLease(number int) seededLease {
	return seededLease{
		Address: fmt.Sprintf("198.18.%d.%d", number/240, 10+number%240),
		MAC:     fmt.Sprintf("02:00:00:01:%02x:%02x", number/256, number%256),
	}
}

// goneBulkLeases are the bulk leases changeLeases deletes, by number: one on
// each page of collect.MinLeasePageSize.
var goneBulkLeases = []int{5, 1500, 2499}

// newLeases are the leases changeLeases adds: one before the first bulk
// lease, one after the last.
var newLeases = []seededLease{
	{Address: "198.18.0.5", MAC: "02:00:00:02:00:05"},
	bulkLease(bulkLeaseCount),
}

// seedLeases adds seededLeases, in their order, then the bulk leases, to Kea
// through client.
func seedLeases(t *testing.T, client *kea.Client) {
	t.Helper()
	addLeases(t, client, seededLeases...)
	for number := range bulkLeaseCount {
		addLeases(t, client, bulkLease(number))
	}
}

// changeLeases deletes goneBulkLeases from Kea through client, and adds
// newLeases.
func changeLeases(t *testing.T, client *kea.Client) {
	t.Helper()
	for _, number := range goneBulkLeases {
		gone := bulkLease(number).Address
		if _, err := callKeaErr(t, client, "lease4-del", map[string]string{"ip-address": gone}); err != nil {
			t.Fatalf("delete the lease of %s: %v", gone, err)
		}
	}
	addLeases(t, client, newLeases...)
}

// addLeases adds leases to Kea through client, in their order.
func addLeases(t *testing.T, client *kea.Client, leases ...seededLease) {
	t.Helper()
	for _, lease := range leases {
		if _, err := callKeaErr(t, client, "lease4-add", lease); err != nil {
			t.Fatalf("add the lease of %s: %v", lease.Address, err)
		}
	}
}

// changedAddresses returns the addresses of the leases Kea holds once
// changeLeases has run, in ascending address order: every one, or only those
// in use.
func changedAddresses(t *testing.T, inUseOnly bool) []string {
	t.Helper()
	held := slices.Clone(seededLeases)
	for number := range bulkLeaseCount {
		if !slices.Contains(goneBulkLeases, number) {
			held = append(held, bulkLease(number))
		}
	}
	held = append(held, newLeases...)
	var addresses []netip.Addr
	for _, lease := range held {
		if inUseOnly && lease.State != 0 {
			continue
		}
		address, err := netip.ParseAddr(lease.Address)
		if err != nil {
			t.Fatalf("lease address %q: %v", lease.Address, err)
		}
		addresses = append(addresses, address)
	}
	slices.SortFunc(addresses, netip.Addr.Compare)
	ordered := make([]string, len(addresses))
	for i, address := range addresses {
		ordered[i] = address.String()
	}
	return ordered
}

// startKea starts the Kea that KEA_IMAGE names with keaConfig and the
// subnet_cmds hook, as runKea does, and returns the settings that reach its
// control socket. Before it returns, Kea has also counted a dropped packet
// and holds the leases seedLeases adds.
func startKea(t *testing.T) kea.Settings {
	t.Helper()
	settings, container := runKea(t, keaConfigWith(t, collect.SubnetCommandsHook))
	client := kea.NewClient(settings, nil)
	seedDrop(t, container, client)
	seedLeases(t, client)
	return settings
}

// keaConfigWith returns keaConfig with the hook library called library added
// to its hooks-libraries, every other part kept as it is.
func keaConfigWith(t *testing.T, library string) []byte {
	t.Helper()
	var config map[string]json.RawMessage
	if err := json.Unmarshal(keaConfig, &config); err != nil {
		t.Fatalf("decode the compatibility Kea's configuration: %v", err)
	}
	var dhcp4 map[string]any
	if err := json.Unmarshal(config["Dhcp4"], &dhcp4); err != nil {
		t.Fatalf("decode the compatibility Kea's Dhcp4: %v", err)
	}
	hooks, _ := dhcp4["hooks-libraries"].([]any)
	dhcp4["hooks-libraries"] = append(hooks, map[string]any{"library": library})
	var err error
	if config["Dhcp4"], err = json.Marshal(dhcp4); err != nil {
		t.Fatalf("encode the Dhcp4 with %s: %v", library, err)
	}
	with, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("encode the configuration with %s: %v", library, err)
	}
	return with
}

// runKea starts the Kea that KEA_IMAGE names, running config, in a container
// removed when t ends, and returns the settings that reach its control
// socket and the container. Before it returns, Kea has answered version-get.
// Kea's log goes to t.ArtifactDir() as kea.log, and into t's log when t has
// failed.
func runKea(t *testing.T, config []byte) (kea.Settings, *testcontainers.DockerContainer) {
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
			configFile("/kea/config/dhcp4.json", config),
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
	return settings, container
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

// Kea's DHCP port takes UDP, which can lose any datagram, so a packet the
// test needs Kea to count is sent up to sendAttempts times, sendInterval
// apart, until Kea has counted it.
const (
	sendAttempts = 10
	sendInterval = time.Second
)

// malformedPacketSize is the size of the packet seedDrop sends: a full
// DHCPv4 header with a zero magic cookie, which Kea counts as a parse
// failure; a datagram under 236 bytes is discarded before any counter
// moves.
const malformedPacketSize = 240

// dialDHCP returns a connection to Kea's DHCP port in container, closed
// when t ends.
func dialDHCP(t *testing.T, container *testcontainers.DockerContainer) net.Conn {
	t.Helper()
	ctx := t.Context()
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
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close the connection to Kea's DHCP port: %v", err)
		}
	})
	return conn
}

// sendUntil sends packet through conn, then again sendInterval later, until
// counted holds, up to sendAttempts times, and returns whether it held; a
// packet that cannot be sent fails t.
func sendUntil(t *testing.T, conn net.Conn, packet []byte, counted func() bool) bool {
	t.Helper()
	for range sendAttempts {
		if _, err := conn.Write(packet); err != nil {
			t.Fatalf("send Kea a packet: %v", err)
		}
		if counted() {
			return true
		}
		time.Sleep(sendInterval)
	}
	return false
}

// seedDrop gives Kea a dropped packet to report: malformedPacketSize zero
// bytes, sent until Kea, read through client, counts the drop. A drop Kea
// never counts is only logged: the subtest that sums the drop reasons then
// fails as not exercised.
func seedDrop(t *testing.T, container *testcontainers.DockerContainer, client *kea.Client) {
	t.Helper()
	conn := dialDHCP(t, container)
	if !sendUntil(t, conn, make([]byte, malformedPacketSize), func() bool { return droppedPackets(t, client) > 0 }) {
		t.Log("Kea reports no drop for the malformed packets")
	}
}

// droppedPackets is Kea's pkt4-receive-drop statistic, read through client,
// 0 while Kea reports none.
func droppedPackets(t *testing.T, client *kea.Client) float64 {
	t.Helper()
	return statistics(t, client)["pkt4-receive-drop"].value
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
	// #nosec G306 -- readable by others: under sudo, as CONTRIBUTING runs
	// the check, root writes the log the user who ran it reads.
	if err := os.WriteFile(filepath.Join(dir, "kea.log"), text, 0o644); err != nil {
		t.Errorf("save Kea's log: %v", err)
	}
	if t.Failed() {
		t.Logf("Kea's log:\n%s", text)
	}
}
