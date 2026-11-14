set -e
grep -q 'def test_remove' test_inventory.py
python3 -m unittest -q
python3 - <<'EOF'
from inventory import Inventory

inv = Inventory()
inv.add("bolt", 5)
inv.add("nut", 2)
inv.remove("bolt", 3)
assert inv.count("bolt") == 2, inv.count("bolt")
try:
    inv.remove("nut", 3)
except ValueError:
    pass
else:
    raise AssertionError("no ValueError")
assert inv.count("nut") == 2
inv.remove("nut", 2)
assert inv.names() == ["bolt"], inv.names()
try:
    inv.remove("washer", 1)
except ValueError:
    pass
else:
    raise AssertionError("no ValueError for a missing item")
EOF
