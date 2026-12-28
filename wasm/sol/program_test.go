package sol

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestProgramSnapshot(t *testing.T) {
	id, genesis, other := Pubkey{11}, Pubkey{22}, Pubkey{33}
	loader, _ := ParsePubkey(loaderUpgradeable)
	dataID, _, err := FindProgramAddress([][]byte{id[:]}, loader)
	if err != nil {
		t.Fatal(err)
	}
	elf := []byte("\x7fELFtest\x00\x00")
	wantDigest := fmt.Sprintf("%x", sha256.Sum256(elf))
	for _, test := range []string{
		"none", "some", "some-default", "legacy", "padding",
		"missing-program", "missing-data", "same-id", "bad-loader", "wrong-owner", "program-flag", "data-flag", "absent-flag", "swapped",
		"stub-length", "stub-tag", "stub-address", "header-length", "option", "future", "bad-tag", "no-code", "no-elf",
		"bad-size", "bad-data", "wrong-encoding", "missing-encoding", "missing-slot", "missing-entry", "moved", "no-genesis", "default-genesis", "bad-id", "bad-version", "rpc-error", "bad-after",
	} {
		t.Run(test, func(t *testing.T) {
			stub := append([]byte{2, 0, 0, 0}, dataID[:]...)
			data := append(make([]byte, 45), elf...)
			data[0] = 3
			binary.LittleEndian.PutUint64(data[4:12], 8)
			copy(data[13:45], other[:]) // ignored for None
			switch test {
			case "some":
				data[12] = 1
			case "some-default":
				data[12] = 1
				clear(data[13:45])
			case "legacy":
				stub = elf
			case "padding":
				data = append(data, 0)
			case "stub-length":
				stub = append(stub, 0)
			case "stub-tag":
				stub[0] = 1
			case "stub-address":
				stub[4] ^= 1
			case "header-length":
				data = data[:13]
			case "option":
				data[12] = 2
			case "future":
				data[4] = 10
			case "bad-tag":
				data[0] = 1
			case "no-code":
				data = data[:45]
			case "no-elf":
				data[45] = 0
			}
			account := func(raw []byte, executable bool) map[string]any {
				return map[string]any{"owner": loaderUpgradeable, "executable": executable, "space": len(raw), "data": []string{base64.StdEncoding.EncodeToString(raw), "base64"}}
			}
			prog, pd := account(stub, true), account(data, false)
			values := []any{prog, pd}
			ctx := map[string]any{"slot": 9}
			switch test {
			case "legacy":
				prog["owner"] = loaderV2
				values[1] = nil
			case "missing-program":
				values[0] = nil
			case "missing-data":
				values[1] = nil
			case "same-id":
				values[1] = prog
			case "bad-loader":
				prog["owner"] = other
			case "wrong-owner":
				pd["owner"] = loaderV2
			case "program-flag":
				prog["executable"] = false
			case "data-flag":
				pd["executable"] = true
			case "absent-flag":
				delete(pd, "executable")
			case "swapped":
				values[0], values[1] = values[1], values[0]
			case "bad-size":
				pd["space"] = 1
			case "bad-data":
				pd["data"] = []string{"%%%", "base64"}
			case "wrong-encoding":
				prog["data"].([]string)[1] = "base58"
			case "missing-encoding":
				prog["data"] = prog["data"].([]string)[:1]
			case "missing-slot":
				delete(ctx, "slot")
			case "missing-entry":
				values = values[:1]
			}
			var methods []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req rpcRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				methods = append(methods, req.Method)
				out := map[string]any{"id": 1, "jsonrpc": "2.0"}
				switch req.Method {
				case "getGenesisHash":
					out["result"] = genesis
					if test == "moved" && len(methods) > 1 {
						out["result"] = other
					}
					if test == "no-genesis" {
						out["result"] = "abc"
					}
					if test == "default-genesis" {
						out["result"] = Pubkey{}
					}
					if test == "bad-after" && len(methods) > 1 {
						out["result"] = nil
					}
				case "getMultipleAccounts":
					want := []any{[]any{id.String(), dataID.String()}, map[string]any{"encoding": "base64", "commitment": "finalized"}}
					if !reflect.DeepEqual(req.Params, want) {
						t.Error("unexpected address or commitment")
					}
					out["result"] = map[string]any{"context": ctx, "value": values}
					if test == "bad-id" {
						out["id"] = 2
					}
					if test == "bad-version" {
						out["jsonrpc"] = "1.0"
					}
					if test == "rpc-error" {
						out["error"] = map[string]any{"code": -1, "message": "sensitive-node-error"}
					}
				default:
					t.Error("unexpected RPC")
				}
				if err := json.NewEncoder(w).Encode(out); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			info, err := New(server.URL).InspectProgram(context.Background(), id.String())
			server.Close()
			switch test {
			case "none", "some", "some-default", "legacy", "padding":
				if err != nil {
					t.Fatal(err)
				}
			default:
				if err == nil || info != nil || strings.Contains(err.Error(), "sensitive-node-error") {
					t.Fatalf("expected a safe failure, got %v", err)
				}
				return
			}
			if strings.Join(methods, ",") != "getGenesisHash,getMultipleAccounts,getGenesisHash" || !info.OK || !info.Executable || info.Address != id.String() || info.Genesis != genesis.String() || info.Slot != 9 || info.CodeMatches || info.ReferenceSHA256 != ReferenceSHA256 {
				t.Fatal("incorrect snapshot")
			}
			if test != "legacy" && (info.ProgramData != dataID.String() || info.DeploymentSlot != 8) {
				t.Fatal("incorrect deployment metadata")
			}
			if test == "padding" {
				if info.CodeSHA256 == wantDigest || info.CodeBytes != len(elf)+1 {
					t.Fatal("ignored allocated bytes")
				}
			} else if info.CodeSHA256 != wantDigest || info.CodeBytes != len(elf) {
				t.Fatal("wrong code range")
			}
			authority := map[string]string{"some": other.String(), "some-default": (Pubkey{}).String()}[test]
			if info.Authority != authority || info.Upgradeable != (authority != "") {
				t.Fatal("incorrect authority")
			}
			if info.CheckDeployment(id.String(), genesis.String(), ReferenceSHA256) == nil || info.CheckDeployment(id.String(), genesis.String(), info.CodeSHA256) == nil {
				t.Fatal("accepted unpinned code")
			}
			// Simulate a matching build independently of the parsing fixtures.
			info.CodeSHA256 = ReferenceSHA256
			info.CodeMatches = true
			if (info.CheckDeployment(id.String(), genesis.String(), ReferenceSHA256) == nil) != (test == "none" || test == "padding") {
				t.Fatal("incorrect authority or loader policy")
			}
		})
	}
}

func TestProgramPins(t *testing.T) {
	id, genesis := (Pubkey{1}).String(), (Pubkey{2}).String()
	p := &ProgramInfo{OK: true, Executable: true, Address: id, Genesis: genesis, Owner: loaderUpgradeable, ProgramData: (Pubkey{3}).String(), CodeSHA256: ReferenceSHA256}
	p.CompareBuild(id, "")
	if p.DeploymentStatus != "unbound" || p.ExpectedAddress != "" {
		t.Fatal("treated a default as an operator pin")
	}
	p.CompareBuild(id, genesis)
	if p.DeploymentStatus != "matched" || p.ExpectedAddress != id || p.ExpectedGenesis != genesis {
		t.Fatal("missing build identity")
	}
	for _, pins := range [][3]string{{genesis, genesis, ReferenceSHA256}, {id, id, ReferenceSHA256}, {"", genesis, ReferenceSHA256}, {id, "", ReferenceSHA256}, {id, genesis, ""}, {id, genesis, strings.Repeat("0", 64)}} {
		if pins[1] != "" && pins[2] == ReferenceSHA256 {
			p.CompareBuild(pins[0], pins[1])
			if p.DeploymentStatus != "rejected" || p.DeploymentProblem == "" {
				t.Fatal("ignored pinned deployment mismatch")
			}
		}
		if p.CheckDeployment(pins[0], pins[1], pins[2]) == nil {
			t.Fatal("accepted a missing or mismatched pin")
		}
	}
	for _, bad := range []string{"", "garbage", (Pubkey{}).String(), " " + id, strings.Repeat("x", 45)} {
		if _, err := ParseProgramKey(bad); err == nil {
			t.Error("accepted invalid identifier")
		}
	}
}
