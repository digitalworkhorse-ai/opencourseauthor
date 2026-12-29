#!/bin/sh
# Run once, by the publisher. Gives the Apple certificate and the key for the
# notarization to the release workflow on GitHub.
#
#   add-mac-certificate.sh <mac.key> <developerID_application.cer> <AuthKey_ID.p8> <issuer ID>
set -eu
cd "$(dirname "$0")/.."
key=$1 cer=$2 notary=$3 issuer=$4
id=$(basename "$notary" .p8)
id=${id#AuthKey_}
umask 077
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

openssl x509 -inform DER -in "$cer" -out "$tmp/certificate.pem"
name=$(openssl x509 -in "$tmp/certificate.pem" -noout -subject)
case $name in *"Developer ID Application"*) ;; *) echo "Wrong kind of certificate: $name"; exit 1 ;; esac
if [ "$(openssl x509 -in "$tmp/certificate.pem" -noout -pubkey)" != "$(openssl pkey -in "$key" -pubout)" ]; then
	echo "The certificate does not belong to this key."
	exit 1
fi
openssl pkey -in "$notary" -noout

openssl rand -hex 24 | tr -d '\n' > "$tmp/password"
# macOS only reads the old encryption of .p12 files.
legacy=
if openssl pkcs12 -help 2>&1 | grep -q -- -legacy; then legacy=-legacy; fi
openssl pkcs12 -export $legacy -inkey "$key" -in "$tmp/certificate.pem" -out "$tmp/certificate.p12" -passout "file:$tmp/password"

base64 < "$tmp/certificate.p12" | gh secret set MAC_CERTIFICATE
gh secret set MAC_CERTIFICATE_PASSWORD < "$tmp/password"
gh secret set NOTARY_KEY < "$notary"
printf %s "$id" | gh secret set NOTARY_KEY_ID
printf %s "$issuer" | gh secret set NOTARY_ISSUER
echo "Done: $name"
