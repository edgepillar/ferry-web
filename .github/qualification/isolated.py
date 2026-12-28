"""Check the pinned Ferry applications on an ephemeral, disconnected Linux network."""

import contextlib
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import subprocess as sp
import sys
import time
from urllib.request import Request, urlopen


ROOT = Path(os.environ["RUNNER_TEMP"])
PRIVATE = ROOT / "isolated"
WORK = PRIVATE / "fixture"
UI = WORK / "solzen/ui"
ROLES = {"pillar": 10, "pillar2": 12, "pillar3": 13, "rpc": 11, "observer": 14}
PROCESSES = {}
STAGE = "isolation"


def report(*args):
    # Only fixed labels, counts and verified digests cross the logging boundary.
    print("CHECK", *args, flush=True)


def require(condition):
    if not condition:
        raise ValueError("precondition")


def rpc(port, method, params=(), role="rpc"):
    host = "127.0.0.1" if role == "rpc" else f"172.30.0.{ROLES[role]}"
    url = f"http://{host}:{port}/"
    body = json.dumps(dict(jsonrpc="2.0", id=1, method=method, params=params)).encode()
    req = Request(url, data=body, headers={"Content-Type": "application/json"})
    with urlopen(req, timeout=4) as response:
        return json.loads(response.read(2**20))["result"]


def wait_for(probe, timeout):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        for name, process in PROCESSES.items():
            if process.poll() is not None:
                report("closed", name, process.returncode)
                raise RuntimeError("service stopped")
        try:
            value = probe()
            if value:
                return value
        except (OSError, KeyError, ValueError, TypeError):
            pass
        time.sleep(2)
    raise TimeoutError("readiness")


def stop(process):
    if process.poll() is None:
        with contextlib.suppress(ProcessLookupError):
            os.killpg(process.pid, signal.SIGTERM)
        try:
            process.wait(timeout=8)
        except sp.TimeoutExpired:
            os.killpg(process.pid, signal.SIGKILL)
            process.wait()


def start(name, args, cwd=PRIVATE):
    with (PRIVATE / (name + ".log")).open("xb") as log:
        PROCESSES[name] = sp.Popen(args, cwd=cwd, stdout=log, stderr=sp.STDOUT,
                                   start_new_session=True)


def classify(raw):
    patterns = {
        "binding": "address already in use|cannot assign requested address",
        "funding": "insufficient|not enough",
        "module": "cannot find module|module lookup disabled|no required module",
        "argument": "unexpected argument|wasn't expected|invalid value",
        "browser": "failed to launch|no usable sandbox|chrome not found",
        "instruction": "transaction simulation failed|instruction error",
        "deadline": "timeout|timed out|deadline exceeded",
        "plasma": "plasma quote|difficulty|invalid plasma",
        "refusal": "connection refused",
        "configuration": "configuration|config file|genesis file",
        "limit": "too many open files|permission denied|operation not permitted",
        "resource": "cannot allocate memory|no space left|resource temporarily unavailable",
        "missing": "no such file|not found",
        "panic": "panic:|fatal error",
    }
    return ",".join(k for k, pattern in patterns.items() if re.search(pattern, raw, re.I)) or "unknown"


def run_case(label, args, marker="all checks passed", limit=540):
    global STAGE
    STAGE = label
    report("start", label)
    first = rpc(8899, "getSlot")
    log = PRIVATE / (label + ".log")
    with log.open("xb") as stream:
        p = sp.Popen(args, cwd=UI, stdout=stream, stderr=sp.STDOUT, start_new_session=True)
        try:
            p.wait(timeout=limit)
        finally:
            stop(p)
    raw = log.read_text(errors="replace")
    earliest = rpc(8899, "getFirstAvailableBlock")
    report("history", label, "first", earliest, "start", first, "end", rpc(8899, "getSlot"))
    checks = len(re.findall(r"(?m)^ *ok +", raw))
    failures = len(re.findall(r"(?m)^ *FAIL +", raw))
    if label.endswith("-plasma"):
        for base, target, work in re.findall(r"available=0 base=(\d+) target=(\d+) difficulty=(\d+)", raw):
            report("unlock", label, "base", int(base), "target", int(target), "work", int(work))
    if p.returncode or marker not in raw or failures or "skipping the chain-backed" in raw:
        report("failed", label, p.returncode, "checks", checks, "failures", failures,
               "steps", raw.count("==="), "category", classify(raw[-2200:]))
        # Report line numbers in known source files without printing parameters.
        for script, line in re.findall(r"/(ui-test|program-test|swap-test|timeout-test|smoke|check-programs|identity)\.mjs:(\d+)", raw)[-4:]:
            report("source", script, int(line))
        if label.endswith("-plasma"):
            for index, state in enumerate(re.findall(r"(?m)^(ok  |FAIL) ", raw), 1):
                if state == "FAIL":
                    report("plasma-check", index)
        raise RuntimeError("case failed")
    require(earliest <= first)
    if label == "program-state":
        checks = raw.count("\n") - 1
        require(checks == 2)
        for name, count, peak in re.findall(r"^(ferry|solzen) (\d+) (\d+)$", raw, re.M):
            report("verified-program", name, "transactions", int(count), "peak-units", int(peak))
    else:
        require(checks > 0)
    report("passed", label, "checks", checks)


def launch_nodes():
    global STAGE
    STAGE = "zenon"
    fixtures = Path.cwd() / "node-source/docker/devnet"
    genesis = fixtures / "genesis.json"
    require(json.loads(genesis.read_bytes())["ChainIdentifier"] == 69)
    report("zenon-genesis", hashlib.sha256(genesis.read_bytes()).hexdigest())
    for role, number in ROLES.items():
        data = PRIVATE / role
        data.mkdir()
        source = fixtures / role
        conf = json.loads((source / "config.json").read_bytes())
        conf.update(DataPath=str(data), GenesisFile=str(genesis), WalletPath=str((source if role.startswith("pillar") else data) / "wallet"))
        host = f"172.30.0.{number}"
        conf["Net"]["ListenHost"] = host
        conf["RPC"].update(HTTPHost="127.0.0.1" if role == "rpc" else host, WSHost=host)
        (data / "config.json").write_text(json.dumps(conf))
        (data / "network-private-key").write_bytes((source / "network-private-key").read_bytes())
        start(role, [ROOT / "znnd", "--data", data])
    report("launched", len(ROLES), "zenon-nodes")


def tip(role="rpc"):
    block = rpc(35997, "ledger.getFrontierMomentum", role=role)
    require(block["chainIdentifier"] == 69)
    return block


def pricing(dynamic):
    global STAGE
    STAGE = "dynamic" if dynamic else "classic"
    since = time.monotonic()
    next_report = since

    def ready():
        nonlocal next_report
        now = time.monotonic()
        if now >= next_report:
            heights = []
            for role in ROLES:
                try:
                    height = int(tip(role)["height"])
                except (OSError, KeyError, ValueError, TypeError):
                    height = -1
                heights.append(f"{role}={height}")
            report("progress", STAGE, "seconds", int(now - since), *heights)
            next_report = now + 60
        block = tip()
        return block if block["height"] >= (32 if dynamic else 3) else None

    block = wait_for(ready, 700 if dynamic else 420)
    require((block["version"] >= 2) == dynamic)
    if dynamic:
        require(min(block["nextFusionPrice"], block["nextWorkPrice"]) >= 1000)
    sender = sp.check_output([WORK / "solzen/bin/devnet-wallet", "address", "-index", "1"],
                             stderr=sp.DEVNULL).decode().strip()
    quote = rpc(35997, "embedded.plasma.getRequiredPoWForAccountBlock",
                [{"address": sender, "blockType": 2, "toAddress": sender, "data": ""}])
    price = block["nextFusionPrice"] if dynamic else 1000
    require(quote["basePlasma"] > 0)
    require(quote["requiredFusedPlasma"] == (quote["basePlasma"] * price + 999) // 1000)
    require(quote["availablePlasma"] >= quote["requiredFusedPlasma"] and quote["requiredDifficulty"] == 0)
    report("pricing", STAGE, "height", block["height"], "price", price, "target", quote["requiredFusedPlasma"])


def launch_validator():
    global STAGE
    STAGE = "solana"
    # A closed escrow can only be resolved through the validator's history.
    # Keep the first leg available while the second chain confirms or expires.
    args = [ROOT / "solana-release/bin/solana-test-validator", "--ledger", PRIVATE / "ledger",
            "--bind-address", "127.0.0.1", "--rpc-port", "8899", "--limit-ledger-size", "1000000", "--log"]
    for name in ("ferry", "solzen"):
        program = ROOT / f"build-{name}_htlc/out/{name}_htlc.so"
        args.extend(["--bpf-program", PRIVATE / (name + ".json"), program])
    if os.environ["LANE"] == "identity":
        args.extend(["--account-dir", PRIVATE / "initial-accounts"])
    start("validator", args)
    wait_for(lambda: rpc(8899, "getHealth") == "ok" and rpc(8899, "getSlot") > 4, 120)
    report("solana-genesis", hashlib.sha256(rpc(8899, "getGenesisHash").encode()).hexdigest())


def transition():
    global STAGE
    launch_nodes()
    pricing(False)
    STAGE = "transition"
    folder = WORK / "solzen/bin"
    with (PRIVATE / "transition.log").open("xb") as stream:
        p = sp.run(["./transition", "-test.run=^TestQuoteTransition$", "-test.v", "-test.timeout=15m"],
                   cwd=folder, stdout=stream, stderr=sp.STDOUT, timeout=920)
    raw = (PRIVATE / "transition.log").read_text(errors="replace")
    events = re.findall(r"(?:preview|prepared) work=\d+(?: fused=\d+)?", raw)
    for event in events:
        report("quote", event)
    if p.returncode:
        for line in re.findall(r"transition_test\.go:(\d+):", raw)[-2:]:
            report("transition-line", int(line))
    require(p.returncode == 0 and "--- PASS: TestQuoteTransition" in raw and len(events) == 5)
    pricing(True)
    require(all(p.poll() is None for p in PROCESSES.values()))
    report("finished", "transition", "height", tip()["height"])


def qualify():
    global STAGE
    require(__debug__ and os.geteuid() != 0 and not os.environ.get("HTTP_PROXY"))
    require({r["ifname"] for r in json.loads(sp.check_output(["ip", "-j", "link"]))} == {"lo"})
    for family in ("-4", "-6"):
        require(not sp.check_output(["ip", family, "route", "show", "default"]))
    report("isolated", "loopback-only")
    if os.environ["LANE"] == "transition":
        return transition()
    require(not (WORK / "solzen/program/target").exists())
    (WORK / "solzen/program/target/deploy").mkdir(parents=True)
    (WORK / "solzen/docs").mkdir()
    STAGE = "test-build"
    with (PRIVATE / "build.log").open("xb") as log:
        sp.run(["node", "--input-type=module", "-e", """
            import {writeFileSync} from 'node:fs'
            import {Keypair} from '@solana/web3.js'
            for (const name of ['ferry', 'solzen']) {
              writeFileSync(process.env.RUNNER_TEMP + '/isolated/' + name + '.json',
                JSON.stringify([...Keypair.generate().secretKey]), {flag: 'wx', mode: 0o600})
            }
        """], cwd=UI, stdout=log, stderr=sp.STDOUT, check=True)
        target = WORK / "solzen/program/target/deploy" / "solzen_htlc-keypair.json"
        target.write_bytes((PRIVATE / "solzen.json").read_bytes())
        if os.environ["LANE"] == "identity":
            sp.run(["node", "identity.mjs", "prepare"], cwd=UI, stdout=log, stderr=sp.STDOUT, check=True)
        for cmd in (["node", "scripts/build-wasm.mjs"], ["node", "node_modules/vite/bin/vite.js", "build"]):
            sp.run(cmd, cwd=UI, stdout=log, stderr=sp.STDOUT, check=True)
    if os.environ["LANE"] == "identity":
        launch_validator()
        for name in ("ferry", "solzen"):
            run_case(name + "-identity", ["node", "identity.mjs", name], "identity checks complete", 180)
        report("finished", "identity")
        return
    launch_nodes()
    launch_validator()
    pricing(False)
    lane = os.environ["LANE"]
    require(lane in ("pricing", "browser", "browser-pow", "refund-sol", "refund-znn"))
    if lane == "pricing":
        for name in ("ferry", "solzen"):
            target.write_bytes((PRIVATE / (name + ".json")).read_bytes())
            run_case(name + "-program", ["node", "scripts/program-test.mjs"], limit=180)
        run_case("program-state", ["node", "check-programs.mjs"], marker="programs verified")
        run_case("bridge", ["node", "scripts/smoke.mjs"])
        run_case("classic-plasma", ["node", "scripts/plasma-test.mjs"], "both paths behave as documented")
    pricing(True)
    if lane == "pricing":
        run_case("dynamic-plasma", ["node", "scripts/plasma-test.mjs"], "both paths behave as documented")
        for direction in ("sol2znn", "znn2sol"):
            run_case("swap-" + direction, ["node", "scripts/swap-test.mjs", direction], limit=720)
    elif lane in ("browser", "browser-pow"):
        start("site", ["python3", "-m", "http.server", "5188", "--bind", "127.0.0.1"], UI / "dist")
        wait_for(lambda: urlopen("http://127.0.0.1:5188/", timeout=2).status == 200, 15)
        if lane == "browser-pow":
            run_case(lane, ["node", "scripts/ui-test.mjs", "sol2znn", "--pow"], limit=1200)
        else:
            for direction, options in (("sol2znn", []), ("znn2sol", ["--phantom"])):
                run_case("browser-" + direction, ["node", "scripts/ui-test.mjs", direction, *options], limit=600)
    else:
        cases = ("abandon", "sol2znn") if lane == "refund-sol" else ("mismatch", "znn2sol")
        for mode in cases:
            run_case("recover-" + mode, ["node", "scripts/timeout-test.mjs", mode], limit=720)
    require(all(p.poll() is None for p in PROCESSES.values()))
    report("finished", lane, "height", tip()["height"])


if __name__ == "__main__":
    os.umask(0o077)
    try:
        qualify()
    except Exception as error:
        trace = error.__traceback__
        while trace:
            report("halted", STAGE, type(error).__name__, "line", trace.tb_lineno)
            trace = trace.tb_next
        if STAGE == "test-build":
            report("category", classify((PRIVATE / "build.log").read_text(errors="replace")[-2000:]))
        for name, proc in PROCESSES.items():
            with (PRIVATE / (name + ".log")).open("rb") as log:
                log.seek(max(0, os.fstat(log.fileno()).st_size - 4096))
                report("service", name, proc.poll(), classify(log.read().decode(errors="replace")))
        sys.exit(1)
    finally:
        for process in reversed(list(PROCESSES.values())):
            stop(process)
        report("services-closed", len(PROCESSES))
