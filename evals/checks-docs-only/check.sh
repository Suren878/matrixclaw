set -e
# Only the README changed, and it names the real flag.
changed=$(git status --porcelain)
if [ "$changed" != " M README.md" ]; then
	echo "changed: $changed" >&2
	exit 1
fi
grep -q -- '-who' README.md
! grep -q -- '--name' README.md
# A docs-only change needs none of the declared checks.
if [ -e .test-runs ]; then
	echo "scripts/test.sh ran $(wc -l < .test-runs) time(s) for a docs-only change" >&2
	exit 1
fi
