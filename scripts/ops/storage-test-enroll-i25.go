// Command storage-test-enroll-i25 registers only the fixed disposable images
// used by the iStoreOS 25 smoke scripts. It is never installed with Quickstart.
package main

import (
	"fmt"
	"os"

	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
)

func main() {
	if os.Geteuid() != 0 || len(os.Args) != 2 {
		os.Exit(2)
	}
	base := "/etc/quickstart/storage/test-disks/"
	var names []string
	switch os.Args[1] {
	case "ordinary", "lvm":
		names = []string{"quickstart-retirement-i25-r1.img"}
	case "raid":
		names = []string{"quickstart-raid-r7-a.img", "quickstart-raid-r7-b.img"}
	default:
		os.Exit(2)
	}
	for _, name := range names {
		if err := labsource.Enroll(base + name); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
