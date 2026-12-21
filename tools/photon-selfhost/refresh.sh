#!/usr/bin/env bash
# Monthly refresh of the Photon Indonesia index. Run from the directory holding compose.yaml (e.g. /opt/photon).
# Downloads the newest official extract, verifies md5, swaps the data directory, restarts Photon, rolls back on failure.
set -euo pipefail
BASE=https://download1.graphhopper.com/public/extracts/by-country-code/id
cd "$(dirname "$0")"
FILE=$(curl -fsS "$BASE/" | grep -o 'photon-db-id-[0-9]*\.tar\.bz2"' | tr -d '"' | sort | tail -1)
[ -n "$FILE" ] || { echo "no extract found"; exit 1; }
echo "latest: $FILE"
[ "$(cat data.version 2>/dev/null || true)" = "$FILE" ] && { echo "already current"; exit 0; }
curl -fSL -o new.tar.bz2 "$BASE/$FILE"
want=$(curl -fsS "$BASE/$FILE.md5" | awk '{print $1}')
got=$(md5sum new.tar.bz2 | awk '{print $1}')
[ "$want" = "$got" ] || { echo "md5 mismatch"; rm -f new.tar.bz2; exit 1; }
rm -rf data.new && mkdir data.new && tar -xjf new.tar.bz2 -C data.new && rm new.tar.bz2
docker compose stop photon
rm -rf data.old && mv data data.old && mv data.new data
docker compose up -d photon
for i in $(seq 1 40); do
  if curl -fsS "http://127.0.0.1:2322/api?q=Bandung&limit=1" 2>/dev/null | grep -q features; then
    echo "$FILE" > data.version; rm -rf data.old; echo "refreshed to $FILE"; exit 0
  fi
  sleep 5
done
echo "new index unhealthy — rolling back"
docker compose stop photon; rm -rf data; mv data.old data; docker compose up -d photon; exit 1
