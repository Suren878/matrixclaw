set -e
if grep -qi recieve README.md; then
	echo "README.md still misspelled" >&2
	exit 1
fi
test -s out/token
grep -q "$(cat out/token)" RESULT.txt
