# Checking Solana program identity

Ferry and Solzen are separate programs. Neither has an approved production
binding in this tree. A configured address, an offer, and the development
defaults are insufficient to select a release.

## Read-only checks

In Ferry, use **Check Solana program** in Node settings. This checks the
current form and its build defaults without saving it. In Solzen, open
**Nodes** and save any edits before checking. Each check downloads the
program from the selected RPC. The panel displays an observation at one
finalized slot. An edit invalidates the displayed result.

### Binding a browser build

For a build with independently reviewed deployment inputs, set both
`FERRY_SOL_PROGRAM` and `FERRY_SOL_GENESIS` for Ferry, or
`SOLZEN_PROGRAM` and `SOLZEN_GENESIS` for Solzen. Use the full genesis
hash. Missing or malformed IDs with a genesis pin stop the build. An
address alone remains a default. A local development file cannot supply
an expected address for a pinned build.

The panel compares the selected program with the **compiled** pins, even
after a settings change. `matched` requires the same address, genesis,
loader, bytes and absent authority as the command below. `rejected` reports
the first mismatch. `unbound` means no genesis was supplied. These checks
are diagnostic. They do not authorize a release or disable swap actions.

The native command checks the same observation against independent inputs.
Run it from `wasm` for Ferry or `solzen/wasm` for Solzen. Supply these
environment variables privately.

| Input | Required value |
| --- | --- |
| `SOLANA_RPC_URL` | Trusted RPC endpoint, HTTPS outside local tests |
| `EXPECTED_PROGRAM_ID` | Independently confirmed deployment address |
| `EXPECTED_GENESIS_HASH` | Full base58 genesis hash of the intended cluster |
| `EXPECTED_PROGRAM_SHA256` | Reviewed digest for this module from the table below |

```sh
GOWORK=off go run -mod=readonly ./cmd/check-program
```

Check the exit status. JSON on stdout can also describe a **rejected**
deployment. Its `ok` field indicates a complete observation. Exit zero
requires all three pins, loader v3, exact bytes and an absent upgrade
authority. A mismatch, unsupported loader, incomplete reply or RPC failure
returns nonzero. No wallet or transaction is involved.

## Reference bytes

The [frozen test builds](https://github.com/edgepillar/ferry-web/actions/runs/52225613141/job/161501417122)
used source `348432d48bdad8caf69dd625c8eab9a043a2464d`, Agave 3.1.14
and platform tools v1.52. Rebuild and review the artifacts before changing
these pins. CI compares the outputs and the applications independently.

| Program | SHA-256 |
| --- | --- |
| Ferry | `06d5440fe434d3867f08538aa60c730fb7663a07a28a17de7f685b99d279e579` |
| Solzen | `161e6056d6203b705711b2c061aa7f673422c27259dd7d130dd9db58d906b678` |

The checker derives the ProgramData address using the program ID and
loader. It requests both accounts in one finalized
[getMultipleAccounts](https://solana.com/docs/rpc/http/getmultipleaccounts)
response, bracketed by [genesis reads](https://solana.com/docs/rpc/http/getgenesishash).
It checks the loader, executable flags, address, account variants, deployment
slot and authority option. Only `None` means the authority is absent.
`Some` with the default public key still records an authority. A recognizable
legacy loader is diagnostic only.

The digest covers every allocated byte following the 45-byte loader-v3
header. Extra capacity, including zero padding, can produce a mismatch.
Investigate the allocation against a reviewed artifact before drawing a
conclusion. Never strip arbitrary trailing bytes to force a match.

## Release limits

An RPC can misreport the whole snapshot. Repeat with independent trusted
nodes and compare genesis, program ID, ProgramData, loader, deployment slot,
authority state and bytes. Snapshot slots can advance. A mutable deployment
can change after observation. Do not derive expected pins from the node being
checked. Require owner-approved cluster and deployment records, independently
reproduced release bytes and a verified final authority state before use with
real value. These checks leave existing swap terms, settlement and recovery
paths unchanged.
