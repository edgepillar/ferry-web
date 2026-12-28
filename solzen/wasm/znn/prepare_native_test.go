//go:build !(js && wasm)

package znn

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zenon-network/go-zenon/common/types"
)

// Exercise only the unsigned block builder against a synthetic node.
func TestPreparePlasmaCompatibility(t *testing.T) {
	for _, tc := range plasmaQuotes {
		t.Run(tc.name, func(t *testing.T) {
			node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req rpcRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				var result string
				switch req.Method {
				case "ledger.getFrontierMomentum":
					result = `{"height":42,"chainIdentifier":3}`
				case "ledger.getFrontierAccountBlock":
					result = "null"
				case "embedded.plasma.getRequiredPoWForAccountBlock":
					result = tc.result
				default:
					t.Errorf("unexpected RPC %s", req.Method)
					return
				}
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":%s}`, result)
			}))
			defer node.Close()

			client := New(node.URL)
			for _, kind := range []uint64{BlockTypeUserSend, BlockTypeUserReceive} {
				op, err := client.Prepare(context.Background(), &Key{}, kind, types.Address{}, nil, "", nil, types.Hash{})
				if err != nil {
					t.Fatal(err)
				}
				want := tc.target
				if tc.difficulty > 0 {
					want = tc.available
				}
				if op.Block.FusedPlasma != want || op.Block.Difficulty != tc.difficulty ||
					op.Difficulty != tc.difficulty || op.ExpectedHashes != ExpectedHashes(tc.difficulty) {
					t.Errorf("block type %d: fused %d, block difficulty %d, quoted difficulty %d, expected hashes %d",
						kind, op.Block.FusedPlasma, op.Block.Difficulty, op.Difficulty, op.ExpectedHashes)
				}
			}
		})
	}
}
