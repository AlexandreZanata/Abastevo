#!/bin/sh
# Creates the key directory of the synthetic operator process (B-BR-FIS-240).
# Usage: synthetic-credential.sh EMPTY_DIRECTORY SYNTHETIC_ISSUER
# SYNTHETIC_ISSUER is the invented 14-character identifier of the development
# company. The certificate names an invented organization, expires in 30 days
# and has no fiscal value; its revocation list lasts 7 days. The key of the
# anchor is destroyed at the end, so nothing else can be signed with it.
set -eu
umask 077
dir=${1:?directory}
issuer=${2:?issuer}
case $issuer in
*[!0-9A-Z]*) echo "invalid issuer" >&2; exit 2 ;;
esac
[ "${#issuer}" -eq 14 ] || { echo "invalid issuer" >&2; exit 2; }
mkdir -p "$dir"
cd "$dir"
[ -z "$(ls -A)" ] || { echo "the directory must be empty" >&2; exit 2; }
chmod 700 .
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cat > "$work/openssl.cnf" <<EOF
[ req ]
distinguished_name = dn
prompt = no
[ dn ]
O = ABASTEVO SINTETICO SEM VALOR FISCAL
[ anchor ]
basicConstraints = critical, CA:TRUE
keyUsage = critical, keyCertSign, cRLSign
subjectKeyIdentifier = hash
[ leaf ]
basicConstraints = critical, CA:FALSE
keyUsage = critical, digitalSignature, nonRepudiation
authorityKeyIdentifier = keyid
subjectAltName = @holder
[ holder ]
otherName.0 = 2.16.76.1.3.3;FORMAT:ASCII,OCT:$issuer
[ ca ]
default_ca = synthetic
[ synthetic ]
database = $work/index.txt
crlnumber = $work/crlnumber
default_md = sha256
EOF
: > "$work/index.txt"
echo 01 > "$work/crlnumber"
quiet() { "$@" 2> "$work/log" || { cat "$work/log" >&2; exit 1; }; }
quiet openssl req -x509 -newkey rsa:2048 -nodes -sha256 -days 30 -config "$work/openssl.cnf" -extensions anchor \
    -keyout "$work/anchor.key" -out "$work/anchor.pem"
quiet openssl req -new -newkey rsa:2048 -nodes -config "$work/openssl.cnf" -subj "/CN=Synthetic holder" \
    -keyout "$work/leaf.key" -out "$work/leaf.csr"
quiet openssl x509 -req -sha256 -days 30 -in "$work/leaf.csr" -CA "$work/anchor.pem" -CAkey "$work/anchor.key" \
    -set_serial 77 -extfile "$work/openssl.cnf" -extensions leaf -out "$work/leaf.pem"
quiet openssl ca -gencrl -config "$work/openssl.cnf" -keyfile "$work/anchor.key" -cert "$work/anchor.pem" \
    -crldays 7 -out "$work/revocation.pem"
quiet openssl x509 -in "$work/anchor.pem" -outform DER -out anchor.der
quiet openssl x509 -in "$work/leaf.pem" -outform DER -out leaf.der
quiet openssl pkcs8 -topk8 -nocrypt -in "$work/leaf.key" -outform DER -out leaf.key
quiet openssl crl -in "$work/revocation.pem" -outform DER -out revocation.crl
quiet openssl rand -out goods-vault.key 32
quiet openssl rand -out service-vault.key 32
printf %s "$issuer" > issuer
