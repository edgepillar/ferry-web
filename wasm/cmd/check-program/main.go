// Command check-program checks a specific deployment without a wallet.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/zenon/ferry-web-v2/wasm/sol"
)

func run() error {
	rpc := os.Getenv("SOLANA_RPC_URL")
	id, genesis, digest := os.Getenv("EXPECTED_PROGRAM_ID"), os.Getenv("EXPECTED_GENESIS_HASH"), os.Getenv("EXPECTED_PROGRAM_SHA256")
	if rpc == "" || id == "" || genesis == "" || digest == "" {
		return fmt.Errorf("set SOLANA_RPC_URL, EXPECTED_PROGRAM_ID, EXPECTED_GENESIS_HASH and EXPECTED_PROGRAM_SHA256")
	}
	if _, err := sol.ParseProgramKey(genesis); err != nil || digest != sol.ReferenceSHA256 {
		return fmt.Errorf("expected a valid genesis hash and the reviewed build digest for this module")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	info, err := sol.New(rpc).InspectProgram(ctx, id)
	if err != nil {
		return err
	}
	info.CompareBuild(id, genesis)
	if err = json.NewEncoder(os.Stdout).Encode(info); err != nil {
		return err
	}
	return info.CheckDeployment(id, genesis, digest)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Program check failed:", err)
		os.Exit(1)
	}
}
