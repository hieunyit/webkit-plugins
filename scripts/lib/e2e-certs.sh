#!/usr/bin/env bash
# Throwaway TLS material for the E2E stack, generated at test time and never
# committed. Two independent CAs: one signs the Webkit server certificate (the
# runner trusts it through ca_file), the other is Webkit's machine CA that signs
# runner client certificates (tls.* / machine_ca.* config keys).
#
# e2e_make_certs <dir> [extra-host ...]
# Extra hosts (DNS names or IP addresses) are added to the server certificate
# SAN, so runners on other machines can verify the demo host.
e2e_make_certs() {
	local dir="$1" san='DNS:webkit,DNS:localhost,IP:127.0.0.1' host
	shift
	for host in "$@"; do
		[[ -n "$host" ]] || continue
		if [[ "$host" =~ ^[0-9.]+$ || "$host" == *:* ]]; then san+=",IP:${host}"; else san+=",DNS:${host}"; fi
	done
	mkdir -p "$dir"
	(
		cd "$dir"
		openssl ecparam -name prime256v1 -genkey -noout -out server-ca.key
		openssl req -x509 -new -key server-ca.key -sha256 -days "${CRONHUB_CERT_DAYS:-2}" -subj '/CN=cronhub-e2e server CA' \
			-addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign' -out server-ca.crt
		openssl ecparam -name prime256v1 -genkey -noout -out server.key
		openssl req -new -key server.key -subj '/CN=webkit' -out server.csr
		printf 'subjectAltName=%s\nbasicConstraints=CA:FALSE\nkeyUsage=digitalSignature\nextendedKeyUsage=serverAuth\n' "$san" > server.ext
		openssl x509 -req -in server.csr -CA server-ca.crt -CAkey server-ca.key -CAcreateserial \
			-days "${CRONHUB_CERT_DAYS:-2}" -sha256 -extfile server.ext -out server.crt
		openssl ecparam -name prime256v1 -genkey -noout -out machine-ca.key
		openssl req -x509 -new -key machine-ca.key -sha256 -days "${CRONHUB_CERT_DAYS:-2}" -subj '/CN=cronhub-e2e machine CA' \
			-addext 'basicConstraints=critical,CA:TRUE,pathlen:0' -addext 'keyUsage=critical,keyCertSign' -out machine-ca.crt
		rm -f server.csr server.ext server-ca.srl server-ca.key
		# Bind-mounted into containers that run as other uids; the material is
		# throwaway and lives in a private temp directory.
		chmod 0755 .
		chmod 0644 ./*
	)
}
