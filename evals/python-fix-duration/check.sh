set -e
git diff --quiet HEAD -- test_duration.py
python3 -m unittest -q
python3 -c 'from duration import parse_duration as p; assert p("2h5m10s") == 7510, p("2h5m10s"); assert p("45s") == 45; assert p("3m") == 180'
