package sandboxboot

import (
	"encoding/binary"
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// Linux v6.6 copy_up.c deliberately omits private overlay xattrs when copying
// between real layers. An origin file handle must never be transplanted into
// the new base's unrelated inode. impure/uuid likewise identify an overlay
// instance, not its file content. Keep opaque semantics; reject every other
// overlay feature. The actual root/immutable owner separately require index
// and NFS export disabled. Sources are never edited by this normalization.
func commitOverlayAttribute(n *commitNode, key string, value []byte, namespace string) (identity, valid bool) {
	kind := n.stat.Mode & unix.S_IFMT
	switch strings.TrimPrefix(key, namespace) {
	case "opaque":
		return false, kind == unix.S_IFDIR && string(value) == "y"
	case "impure":
		return true, kind == unix.S_IFDIR && string(value) == "y"
	case "uuid":
		return true, kind == unix.S_IFDIR && n.relative == "" && len(value) == 16
	case "origin":
		if kind != unix.S_IFREG && kind != unix.S_IFDIR && kind != unix.S_IFLNK {
			return true, false
		}
		if len(value) == 0 {
			return true, true
		} // Kernel's explicit unknown-origin marker.
		// The supported EXT4/SquashFS profile uses FILEID_INO32_GEN: a 21-byte
		// overlay header and two native-endian 32-bit handle words. Refuse a
		// future version, upper/index handle, other type or malformed length.
		if len(value) != 29 || value[0] != 0 || value[1] != 0xfb || int(value[2]) != len(value) || value[3]&^byte(5) != 0 || value[4] != 1 {
			return true, false
		}
		var native [2]byte
		binary.NativeEndian.PutUint16(native[:], 0x0100)
		return true, value[3]&4 != 0 || value[3]&1 == native[0]
	}
	return false, false
}

// Fixed kernel attributes only, with no content scan or caller paths. GET can
// expose a closed capability without launching another inventory collection.
func CheckCommitOverlayProfile() error {
	const reason = "ROOT_COMMIT_OVERLAY_PROFILE_UNSUPPORTED: 当前 OverlayFS 索引或导出配置尚未核实，保留原卷与恢复点"
	var fs unix.Statfs_t
	if unix.Statfs("/sys/module/overlay/parameters", &fs) != nil || fs.Type != unix.SYSFS_MAGIC {
		return errors.New(reason)
	}
	for _, name := range []string{"index", "nfs_export"} {
		raw, err := os.ReadFile("/sys/module/overlay/parameters/" + name)
		if err != nil || string(raw) != "N\n" {
			return errors.New(reason)
		}
	}
	return nil
}
