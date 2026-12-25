package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Fixtures the subnet export tests share: the commands a subnet scrape may
// send, a Kea that answers them from the captures, and subnet identity as
// plain values to compare.

// subnetCommands are every command a read of subnet identity may send, as a
// recorder of a test's reads declares them: those of a read of user-context,
// which may take every way.
var subnetCommands = newSubnetSourceReader(true).commands()

// otherConfigHash is the hash of a configuration other than the captured
// one.
const otherConfigHash = "0000000000000000000000000000000000000000000000000000000000000000"

// subnetKea is a Caller that answers subnet4-get by the subnet its "id"
// argument names, from the captures: 1 with its user-context, 2 without one,
// 3 in the shared network, 4, the other subnet of the network, as subnet4-get
// answers 3 with the ID and prefix subnet4-list lists for 4 and no
// user-context, and any other ID as Kea answers an ID it does not have, with
// no arguments. Every other command it answers as its
// pagingKea does, list-commands, subnet4-list, config-hash-get and config-get
// with the captures of the Kea with the subnet_cmds hook. Its Kea records
// every call, subnet4-get's included, and an error set in its Kea's Errs
// fails that command whatever the ID. It panics on a call past its cap,
// subnetKeaCalls unless allowCalls set another, so a read that never stops
// fails its test rather than run until the test's timeout. Safe for
// concurrent use.
type subnetKea struct {
	*pagingKea

	mu      sync.Mutex
	details map[uint32]json.RawMessage
	refused map[uint32]error
	calls   int
	callCap int
}

// subnetKeaCalls is more calls than any test of the captured subnets sends
// to one subnetKea, over all its rounds.
const subnetKeaCalls = 200

// newSubnetKea returns the subnetKea that answers as a healthy Kea with the
// subnet_cmds hook does, and pages through leases at addresses as
// newPagingKea does.
func newSubnetKea(t testing.TB, addresses ...string) *subnetKea {
	t.Helper()
	paging := newPagingKea(t, addresses...)
	for command, capture := range map[string]string{
		cmdListCommands:  keatest.ListCommands321,
		cmdSubnet4List:   keatest.Subnet4List321,
		cmdConfigHashGet: keatest.ConfigHashGet321,
		cmdConfigGet:     keatest.ConfigGet321,
	} {
		paging.Replies[command] = keatest.Arguments(t, capture)
	}
	// Answered by ID in Call; this only lets its Kea pass the command on.
	paging.Replies[cmdSubnet4Get] = json.RawMessage(`{}`)
	return &subnetKea{
		pagingKea: paging,
		details: map[uint32]json.RawMessage{
			1: keatest.Arguments(t, keatest.Subnet4Get321),
			2: keatest.Arguments(t, keatest.Subnet4GetNoContext321),
			3: keatest.Arguments(t, keatest.Subnet4GetInNetwork321),
			4: keatest.DerivedArguments(t, keatest.Subnet4GetInNetwork321, func(arguments map[string]any) {
				subnet := arguments["subnet4"].([]any)[0].(map[string]any)
				subnet["id"] = json.Number("4")
				subnet["subnet"] = "203.0.113.64/26"
				subnet["pools"] = []any{map[string]any{"option-data": []any{}, "pool": "203.0.113.70-203.0.113.80"}}
				delete(subnet, "user-context")
			}),
		},
		refused: map[uint32]error{},
		callCap: subnetKeaCalls,
	}
}

// allowCalls makes limit the calls the Kea answers before it panics.
func (k *subnetKea) allowCalls(limit int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.callCap = limit
}

// answer makes reply the answer to subnet4-get of the subnet id.
func (k *subnetKea) answer(id uint32, reply json.RawMessage) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.details[id] = reply
}

// refuse makes subnet4-get of the subnet id fail with err, or answer again
// while err is nil.
func (k *subnetKea) refuse(id uint32, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.refused[id] = err
}

// Call answers subnet4-get with the subnet its arguments name, once its
// pagingKea has recorded the call and not failed it, and any other command
// as its pagingKea does. It panics on a call past the Kea's cap.
func (k *subnetKea) Call(ctx context.Context, command string, arguments json.RawMessage) (json.RawMessage, error) {
	k.mu.Lock()
	k.calls++
	over := k.calls > k.callCap
	k.mu.Unlock()
	if over {
		panic(fmt.Sprintf("the fake Kea was sent %s past its cap of %d calls: a read did not stop", command, k.callCap))
	}
	reply, err := k.pagingKea.Call(ctx, command, arguments)
	if err != nil || command != cmdSubnet4Get {
		return reply, err
	}
	var query struct {
		ID uint32 `json:"id"`
	}
	if err := json.Unmarshal(arguments, &query); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.refused[query.ID]; err != nil {
		return nil, err
	}
	return k.details[query.ID], nil
}

// deadlineAfter returns a context of t's whose deadline is after from now,
// cancelled when t ends.
func deadlineAfter(t *testing.T, after time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(after))
	t.Cleanup(cancel)
	return ctx
}

// setHash makes config-hash-get answer with hash, as Kea does once its
// configuration changed.
func (k *subnetKea) setHash(t testing.TB, hash string) {
	t.Helper()
	k.Replies[cmdConfigHashGet] = keatest.DerivedArguments(t, keatest.ConfigHashGet321, func(arguments map[string]any) {
		arguments["hash"] = hash
	})
}

// detailIDs returns the ID each subnet4-get kea received asked for, in
// order, failing the test if one cannot be decoded.
func detailIDs(t testing.TB, kea *subnetKea) []uint32 {
	t.Helper()
	var ids []uint32
	for _, call := range kea.Calls() {
		if call.Command != cmdSubnet4Get {
			continue
		}
		var query struct {
			ID uint32 `json:"id"`
		}
		if err := json.Unmarshal(call.Arguments, &query); err != nil {
			t.Fatalf("decode the arguments of subnet4-get: %v", err)
		}
		ids = append(ids, query.ID)
	}
	return ids
}

// sendCalls sends through recorder under ctx, one at a time with their
// sendNext, up to calls of the calls read has left, while one is left, and
// returns the read as it then stands, with the error of a call that failed.
func sendCalls(ctx context.Context, recorder *outcomeRecorder, read subnetRead, calls int) (subnetRead, error) {
	for sent := 0; sent < calls && read.calls != nil; sent++ {
		next, err := read.calls.sendNext(ctx, recorder)
		if err != nil {
			return next, err
		}
		read = next
	}
	return read, nil
}

// subnetView is a subnet's identity as plain values: its ID, its prefix as
// text, its shared network and its user-context decoded as decodedContext
// decodes it.
type subnetView struct {
	id      uint32
	prefix  string
	network string
	context map[string]any
}

// viewsOf returns each of subnets as a subnetView, in order.
func viewsOf(t *testing.T, subnets []subnetIdentity) []subnetView {
	t.Helper()
	views := make([]subnetView, 0, len(subnets))
	for _, subnet := range subnets {
		views = append(views, subnetView{subnet.id, subnet.prefix.String(), subnet.network, decodedContext(t, subnet.context)})
	}
	return views
}

// idsOf returns the ID of each of subnets, in order.
func idsOf(subnets []subnetIdentity) []uint32 {
	ids := make([]uint32, 0, len(subnets))
	for _, subnet := range subnets {
		ids = append(ids, subnet.id)
	}
	return ids
}
