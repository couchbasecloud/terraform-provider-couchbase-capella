#!/usr/bin/env python3
"""Time Terraform deploying many Capella clusters from one apply.

  benchmark.py run     deploy, refresh and destroy at each cluster count
  benchmark.py report  rebuild the summary from an earlier results directory

`run` creates real, billable clusters. See README.md before using it.
"""
import argparse
import collections
import csv
import datetime
import json
import math
import os
import re
import shutil
import signal
import subprocess
import sys
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
CLUSTER_TYPE = "couchbase-capella_cluster"
PRODUCTION_HOST = "cloudapi.cloud.couchbase.com"
PHASES = ("plan", "apply", "refresh", "destroy")

# Messages logged by the provider at DEBUG or WARN level. The provider retries
# these itself, so they never reach Terraform's normal output.
LOG_PATTERNS = {
    "http_429": re.compile(r"API rate limited"),
    "http_503": re.compile(r"API returned 503"),
    "status_poll_errors": re.compile(r"could not get cluster status"),
}
RETRY_AFTER = re.compile(r"retry_after=([\d.]+)")
LOG_MINUTE = re.compile(r"^(\d{4}-\d\d-\d\dT\d\d:\d\d)")

# First match wins, so the specific causes come before the generic HTTP codes.
ERROR_KINDS = [
    ("capacity_or_quota", re.compile(r"required\s+resources\s+are\s+not\s+available|increase\s+the\s+quota", re.I)),
    ("cidr_conflict", re.compile(r"CIDR.*not\s+unique", re.I | re.S)),
    ("deployment_failed", re.compile(r"cluster\s+operation\s+failed", re.I)),
    ("timeout", re.compile(r"timed\s+out|deadline\s+exceeded", re.I)),
    ("http_429", re.compile(r'httpStatusCode"?:\s*429|unexpected code: 429', re.I)),
    ("http_5xx", re.compile(r'httpStatusCode"?:\s*5\d\d|unexpected code: 5\d\d', re.I)),
    ("http_4xx", re.compile(r'httpStatusCode"?:\s*4\d\d|unexpected code: 4\d\d', re.I)),
]
CREATED_ID = re.compile(r"Could\s+not\s+create\s+cluster\s+id\s+([0-9a-f-]{36})", re.I)

interrupted = False


def on_interrupt(_signum, _frame):
    # Terraform is in the same process group, so it gets the signal too and stops
    # cleanly. Python must keep waiting: killing Terraform would lose its state.
    global interrupted
    interrupted = True
    print("\nInterrupted: waiting for Terraform to save its state. "
          "Clusters still being created will be orphaned; their IDs are listed below.", file=sys.stderr)


def terraform(work, args, output, log=None):
    """Run Terraform, write its output to a file, and return (exit code, seconds)."""
    env = dict(os.environ, TF_IN_AUTOMATION="1", TF_INPUT="0")
    for name in ("TF_LOG", "TF_LOG_CORE", "TF_LOG_PROVIDER", "TF_LOG_PATH"):
        env.pop(name, None)
    if log:
        # Only the provider's log is needed. TF_LOG=DEBUG would add Terraform's own,
        # which is far larger.
        env.update(TF_LOG_PROVIDER="DEBUG", TF_LOG_PATH=str(log))
    start = time.monotonic()
    with open(output, "w") as out:
        process = subprocess.Popen(["terraform", *args], cwd=work, env=env, stdout=out, stderr=subprocess.STDOUT)
        code = process.wait()
    return code, round(time.monotonic() - start, 1)


def read_events(path):
    if not path.exists():
        return
    with open(path, errors="replace") as lines:
        for line in lines:
            try:
                event = json.loads(line)
            except ValueError:
                continue
            if isinstance(event, dict):
                yield event


def percentile(values, fraction):
    values = sorted(values)
    return values[max(0, math.ceil(len(values) * fraction) - 1)] if values else None


def classify(text):
    return next((kind for kind, pattern in ERROR_KINDS if pattern.search(text)), "other")


def analyse_events(path):
    """Summarise the cluster operations and errors in `terraform ... -json` output."""
    running, peak, finished = set(), 0, {}
    failed, errors = [], []
    for event in read_events(path):
        kind = event.get("type")
        if kind == "diagnostic" and event["diagnostic"].get("severity") == "error":
            diagnostic = event["diagnostic"]
            text = diagnostic.get("summary", "") + "\n" + diagnostic.get("detail", "")
            errors.append({"address": diagnostic.get("address", ""), "kind": classify(text), "text": text})
        if kind not in ("apply_start", "apply_complete", "apply_errored"):
            continue
        hook = event["hook"]
        if hook["resource"]["resource_type"] != CLUSTER_TYPE:
            continue
        address = hook["resource"]["addr"]
        if kind == "apply_start":
            running.add(address)
            peak = max(peak, len(running))
        else:
            running.discard(address)
            if kind == "apply_complete":
                finished[address] = hook["elapsed_seconds"]
            else:
                failed.append(address)
    times = list(finished.values())
    return {
        "clusters_ok": len(finished),
        "clusters_failed": len(failed),
        "peak_concurrent": peak,
        "cluster_seconds_p50": percentile(times, 0.5),
        "cluster_seconds_p90": percentile(times, 0.9),
        "cluster_seconds_max": max(times, default=None),
        "errors": dict(collections.Counter(error["kind"] for error in errors)),
        "error_details": errors,
    }


def analyse_log(path):
    """Count the retries that only the provider's debug log records."""
    counts, per_minute, waited = collections.Counter(), collections.Counter(), 0.0
    if not path.exists():
        return {"log_captured": False}
    with open(path, errors="replace") as lines:
        for line in lines:
            for name, pattern in LOG_PATTERNS.items():
                if not pattern.search(line):
                    continue
                counts[name] += 1
                if name == "http_429":
                    minute = LOG_MINUTE.match(line)
                    if minute:
                        per_minute[minute.group(1)] += 1
                    retry_after = RETRY_AFTER.search(line)
                    if retry_after:
                        waited += float(retry_after.group(1))
    result = {name: counts[name] for name in LOG_PATTERNS}
    result.update(
        log_captured=True,
        http_429_peak_per_minute=max(per_minute.values(), default=0),
        http_429_retry_after_seconds=round(waited, 1),
    )
    return result


def find_orphans(apply):
    """Clusters that Capella may have created but Terraform does not track.

    The provider saves a cluster to state only once it is healthy. When a create
    fails after Capella accepted it, `terraform destroy` cannot remove the cluster.
    """
    orphans = []
    for error in apply["error_details"]:
        match = CREATED_ID.search(error["text"])
        if match:
            orphans.append({"address": error["address"], "cluster_id": match.group(1)})
        elif "Error refreshing cluster state" in error["text"] or "Error unmarshalling cluster" in error["text"]:
            orphans.append({"address": error["address"], "cluster_id": "unknown"})
    return orphans


def summarise(run_dir):
    meta = json.loads((run_dir / "run.json").read_text())
    phases = {}
    for phase in PHASES:
        if phase in meta["phases"]:
            phases[phase] = {
                **meta["phases"][phase],
                **analyse_events(run_dir / f"{phase}.jsonl"),
                "retries": analyse_log(run_dir / f"{phase}.log"),
            }
    summary = {**meta, "phases": phases}
    summary["possible_orphans"] = find_orphans(phases["apply"]) if "apply" in phases else []
    (run_dir / "summary.json").write_text(json.dumps(summary, indent=2) + "\n")
    return summary


def write_report(results):
    summaries = [summarise(path.parent) for path in sorted(results.glob("*/run.json"))]
    if not summaries:
        sys.exit(f"No runs found in {results}")
    summaries.sort(key=lambda s: (s["cluster_count"], s["parallelism"]))

    def minutes(summary, phase):
        seconds = summary["phases"].get(phase, {}).get("seconds")
        return "" if seconds is None else round(seconds / 60, 1)

    def total(summary, name):
        """Total across phases, or blank if a phase has no log: unknown is not zero."""
        retries = [phase["retries"] for phase in summary["phases"].values()]
        return sum(r[name] for r in retries) if all(r["log_captured"] for r in retries) else ""

    rows = []
    for s in summaries:
        apply = s["phases"].get("apply", {})
        errors = collections.Counter()
        for phase in s["phases"].values():
            errors.update(phase["errors"])
        rows.append({
            "clusters": s["cluster_count"],
            "nodes": s["node_count"],
            "parallelism": s["parallelism"],
            "created": apply.get("clusters_ok", 0),
            "failed": apply.get("clusters_failed", 0),
            "peak_concurrent": apply.get("peak_concurrent", 0),
            "apply_min": minutes(s, "apply"),
            "refresh_min": minutes(s, "refresh"),
            "destroy_min": minutes(s, "destroy"),
            "create_p50_s": apply.get("cluster_seconds_p50"),
            "create_p90_s": apply.get("cluster_seconds_p90"),
            "create_max_s": apply.get("cluster_seconds_max"),
            "429s": total(s, "http_429"),
            "503s": total(s, "http_503"),
            "errors": " ".join(f"{kind}={count}" for kind, count in sorted(errors.items())),
            "left_in_state": s["left_in_state"],
            "possible_orphans": len(s["possible_orphans"]),
        })

    with open(results / "summary.csv", "w", newline="") as out:
        writer = csv.DictWriter(out, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)
    table = ["| " + " | ".join(rows[0]) + " |", "|" + "---|" * len(rows[0])]
    table += ["| " + " | ".join("" if v is None else str(v) for v in row.values()) + " |" for row in rows]
    (results / "summary.md").write_text("\n".join(table) + "\n")
    print("\n".join(table))

    for s in summaries:
        for orphan in s["possible_orphans"]:
            print(f"POSSIBLE ORPHAN in {s['name']}: {orphan['address']} id={orphan['cluster_id']}")
        if s["left_in_state"]:
            print(f"NOT DESTROYED in {s['name']}: {s['left_in_state']} resources. To remove them:")
            print(f"  terraform -chdir='{results / s['name'] / 'work'}' destroy")
    print(f"\nResults: {results}")
    return summaries


def run_one(args, results, stamp, count, parallelism, cidr_offset):
    """Run every phase for one size. Returns True when it is safe to go on."""
    name = f"clusters-{count:03d}-parallel-{parallelism:03d}"
    run_dir = results / name
    work = run_dir / "work"
    work.mkdir(parents=True)
    for source in HERE.glob("*.tf"):
        shutil.copy(source, work)
    # An auto-loaded file, so a manual destroy later needs no extra arguments.
    shutil.copy(args.var_file, work / "benchmark.auto.tfvars")
    (work / "zz_run.auto.tfvars.json").write_text(json.dumps({
        "cluster_count": count,
        "node_count": args.nodes,
        "cidr_offset": cidr_offset,
        "run_id": f"{stamp}-{count}-{parallelism}",
    }))

    meta = {
        "name": name, "cluster_count": count, "node_count": args.nodes, "parallelism": parallelism,
        "started": datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="seconds"),
        "host": os.environ["CAPELLA_HOST"], "phases": {}, "left_in_state": 0,
    }

    def save():
        (run_dir / "run.json").write_text(json.dumps(meta, indent=2) + "\n")

    print(f"\n== {name}")
    code, _ = terraform(work, ["init", "-no-color"], run_dir / "init.txt")
    if code:
        sys.exit(f"terraform init failed, see {run_dir / 'init.txt'}")
    version = subprocess.run(["terraform", "version", "-json"], cwd=work, capture_output=True, text=True, check=True)
    meta["versions"] = json.loads(version.stdout)
    save()

    parallel = f"-parallelism={parallelism}"
    commands = {
        "plan": ["plan", "-json", parallel, "-out=benchmark.tfplan"],
        "apply": ["apply", "-json", parallel, "benchmark.tfplan"],
        "refresh": ["plan", "-refresh-only", "-json", parallel],
        "destroy": ["destroy", "-auto-approve", "-json", parallel],
    }
    if args.keep:
        del commands["destroy"]

    for phase, command in commands.items():
        code, seconds = terraform(work, command, run_dir / f"{phase}.jsonl", run_dir / f"{phase}.log")
        meta["phases"][phase] = {"exit_code": code, "seconds": seconds}
        print(f"   {phase:<8} exit {code}  {seconds / 60:6.1f} min")
        # Saved after every phase, so a crash still leaves a usable report.
        save()
        # A failed apply still goes on to destroy, or its clusters would keep running.
        if interrupted or (phase == "plan" and code):
            break

    state = subprocess.run(["terraform", "state", "list"], cwd=work, capture_output=True, text=True)
    left = [line for line in state.stdout.splitlines() if line and not line.startswith("data.")]
    meta["left_in_state"] = len(left)
    save()
    clean = args.keep or not left
    return clean and not interrupted and all(p["exit_code"] == 0 for p in meta["phases"].values())


def confirm(args):
    host = os.environ.get("CAPELLA_HOST", "")
    if not host or not os.environ.get("CAPELLA_AUTHENTICATION_TOKEN"):
        sys.exit("Set CAPELLA_HOST and CAPELLA_AUTHENTICATION_TOKEN first.")
    if PRODUCTION_HOST in host and not args.allow_production:
        sys.exit(f"{host} is production. Pass --allow-production if that is intended.")
    if not Path(args.var_file).is_file():
        sys.exit(f"{args.var_file} not found. Copy benchmark.tfvars.example and fill it in.")
    if not shutil.which("terraform"):
        sys.exit("terraform is not on PATH.")

    sizes = list(dict.fromkeys((c, p) for c in args.counts for p in args.parallelism))
    total = sum(count for count, _ in sizes)
    print(f"Host:        {host}")
    print(f"Runs:        {', '.join(f'{c} clusters at parallelism {p}' for c, p in sizes)}")
    print(f"Total:       {total} billable clusters created, {total * args.nodes} nodes")
    print(f"At one time: up to {total if args.keep else max(args.counts)} clusters")
    print(f"Afterwards:  {'KEPT RUNNING (--keep)' if args.keep else 'destroyed after each run'}")
    if not args.yes and input(f"Type {total} to continue: ").strip() != str(total):
        sys.exit("Cancelled.")
    return sizes


def positive(text):
    value = int(text)
    if value < 1:
        raise argparse.ArgumentTypeError("must be 1 or more")
    return value


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)
    run = commands.add_parser("run", help="deploy real clusters and time them")
    run.add_argument("--counts", type=positive, nargs="+", default=[2], help="cluster counts, run in order (default: 2)")
    run.add_argument("--parallelism", type=positive, nargs="+", default=[10], help="Terraform parallelism (default: 10)")
    run.add_argument("--nodes", type=positive, default=3, help="nodes per cluster (default: 3)")
    run.add_argument("--cidr-offset", type=int, default=0, help="CIDR blocks to skip, to run beside another benchmark")
    run.add_argument("--var-file", default=str(HERE / "benchmark.tfvars"))
    run.add_argument("--results", type=Path, default=HERE / "results")
    run.add_argument("--keep", action="store_true", help="do not destroy the clusters")
    run.add_argument("--continue-on-error", action="store_true", help="go on to the next size after a failure")
    run.add_argument("--allow-production", action="store_true")
    run.add_argument("--yes", action="store_true", help="skip the confirmation")
    report = commands.add_parser("report", help="rebuild the summary of an earlier run")
    report.add_argument("results", type=Path)
    args = parser.parse_args()

    if args.command == "report":
        write_report(args.results.resolve())
        return

    sizes = confirm(args)
    signal.signal(signal.SIGINT, on_interrupt)
    stamp = datetime.datetime.now().strftime("%m%d-%H%M%S")
    results = args.results.resolve() / stamp
    ok, cidr_offset = True, args.cidr_offset
    for count, parallelism in sizes:
        ok = run_one(args, results, stamp, count, parallelism, cidr_offset) and ok
        # Fresh CIDRs for every size, so a kept or orphaned cluster cannot conflict.
        cidr_offset += count
        if interrupted or not (ok or args.continue_on_error):
            print("Stopping before any larger run.")
            break
    print()
    write_report(results)
    sys.exit(0 if ok else 1)


if __name__ == "__main__":
    main()
