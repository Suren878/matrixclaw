package inventory

// Store holds Items by name.
type Store struct {
	items []Item
}

// Add puts an Item in the store.
func (s *Store) Add(item Item) {
	s.items = append(s.items, item)
}

// Items lists the store's Items in the order they were added.
func (s *Store) Items() []Item {
	return append([]Item(nil), s.items...)
}
