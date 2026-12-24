package collect

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/dimidur/kea-prom-exporter/internal/kea/keatest"
)

// Tests for subnet_identity.go: what identifies a subnet in any of Kea's
// replies.

// decodedContext returns context, a user-context as read, with each value
// decoded, numbers as json.Number, or nil when context is; failing the test
// if a value cannot be decoded.
func decodedContext(t *testing.T, context map[string]json.RawMessage) map[string]any {
	t.Helper()
	if context == nil {
		return nil
	}
	decoded := map[string]any{}
	for key, raw := range context {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			t.Fatalf("decode %s: %v", key, err)
		}
		decoded[key] = value
	}
	return decoded
}

// errorOf returns the error decode fails its arguments with, whatever it
// decodes them to.
func errorOf[Decoded any](decode func(json.RawMessage) (Decoded, error)) func(json.RawMessage) error {
	return func(arguments json.RawMessage) error {
		_, err := decode(arguments)
		return err
	}
}

// readDetailError returns the error readSubnetDetail fails arguments with.
func readDetailError(arguments json.RawMessage) error {
	_, _, err := readSubnetDetail(arguments)
	return err
}

// dropFromFirstSubnet returns the edit that deletes field from the first
// subnet of the list at subnets, a path of keys from the arguments down to
// that list.
func dropFromFirstSubnet(field string, subnets ...string) func(arguments map[string]any) {
	return func(arguments map[string]any) {
		var node any = arguments
		for _, key := range subnets {
			switch level := node.(type) {
			case map[string]any:
				node = level[key]
			case []any:
				node = level[0].(map[string]any)[key]
			}
		}
		delete(node.([]any)[0].(map[string]any), field)
	}
}

func TestASubnetWithoutItsIDOrPrefixFailsTheReplyItIsIn(t *testing.T) {
	// A subnet without its ID or prefix cannot be told from another, so
	// whichever reply it comes in, the reply fails rather than export an
	// identity that is wrong or that two subnets share.
	tests := []struct {
		name    string
		decode  func(json.RawMessage) error
		capture string
		edit    func(arguments map[string]any)
	}{
		{"subnet4-list, no ID", errorOf(decodeSubnetList), keatest.Subnet4List321, dropFromFirstSubnet("id", "subnets")},
		{"subnet4-list, no prefix", errorOf(decodeSubnetList), keatest.Subnet4List321, dropFromFirstSubnet("subnet", "subnets")},
		{"subnet4-get, no ID", readDetailError, keatest.Subnet4Get321, dropFromFirstSubnet("id", "subnet4")},
		{"subnet4-get, no prefix", readDetailError, keatest.Subnet4Get321, dropFromFirstSubnet("subnet", "subnet4")},
		{"config-get, no ID outside a shared network", errorOf(decodeConfigSubnets), keatest.ConfigGet321,
			dropFromFirstSubnet("id", "Dhcp4", "subnet4")},
		{"config-get, no ID in a shared network", errorOf(decodeConfigSubnets), keatest.ConfigGet321,
			dropFromFirstSubnet("id", "Dhcp4", "shared-networks", "subnet4")},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			reply := keatest.DerivedArguments(t, testCase.capture, testCase.edit)

			// Act
			err := testCase.decode(reply)

			// Assert
			if !errors.Is(err, errSubnetWithoutIdentity) {
				t.Errorf("decoding failed with %v, want errSubnetWithoutIdentity", err)
			}
		})
	}
}
