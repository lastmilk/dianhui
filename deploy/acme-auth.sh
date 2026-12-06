#!/bin/sh
set -eu
state=/var/lib/dianhui/acme
umask 077
printf '%s\n' "$CERTBOT_VALIDATION" > "$state/challenge.tmp"
mv "$state/challenge.tmp" "$state/challenge"
deadline=$(( $(date +%s) + 1600 ))
while [ "$(date +%s)" -lt "$deadline" ]; do
    ready=true
    for server in dns3.hichina.com dns4.hichina.com; do
        if ! dig @"$server" +short +time=2 +tries=1 TXT _acme-challenge.nbs.red | grep -Fqx "\"$CERTBOT_VALIDATION\""; then
            ready=false
        fi
    done
    if "$ready"; then
        exit 0
    fi
    sleep 10
done
printf '%s\n' "等待权威 DNS 上的 TXT 记录超时" >&2
exit 1
