"""A tiny stock keeper."""


class Inventory:
    def __init__(self):
        self._counts = {}

    def add(self, name, qty):
        """Add qty items called name."""
        if qty <= 0:
            raise ValueError("qty must be positive")
        self._counts[name] = self._counts.get(name, 0) + qty

    def count(self, name):
        """Return how many items called name there are."""
        return self._counts.get(name, 0)

    def names(self):
        """Return the names of the items in stock, sorted."""
        return sorted(self._counts)
