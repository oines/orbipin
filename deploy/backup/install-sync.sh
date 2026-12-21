#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
cred=/etc/orbipin-backup-sync
for name in endpoint bucket access_key_id secret_access_key; do
    if [[ ! -s "$cred/$name" ]]; then
        echo "Populate $cred/$name (mode 0600, root-owned) before installing off-site sync." >&2
        exit 1
    fi
done
chmod 0700 "$cred"
chmod 0600 "$cred"/*
if ! id -u orbipin-backup-sync >/dev/null 2>&1; then
    useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin orbipin-backup-sync
fi
if [[ ! -d /var/backups/orbipin ]]; then
    echo "Run deploy/backup/install.sh first to configure local encrypted snapshots." >&2
    exit 1
fi
# Grant read-only group access to already-encrypted snapshots; never expose plaintext or postgres files.
chgrp orbipin-backup-sync /var/backups/orbipin
chmod 2750 /var/backups/orbipin
find /var/backups/orbipin -maxdepth 1 -type f -name 'orbipin-????-??-??.dump.age' -exec chgrp orbipin-backup-sync {} + -exec chmod 0640 {} +
install -D -m 0755 snapshot.sh /usr/local/lib/orbipin/snapshot.sh
install -D -m 0644 upload.py /usr/local/lib/orbipin/backup-upload.py
install -m 0644 orbipin-backup.service orbipin-backup-sync.service orbipin-backup-sync.timer /etc/systemd/system/
systemctl daemon-reload
systemctl start orbipin-backup-sync.service
systemctl enable --now orbipin-backup-sync.timer
