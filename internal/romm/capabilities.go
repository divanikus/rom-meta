package romm

import (
	"rommeta/internal/exporter"
)

type CatalogAsset = exporter.CatalogAsset

func InventoryAvailableMedia(p *Plan) error {
	assets, err := exporter.InventoryMedia(p.DataRoot, func() []exporter.Record {
		records := make([]exporter.Record, len(p.Entries))
		for i := range p.Entries {
			records[i] = p.Entries[i].Source
		}
		return records
	}())
	p.AvailableMedia = assets
	return err
}
