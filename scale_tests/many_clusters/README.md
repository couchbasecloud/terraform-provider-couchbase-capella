# Many-cluster scale benchmark

Times Terraform deploying many Capella clusters from **one apply**, for
[IDEA-2309](https://jira.issues.couchbase.com/browse/IDEA-2309). For each size it
runs plan, apply, refresh and destroy, then writes one summary table.

**This creates real, billable clusters.** Confirm the organization's cluster quota
and the cost before going past a handful.

## Run it

Needs Terraform 1.5+, Python 3.8+ and a V4 API key that can create projects and clusters.

```bash
cp benchmark.tfvars.example benchmark.tfvars   # then set organization_id
export CAPELLA_HOST=https://cloudapi.<environment>
export CAPELLA_AUTHENTICATION_TOKEN=<v4-api-key-secret>
```

Start with two clusters to check the setup:

```bash
./benchmark.py run --counts 2
```

Then step up:

```bash
./benchmark.py run --counts 10 25 50 100 --nodes 10 --parallelism 10
```

The script shows the total number of clusters and nodes and asks you to type the
total before it starts. It destroys each size before starting the next, and stops
at the first size that has a failure.

| Option | Effect |
|---|---|
| `--parallelism 10 50` | Runs every count at each parallelism |
| `--cidr-offset N` | Skips N CIDR blocks, to run beside another benchmark |
| `--continue-on-error` | Goes on to the next size after a failure |
| `--keep` | Leaves the clusters running |
| `--allow-production` | Allows the production API host, which is refused by default |

## Results

Each run writes to `results/<timestamp>/`: `summary.md`, `summary.csv`, and a
directory for each size with Terraform's JSON output and the provider's debug log.
`./benchmark.py report results/<timestamp>` rebuilds the summary.

| Column | Meaning |
|---|---|
| `peak_concurrent` | Most clusters being created at once |
| `create_p50_s`, `create_p90_s`, `create_max_s` | Create time per cluster, successful creates only |
| `429s`, `503s` | Throttled or unavailable responses the provider retried, in all phases |
| `errors` | Errors that reached Terraform, by cause |
| `left_in_state` | Resources Terraform still tracks, so still running |
| `possible_orphans` | Clusters that may exist but that Terraform does not track |

## Know before you run

- **Orphans:** the provider saves a cluster to state only once it is healthy. If a
  create fails after Capella accepts it, destroy cannot remove that cluster. The
  script prints its ID; delete it in Capella, then rerun the printed destroy command.
- **Avoid Ctrl-C during apply:** every cluster still being created becomes an orphan,
  for the same reason. Let the apply finish; destroy follows. If you must stop, press
  it once: Terraform saves its state and the script lists the orphan IDs and the
  destroy command. It does not destroy anything itself.
- **Timing resolution:** the provider checks cluster status once a minute, so create
  times are accurate to about a minute.
- **One API key:** every request uses the same key, so results reflect that key's
  rate limit.
- **Not covered:** active/passive replication, buckets and App Services.
