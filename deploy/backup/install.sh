#!/bin/bash
set -euo pipefail
recipient=$(realpath "${1:?supply a file containing the public age recipient}")
[[ $(wc -l < "$recipient") -eq 1 ]]
grep -Eq '^age1[a-z0-9]+$' "$recipient"
age -R "$recipient" </dev/null >/dev/null
cd "$(dirname "$0")"
if [[ ! -d /var/backups/orbipin ]]; then
    install -d -o postgres -g postgres -m 0700 /var/backups/orbipin
fi
install -d -m 0755 /etc/orbipin-backup
dst=/etc/orbipin-backup/recipient
if [[ -e $dst ]] && ! cmp -s "$recipient" "$dst"; then
    echo "Existing backup recipient differs. Rotate it explicitly." >&2
    exit 1
fi
install -m 0644 "$recipient" "$dst"
install -D -m 0755 snapshot.sh /usr/local/lib/orbipin/snapshot.sh
install -m 0644 orbipin-backup.service orbipin-backup.timer /etc/systemd/system/
systemctl daemon-reload
systemctl start orbipin-backup.service
systemctl enable --now orbipin-backup.timer
