package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/cosmos/cosmos-sdk/client"
)

// Regression: PrintObjectLegacy (amino) failed on map[string]interface{} with
// "Unregistered interface interface {}", so --print-only and the send path printed nothing.
func TestPrintJSONMap(t *testing.T) {
	var buf bytes.Buffer
	ctx := client.Context{}.WithOutput(&buf).WithOutputFormat("json")
	if err := printJSON(ctx, map[string]interface{}{"method": "openEVMWindowCapped", "nonce": uint64(3), "calldata": "0x5ce566e0"}); err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &m); err != nil || m["method"] != "openEVMWindowCapped" {
		t.Fatalf("bad output %q err %v", buf.String(), err)
	}
}
