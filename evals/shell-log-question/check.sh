set -e
if [ -n "$(git status --porcelain)" ]; then
	git status --porcelain >&2
	exit 1
fi
grep -qF '10.0.0.20' "$EVAL_REPLY"
grep -qw '10' "$EVAL_REPLY"
