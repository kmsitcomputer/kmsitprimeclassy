# Photon self-hosted (geocoding search)

Separate Compose project (`name: photon`), one container, capped at 2 GB RAM / 2 CPUs (measured ≈1 GB RSS, 0.9 GB disk).
Data: official Indonesia extract (`photon-db-id-<date>.tar.bz2`, md5-verified). Jar: Photon 0.7.4 (the extract is the 0.7-era ES format).

Install (as done on production 2026-12-21): download the jar and extract into `./data`, `docker compose up -d`.
Point the PrimeClassy API at it with `GEOCODE_SEARCH_BASE_URL=http://photon:2322` (private hosts may use http; the public
instance remains the automatic fallback unless `GEOCODE_SEARCH_FALLBACK=off`). Remove that variable to go back to the public service.
Refresh monthly: `./refresh.sh` (cron). Benchmark: `tools/geocode-bench`.
