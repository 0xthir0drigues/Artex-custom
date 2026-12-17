#!/bin/sh
set -eu

cert=/certs/artex.crt
key=/certs/artex.key
if [ -s "$cert" ] && [ -s "$key" ]; then
  exit 0
fi

umask 077
mkdir -p /certs
openssl req -x509 -newkey rsa:3072 -sha256 -nodes -days 825 \
  -subj "/CN=localhost/O=Artex Local Deployment" \
  -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" \
  -keyout "$key" -out "$cert"
chmod 0644 "$cert"
chmod 0640 "$key"
