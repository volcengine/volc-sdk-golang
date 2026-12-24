package vikingdb

type CollectionClient struct {
	Collection //
}

// NewCollectionClient accepts an optional session token for temporary credentials.
func NewCollectionClient(collection string, host string, region string, ak string, sk string, schema string, sessionToken ...string) *CollectionClient {
	vikingdbService := NewVikingDBService(host, region, ak, sk, schema, sessionToken...)
	return &CollectionClient{
		Collection: Collection{
			CollectionName:  collection,
			VikingDBService: vikingdbService,
			isClient:        true,
			PrimaryKey:      "__primary_key",
		},
	}
}
