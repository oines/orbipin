#!/bin/bash
# The database host only receives a public age recipient. Never write plaintext to disk.
set -euo pipefail
umask 027
dir=/var/backups/orbipin
recipient=/etc/orbipin-backup/recipient
cd "$dir"
day=$(date -u +%Y-%m-%d)
avail=$(df -Pk . | awk 'NR == 2 {print $4}')
# Bound disk use on a 25 GB host, even if a large import fills the database.
if ((avail < 3 * 1024 * 1024)); then
    echo "Insufficient space for an OrbiPin backup" >&2
    exit 1
fi
tmp=$(mktemp .partial.XXXXXXXX)
trap 'rm -f -- "$tmp"' EXIT
pg_dump -Fc --no-password orbipin | age -R "$recipient" > "$tmp"
test -s "$tmp"
chmod 0640 "$tmp"
mv -f -- "$tmp" "orbipin-$day.dump.age"
find . -maxdepth 1 -type f -name 'orbipin-????-??-??.dump.age' -mtime +2 -delete
