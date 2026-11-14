import unittest

from inventory import Inventory


class InventoryTest(unittest.TestCase):
    def test_add_sums_counts(self):
        inv = Inventory()
        inv.add("bolt", 2)
        inv.add("bolt", 3)
        self.assertEqual(inv.count("bolt"), 5)
        self.assertEqual(inv.names(), ["bolt"])


if __name__ == "__main__":
    unittest.main()
