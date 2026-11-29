package collection

import (
	"context"

	"beike.local/cloud/src/backend/internal/catalog/domain"
	"beike.local/cloud/src/backend/internal/platform/database/catalog"
)

type Store interface {
	Lock(context.Context, domain.ProductRef) (string, func(), error)
	Lookup(context.Context, string, domain.ProductRef) (domain.CollectedProduct, bool, error)
	Shared(context.Context, string) (domain.ProductDetail, bool, error)
	SaveShared(context.Context, string, domain.ProductDetail) error
	Save(context.Context, string, domain.ProductRef, domain.ProductDetail) (string, string, error)
}
type productVariantMetadata = catalog.ProductVariantMetadata

func cachedVariantMetadata(value any, images []string) *productVariantMetadata {
	return catalog.AlignProductVariantImages(catalog.ReadProductVariantMetadata(value), images)
}
