# hetzner-ddns

Small Go program (standard library only) that points DNS records at the current public IPv4. It runs once and exits; scheduling is done by a Kubernetes CronJob.

1. Gets the public IPv4 from `https://api.ipify.org`.
2. Finds the zone via the Hetzner Cloud API (`https://api.hetzner.cloud/v1`, DNS in Hetzner Console).
3. For each record name: sets the `A` RRSet to that IP (`actions/set_records`), creates it with TTL 300 if missing, and does nothing if it is already correct.

Exits non-zero if any record failed, so the Job shows as failed.

## Configuration

| Variable | Example | |
| --- | --- | --- |
| `HETZNER_API_TOKEN` | | Hetzner Cloud API token with read/write on the project holding the zone |
| `HETZNER_ZONE` | `jonatankunze.de` | Zone name |
| `HETZNER_RECORDS` | `@,*` | Comma-separated record names (`@` = zone apex) |

## Run locally

```bash
HETZNER_API_TOKEN=... HETZNER_ZONE=jonatankunze.de HETZNER_RECORDS=@,* go run .
```

This changes the live records.

## Build and deploy

A push to `main` (except one that only touches `README.md`/`CLAUDE.md`) runs `.github/workflows/build.yaml` and pushes `ghcr.io/rebornstreicherjo/hetzner-ddns` with the tags `<commit sha>`, `latest` and `1.0.0`. The image is distroless (`static-debian12:nonroot`), built with Go from `golang:1.27-alpine`.

In the cluster it runs as CronJob `hetzner-ddns` (hourly) in namespace `infrastructure`, defined in [homelab-gitops](https://github.com/RebornStreicherJo/homelab-gitops) under `applications/infrastructure-bot` (token in the SOPS secret `secret-hetzner-ddns.enc.yaml`). Check:

```bash
ssh jonatan@192.168.5.3 'kubectl get jobs -n infrastructure; kubectl logs -n infrastructure job/<name>'
```

**Caveat:** the CronJob uses the tag `1.0.0` with `imagePullPolicy: IfNotPresent`, and every push here overwrites that tag. A new build therefore only reaches the node once the cached image is gone. Open item in the homelab-gitops README TODO: pin a digest or let the Image Updater track it.

## Dependency updates

The self-hosted Renovate in homelab-gitops (daily 05:00, rules in `homelab-gitops/apps/renovate.yaml`) opens PRs for the Go and distroless base images (pinned to digests), the Go version and the GitHub Actions.
