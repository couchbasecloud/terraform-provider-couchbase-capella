#!/usr/bin/env python3
"""Load one Capella cluster with parallel changes and count what goes wrong.

  stress.py run     create, update, refresh and destroy at each parallelism
  stress.py report  rebuild the summary from an earlier results directory

`run` changes a real cluster. See README.md before using it.
"""
import argparse
import collections
import csv
import datetime
import json
import os
import re
import shutil
import signal
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "many_clusters"))
from benchmark import (  # noqa: E402
    PRODUCTION_HOST, analyse_log, classify, percentile, positive, read_events, terraform,
)

PHASES = ("create", "update", "refresh", "destroy")
TYPES = {
    "couchbase-capella_bucket": "buckets",
    "couchbase-capella_scope": "scopes",
    "couchbase-capella_collection": "collections",
    "couchbase-capella_app_endpoint": "endpoints",
    "couchbase-capella_database_credential": "credentials",
    "couchbase-capella_query_indexes": "indexes",
    "couchbase-capella_eventing_function": "functions",
}
# Checked before the causes that many_clusters knows about.
ERROR_KINDS = [
    ("cluster_busy", re.compile(r"Cluster\s+is\s+in\s+the\s+\w+\s+state|rebalanc", re.I)),
    ("index_busy", re.compile(r"another index creation|build already in progress|concurrent create index"
                              r"|creation is still finishing", re.I)),
    ("index_slow", re.compile(r"build of index .* did not complete in time", re.I | re.S)),
]

interrupted = False


def on_interrupt(_signum, _frame):
    # Terraform gets the signal too. Wait for it, or its state would be lost.
    global interrupted
    interrupted = True
    print("\nInterrupted: waiting for Terraform to save its state.", file=sys.stderr)


def kind_of(text):
    return next((kind for kind, pattern in ERROR_KINDS if pattern.search(text)), None) or classify(text)


def analyse_events(path):
    """Summarise concurrency, timings and problems for each resource type."""
    stats = {name: {"ok": 0, "failed": 0, "peak": 0, "seconds": []} for name in TYPES.values()}
    running, peak, problems, failed_with = {}, 0, [], {}
    for event in read_events(path):
        kind = event.get("type")
        if kind == "diagnostic":
            diagnostic = event["diagnostic"]
            text = diagnostic.get("summary", "") + "\n" + diagnostic.get("detail", "")
            severity = diagnostic.get("severity")
            category = kind_of(text)
            # The provider reports some failures as warnings, such as a failed read after
            # a create, or an index that was refused because another was building.
            # Other warnings, such as deprecations, are not load problems.
            if severity == "error" or category != "other":
                problems.append({"address": diagnostic.get("address", ""), "severity": severity,
                                 "kind": category, "text": text})
        elif kind in ("apply_start", "apply_complete", "apply_errored"):
            hook = event["hook"]
            address, name = hook["resource"]["addr"], TYPES.get(hook["resource"]["resource_type"])
            if not name:
                continue
            if kind == "apply_start":
                running[address] = name
                peak = max(peak, len(running))
                stats[name]["peak"] = max(stats[name]["peak"], sum(1 for n in running.values() if n == name))
                continue
            if kind == "apply_errored":
                # What else was in flight, including the failed resource itself.
                failed_with[address] = dict(collections.Counter(running.values()))
                stats[name]["failed"] += 1
            else:
                stats[name]["ok"] += 1
                stats[name]["seconds"].append(hook["elapsed_seconds"])
            running.pop(address, None)
    for problem in problems:
        if problem["address"] in failed_with:
            problem["running_at_failure"] = failed_with[problem["address"]]
    for entry in stats.values():
        seconds = entry.pop("seconds")
        entry.update(p50=percentile(seconds, 0.5), p90=percentile(seconds, 0.9), max=max(seconds, default=None))
    return {"peak": peak, "types": stats, "problems": problems}


def summarise(run_dir):
    meta = json.loads((run_dir / "run.json").read_text())
    phases = {
        phase: {**meta["phases"][phase], **analyse_events(run_dir / f"{phase}.jsonl"),
                "retries": analyse_log(run_dir / f"{phase}.log")}
        for phase in PHASES if phase in meta["phases"]
    }
    # A create that failed on the server side may still have made the resource, and an
    # eventing function that cannot be deployed certainly was made. If Terraform did
    # not save it, destroy cannot remove it.
    leftovers = [p["address"] for p in phases.get("create", {}).get("problems", [])
                 if p["severity"] == "error" 
                 and (p["kind"] in ("http_5xx", "timeout", "other") or "was created but" in p["text"])
                 and p["address"] not in meta.get("tracked_after_create", [])]
    summary = {**meta, "phases": phases, "check_for_leftovers": sorted(set(filter(None, leftovers)))}
    (run_dir / "summary.json").write_text(json.dumps(summary, indent=2) + "\n")
    return summary


def write_report(results):
    summaries = [summarise(path.parent) for path in sorted(results.glob("*/run.json"))]
    if not summaries:
        sys.exit(f"No runs found in {results}")
    summaries.sort(key=lambda s: s["parallelism"])

    rows = []
    for s in summaries:
        for phase, data in s["phases"].items():
            retries, types = data["retries"], data["types"]
            counts = collections.Counter(
                f"{p['kind']}{'(warning)' if p['severity'] == 'warning' else ''}" for p in data["problems"])
            rows.append({
                "parallelism": s["parallelism"],
                "phase": phase,
                "minutes": round(data["seconds"] / 60, 1),
                "ok": sum(t["ok"] for t in types.values()),
                "failed": sum(t["failed"] for t in types.values()),
                "peak": data["peak"],
                **{f"peak_{name}": t["peak"] for name, t in types.items()},
                **{f"p90_s_{name}": t["p90"] for name, t in types.items()},
                # Blank, not zero, when the log is missing.
                "429s": retries.get("http_429"),
                "503s": retries.get("http_503"),
                "problems": " ".join(f"{kind}={count}" for kind, count in sorted(counts.items())),
            })

    with open(results / "summary.csv", "w", newline="") as out:
        writer = csv.DictWriter(out, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)

    def by_type(row, prefix):
        return ", ".join(f"{name} {row[prefix + name]}" for name in TYPES.values()
                         if row["peak_" + name] and row[prefix + name] is not None)

    # The CSV has a column for each type. The table joins them to stay readable.
    table = ["| parallelism | phase | minutes | ok | failed | peak | peak by type | p90 seconds by type "
             "| 429s | 503s | problems |", "|" + "---|" * 11]
    for row in rows:
        cells = [row[name] for name in ("parallelism", "phase", "minutes", "ok", "failed", "peak")]
        cells += [by_type(row, "peak_"), by_type(row, "p90_s_"), row["429s"], row["503s"], row["problems"]]
        table.append("| " + " | ".join("" if cell is None else str(cell) for cell in cells) + " |")
    (results / "summary.md").write_text("\n".join(table) + "\n")
    print("\n".join(table))

    for s in summaries:
        for phase, data in s["phases"].items():
            for p in data["problems"]:
                if "running_at_failure" in p:
                    busy = ", ".join(f"{n} {name}" for name, n in sorted(p["running_at_failure"].items()))
                    print(f"FAILED {s['name']} {phase}: {p['address']} {p['kind']}, with {busy} in flight")
        if s["check_for_leftovers"]:
            print(f"CHECK CAPELLA after {s['name']}: these creates failed but may exist, "
                  f"named tfsc-{s['run_id']}-*: {', '.join(s['check_for_leftovers'])}")
        if s["left_in_state"]:
            print(f"NOT DESTROYED in {s['name']}: {s['left_in_state']} resources. To remove them:")
            print(f"  terraform -chdir='{results / s['name'] / 'work'}' destroy")
    print(f"\nResults: {results}")


def run_one(args, results, stamp, parallelism):
    """Run every phase at one parallelism. Returns True when all of it succeeded."""
    name = f"parallel-{parallelism:03d}"
    run_dir = results / name
    work = run_dir / "work"
    work.mkdir(parents=True)
    for source in HERE.glob("*.tf"):
        shutil.copy(source, work)
    # Auto-loaded files, so a manual destroy later needs no extra arguments.
    shutil.copy(args.var_file, work / "stress.auto.tfvars")
    run_id = f"{stamp}-{parallelism}"
    (work / "zz_run.auto.tfvars.json").write_text(json.dumps({
        "bucket_count": args.buckets,
        "collections_per_bucket": args.collections,
        "endpoint_count": args.endpoints,
        "index_count": args.indexes,
        "credential_count": args.credentials,
        "function_count": args.functions,
        "run_id": run_id,
    }))
    meta = {
        "name": name, "run_id": run_id, "parallelism": parallelism, "buckets": args.buckets,
        "collections_per_bucket": args.collections, "endpoints": args.endpoints,
        "indexes": args.indexes, "credentials": args.credentials, "functions": args.functions,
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
        "create": ["apply", "-auto-approve", "-json", parallel],
        "update": ["apply", "-auto-approve", "-json", parallel, "-var=updated=true"],
        "refresh": ["plan", "-refresh-only", "-json", parallel, "-var=updated=true"],
        "destroy": ["destroy", "-auto-approve", "-json", parallel],
    }
    def tracked():
        state = subprocess.run(["terraform", "state", "list"], cwd=work, capture_output=True, text=True)
        return state.stdout.splitlines()

    for phase, command in commands.items():
        # After a failed create, an update would mostly retry the creates.
        if phase in ("update", "refresh") and meta["phases"]["create"]["exit_code"]:
            continue
        code, seconds = terraform(work, command, run_dir / f"{phase}.jsonl", run_dir / f"{phase}.log")
        meta["phases"][phase] = {"exit_code": code, "seconds": seconds}
        print(f"   {phase:<8} exit {code}  {seconds / 60:6.1f} min")
        if phase == "create":
            meta["tracked_after_create"] = tracked()
        save()
        if interrupted:
            break

    meta["left_in_state"] = len(tracked())
    save()
    return not interrupted and not meta["left_in_state"] and all(
        p["exit_code"] == 0 for p in meta["phases"].values())


def confirm(args):
    host = os.environ.get("CAPELLA_HOST", "")
    if not host or not os.environ.get("CAPELLA_AUTHENTICATION_TOKEN"):
        sys.exit("Set CAPELLA_HOST and CAPELLA_AUTHENTICATION_TOKEN first.")
    if PRODUCTION_HOST in host and not args.allow_production:
        sys.exit(f"{host} is production. Pass --allow-production if that is intended.")
    if not Path(args.var_file).is_file():
        sys.exit(f"{args.var_file} not found. Copy stress.tfvars.example and fill it in.")
    if not shutil.which("terraform"):
        sys.exit("terraform is not on PATH.")
    if args.endpoints > args.buckets:
        sys.exit("--endpoints cannot be more than --buckets: each endpoint needs its own bucket.")
    if args.functions > args.buckets:
        sys.exit("--functions cannot be more than --buckets: each function needs its own bucket.")
    if args.functions and args.collections < 2:
        sys.exit("--functions needs --collections 2 or more: one to listen to and one for metadata.")
    cluster = re.search(r'^\s*cluster_id\s*=\s*"([^"]+)"', Path(args.var_file).read_text(), re.M)
    if not cluster:
        sys.exit(f"{args.var_file} does not set cluster_id.")
    has_app_service = re.search(r'^\s*app_service_id\s*=\s*"', Path(args.var_file).read_text(), re.M)

    levels = list(dict.fromkeys(args.parallelism))
    print(f"Host:        {host}")
    print(f"Cluster:     {cluster.group(1)}")
    print(f"Each level:  {args.buckets} buckets, {args.buckets} scopes, {args.buckets * args.collections} collections,\n"
          f"             {args.indexes} indexes, {args.credentials} credentials, {args.functions} eventing functions, "
          f"{args.endpoints if has_app_service else 'no (app_service_id is not set)'} app endpoints")
    print(f"Parallelism: {', '.join(map(str, levels))}")
    print("Afterwards:  destroyed after each level")
    if not args.yes and input("Type the cluster ID to continue: ").strip() != cluster.group(1):
        sys.exit("Cancelled.")
    return levels


def count(text):
    value = int(text)
    if value < 0:
        raise argparse.ArgumentTypeError("must be 0 or more")
    return value


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)
    run = commands.add_parser("run", help="load a real cluster")
    run.add_argument("--parallelism", type=positive, nargs="+", default=[10, 20, 50],
                     help="Terraform parallelism levels, run in order (default: 10 20 50)")
    run.add_argument("--buckets", type=positive, default=20, help="buckets at each level (default: 20)")
    run.add_argument("--collections", type=positive, default=5, help="collections per bucket (default: 5)")
    run.add_argument("--endpoints", type=count, default=20, help="app endpoints at each level (default: 20)")
    run.add_argument("--indexes", type=count, default=20, help="secondary indexes at each level (default: 20)")
    run.add_argument("--credentials", type=count, default=20, help="database credentials at each level (default: 20)")
    run.add_argument("--functions", type=count, default=10, help="eventing functions at each level (default: 10)")
    run.add_argument("--var-file", default=str(HERE / "stress.tfvars"))
    run.add_argument("--results", type=Path, default=HERE / "results")
    run.add_argument("--stop-on-error", action="store_true", help="skip higher levels after a failure")
    run.add_argument("--allow-production", action="store_true")
    run.add_argument("--yes", action="store_true", help="skip the confirmation")
    report = commands.add_parser("report", help="rebuild the summary of an earlier run")
    report.add_argument("results", type=Path)
    args = parser.parse_args()

    if args.command == "report":
        write_report(args.results.resolve())
        return

    levels = confirm(args)
    signal.signal(signal.SIGINT, on_interrupt)
    stamp = datetime.datetime.now().strftime("%m%d-%H%M%S")
    results = args.results.resolve() / stamp
    ok = True
    for parallelism in levels:
        ok = run_one(args, results, stamp, parallelism) and ok
        leftovers = json.loads((results / f"parallel-{parallelism:03d}" / "run.json").read_text())["left_in_state"]
        # Resources left behind would add load to the next level and skew it.
        if interrupted or leftovers or (args.stop_on_error and not ok):
            print("Stopping before any higher level.")
            break
    print()
    write_report(results)
    sys.exit(0 if ok else 1)


if __name__ == "__main__":
    main()
