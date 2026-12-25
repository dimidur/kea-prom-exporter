package collect

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
	"github.com/dimidur/kea-prom-exporter/internal/logtest"
)

// Tests for subnet_source_reader.go: subnet identity read the way the
// commands Kea offers allow, and each change of way logged. A read with
// user-context leaves its subnet4-get calls to the round; a test that needs
// them sent sends them as the round's turns do, with readSending.

// sourceRead is what one read of a subnetSourceReader did: the commands it
// sent, what it read, and the error it ended with.
type sourceRead struct {
	sent []string
	read subnetRead
	err  error
}

// readThrough reads once with reader under ctx through kea, cachedHash being
// the hash of the identity cached, logging to log, and sends none of the
// subnet4-get calls the read leaves to the round.
func readThrough(ctx context.Context, reader *subnetSourceReader, kea *subnetKea, cachedHash string, log *slog.Logger) sourceRead {
	return readSending(ctx, reader, kea, cachedHash, log, 0)
}

// readSending reads once as readThrough does, then sends up to calls of the
// subnet4-get calls the read leaves to the round, as sendCalls does, and
// returns what the read found then.
func readSending(ctx context.Context, reader *subnetSourceReader, kea *subnetKea, cachedHash string, log *slog.Logger, calls int) sourceRead {
	before := len(kea.Calls())
	recorder := newOutcomeRecorder(kea, subnetCommands)
	read, err := reader.read(ctx, recorder, cachedHash, log)
	if err == nil {
		read, err = sendCalls(ctx, recorder, read, calls)
	}
	return sourceRead{sent: commandsAfter(kea, before), read: read, err: err}
}

// withoutTheHook makes kea list the commands of the Kea without the
// subnet_cmds hook.
func withoutTheHook(t *testing.T, kea *subnetKea) {
	t.Helper()
	kea.Replies[cmdListCommands] = keatest.Arguments(t, keatest.ListCommandsNoSubnetCmds321)
}

func TestEachWayOfReadingSendsItsOwnCommands(t *testing.T) {
	// The way list-commands allows decides what Kea is asked: subnet4-list
	// alone without user-context, subnet4-get for each subnet with it, and
	// config-get, Kea's whole configuration, secrets included, only without
	// the subnet_cmds hook. A read sent the wrong way either misses the
	// user-context asked for or asks Kea for its secrets for nothing. A read
	// with user-context leaves its subnet4-get calls to the round, which
	// sends them here.
	tests := []struct {
		name        string
		capture     string
		wantContext bool
		wantSent    []string
		wantHash    string
	}{
		{"subnet4-list", keatest.ListCommands321, false, []string{cmdListCommands, cmdSubnet4List}, ""},
		{"subnet4-list and subnet4-get", keatest.ListCommands321, true,
			[]string{cmdListCommands, cmdConfigHashGet, cmdSubnet4List, cmdSubnet4Get, cmdSubnet4Get, cmdSubnet4Get, cmdSubnet4Get},
			capturedConfigHash},
		{"config-get", keatest.ListCommandsNoSubnetCmds321, true, []string{cmdListCommands, cmdConfigHashGet, cmdConfigGet},
			capturedConfigHash},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[cmdListCommands] = keatest.Arguments(t, testCase.capture)
			reader := newSubnetSourceReader(testCase.wantContext)

			// Act
			done := readSending(t.Context(), reader, kea, "", logtest.QuietLogger, len(detailedSubnets))

			// Assert
			if !slices.Equal(done.sent, testCase.wantSent) {
				t.Errorf("sent %q, want %q", done.sent, testCase.wantSent)
			}
			if done.err != nil || done.read.state != subnetReadDone || done.read.hash != testCase.wantHash ||
				!slices.Equal(idsOf(done.read.subnets), []uint32{1, 2, 3, 4}) {
				t.Errorf("read = state %v, hash %q, subnets %v, %v; want done, %q, 1 to 4, nil",
					done.read.state, done.read.hash, idsOf(done.read.subnets), done.err, testCase.wantHash)
			}
		})
	}
}

func TestTheWayOfReadingIsLoggedWhenFirstChosen(t *testing.T) {
	// Whoever runs the exporter needs to know where identity comes from, and
	// config-get, which returns Kea's whole configuration, secrets included,
	// is a warning: loading the subnet_cmds hook avoids it.
	tests := []struct {
		name        string
		capture     string
		wantContext bool
		wantLevel   slog.Level
		wantMessage string
		wantSource  string
	}{
		{"subnet4-list", keatest.ListCommands321, false, slog.LevelInfo, "reading subnet identity", "subnet4-list"},
		{"subnet4-list and subnet4-get", keatest.ListCommands321, true, slog.LevelInfo, "reading subnet identity",
			"subnet4-list and subnet4-get"},
		{"config-get", keatest.ListCommandsNoSubnetCmds321, false, slog.LevelWarn,
			"reading subnet identity from Kea's whole configuration, secrets included; " +
				"load libdhcp_subnet_cmds.so in Kea to read only the subnets", "config-get"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[cmdListCommands] = keatest.Arguments(t, testCase.capture)
			reader := newSubnetSourceReader(testCase.wantContext)
			logger, records := logtest.CapturingLogger(slog.LevelDebug)

			// Act
			readThrough(t.Context(), reader, kea, "", logger)

			// Assert
			logged := records.All()
			if len(logged) != 1 {
				t.Fatalf("logged %d records, want 1", len(logged))
			}
			if record := logged[0]; record.Level != testCase.wantLevel || record.Message != testCase.wantMessage ||
				record.Attrs["source"].String() != testCase.wantSource || len(record.Attrs) != 1 {
				t.Errorf("logged %v %q %v; want %v %q with source %q alone",
					record.Level, record.Message, record.Attrs, testCase.wantLevel, testCase.wantMessage, testCase.wantSource)
			}
		})
	}
}

func TestTheSameWayOfReadingIsNotLoggedAgain(t *testing.T) {
	// The way is logged when it changes, not every read: a line per
	// interval saying nothing new would bury the one that does.

	// Arrange
	kea := newSubnetKea(t)
	reader := newSubnetSourceReader(false)
	logger, records := logtest.CapturingLogger(slog.LevelDebug)
	readThrough(t.Context(), reader, kea, "", logger)

	// Act
	done := readThrough(t.Context(), reader, kea, "", logger)

	// Assert
	if want := []string{cmdListCommands, cmdSubnet4List}; !slices.Equal(done.sent, want) || len(records.All()) != 1 {
		t.Errorf("a second read sent %q and left %d records; want %q and the first choice's record alone",
			done.sent, len(records.All()), want)
	}
}

func TestAChangeOfTheWayOfReadingIsLoggedAsTheNewWay(t *testing.T) {
	// A Kea restarted without the subnet_cmds hook moves the export to
	// config-get, secrets included, which warrants the warning again; one
	// restarted with the hook moves it back, which is said too.
	tests := []struct {
		name       string
		before     string
		after      string
		wantLevel  slog.Level
		wantSource string
	}{
		{"the hook unloaded", keatest.ListCommands321, keatest.ListCommandsNoSubnetCmds321, slog.LevelWarn, "config-get"},
		{"the hook loaded", keatest.ListCommandsNoSubnetCmds321, keatest.ListCommands321, slog.LevelInfo, "subnet4-list"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			kea := newSubnetKea(t)
			kea.Replies[cmdListCommands] = keatest.Arguments(t, testCase.before)
			reader := newSubnetSourceReader(false)
			logger, records := logtest.CapturingLogger(slog.LevelDebug)
			readThrough(t.Context(), reader, kea, "", logger)
			kea.Replies[cmdListCommands] = keatest.Arguments(t, testCase.after)

			// Act
			readThrough(t.Context(), reader, kea, "", logger)

			// Assert
			logged := records.All()
			if len(logged) != 2 {
				t.Fatalf("logged %d records, want 2", len(logged))
			}
			if record := logged[1]; record.Level != testCase.wantLevel || record.Attrs["source"].String() != testCase.wantSource {
				t.Errorf("logged %v with source %q after the change, want %v with %q",
					record.Level, record.Attrs["source"].String(), testCase.wantLevel, testCase.wantSource)
			}
		})
	}
}

func TestAFailedListCommandsLeavesTheReadUnderWayWhereItStopped(t *testing.T) {
	// A read that cannot learn what Kea offers sends nothing more, and the
	// detail read under way, which a round left after two of its subnet4-get
	// calls, is kept: the next read, the hook still offered, goes on at the
	// subnet it stopped at rather than ask again for every subnet already
	// read.

	// Arrange
	kea := newSubnetKea(t)
	reader := newSubnetSourceReader(true)
	cutShort := readSending(t.Context(), reader, kea, "", logtest.QuietLogger, 2)
	refusal := errors.New("refused")
	kea.Errs = map[string]error{cmdListCommands: refusal}
	failed := readThrough(t.Context(), reader, kea, "", logtest.QuietLogger)
	kea.Errs = nil
	askedBefore := len(detailIDs(t, kea))

	// Act
	next := readSending(t.Context(), reader, kea, "", logtest.QuietLogger, len(detailedSubnets))

	// Assert
	if cutShort.err != nil || cutShort.read.state != subnetReadPending || !slices.Equal(detailIDs(t, kea)[:askedBefore], []uint32{1, 2}) {
		t.Errorf("the read cut short asked for %v and read state %v, %v; want 1, 2, pending, nil",
			detailIDs(t, kea)[:askedBefore], cutShort.read.state, cutShort.err)
	}
	if !errors.Is(failed.err, refusal) || !slices.Equal(failed.sent, []string{cmdListCommands}) {
		t.Errorf("the failed read sent %q and ended with %v; want list-commands alone, refused", failed.sent, failed.err)
	}
	want := []string{cmdListCommands, cmdSubnet4Get, cmdSubnet4Get}
	if ids := detailIDs(t, kea)[askedBefore:]; next.err != nil || !slices.Equal(next.sent, want) || !slices.Equal(ids, []uint32{3, 4}) ||
		next.read.state != subnetReadDone {
		t.Errorf("the next read sent %q asking for %v and read state %v, %v; want %q asking for 3, 4, done, nil",
			next.sent, ids, next.read.state, next.err, want)
	}
}

func TestAChangeOfTheWayOfReadingDropsTheDetailReadUnderWay(t *testing.T) {
	// A detail read under way belongs to the configuration and hooks it
	// began on; once Kea stops offering subnet4-get it is dropped, so a
	// later return of the hook starts from the hash rather than finishing a
	// read of a configuration that may be long gone. The read put under way
	// is left by its round after two of its subnet4-get calls.

	// Arrange
	kea := newSubnetKea(t)
	reader := newSubnetSourceReader(true)
	cutShort := readSending(t.Context(), reader, kea, "", logtest.QuietLogger, 2)
	withoutTheHook(t, kea)
	viaConfig := readThrough(t.Context(), reader, kea, "", logtest.QuietLogger)
	kea.Replies[cmdListCommands] = keatest.Arguments(t, keatest.ListCommands321)

	// Act
	back := readThrough(t.Context(), reader, kea, capturedConfigHash, logtest.QuietLogger)

	// Assert
	if cutShort.err != nil || cutShort.read.state != subnetReadPending {
		t.Errorf("the read cut short read state %v, %v; want pending, nil", cutShort.read.state, cutShort.err)
	}
	if want := []string{cmdListCommands, cmdConfigHashGet, cmdConfigGet}; viaConfig.err != nil || !slices.Equal(viaConfig.sent, want) {
		t.Errorf("the read without the hook sent %q, %v; want %q, nil", viaConfig.sent, viaConfig.err, want)
	}
	if want := []string{cmdListCommands, cmdConfigHashGet}; back.err != nil || !slices.Equal(back.sent, want) ||
		back.read.state != subnetReadUnchanged {
		t.Errorf("the read with the hook back sent %q and read state %v, %v; want %q, unchanged, nil",
			back.sent, back.read.state, back.err, want)
	}
}
