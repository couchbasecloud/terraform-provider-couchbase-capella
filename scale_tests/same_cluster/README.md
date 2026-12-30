# Same-cluster stress test

Runs many Terraform changes on **one existing cluster** at once and counts rate
limits, 5xx responses, "cluster is rebalancing" errors and refused index builds, for
[IDEA-2309](https://jira.issues.couchbase.com/browse/IDEA-2309). At each parallelism
it creates, updates, refreshes and destroys:

| Resource | Default | Update phase |
|---|---|---|
| Buckets | 20 | Changes the TTL |
| Scopes | 1 per bucket | Unchanged |
| Collections | 5 per bucket | Unchanged |
| App endpoints | 20 | Turns on delta sync |
| Database credentials | 20 | Adds write access to one test bucket |
| Secondary indexes | 20 | Unchanged; the provider can only change the replica count |
| Eventing functions | 10, deployed | Undeploys, then changes the script timeout |

**This puts real load on the cluster.** Use one that nothing else depends on. It
creates no clusters or App Services, and destroys only what it created.

## Before you start

- Terraform 1.5+, Python 3.8+ and a V4 API key that can manage the cluster.
- A healthy cluster with room for the buckets: the default 20 need 2,000 MB of data
  memory on every node, more with replicas.
- The data, index, query and eventing services on that cluster. Without eventing, pass
  `--functions 0`; without index and query, also pass `--indexes 0`.
- Enough eventing capacity for 10 deployed functions, or set `deploy_functions = false`.
- A healthy App Service on that cluster, to include app endpoints.
- Keep `../many_clusters` beside this directory; the script reuses its code.

## Run it

```bash
cp stress.tfvars.example stress.tfvars   # then set the IDs
export CAPELLA_HOST=https://cloudapi.<environment>
export CAPELLA_AUTHENTICATION_TOKEN=<v4-api-key-secret>
```

Start small to check the setup:

```bash
./stress.py run --parallelism 2 --buckets 2 --endpoints 2 --indexes 2 --credentials 2 --functions 1
```

Then run the full test, at parallelism 10, 20 and 50:

```bash
./stress.py run
```

The script asks you to type the cluster ID before it starts.

| Option | Default | Effect |
|---|---|---|
| `--parallelism 10 20 50` | 10 20 50 | Levels to run, in order |
| `--buckets N` | 20 | Buckets, each with one scope |
| `--collections N` | 5 | Collections in each bucket |
| `--endpoints N` | 20 | App endpoints, each on its own bucket |
| `--indexes N` | 20 | Secondary indexes, spread over the collections |
| `--credentials N` | 20 | Database credentials, spread over the buckets |
| `--functions N` | 10 | Eventing functions, each on its own bucket |
| `--stop-on-error` | off | Skips higher levels after a failure |
| `--allow-production` | off | Allows the production API host |

A level that leaves resources behind always stops the run, because they would skew the next one.

## Results

Each run writes `summary.md`, `summary.csv` and the raw logs to `results/<timestamp>/`.
The CSV has a separate column for each resource type.
`./stress.py report results/<timestamp>` rebuilds the summary.

| Column | Meaning |
|---|---|
| `peak`, `peak by type` | Most resources being changed at once |
| `p90 seconds by type` | 90% of successful changes took this long or less |
| `429s`, `503s` | Throttled or unavailable responses the provider retried |
| `problems` | Errors and warnings that reached Terraform, by cause |
| `cluster_busy` | The cluster refused the change, for example while rebalancing |
| `index_busy`, `index_slow` | Another index was building, or the build did not finish in time |
| `(warning)` | Terraform reported success, but part of the change failed or is still pending |

Below the table, each `FAILED` line shows what else was in flight at that moment.
Use it to find the concurrency at which errors start.

## Know before you run

- **Check `peak by type`, not just parallelism:** at 50, the default 20 endpoints can
  never have more than 20 in flight. Raise the counts to go higher.
- **Indexes are slowed by the provider:** it sends at most one index request a second,
  so 20 indexes take at least 40 seconds to create at any parallelism. Their peak
  includes ones waiting for their turn.
- **One failure can hide others:** if any collection fails, Terraform skips every index
  and function. To test those alone, rerun with fewer collections.
- **After a failed create**, that level skips update and refresh and goes straight to destroy.
- **`CHECK CAPELLA` lines:** a create that returned a 5xx may still have made the
  resource, and Terraform cannot remove it. An eventing function that was created but
  could not be deployed is always left behind. Look for the printed name prefix.
- **Passwords:** Terraform keeps the generated credential passwords in the state files
  under `results/`. Do not share that directory. Destroy deletes the credentials.
- **Ctrl-C:** press it once. Terraform saves its state and the script prints the
  destroy command. It does not destroy anything itself.
- **Not covered:** creating App Services (one per cluster, so never parallel) and snapshots.
