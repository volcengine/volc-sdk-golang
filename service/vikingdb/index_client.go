package vikingdb

type IndexClient struct {
	Index //
}

// NewIndexClient accepts an optional session token for temporary credentials.
func NewIndexClient(collection string, index string, host string, region string, ak string, sk string, schema string, sessionToken ...string) *IndexClient {
	vikingdbService := NewVikingDBService(host, region, ak, sk, schema, sessionToken...)
	return &IndexClient{
		Index: Index{
			CollectionName:  collection,
			IndexName:       index,
			VikingDBService: vikingdbService,
			isClient:        true,
			primaryKey:      "__primary_key",
		},
	}
}
