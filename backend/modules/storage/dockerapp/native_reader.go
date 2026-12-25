package dockerapp

import "github.com/istoreos/quickstart/backend/modules/storage/inventory"

func newNativeReader() *inventory.Collector { return inventory.New(inventory.SystemHost{}) }
