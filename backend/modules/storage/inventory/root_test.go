package inventory

import (
	"strings"
	"testing"
)

const externalRoot = "1 0 8:17 / /ext_overlay rw - ext4 /dev/sdb1 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/overlay/upper:/,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work\n"

func TestInspectActualHostRoot(t *testing.T) {
	for _, tc := range []struct {
		name, raw, mount string
		valid            bool
	}{
		{"external", externalRoot, "/ext_overlay", true},
		{"base", strings.ReplaceAll(externalRoot, "/ext_overlay", "/overlay"), "/overlay", true},
		{"container does not replace host", externalRoot + "3 1 0:41 / /mnt/docker/merged rw - overlay overlay rw,lowerdir=/x,upperdir=/mnt/docker/diff,workdir=/mnt/docker/work\n", "/ext_overlay", true},
		{"root missing", "1 0 8:17 / /ext_overlay rw - ext4 /dev/sdb1 rw\n", "", false},
		{"two roots", externalRoot + "4 1 0:42 / / rw - overlay overlay rw,lowerdir=/x,upperdir=/x/u,workdir=/x/w\n", "", false},
		{"read only", strings.ReplaceAll(externalRoot, "rw - ext4", "ro - ext4"), "", false},
		{"root overlay read only", strings.ReplaceAll(externalRoot, "rw - overlay", "ro - overlay"), "", false},
		{"bind subdirectory", strings.Replace(externalRoot, "8:17 / /ext_overlay", "8:17 /nested /ext_overlay", 1), "", false},
		{"work elsewhere", strings.ReplaceAll(externalRoot, "workdir=/ext_overlay/work", "workdir=/overlay/work"), "", false},
		{"unknown fs", strings.ReplaceAll(externalRoot, "- ext4", "- xfs"), "", false},
		{"nonstandard root", strings.ReplaceAll(externalRoot, "/ext_overlay", "/mnt/root"), "", false},
		{"duplicate mount", externalRoot + "5 1 8:18 / /ext_overlay rw - ext4 /dev/sdc1 rw\n", "", false},
		{"duplicate option", strings.ReplaceAll(externalRoot, "workdir=", "upperdir=/bad,workdir="), "", false},
		{"non clean path", strings.ReplaceAll(externalRoot, "upperdir=/ext_overlay/upper", "upperdir=/ext_overlay/../upper"), "", false},
		{"nested upper bind", externalRoot + "5 1 8:18 / /ext_overlay/upper rw - ext4 /dev/sdc1 rw\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := InspectRootOverlay([]byte(tc.raw))
			if (err == nil) != tc.valid {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if tc.valid && (result.MountPoint != tc.mount || result.Device != "8:17") {
				t.Fatalf("wrong root: %+v", result)
			}
		})
	}
}

func TestPreparedRootDoesNotMistakeSquashfsOrContainerForPivotTarget(t *testing.T) {
	prepared := strings.Replace(externalRoot, "/ / rw - overlay", "/ /mnt rw - overlay", 1) + "3 0 8:2 / / ro - squashfs /dev/root ro\n"
	if _, err := InspectPreparedRoot([]byte(prepared)); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectRootOverlay([]byte(prepared)); err == nil {
		t.Fatal("unpivoted root acknowledged")
	}
	container := strings.Replace(prepared, "/ /mnt rw - overlay", "/ /mnt/docker/merged rw - overlay", 1)
	if _, err := InspectPreparedRoot([]byte(container)); err == nil {
		t.Fatal("container acknowledged as prepared root")
	}
}
