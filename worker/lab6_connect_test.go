// Lab 6: characterization tests for how Sync connects to the data and cache stores.
// The existing Sync test only covers SQLite (through the master). These cover a
// direct connection and a failed connection. No database server is needed,
// because the Redis and MongoDB clients connect lazily.
package worker

import (
	"encoding/json"
	"testing"

	"github.com/gorse-io/gorse/config"
	"github.com/gorse-io/gorse/protocol"
	"github.com/gorse-io/gorse/storage/cache"
	"github.com/gorse-io/gorse/storage/data"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func syncWithStoresLab6(t *testing.T, dataStore, cacheStore string) *Worker {
	master := newMockMaster(t)
	cfg := config.GetDefaultConfig()
	assert.NoError(t, json.Unmarshal([]byte(master.meta.Config), cfg))
	cfg.Database.DataStore = dataStore
	cfg.Database.CacheStore = cacheStore
	bytes, err := json.Marshal(cfg)
	assert.NoError(t, err)
	master.meta.Config = string(bytes)
	go master.Start(t)
	t.Cleanup(master.Stop)
	conn, err := grpc.Dial(<-master.addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.NoError(t, err)
	node := &Worker{
		Pipeline: Pipeline{
			Config:      config.GetDefaultConfig(),
			CacheClient: new(cache.NoDatabase),
			DataClient:  new(data.NoDatabase),
		},
		testMode:     true,
		masterClient: protocol.NewMasterClient(conn),
		syncedChan:   make(chan struct{}, 1),
	}
	node.Sync()
	return node
}

func TestLab6SyncConnectsStoresDirectly(t *testing.T) {
	node := syncWithStoresLab6(t, "mongodb://127.0.0.1:1/gorse", "redis://127.0.0.1:1/0")
	assert.IsType(t, &data.MongoDB{}, node.DataClient)
	assert.IsType(t, &cache.Redis{}, node.CacheClient)
	assert.Equal(t, "mongodb://127.0.0.1:1/gorse", node.dataPath)
	assert.Equal(t, "redis://127.0.0.1:1/0", node.cachePath)
}

func TestLab6SyncDataStoreFailure(t *testing.T) {
	node := syncWithStoresLab6(t, "unknown://data", "redis://127.0.0.1:1/0")
	// the failed result is still assigned, the path is not remembered (so the
	// next round retries) and the cache store is not touched in this round
	assert.Nil(t, node.DataClient)
	assert.Empty(t, node.dataPath)
	assert.IsType(t, &cache.NoDatabase{}, node.CacheClient)
	assert.Empty(t, node.cachePath)
}

func TestLab6SyncCacheStoreFailure(t *testing.T) {
	node := syncWithStoresLab6(t, "mongodb://127.0.0.1:1/gorse", "unknown://cache")
	assert.IsType(t, &data.MongoDB{}, node.DataClient)
	assert.Nil(t, node.CacheClient)
	assert.Equal(t, "mongodb://127.0.0.1:1/gorse", node.dataPath)
	assert.Empty(t, node.cachePath)
}
