# Geocode benchmark (Pelias PoC vs Photon) — 2026-12-21

`bench.py queries.tsv out.json` sends the same 106 public-place queries (same location bias, Indonesia only, 5 results) to a
local Pelias `/v1/autocomplete` and to the public Photon instance and scores them against approximate reference coordinates
(`queries.tsv`: query, category, lat, lon, tolerance in metres, expected city). Pelias queries get the same Indonesian
abbreviation expansion the backend applies (`expandAddressAbbreviations`); Photon gets the raw text, as in production.

Limits: ground truth is hand-entered approximate coordinates (landmark-level tolerances), not an independent survey; 106 queries;
Photon is a shared public instance. See the remediation report (section I.3) for results and interpretation. The Pelias
PoC itself lives outside this repository (a separate infrastructure project, official `pelias/docker` compose).

## Three-way run (same machine) — 2026-12-21

`PROVIDERS=pelias,photon_local,photon python3 bench.py queries.tsv results-2026-12-21-threeway.json`

`photon_local` is a self-hosted Photon 0.7.4 (official Indonesia extract `photon-db-id-250720`, md5 verified, July 2025 data)
running in a separate container outside the PrimeClassy Compose project, queried at `127.0.0.1:2322`. Latency comparisons are
only valid between the two LOCAL engines (`pelias` vs `photon_local`); `photon` (public, over the internet) is accuracy-only.
Ground truth is still the approximate hand-entered coordinates in `queries.tsv`, not an independent survey.
