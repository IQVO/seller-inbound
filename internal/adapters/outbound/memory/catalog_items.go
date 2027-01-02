package memory

import "context"

// CatalogItems is the in-memory ports.CatalogItems.
type CatalogItems struct{ s *Store }

// CatalogItems returns the catalogue item double.
func (s *Store) CatalogItems() *CatalogItems { return &CatalogItems{s: s} }

// Record remembers the item.
func (r *CatalogItems) Record(ctx context.Context, id string) error {
	defer r.s.enter(ctx)()
	r.s.items[id] = struct{}{}
	return nil
}

// Missing answers which of the ids are not recorded, in the order given.
func (r *CatalogItems) Missing(ctx context.Context, ids []string) ([]string, error) {
	defer r.s.enter(ctx)()
	var out []string
	for _, id := range ids {
		if _, ok := r.s.items[id]; !ok {
			out = append(out, id)
		}
	}
	return out, nil
}
