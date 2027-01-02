package usecases

import (
	"context"
	"fmt"

	"github.com/claudioed/seller-inbound/internal/domain/inboundplan"
	"github.com/claudioed/seller-inbound/internal/domain/inboundshipment"
	"github.com/claudioed/seller-inbound/internal/domain/network"
	"github.com/claudioed/seller-inbound/internal/domain/shared"
)

const evItemCreated = "CatalogItemCreated"

// ApplyCatalogItemCreated records offer-availability's CatalogItemCreated in
// the local copy of the catalogue items (ADR 0029).
func (s *Service) ApplyCatalogItemCreated(ctx context.Context, eventID, catalogItemID string) error {
	return s.consume(ctx, eventID, evItemCreated, func(ctx context.Context) error {
		if !shared.ValidID(catalogItemID) {
			return shared.Invalid("catalogItemId must be a valid id")
		}
		return s.d.Items.Record(ctx, catalogItemID)
	})
}

// checkCatalogue refuses a plan the local catalogue copy cannot honour (ADR
// 0029): every line names a known item, and a CASE_PACKED line is a whole
// number of the cases of an ACTIVE CASE level with its GTIN. The copy is
// event-fed, so an item or level not replicated yet is refused too and the
// caller retries.
func (s *Service) checkCatalogue(ctx context.Context, packing inboundplan.PackingOption, lines []inboundplan.Line) error {
	ids := make([]string, len(lines))
	for i, l := range lines {
		ids[i] = l.CatalogItemID
	}
	missing, err := s.d.Items.Missing(ctx, ids)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: item %q is not in the catalogue copy", network.ErrUnknownCatalogItem, missing[0])
	}
	if packing != inboundplan.CasePacked {
		return nil
	}
	for _, l := range lines {
		if err := s.checkWholeCases(ctx, l); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) checkWholeCases(ctx context.Context, l inboundplan.Line) error {
	rows, err := s.d.Packaging.ListByItem(ctx, l.CatalogItemID)
	if err != nil {
		return err
	}
	units, ok := network.ActiveCaseUnits(rows, l.GTIN)
	if !ok {
		return fmt.Errorf("%w: gtin %s is not an active CASE level of item %q",
			inboundshipment.ErrCaseQtyMismatchesGtin, l.GTIN, l.CatalogItemID)
	}
	if l.QtyEaches%units != 0 {
		return fmt.Errorf("%w: %d eaches of item %q are not a whole number of cases of %d",
			inboundshipment.ErrCaseQtyMismatchesGtin, l.QtyEaches, l.CatalogItemID, units)
	}
	return nil
}
