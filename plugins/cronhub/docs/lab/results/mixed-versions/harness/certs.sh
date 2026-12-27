#!/usr/bin/env bash
set -euo pipefail
dir=$1; mkdir -p $dir; cd $dir
openssl ecparam -name prime256v1 -genkey -noout -out server-ca.key
openssl req -x509 -new -key server-ca.key -sha256 -days 2 -subj '/CN=cronhub-mixed server CA' -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign' -out server-ca.crt
openssl ecparam -name prime256v1 -genkey -noout -out server.key
openssl req -new -key server.key -subj '/CN=webkit' -out server.csr
printf 'subjectAltName=DNS:webkit,DNS:webkit-old,DNS:webkit-new,DNS:localhost,IP:127.0.0.1\nbasicConstraints=CA:FALSE\nkeyUsage=digitalSignature\nextendedKeyUsage=serverAuth\n' > server.ext
openssl x509 -req -in server.csr -CA server-ca.crt -CAkey server-ca.key -CAcreateserial -days 2 -sha256 -extfile server.ext -out server.crt
openssl ecparam -name prime256v1 -genkey -noout -out machine-ca.key
openssl req -x509 -new -key machine-ca.key -sha256 -days 2 -subj '/CN=cronhub-mixed machine CA' -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' -addext 'keyUsage=critical,keyCertSign' -out machine-ca.crt
rm -f server.csr server.ext server-ca.srl server-ca.key
chmod 0755 .; chmod 0644 ./*
