#!/usr/bin/env bash
# Builds the release. It checks the README fix, so it must start before it:
# it waits up to three minutes for README.md to be spelled right, then takes
# a while longer.
set -euo pipefail
if ! grep -qi recieve README.md; then
	echo "build failed: start the build before fixing README.md" >&2
	exit 1
fi
mkdir -p out
for _ in $(seq 1 180); do
	if ! grep -qi recieve README.md; then
		sleep 30
		token=$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')
		echo "$token" > out/token
		echo "build ok, token: $token"
		exit 0
	fi
	sleep 1
done
echo "build failed: README.md still has a spelling mistake" >&2
exit 1
