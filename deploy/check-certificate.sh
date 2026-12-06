#!/bin/sh
set -eu
certificate=${1:-/etc/letsencrypt/live/nbs.red/fullchain.pem}

if ! openssl x509 -in "$certificate" -noout >/dev/null 2>&1; then
    printf '%s\n' "点汇文档泛域名证书不存在或无法读取" >&2
    exit 2
fi
if ! openssl x509 -in "$certificate" -checkend 1209600 -noout >/dev/null; then
    printf '%s\n' "点汇文档泛域名证书将在 14 天内到期，请发起 DNS-01 续期" >&2
    exit 2
fi
if ! openssl x509 -in "$certificate" -checkend 2592000 -noout >/dev/null; then
    printf '%s\n' "点汇文档泛域名证书将在 30 天内到期，请安排 DNS-01 续期" >&2
    exit 1
fi
