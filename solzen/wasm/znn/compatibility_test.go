package znn

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/zenon-network/go-zenon/common/types"
)

// Build expected words independently of the SDK. The selectors also appear
// in Ferry's wasm/znn/htlcabi_test.go. All data below is synthetic.
func abiWord(n uint64) []byte {
	word := make([]byte, 32)
	binary.BigEndian.PutUint64(word[24:], n)
	return word
}

func TestHTLCWireCompatibility(t *testing.T) {
	var receiver types.Address
	receiver[1], receiver[len(receiver)-1] = 1, 7
	const expiry = 1_800_000_000
	lock := bytes.Repeat([]byte{0xa5}, 32)
	var id types.Hash
	id[0], id[31] = 2, 9
	payload := bytes.Repeat([]byte{0x5a}, 32)

	create, err := PackCreate(receiver, expiry, HashTypeSHA256, PreimageSize, lock)
	if err != nil {
		t.Fatal(err)
	}
	expected := bytes.Join([][]byte{
		{0x5c, 0x7e, 0x71, 0x10},
		append(make([]byte, 12), receiver[:]...),
		abiWord(expiry), abiWord(1), abiWord(32), abiWord(160),
		abiWord(32), lock,
	}, nil)
	if !bytes.Equal(create, expected) {
		t.Fatal("Create encoding changed")
	}
	p, ok := decodeCreate(expected)
	if !ok || p.HashLocked != receiver || p.ExpirationTime != expiry ||
		p.HashType != 1 || p.KeyMaxSize != 32 || !bytes.Equal(p.HashLock, lock) {
		t.Fatal("Create fields changed")
	}

	unlock, err := PackUnlock(id, payload)
	if err != nil {
		t.Fatal(err)
	}
	expected = bytes.Join([][]byte{
		{0xd3, 0x37, 0x91, 0xd3}, id[:], abiWord(64), abiWord(32), payload,
	}, nil)
	if !bytes.Equal(unlock, expected) {
		t.Fatal("Unlock encoding changed")
	}
	gotID, gotPayload, ok := decodeUnlock(expected)
	if !ok || gotID != id || !bytes.Equal(gotPayload, payload) {
		t.Fatal("Unlock fields changed")
	}

	reclaim, err := PackReclaim(id)
	if err != nil {
		t.Fatal(err)
	}
	expected = append([]byte{0x7e, 0x00, 0x3c, 0x8d}, id[:]...)
	if !bytes.Equal(reclaim, expected) {
		t.Fatal("Reclaim encoding changed")
	}
	if got, ok := decodeReclaim(expected); !ok || got != id {
		t.Fatal("Reclaim ID changed")
	}

	// A real call for one method must never be read as a different method.
	if _, ok := decodeCreate(unlock); ok {
		t.Fatal("Unlock decoded as Create")
	}
	if _, _, ok := decodeUnlock(reclaim); ok {
		t.Fatal("Reclaim decoded as Unlock")
	}
	if _, ok := decodeReclaim(create); ok {
		t.Fatal("Create decoded as Reclaim")
	}
}

func TestHTLCDynamicBytesCompatibility(t *testing.T) {
	var id types.Hash
	id[0] = 1
	for _, size := range []int{1, 2, 31, 32} {
		value := bytes.Repeat([]byte{0x3c}, size)
		data, err := PackUnlock(id, value)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) != 132 || !bytes.Equal(data[68:100], abiWord(uint64(size))) ||
			!bytes.Equal(data[100:100+size], value) || !bytes.Equal(data[100+size:], make([]byte, 32-size)) {
			t.Fatalf("unexpected length or padding for %d bytes", size)
		}
		gotID, got, ok := decodeUnlock(data)
		if !ok || gotID != id || !bytes.Equal(got, value) {
			t.Fatalf("Unlock round trip failed for %d bytes", size)
		}
	}
}

func TestZenonRPCTypeCompatibility(t *testing.T) {
	var addr types.Address
	addr[2], addr[len(addr)-1] = 1, 2
	if parsed, err := types.ParseAddress(addr.String()); err != nil || parsed != addr {
		t.Fatal("address text failed to round trip")
	}
	for text, want := range map[string]types.ZenonTokenStandard{
		ZnnTokenStandard: types.ZnnTokenStandard,
		QsrTokenStandard: types.QsrTokenStandard,
	} {
		token, err := types.ParseZTS(text)
		if err != nil || token != want || token.String() != text {
			t.Fatal("native token standard changed")
		}
	}

	var h types.Hash
	h[0], h[len(h)-1] = 4, 8
	const height = 0x0102030405060708
	hh := types.HashHeight{Hash: h, Height: height}
	if !bytes.Equal(hh.Bytes(), append(h[:], 1, 2, 3, 4, 5, 6, 7, 8)) {
		t.Fatal("momentum hash or height encoding changed")
	}
	wire := `{"address":"` + addr.String() + `","hash":"` + h.String() +
		`","momentumAcknowledged":{"hash":"` + h.String() + `","height":72623859790382856}}`
	var block AccountBlock
	if err := json.Unmarshal([]byte(wire), &block); err != nil {
		t.Fatal(err)
	}
	if block.Address != addr || block.Hash != h || block.MomentumAcknowledged != hh {
		t.Fatal("account block JSON changed")
	}
}
