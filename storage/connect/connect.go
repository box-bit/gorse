// Copyright 2026 gorse Project Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package connect opens the data store and the cache store of a server or
// worker node. SQLite files live on the master node, so a node cannot open them
// itself and reaches them through the master instead.
package connect

import (
	"strings"

	"github.com/gorse-io/gorse/common/log"
	"github.com/gorse-io/gorse/config"
	"github.com/gorse-io/gorse/storage"
	"github.com/gorse-io/gorse/storage/cache"
	"github.com/gorse-io/gorse/storage/data"
	"go.uber.org/zap"
	"google.golang.org/grpc"
)

// DataStore connects to the data store named in the configuration.
func DataStore(cfg *config.DatabaseConfig, master *grpc.ClientConn) (data.Database, error) {
	if strings.HasPrefix(cfg.DataStore, storage.SQLitePrefix) {
		log.Logger().Info("connect data store via master")
		return data.NewProxyClient(master), nil
	}
	log.Logger().Info("connect data store",
		zap.String("database", log.RedactDBURL(cfg.DataStore)))
	return data.Open(cfg.DataStore, cfg.DataTablePrefix, cfg.StorageOptions(cfg.DataStore)...)
}

// CacheStore connects to the cache store named in the configuration.
func CacheStore(cfg *config.DatabaseConfig, master *grpc.ClientConn) (cache.Database, error) {
	if strings.HasPrefix(cfg.CacheStore, storage.SQLitePrefix) {
		log.Logger().Info("connect cache store via master")
		return cache.NewProxyClient(master), nil
	}
	log.Logger().Info("connect cache store",
		zap.String("database", log.RedactDBURL(cfg.CacheStore)))
	return cache.Open(cfg.CacheStore, cfg.CacheTablePrefix, cfg.StorageOptions(cfg.CacheStore)...)
}
