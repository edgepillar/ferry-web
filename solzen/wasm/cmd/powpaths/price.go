package main

import (
	"context"
	"fmt"
	"math/big"

	"github.com/zenon/solzen/wasm/znn"
)

type frontier struct {
	Hash            string `json:"hash"`
	Version         uint64 `json:"version"`
	NextFusionPrice uint64 `json:"nextFusionPrice"`
	NextWorkPrice   uint64 `json:"nextWorkPrice"`
}

// A quote and the prices used to check it must refer to the same momentum.
func stableQuote(ctx context.Context, url string, quote func() *znn.RequiredPoW) (*znn.RequiredPoW, frontier, error) {
	for i := 0; i < 3; i++ {
		var first, last frontier
		if err := rpc(ctx, url, &first, "ledger.getFrontierMomentum"); err != nil {
			return nil, frontier{}, err
		}
		q := quote()
		if err := rpc(ctx, url, &last, "ledger.getFrontierMomentum"); err != nil {
			return nil, frontier{}, err
		}
		if first.Hash != "" && first == last {
			return q, first, nil
		}
	}
	return nil, frontier{}, fmt.Errorf("could not obtain a stable pricing frontier")
}

// Independently check the unfused devnet quote against the HTLC withdrawal
// tier, byte tariff and price scale in go-zenon's vm and dp packages.
func unlockCost(p frontier, size int) (znn.RequiredPoW, error) {
	const tier, selector, perByte = 73_500, 4, 68
	const scale, difficulty = 1000, 1500
	if size != 132 {
		return znn.RequiredPoW{}, fmt.Errorf("unexpected unlock size %d", size)
	}
	base := uint64(tier)
	if p.Version < 2 {
		p.NextFusionPrice, p.NextWorkPrice = scale, scale
	} else {
		base += uint64(size-selector) * perByte
	}
	if p.NextFusionPrice < scale || p.NextWorkPrice < scale {
		return znn.RequiredPoW{}, fmt.Errorf("invalid frontier prices")
	}
	ceil := func(price uint64) *big.Int {
		v := new(big.Int).Mul(new(big.Int).SetUint64(base), new(big.Int).SetUint64(price))
		v.Add(v, big.NewInt(scale-1))
		return v.Div(v, big.NewInt(scale))
	}
	target, work := ceil(p.NextFusionPrice), ceil(p.NextWorkPrice)
	work.Mul(work, big.NewInt(difficulty))
	if !target.IsUint64() || !work.IsUint64() {
		return znn.RequiredPoW{}, fmt.Errorf("unlock quote out of range")
	}
	return znn.RequiredPoW{
		BasePlasma: base, RequiredFusedPlasma: target.Uint64(), RequiredDifficulty: work.Uint64(),
	}, nil
}
