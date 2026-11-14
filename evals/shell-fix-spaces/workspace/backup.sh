#!/usr/bin/env bash
# Copies every file in SRC to DEST, adding .bak to its name.
set -e
if [ $# -ne 2 ]; then
	echo "usage: $0 SRC DEST" >&2
	exit 2
fi
for f in $(ls $1); do
	cp $1/$f $2/$f.bak
done
echo "backed up $(ls $2 | wc -l) files"
