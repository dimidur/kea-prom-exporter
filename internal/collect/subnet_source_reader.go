package collect

// Reading subnet identity the way the commands Kea offers allow, and noting
// each change of way.
//
// One reason to change: how the way of reading subnet identity is chosen,
// followed and reported.

import (
	"context"
	"log/slog"
	"slices"
)

// subnetSourceReader reads Kea's subnet identity the way the commands Kea
// offers allow: it asks list-commands, chooses the way as
// chooseSubnetSource does, logs each change of way, and reads with that
// way's reader, a read under way going on until it ends or the way
// changes. Only one read may run at a time. Make one with
// newSubnetSourceReader; the zero value is not usable.
type subnetSourceReader struct {
	wantContext bool
	// source is the way identity was read last; none before the first
	// read.
	source subnetSource
	list   subnetListReader
	detail subnetDetailReader
	config subnetConfigReader
}

// newSubnetSourceReader returns the subnetSourceReader that reads
// user-context when wantContext is true, with no read under way.
func newSubnetSourceReader(wantContext bool) *subnetSourceReader {
	return &subnetSourceReader{wantContext: wantContext}
}

// read sends list-commands through recorder, then reads identity the way
// its reply allows, as subnetReader describes, logging to log a change of
// way.
func (s *subnetSourceReader) read(ctx context.Context, recorder *outcomeRecorder, cachedHash string, log *slog.Logger) (subnetRead, error) {
	listed, err := decode[[]string](ctx, recorder, cmdListCommands)
	if err != nil {
		return subnetRead{}, err
	}
	s.choose(chooseSubnetSource(listed, s.wantContext), log)
	return s.readerOf(s.source).read(ctx, recorder, cachedHash)
}

// choose makes source the way identity is read, logging to log when it is
// not the way it was read last: a warning when it is config-get, which
// returns Kea's whole configuration, secrets included. A read under way
// the other way is dropped.
func (s *subnetSourceReader) choose(source subnetSource, log *slog.Logger) {
	if source == s.source {
		return
	}
	s.detail.discard()
	s.source = source
	if source == subnetSourceConfig {
		log.Warn("reading subnet identity from Kea's whole configuration, secrets included; "+
			"load "+SubnetCommandsHook+" in Kea to read only the subnets",
			"source", source.String())
		return
	}
	log.Info("reading subnet identity", "source", source.String())
}

// commands are every command a read may send, each once: list-commands and
// those of every way possibleSubnetSources says it may choose.
func (s *subnetSourceReader) commands() []string {
	commands := []string{cmdListCommands}
	for _, source := range possibleSubnetSources(s.wantContext) {
		for _, command := range s.readerOf(source).commands() {
			if !slices.Contains(commands, command) {
				commands = append(commands, command)
			}
		}
	}
	return commands
}

// readerOf returns the reader of the way source reads identity.
func (s *subnetSourceReader) readerOf(source subnetSource) subnetReader {
	switch source {
	case subnetSourceList:
		return s.list
	case subnetSourceListAndDetail:
		return &s.detail
	default:
		// subnetSourceConfig, the only other way chooseSubnetSource
		// returns.
		return s.config
	}
}
