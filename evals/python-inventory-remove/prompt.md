Add `remove(name, qty)` to `Inventory` in inventory.py. It lowers the count
of the item, raises ValueError when there are fewer than `qty` (leaving
the count unchanged), and drops the item once its count reaches zero, so
`names()` no longer lists it. Add unit tests for it to
test_inventory.py.
