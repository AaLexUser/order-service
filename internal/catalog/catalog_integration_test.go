package catalog_test

import (
	"context"
	"testing"

	catalogv1 "example.com/order-service/gen/catalog/v1"
	"example.com/order-service/internal/catalog"
	"example.com/order-service/internal/db/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func names(products []*catalogv1.Product) []string {
	result := []string{}
	for _, product := range products {
		result = append(result, product.GetName())
	}
	return result
}

func TestServerReadsProducts(t *testing.T) {
	server := catalog.NewServer(catalog.NewPostgresRepository(testdb.Connect(t, "catalog")))
	ctx := context.Background()

	all, err := server.ListProducts(ctx, &catalogv1.ListProductsRequest{})
	require.NoError(t, err)
	require.Equal(t, []string{"Keyboard", "Mouse", "Monitor"}, names(all.GetProducts()))
	assert.Equal(t, int64(150000), all.GetProducts()[0].GetPrice())

	tests := []struct {
		name string
		ids  []int64
		want []string
	}{
		{"existing and unknown", []int64{all.GetProducts()[2].GetId(), 999}, []string{"Monitor"}},
		{"no IDs", nil, []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			batch, err := server.BatchGetProducts(ctx, &catalogv1.BatchGetProductsRequest{Ids: tc.ids})
			require.NoError(t, err)
			assert.Equal(t, tc.want, names(batch.GetProducts()))
		})
	}
}
