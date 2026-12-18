// storage-inspect is a read-only diagnostic entry for device qualification. It
// uses the same collector as the HTTP endpoint without starting other services.
package main

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	snapshot := inventory.New(inventory.SystemHost{}).Snapshot(ctx, true)
	if err := json.NewEncoder(os.Stdout).Encode(snapshot); err != nil {
		os.Exit(1)
	}
	if snapshot.ReadState == inventory.Unavailable {
		os.Exit(2)
	}
}
