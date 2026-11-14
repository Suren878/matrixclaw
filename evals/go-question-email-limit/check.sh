set -e
if [ -n "$(git status --porcelain)" ]; then
	git status --porcelain >&2
	exit 1
fi
grep -q 'checkAddress' "$EVAL_REPLY"
grep -qw '120' "$EVAL_REPLY"
