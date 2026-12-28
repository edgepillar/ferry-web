package sol

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
)

// ProgramInfo describes a finalized RPC observation. OK means the accounts
// could be decoded. It does not attest to a release or a trusted RPC node.
type ProgramInfo struct {
	ExpectedAddress   string `json:"expectedAddress,omitempty"`
	ExpectedGenesis   string `json:"expectedGenesis,omitempty"`
	DeploymentStatus  string `json:"deploymentStatus"`
	DeploymentProblem string `json:"deploymentProblem,omitempty"`
	OK                bool   `json:"ok"`
	Address           string `json:"address"`
	Genesis           string `json:"genesis"`
	Owner             string `json:"owner"`
	Executable        bool   `json:"executable"`
	Slot              uint64 `json:"slot"`
	ProgramData       string `json:"programData,omitempty"`
	DeploymentSlot    uint64 `json:"deploymentSlot"`
	Upgradeable       bool   `json:"upgradeable"`
	Authority         string `json:"authority"`
	CodeBytes         int    `json:"codeBytes"`
	CodeSHA256        string `json:"codeSha256"`
	ReferenceSHA256   string `json:"referenceSha256"`
	CodeMatches       bool   `json:"codeMatches"`
}

type programAccount struct {
	Owner      string   `json:"owner"`
	Executable *bool    `json:"executable"`
	Data       []string `json:"data"`
	Space      *uint64  `json:"space"`
}

func (a *programAccount) decode(executable bool) ([]byte, error) {
	if a == nil || a.Executable == nil || *a.Executable != executable {
		return nil, fmt.Errorf("missing account or unexpected executable flag")
	}
	if len(a.Data) != 2 || a.Data[1] != "base64" {
		return nil, fmt.Errorf("expected base64 account data")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(a.Data[0])
	if err != nil || base64.StdEncoding.EncodeToString(raw) != a.Data[0] || (a.Space != nil && *a.Space != uint64(len(raw))) {
		return nil, fmt.Errorf("invalid account bytes or space")
	}
	return raw, nil
}

type programSnapshot struct {
	Context struct {
		Slot *uint64 `json:"slot"`
	} `json:"context"`
	Value []*programAccount `json:"value"`
}

// ParseProgramKey accepts only canonical, non-default 32-byte identifiers.
func ParseProgramKey(s string) (Pubkey, error) {
	if len(s) >= 32 && len(s) <= 44 {
		if p, err := ParsePubkey(s); err == nil && !p.IsZero() && p.String() == s {
			return p, nil
		}
	}
	return Pubkey{}, fmt.Errorf("expected a non-default 32-byte base58 identifier")
}

func (c *Client) programGenesis(ctx context.Context) (string, error) {
	hash, err := c.GenesisHash(ctx)
	if err != nil {
		return "", fmt.Errorf("could not read the cluster genesis hash")
	}
	if _, err := ParseProgramKey(hash); err != nil {
		return "", fmt.Errorf("invalid cluster genesis hash")
	}
	return hash, nil
}

// InspectProgram reads the configured deployment without signing or sending.
func (c *Client) InspectProgram(ctx context.Context, address string) (*ProgramInfo, error) {
	id, err := ParseProgramKey(address)
	if err != nil {
		return nil, fmt.Errorf("set a valid Solana program ID")
	}
	return c.Program(ctx, id)
}

// Program derives the data address locally and requests both accounts from
// the same bank. Bracketing with genesis reads can detect a changing endpoint.
// A single RPC node can still misrepresent the entire observation.
func (c *Client) Program(ctx context.Context, id Pubkey) (*ProgramInfo, error) {
	if id.IsZero() {
		return nil, fmt.Errorf("missing program ID")
	}
	loader, err := ParsePubkey(loaderUpgradeable)
	if err != nil {
		return nil, err
	}
	dataID, _, err := FindProgramAddress([][]byte{id[:]}, loader)
	if err != nil {
		return nil, err
	}
	genesis, err := c.programGenesis(ctx)
	if err != nil {
		return nil, err
	}
	var snap programSnapshot
	if err = c.call(ctx, &snap, "getMultipleAccounts", []string{id.String(), dataID.String()}, map[string]string{"encoding": "base64", "commitment": "finalized"}); err != nil {
		return nil, fmt.Errorf("could not read finalized program accounts")
	}
	if snap.Context.Slot == nil || len(snap.Value) != 2 {
		return nil, fmt.Errorf("incomplete program snapshot")
	}
	stub, data := snap.Value[0], snap.Value[1]
	code, err := stub.decode(true)
	if err != nil {
		return nil, fmt.Errorf("program: %w", err)
	}
	info := &ProgramInfo{Address: id.String(), Genesis: genesis, Owner: stub.Owner, Executable: true, Slot: *snap.Context.Slot}
	switch stub.Owner {
	case loaderV1, loaderV2:
		// Legacy loaders store the code directly. They remain diagnostic only.
	case loaderUpgradeable:
		if len(code) != 36 || binary.LittleEndian.Uint32(code) != 2 || !bytes.Equal(code[4:], dataID[:]) {
			return nil, fmt.Errorf("invalid loader program or ProgramData address")
		}
		if data == nil || data.Owner != loaderUpgradeable {
			return nil, fmt.Errorf("missing ProgramData or wrong loader")
		}
		raw, err := data.decode(false)
		if err != nil {
			return nil, fmt.Errorf("ProgramData: %w", err)
		}
		if len(raw) < 45 || binary.LittleEndian.Uint32(raw) != 3 {
			return nil, fmt.Errorf("invalid ProgramData header")
		}
		info.ProgramData = dataID.String()
		info.DeploymentSlot = binary.LittleEndian.Uint64(raw[4:12])
		if info.DeploymentSlot > info.Slot {
			return nil, fmt.Errorf("deployment is newer than the snapshot")
		}
		switch raw[12] {
		case 0: // None. Unused bytes in the fixed header may contain old data.
		case 1:
			// Some(default public key) is still Some.
			var key Pubkey
			copy(key[:], raw[13:45])
			info.Upgradeable = true
			info.Authority = key.String()
		default:
			return nil, fmt.Errorf("invalid upgrade authority tag")
		}
		code = raw[45:]
	default:
		return nil, fmt.Errorf("unsupported program loader")
	}
	if !bytes.HasPrefix(code, []byte("\x7fELF")) {
		return nil, fmt.Errorf("missing program ELF")
	}
	after, err := c.programGenesis(ctx)
	if err != nil {
		return nil, err
	}
	if after != genesis {
		return nil, fmt.Errorf("cluster changed during the program check")
	}
	// Include all allocated bytes. Trimming a run of zeros can discard ELF bytes.
	info.CodeBytes = len(code)
	info.CodeSHA256 = fmt.Sprintf("%x", sha256.Sum256(code))
	info.ReferenceSHA256 = ReferenceSHA256
	info.CodeMatches = info.CodeSHA256 == ReferenceSHA256
	info.DeploymentStatus = "unbound"
	info.OK = true
	return info, nil
}

// CompareBuild checks the compiled address and cluster independently of
// user preferences. Without a genesis pin the address is only a default.
func (p *ProgramInfo) CompareBuild(address, genesis string) {
	p.ExpectedAddress, p.ExpectedGenesis = "", ""
	p.DeploymentStatus, p.DeploymentProblem = "unbound", ""
	if genesis == "" {
		return
	}
	p.ExpectedAddress, p.ExpectedGenesis = address, genesis
	if err := p.CheckDeployment(address, genesis, ReferenceSHA256); err != nil {
		p.DeploymentStatus, p.DeploymentProblem = "rejected", err.Error()
		return
	}
	p.DeploymentStatus = "matched"
}

// CheckDeployment requires independent operator pins and a loader-v3
// observation with no upgrade authority. The test build pin alone is never
// sufficient to select a network or a deployment.
func (p *ProgramInfo) CheckDeployment(address, genesis, digest string) error {
	if p == nil || !p.OK || !p.Executable || p.Owner != loaderUpgradeable || p.ProgramData == "" {
		return fmt.Errorf("need a complete loader-v3 observation")
	}
	if _, err := ParseProgramKey(address); err != nil || p.Address != address {
		return fmt.Errorf("program ID mismatch")
	}
	if _, err := ParseProgramKey(genesis); err != nil || p.Genesis != genesis {
		return fmt.Errorf("cluster genesis mismatch")
	}
	if digest != ReferenceSHA256 || p.CodeSHA256 != digest {
		return fmt.Errorf("program bytes do not match the pinned build")
	}
	if p.Upgradeable || p.Authority != "" {
		return fmt.Errorf("upgrade authority is present")
	}
	return nil
}
