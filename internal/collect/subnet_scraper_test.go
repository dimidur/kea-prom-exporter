package collect

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/clocktest"
	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
	"github.com/dimidur/kea-prom-exporter/internal/promtest"
	dto "github.com/prometheus/client_model/go"
)

// Tests for subnet_scraper.go: a round that refreshes and exports Kea's
// subnet identity. The tests of a read cut short by the round's deadline
// run in a synctest bubble, whose clock moves only when every goroutine in
// it is blocked.

// subnetOptions turn the subnet export on, refreshed every subnetInterval,
// with the user-context keys keys exported as labels.
func subnetOptions(keys ...string) Options {
	return Options{Subnets: SubnetOptions{Export: true, RefreshInterval: subnetInterval, ContextKeys: keys}}
}

// subnetCommandUp is kea_command_up in families for each subnet command that
// has one.
func subnetCommandUp(families []*dto.MetricFamily) map[string]float64 {
	up := promtest.ValuesByLabel(families, "kea_command_up", "command")
	maps.DeleteFunc(up, func(command string, _ float64) bool { return !slices.Contains(subnetCommands, command) })
	return up
}

// subnetCommandsSent counts the subnet commands kea received.
func subnetCommandsSent(kea *subnetKea) int {
	sent := 0
	for _, command := range kea.Commands() {
		if slices.Contains(subnetCommands, command) {
			sent++
		}
	}
	return sent
}

func TestARoundExportsEachSubnetsIdentityAndWhenItWasRead(t *testing.T) {
	// The point of the export: one series per subnet carrying its ID,
	// prefix, shared network and the user-context keys asked for, which
	// queries join to the per-subnet statistics, and the read time an alert
	// on a stale cache reads.

	// Arrange
	kea := newSubnetKea(t)
	runner := NewRoundRunner(kea, subnetOptions("site"), logtest.QuietLogger, clocktest.At(subnetTime).Now)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert: the registry sorts series by their label values.
	want := `kea_dhcp4_subnet_info{context_site="",prefix="198.18.0.0/20",shared_network="",subnet="2"} 1
kea_dhcp4_subnet_info{context_site="",prefix="203.0.113.0/26",shared_network="compat-net",subnet="3"} 1
kea_dhcp4_subnet_info{context_site="",prefix="203.0.113.64/26",shared_network="compat-net",subnet="4"} 1
kea_dhcp4_subnet_info{context_site="lab",prefix="192.0.2.0/24",shared_network="",subnet="1"} 1
kea_exporter_subnet_info_read_time_seconds 1.7981136e+09
`
	if series := promtest.Series(t, families, "kea_dhcp4_subnet_info", "kea_exporter_subnet_info_read_time_seconds"); series != want {
		t.Errorf("exported\n%s\nwant\n%s", series, want)
	}
	if up := promtest.SumOf(families, "kea_up"); up != 1 {
		t.Errorf("kea_up = %v, want 1", up)
	}
}

func TestARoundThatPanicsWhileRefreshingLeavesTheNextFreeToRefresh(t *testing.T) {
	// client_golang recovers a panic in a round and the exporter goes on;
	// the refresher the panicking round held is given up all the same, or
	// no later round would refresh and no identity would ever be exported,
	// with no error.

	// Arrange
	kea := newSubnetKea(t)
	panicked := false
	kea.OnCall = func(command string) {
		if command == cmdSubnet4List && !panicked {
			panicked = true
			panic("reading the subnets failed unexpectedly")
		}
	}
	runner := NewRoundRunner(kea, subnetOptions(), logtest.QuietLogger, clocktest.At(subnetTime).Now)
	if _, err := runner.Gather(t.Context()); err == nil {
		t.Fatal("the first round did not fail: the panic this test needs was not raised")
	}

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	if subnets := promtest.FamilySize(families, "kea_dhcp4_subnet_info"); subnets != 4 {
		t.Errorf("the round after the panic exported %d subnets, want all 4", subnets)
	}
}

// loggedRename is a record of a user-context key exported under another
// label's name, as plain values.
type loggedRename struct {
	level slog.Level
	key   string
	label string
}

func TestBuildingTheRoundWarnsOfEachUserContextKeyExportedUnderAnotherName(t *testing.T) {
	// A user-context key a label name cannot hold, or that comes out alike
	// with another, is exported under a name the user did not write; the
	// warning as the exporter starts, one per key with the key and its
	// label, is the only place they learn which label to query. Keys
	// exported as context_ and the key are not warned of, or a correct
	// configuration would warn on every start; nor are keys with the subnet
	// export off, which exports no label at all, so a warning would name a
	// label nobody can query.
	const warning = "user-context key exported as a label of another name"
	tests := []struct {
		name    string
		options Options
		want    []loggedRename
	}{
		{"keys that come out alike", subnetOptions("site", "rack.id", "rack-id"), []loggedRename{
			{slog.LevelWarn, "rack-id", "context_rack_id_conflict1"},
			{slog.LevelWarn, "rack.id", "context_rack_id_conflict2"},
		}},
		{"keys each a label of its own", subnetOptions("site", "vlan"), nil},
		{"keys that come out alike with the export off",
			Options{Subnets: SubnetOptions{RefreshInterval: subnetInterval, ContextKeys: []string{"site", "rack.id", "rack-id"}}}, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			logger, records := logtest.CapturingLogger(slog.LevelDebug)

			// Act
			NewRoundRunner(kea, testCase.options, logger, clocktest.Stopped)

			// Assert
			var logged []loggedRename
			for _, record := range records.All() {
				if record.Message != warning || len(record.Attrs) != 2 {
					t.Errorf("logged %v %q %v; want only the rename warning, with a key and a label", record.Level, record.Message, record.Attrs)
					continue
				}
				logged = append(logged, loggedRename{record.Level, record.Attrs["key"].String(), record.Attrs["label"].String()})
			}
			if !slices.Equal(logged, testCase.want) {
				t.Errorf("logged %v, want %v", logged, testCase.want)
			}
		})
	}
}

func TestASubnetRoundDeclaresEveryCommandARefreshMaySend(t *testing.T) {
	// Each declared command has its own health series from the first round,
	// so an alert can watch it before it first fails. Which commands a
	// refresh may send depends on the user-context keys asked for, not on
	// the Kea: every way of reading is declared, since the hook may be
	// loaded or unloaded at any time, but subnet4-get is sent only for
	// user-context, so only with keys asked for is it declared, and an
	// export without them has no series for a command it never sends.
	tests := []struct {
		name string
		keys []string
		want []string
	}{
		{"without user-context", nil,
			[]string{"config-get", "config-hash-get", "list-commands", "statistic-get-all", "status-get", "subnet4-list"}},
		{"with user-context", []string{"site"},
			[]string{"config-get", "config-hash-get", "list-commands", "statistic-get-all", "status-get", "subnet4-get", "subnet4-list"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			runner := NewRoundRunner(kea, subnetOptions(testCase.keys...), logtest.QuietLogger, clocktest.At(subnetTime).Now)

			// Act
			families := gather(t, t.Context(), runner)

			// Assert
			declared := slices.Sorted(slices.Values(promtest.LabelValues(families, "kea_scrape_errors_total", "command")))
			if !slices.Equal(declared, testCase.want) {
				t.Errorf("the round declares %q, want %q", declared, testCase.want)
			}
		})
	}
}

func TestTheSubnetExportOffSendsNoSubnetCommand(t *testing.T) {
	// Without the export asked for, a round neither asks Kea about its
	// subnets nor exports a subnet family, whatever else the subnet options
	// say: config-get would return Kea's secrets for nothing.

	// Arrange
	kea := newSubnetKea(t)
	options := Options{Subnets: SubnetOptions{RefreshInterval: subnetInterval, ContextKeys: []string{"site"}}}
	runner := NewRoundRunner(kea, options, logtest.QuietLogger, clocktest.At(subnetTime).Now)

	// Act
	families := gather(t, t.Context(), runner)

	// Assert
	if sent := subnetCommandsSent(kea); sent != 0 {
		t.Errorf("sent %d subnet commands, want none", sent)
	}
	if series := promtest.Series(t, families, "kea_dhcp4_subnet_info", "kea_exporter_subnet_info_read_time_seconds"); series != "" {
		t.Errorf("exported %q, want no subnet family", series)
	}
}

func TestAFailedCommandWithIdentityCachedLeavesTheRoundUp(t *testing.T) {
	// Identity changes only when Kea is reconfigured, so a failed refresh
	// costs only freshness: the cached identity is exported, kea_up stays 1,
	// and the command that failed, alone, says so. Reporting the subnets
	// missing would page for a Kea that is serving.
	tests := []struct {
		name    string
		capture string
		keys    []string
		command string
		wantUp  map[string]float64
	}{
		{"list-commands", keatest.ListCommands321, nil, cmdListCommands,
			map[string]float64{cmdListCommands: 0, cmdSubnet4List: 1}},
		{"subnet4-list", keatest.ListCommands321, nil, cmdSubnet4List,
			map[string]float64{cmdListCommands: 1, cmdSubnet4List: 0}},
		{"config-hash-get", keatest.ListCommandsNoSubnetCmds321, nil, cmdConfigHashGet,
			map[string]float64{cmdListCommands: 1, cmdConfigHashGet: 0, cmdConfigGet: 1}},
		{"config-get", keatest.ListCommandsNoSubnetCmds321, nil, cmdConfigGet,
			map[string]float64{cmdListCommands: 1, cmdConfigHashGet: 1, cmdConfigGet: 0}},
		{"subnet4-get", keatest.ListCommands321, []string{"site"}, cmdSubnet4Get,
			map[string]float64{cmdListCommands: 1, cmdConfigHashGet: 1, cmdSubnet4List: 1, cmdSubnet4Get: 0}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[cmdListCommands] = keatest.Arguments(t, testCase.capture)
			clock := clocktest.At(subnetTime)
			runner := NewRoundRunner(kea, subnetOptions(testCase.keys...), logtest.QuietLogger, clock.Now)
			cached := promtest.FamilySize(gather(t, t.Context(), runner), "kea_dhcp4_subnet_info")
			kea.setHash(t, otherConfigHash)
			kea.Errs = map[string]error{testCase.command: errors.New("refused")}
			clock.Advance(subnetInterval)

			// Act
			families := gather(t, t.Context(), runner)

			// Assert
			if up := promtest.SumOf(families, "kea_up"); up != 1 {
				t.Errorf("kea_up = %v, want 1", up)
			}
			if up := subnetCommandUp(families); !reflect.DeepEqual(up, testCase.wantUp) {
				t.Errorf("kea_command_up of the subnet commands = %v, want %v", up, testCase.wantUp)
			}
			exported := promtest.FamilySize(families, "kea_dhcp4_subnet_info")
			readAt := promtest.SumOf(families, "kea_exporter_subnet_info_read_time_seconds")
			if cached == 0 || exported != cached || readAt != 1798113600 {
				t.Errorf("exported %d subnets read at %v, want the %d cached, read at 1798113600", exported, readAt, cached)
			}
		})
	}
}

func TestAFailedCommandWithNothingCachedTakesTheRoundDown(t *testing.T) {
	// Until identity has been read once, nothing stands in for a failed
	// refresh: the subnets are missing, so kea_up is 0, as for any command
	// whose metrics are missing.
	tests := []struct {
		name    string
		command string
		edit    func(arguments map[string]any)
		refused error
	}{
		{"list-commands refused", cmdListCommands, unedited, errors.New("refused")},
		{"subnet4-list refused", cmdSubnet4List, unedited, errors.New("refused")},
		{"subnet4-list that cannot be read", cmdSubnet4List, dropFromFirstSubnet("id", "subnets"), nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[cmdSubnet4List] = keatest.DerivedArguments(t, keatest.Subnet4List321, testCase.edit)
			kea.Errs = map[string]error{testCase.command: testCase.refused}
			runner := NewRoundRunner(kea, subnetOptions(), logtest.QuietLogger, clocktest.At(subnetTime).Now)

			// Act
			families := gather(t, t.Context(), runner)

			// Assert
			if up, commandUp := promtest.SumOf(families, "kea_up"), subnetCommandUp(families)[testCase.command]; up != 0 || commandUp != 0 {
				t.Errorf("kea_up %v, %s up %v; want 0 and 0", up, testCase.command, commandUp)
			}
			if exported := promtest.FamilySize(families, "kea_dhcp4_subnet_info"); exported != 0 {
				t.Errorf("exported %d subnets, want none", exported)
			}
		})
	}
}

func TestTwoRoundsAtOnceShareOneRefresher(t *testing.T) {
	// A round that finds another refreshing subnet identity exports the
	// cache as it is rather than wait or send the same commands again, even
	// when a refresh is due every round.

	// Arrange: with an interval of 0 every round's refresh is due, and the
	// second round's list-commands holds it until the other has run.
	kea := newSubnetKea(t)
	entered, release := make(chan struct{}), make(chan struct{})
	var listCalls atomic.Int32
	kea.OnCall = func(command string) {
		if command == cmdListCommands && listCalls.Add(1) == 2 {
			close(entered)
			<-release
		}
	}
	runner := NewRoundRunner(kea, Options{Subnets: SubnetOptions{Export: true}}, logtest.QuietLogger, clocktest.At(subnetTime).Now)
	gather(t, t.Context(), runner)
	refreshing := make(chan error, 1)
	go func() {
		_, err := runner.Gather(t.Context())
		refreshing <- err
	}()
	<-entered
	sentBefore := subnetCommandsSent(kea)

	// Act
	families, err := runner.Gather(t.Context())
	sentWhileHeld := subnetCommandsSent(kea) - sentBefore
	close(release)
	refreshingErr := <-refreshing

	// Assert
	if err != nil || refreshingErr != nil {
		t.Fatalf("gather = %v and %v while refreshing, want both to succeed", err, refreshingErr)
	}
	if exported := promtest.FamilySize(families, "kea_dhcp4_subnet_info"); sentWhileHeld != 0 || exported != 4 {
		t.Errorf("while one round refreshed, the other sent %d subnet commands and exported %d subnets; want none and the 4 cached",
			sentWhileHeld, exported)
	}
	if up := promtest.SumOf(families, "kea_up"); up != 1 {
		t.Errorf("kea_up = %v, want 1", up)
	}
}

func TestEveryRoundReadsASubnetWhenListCommandsTakesMostOfTheRound(t *testing.T) {
	// A slow Kea can take most of a round to answer list-commands alone,
	// leaving less than twice the time a subnet4-get took in the round
	// before. Were each round's first subnet4-get judged by that, every
	// round would send list-commands and nothing more: the read would never
	// end, kea_dhcp4_subnet_info would never appear, and kea_up would stay
	// 1 with nothing failed or logged. So each round's read times its own
	// calls, its first starting while the deadline has not passed, and
	// enough rounds finish the read and export it. A round given 1100 ms
	// runs 1000 ms, answerMargin short of it; list-commands takes 600 ms
	// and each subnet4-get 250 ms, so each round sends subnet4-get at
	// 600 ms, with 400 ms left to its deadline, and no second one at
	// 850 ms, with 150 ms left, less than twice 250 ms. The four captured
	// subnets take four rounds.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		kea := newSubnetKea(t)
		kea.OnCall = takingTime(map[string]time.Duration{
			cmdListCommands: 600 * time.Millisecond,
			cmdSubnet4Get:   250 * time.Millisecond,
		})
		runner := NewRoundRunner(kea, subnetOptions("site"), logtest.QuietLogger, clocktest.At(subnetTime).Now)
		var rounds [][]*dto.MetricFamily
		var asked [][]uint32

		// Act
		for range 4 {
			askedBefore := len(detailIDs(t, kea))
			ctx, cancel := context.WithTimeout(t.Context(), 1100*time.Millisecond)
			rounds = append(rounds, gather(t, ctx, runner))
			cancel()
			asked = append(asked, detailIDs(t, kea)[askedBefore:])
		}

		// Assert
		if want := [][]uint32{{1}, {2}, {3}, {4}}; !reflect.DeepEqual(asked, want) {
			t.Errorf("the rounds asked for %v, want %v", asked, want)
		}
		for index, families := range rounds[:3] {
			if up, exported := promtest.SumOf(families, "kea_up"), promtest.FamilySize(families, "kea_dhcp4_subnet_info"); up != 1 || exported != 0 {
				t.Errorf("round %d exported %d subnets with kea_up %v; want none, 1", index+1, exported, up)
			}
		}
		want := `kea_dhcp4_subnet_info{context_site="",prefix="198.18.0.0/20",shared_network="",subnet="2"} 1
kea_dhcp4_subnet_info{context_site="",prefix="203.0.113.0/26",shared_network="compat-net",subnet="3"} 1
kea_dhcp4_subnet_info{context_site="",prefix="203.0.113.64/26",shared_network="compat-net",subnet="4"} 1
kea_dhcp4_subnet_info{context_site="lab",prefix="192.0.2.0/24",shared_network="",subnet="1"} 1
kea_exporter_subnet_info_read_time_seconds 1.7981136e+09
`
		if series := promtest.Series(t, rounds[3], "kea_dhcp4_subnet_info", "kea_exporter_subnet_info_read_time_seconds"); series != want {
			t.Errorf("the fourth round exported\n%s\nwant\n%s", series, want)
		}
		if up := promtest.SumOf(rounds[3], "kea_up"); up != 1 {
			t.Errorf("the fourth round's kea_up = %v, want 1", up)
		}
	})
}

// capturedIdentity is what a round exports of the captured subnets' identity
// with the user-context key site as a label, read at subnetTime, as the
// registry sorts it.
const capturedIdentity = `kea_dhcp4_subnet_info{context_site="",prefix="198.18.0.0/20",shared_network="",subnet="2"} 1
kea_dhcp4_subnet_info{context_site="",prefix="203.0.113.0/26",shared_network="compat-net",subnet="3"} 1
kea_dhcp4_subnet_info{context_site="",prefix="203.0.113.64/26",shared_network="compat-net",subnet="4"} 1
kea_dhcp4_subnet_info{context_site="lab",prefix="192.0.2.0/24",shared_network="",subnet="1"} 1
kea_exporter_subnet_info_read_time_seconds 1.7981136e+09
`

// takingTime returns an OnCall that makes each command took names take that
// long, on the clock of the synctest bubble the test runs in, and every
// other command none.
func takingTime(took map[string]time.Duration) func(command string) {
	return func(command string) { time.Sleep(took[command]) }
}

// subnetAndLeaseOptions turn on the subnet export with the user-context key
// site as a label, and the lease export leases, two leases a page.
func subnetAndLeaseOptions(leases LeaseExport) Options {
	return Options{
		Subnets: SubnetOptions{Export: true, RefreshInterval: subnetInterval, ContextKeys: []string{"site"}},
		Leases:  LeaseOptions{Export: leases, RefreshInterval: leaseInterval, PageSize: 2},
	}
}

// commandCount counts the calls of command kea received.
func commandCount(kea *subnetKea, command string) int {
	count := 0
	for _, sent := range kea.Commands() {
		if sent == command {
			count++
		}
	}
	return count
}

func TestASubnetReadThatFitsTheRoundIsExportedInThatRound(t *testing.T) {
	// A subnet read starts each subnet4-get while twice the time the last
	// one took is left before the round's deadline, as the lease pages do,
	// so a read that fits the round is exported in that round, however much
	// of it the read takes. Cut short at a fixed share of the round instead,
	// a read that fits would still take two rounds, and kea_dhcp4_subnet_info
	// would be missing from the first scrape after each start and each
	// reconfiguration for nothing. A round given 1100 ms runs 1000 ms,
	// answerMargin short of it, and every command but subnet4-get answers at
	// once.
	tests := []struct {
		name       string
		detailTook time.Duration
	}{
		// subnet4-get at 0, 150, 300 and 450 ms: the read takes 600 of the
		// round's 1000 ms.
		{"a read that takes 600 of the round's 1000 ms", 150 * time.Millisecond},
		// subnet4-get at 0, 200, 400 and 600 ms: the last starts with 400 ms
		// left, exactly twice the 200 ms the one before took.
		{"a last subnet4-get with exactly twice the last one's time left", 200 * time.Millisecond},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				kea := newSubnetKea(t)
				kea.OnCall = takingTime(map[string]time.Duration{cmdSubnet4Get: testCase.detailTook})
				runner := NewRoundRunner(kea, subnetOptions("site"), logtest.QuietLogger, clocktest.At(subnetTime).Now)
				ctx := deadlineAfter(t, 1100*time.Millisecond)

				// Act
				families := gather(t, ctx, runner)

				// Assert
				if ids := detailIDs(t, kea); !slices.Equal(ids, []uint32{1, 2, 3, 4}) {
					t.Errorf("the round asked for %v, want subnets 1 to 4", ids)
				}
				if series := promtest.Series(t, families, "kea_dhcp4_subnet_info", "kea_exporter_subnet_info_read_time_seconds"); series != capturedIdentity {
					t.Errorf("the round exported\n%s\nwant\n%s", series, capturedIdentity)
				}
				if up := promtest.SumOf(families, "kea_up"); up != 1 {
					t.Errorf("kea_up = %v, want 1", up)
				}
			})
		})
	}
}

func TestASubnetReadTooBigForOneRoundTakesTheFewestRounds(t *testing.T) {
	// A read too big for one round goes on in the next, and each round reads
	// as many subnets as fit before its deadline, so the read is exported
	// after as few rounds as its size allows: the fewer, the sooner identity
	// appears after a start or a reconfiguration. Each subnet4-get takes
	// 300 ms of a round given 1100 ms, which runs 1000 ms, answerMargin
	// short of it: the four take 1200 ms, so two rounds at least. The first
	// round sends subnet4-get at 0 and 300 ms, with 700 ms left, and not at
	// 600 ms, with 400 ms left, less than twice 300 ms; the next sends the
	// two left at 0 and 300 ms.
	synctest.Test(t, func(t *testing.T) {
		// Arrange
		kea := newSubnetKea(t)
		kea.OnCall = takingTime(map[string]time.Duration{cmdSubnet4Get: 300 * time.Millisecond})
		runner := NewRoundRunner(kea, subnetOptions("site"), logtest.QuietLogger, clocktest.At(subnetTime).Now)
		var rounds [][]*dto.MetricFamily
		var asked [][]uint32

		// Act
		for range 2 {
			askedBefore := len(detailIDs(t, kea))
			rounds = append(rounds, gather(t, deadlineAfter(t, 1100*time.Millisecond), runner))
			asked = append(asked, detailIDs(t, kea)[askedBefore:])
		}

		// Assert
		if want := [][]uint32{{1, 2}, {3, 4}}; !reflect.DeepEqual(asked, want) {
			t.Errorf("the rounds asked for %v, want %v", asked, want)
		}
		if up, exported := promtest.SumOf(rounds[0], "kea_up"), promtest.FamilySize(rounds[0], "kea_dhcp4_subnet_info"); up != 1 || exported != 0 {
			t.Errorf("the first round exported %d subnets with kea_up %v; want none, 1", exported, up)
		}
		if series := promtest.Series(t, rounds[1], "kea_dhcp4_subnet_info", "kea_exporter_subnet_info_read_time_seconds"); series != capturedIdentity {
			t.Errorf("the second round exported\n%s\nwant\n%s", series, capturedIdentity)
		}
		if up := promtest.SumOf(rounds[1], "kea_up"); up != 1 {
			t.Errorf("the second round's kea_up = %v, want 1", up)
		}
	})
}

func TestTheAllExportReadsTheLeasePagesInTheTimeTheSubnetReadLeaves(t *testing.T) {
	// The lease pages run last and read in whatever time the round has left
	// once the subnet read ends, as twice the time the last page took
	// allows: no share of the round is held back for them, so subnet
	// identity is read whole when it fits, and the pages lag instead when
	// the subnets leave them too little, to go on the next round. A round
	// given 1100 ms runs 1000 ms, answerMargin short of it; each subnet4-get
	// takes 150 ms, sent at 0, 150, 300 and 450 ms, so the read leaves the
	// pages 400 ms from 600 ms.
	tests := []struct {
		name      string
		pageTook  time.Duration
		wantPages int
	}{
		// Pages at 600, 650 and 700 ms, the last with 300 ms left: the whole
		// table.
		{"pages that fit what the read leaves", 50 * time.Millisecond, 3},
		// A page at 600 ms, then 250 ms left at 750 ms, less than twice
		// 150 ms: one page.
		{"pages slower than what the read leaves allows", 150 * time.Millisecond, 1},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Arrange
				kea := newSubnetKea(t, leaseAddresses...)
				kea.OnCall = takingTime(map[string]time.Duration{
					cmdSubnet4Get:    150 * time.Millisecond,
					cmdLease4GetPage: testCase.pageTook,
				})
				runner := NewRoundRunner(kea, subnetAndLeaseOptions(leaseExportAll), logtest.QuietLogger, clocktest.At(subnetTime).Now)
				ctx := deadlineAfter(t, 1100*time.Millisecond)

				// Act
				families := gather(t, ctx, runner)

				// Assert
				sent := kea.Commands()
				lastDetail := -1
				for index, command := range sent {
					if command == cmdSubnet4Get {
						lastDetail = index
					}
				}
				if firstPage := slices.Index(sent, cmdLease4GetPage); firstPage < lastDetail {
					t.Errorf("the round sent %q, want every lease4-get-page after every subnet4-get", sent)
				}
				if exported := promtest.FamilySize(families, "kea_dhcp4_subnet_info"); exported != 4 {
					t.Errorf("the round exported %d subnets, want the 4 captured", exported)
				}
				if pages := commandCount(kea, cmdLease4GetPage); pages != testCase.wantPages {
					t.Errorf("the round sent %d lease pages, want %d", pages, testCase.wantPages)
				}
				if up, pagesUp := promtest.SumOf(families, "kea_up"), leaseCommandUp(families); up != 1 || pagesUp != 1 {
					t.Errorf("kea_up %v, kea_command_up of lease4-get-page %v; want 1 and 1", up, pagesUp)
				}
			})
		})
	}
}
