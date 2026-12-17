package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
)

func metadata(ctx context.Context, reader *inventory.Collector, native dockerapp.Native, prepare bool) (any, error) {
	status, err := native.Inspect(ctx)
	if err != nil {
		return nil, err
	}
	s := reader.Snapshot(ctx, true)
	safe := false
	for _, r := range s.Resources {
		if r.Kind != "filesystem" || !enrolled(s, r.ID, map[string]bool{}) {
			continue
		}
		for _, mount := range r.Mounts {
			if status.Path == mount || len(status.Path) > len(mount) && status.Path[:len(mount)+1] == mount+"/" {
				safe = true
			}
		}
	}
	if !safe {
		return nil, errors.New("metadata fixture accepts enrolled current Docker filesystem only")
	}
	dir := filepath.Join(status.Path, "m06-copy-metadata")
	literal := filepath.Join(dir, "literal O'Brien $value")
	if prepare {
		if err = os.Mkdir(dir, 0700); err != nil {
			return nil, err
		}
		if err = os.WriteFile(literal, []byte("quickstart-m06-hardlinks-xattr-acl\n"), 0640); err != nil {
			return nil, err
		}
		if err = os.Link(literal, filepath.Join(dir, "hardlink")); err != nil {
			return nil, err
		}
		if err = os.Symlink("literal O'Brien $value", filepath.Join(dir, "symlink")); err != nil {
			return nil, err
		}
		if err = unix.Setxattr(literal, "user.quickstart-m06", []byte("retained-xattr"), 0); err != nil {
			return nil, err
		}
		acl := make([]byte, 4+5*8)
		binary.LittleEndian.PutUint32(acl, 2)
		for i, e := range [][3]uint32{{1, 6, ^uint32(0)}, {2, 4, 1234}, {4, 0, ^uint32(0)}, {16, 4, ^uint32(0)}, {32, 0, ^uint32(0)}} {
			offset := 4 + i*8
			binary.LittleEndian.PutUint16(acl[offset:], uint16(e[0]))
			binary.LittleEndian.PutUint16(acl[offset+2:], uint16(e[1]))
			binary.LittleEndian.PutUint32(acl[offset+4:], e[2])
		}
		if err = unix.Setxattr(literal, "system.posix_acl_access", acl, 0); err != nil {
			return nil, err
		}
		f, e := os.OpenFile(filepath.Join(dir, "sparse"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return nil, e
		}
		if _, e = f.WriteAt([]byte("end"), 16*1024*1024-3); e != nil {
			f.Close()
			return nil, e
		}
		e = f.Sync()
		f.Close()
		if e != nil {
			return nil, e
		}
	}
	var file, hard, sparse unix.Stat_t
	if err = unix.Stat(literal, &file); err != nil {
		return nil, err
	}
	if err = unix.Stat(filepath.Join(dir, "hardlink"), &hard); err != nil {
		return nil, err
	}
	if err = unix.Stat(filepath.Join(dir, "sparse"), &sparse); err != nil {
		return nil, err
	}
	xattr := make([]byte, 4096)
	n, e := unix.Getxattr(literal, "user.quickstart-m06", xattr)
	if e != nil {
		return nil, e
	}
	acl := make([]byte, 4096)
	an, e := unix.Getxattr(literal, "system.posix_acl_access", acl)
	if e != nil {
		return nil, e
	}
	link, e := os.Readlink(filepath.Join(dir, "symlink"))
	if e != nil {
		return nil, e
	}
	raw, e := os.ReadFile(literal)
	if e != nil {
		return nil, e
	}
	hash := sha256.Sum256(raw)
	if file.Ino != hard.Ino || file.Nlink != 2 || sparse.Size != 16*1024*1024 || sparse.Blocks >= 1024 || string(xattr[:n]) != "retained-xattr" || link != "literal O'Brien $value" {
		return nil, errors.New("metadata verification failed")
	}
	return map[string]any{"path": dir, "hardlinkSameInode": true, "hardlinks": file.Nlink, "mode": file.Mode, "uid": file.Uid, "gid": file.Gid, "sparseBytes": sparse.Size, "sparseAllocated512Blocks": sparse.Blocks, "xattr": string(xattr[:n]), "acl": hex.EncodeToString(acl[:an]), "sha256": hex.EncodeToString(hash[:])}, nil
}
