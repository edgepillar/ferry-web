package main

import (
	"bytes"
	"context"
	"os/exec"
	"testing"
	"time"

	zt "github.com/zenon-network/go-zenon/common/types"
	"github.com/zenon/solzen/wasm/znn"
)

// Run only in the disconnected fixture, on the stock chain 69 devnet.
// The unsigned calls use synthetic arguments and are never submitted.
func TestQuoteTransition(t *testing.T) {
	const endpoint = "http://127.0.0.1:35997"
	ctx, cancel := context.WithTimeout(t.Context(), 14*time.Minute)
	defer cancel()
	client := znn.New(endpoint)
	tip := func() uint64 {
		m, err := client.FrontierMomentum(ctx)
		if err != nil || m.ChainIdentifier != 69 {
			t.Fatal("unexpected test chain")
		}
		return m.Height
	}
	if tip() >= 20 {
		t.Fatal("missed classic preview window")
	}
	key, err := znn.NewKey()
	if err != nil {
		t.Fatal("test account unavailable")
	}
	store := NewStore(NewMemoryBackend())
	if err := store.Put(&Swap{ID: "probe", ZnnSwapSeed: key.SeedHex()}); err != nil {
		t.Fatal("test record unavailable")
	}
	manager := NewManager(store)
	manager.SetConfig(Config{ZenonURL: endpoint})
	preview := func(work uint64) {
		p, err := manager.ZenonCostOf(ctx, "probe", "znn.unlock")
		if err != nil || p.Address != key.Address.String() || p.Blocks != 1 ||
			p.NeedsWork != (work != 0) || p.Difficulty != work || p.ExpectedHashes != work {
			t.Fatal("incorrect preview")
		}
		t.Logf("preview work=%d", work)
	}
	prepare := func(work, fused uint64) {
		op, err := client.PrepareUnlockHtlc(ctx, key, zt.Hash{1}, bytes.Repeat([]byte{2}, znn.PreimageSize))
		if err != nil || op.Block.Address != key.Address || op.Block.ChainIdentifier != 69 ||
			op.NeedsWork() != (work != 0) || op.ExpectedHashes != work || op.Difficulty != work ||
			op.Block.Difficulty != work || op.Block.FusedPlasma != fused {
			t.Fatal("incorrect preparation")
		}
		t.Logf("prepared work=%d fused=%d", work, fused)
	}

	preview(110_250_000)
	for tip() < 32 {
		select {
		case <-ctx.Done():
			t.Fatal("activation timeout")
		case <-time.After(2 * time.Second):
		}
	}
	prepare(123_306_000, 0)
	preview(123_306_000)

	cmd := exec.CommandContext(ctx, "./devnet-wallet", "fuse", "-url", endpoint,
		"-index", "1", "-to", key.Address.String(), "-amount", "60")
	out, err := cmd.Output()
	if err != nil || !bytes.Contains(out, []byte("confirmed=true")) {
		t.Fatal("test fusion was not confirmed")
	}
	prepare(0, 82_204)
	preview(0)
}
