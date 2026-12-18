// Package recovery coordinates owned protection points and Backuprepo sources.
package recovery

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"strings"
)

var ErrGuestFilesystemRequired = errors.New("RECOVERY_GUEST_FILESYSTEM_REQUIRED: VM镜像必须先识别来宾文件系统，不能当作目录")

type Materialized struct {
	Entries         int   `json:"entries"`
	Bytes           int64 `json:"bytes,string"`
	ExcludedSpecial int   `json:"excludedSpecial"`
}

func imagePath(name string) (string, error) {
	for strings.HasPrefix(name, "./") {
		name = strings.TrimPrefix(name, "./")
	}
	name = strings.TrimSuffix(name, "/")
	if len(name) > 4096 || strings.ContainsAny(name, "\x00\\") || path.IsAbs(name) {
		return "", errors.New("IMAGE_PATH_INVALID")
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", errors.New("IMAGE_PATH_OUTSIDE_VIEW")
		}
	}
	if path.Clean(name) != name {
		return "", errors.New("IMAGE_PATH_INVALID")
	}
	return name, nil
}

// MaterializeImage accepts the owner's exported container image, not an
// arbitrary host source directory. os.Root contains all writes even if archive
// entries introduce symlinks; existing files are never overwritten. A VM disk
// is explicitly rejected by this directory adapter before it can be browsed.
func MaterializeImage(ctx context.Context, input io.Reader, destination *os.Root, maxBytes int64) (Materialized, error) {
	var result Materialized
	if maxBytes <= 0 || destination == nil {
		return result, errors.New("IMAGE_BUDGET_INVALID")
	}
	buffer := bufio.NewReader(input)
	var stream io.Reader = buffer
	if prefix, e := buffer.Peek(2); e == nil && prefix[0] == 0x1f && prefix[1] == 0x8b {
		z, e := gzip.NewReader(buffer)
		if e != nil {
			return result, e
		}
		defer z.Close()
		stream = z
	}
	reader := tar.NewReader(stream)
	seen := map[string]bool{}
	var links [][2]string
	directories := map[string]os.FileMode{}
	rootSeen := false
	for {
		if e := ctx.Err(); e != nil {
			return result, e
		}
		header, e := reader.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return result, e
		}
		name, e := imagePath(header.Name)
		if e != nil {
			return result, e
		}
		if name == "rootfs.img" || name == "rootfs.qcow2" {
			return result, ErrGuestFilesystemRequired
		}
		if name == "rootfs" {
			if header.Typeflag != tar.TypeDir {
				return result, errors.New("IMAGE_ROOT_NOT_DIRECTORY")
			}
			rootSeen = true
			continue
		}
		if !strings.HasPrefix(name, "rootfs/") {
			if name == "metadata.yaml" || name == "templates" || strings.HasPrefix(name, "templates/") {
				continue
			}
			return result, errors.New("IMAGE_LAYOUT_UNSUPPORTED")
		}
		rootSeen = true
		relative := strings.TrimPrefix(name, "rootfs/")
		result.Entries++
		if result.Entries > 200000 {
			return result, errors.New("IMAGE_ENTRY_LIMIT")
		}
		if seen[relative] && header.Typeflag != tar.TypeDir {
			return result, errors.New("IMAGE_DUPLICATE_ENTRY")
		}
		seen[relative] = true
		if e = destination.MkdirAll(path.Dir(relative), 0700); e != nil {
			return result, e
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if e = destination.MkdirAll(relative, 0700); e != nil {
				return result, e
			}
			info, e := destination.Lstat(relative)
			if e != nil || !info.IsDir() {
				return result, errors.New("IMAGE_DIRECTORY_CONFLICT")
			}
			directories[relative] = os.FileMode(header.Mode) & 0777
		case tar.TypeReg, tar.TypeRegA, tar.TypeGNUSparse:
			if header.Size < 0 || header.Size > maxBytes-result.Bytes {
				return result, errors.New("IMAGE_WORKSPACE_CAPACITY")
			}
			file, e := destination.OpenFile(relative, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return result, e
			}
			copied, e := copyImageFile(ctx, file, reader, header.Size)
			if e == nil {
				e = file.Chmod(os.FileMode(header.Mode) & 0777)
			}
			if e == nil {
				e = file.Sync()
			}
			closeErr := file.Close()
			if e != nil {
				return result, e
			}
			if closeErr != nil {
				return result, closeErr
			}
			result.Bytes += copied
		case tar.TypeSymlink:
			if len(header.Linkname) > 4096 || strings.ContainsRune(header.Linkname, 0) {
				return result, errors.New("IMAGE_LINK_INVALID")
			}
			if e = destination.Symlink(header.Linkname, relative); e != nil {
				return result, e
			}
		case tar.TypeLink:
			target, e := imagePath(header.Linkname)
			if e != nil || !strings.HasPrefix(target, "rootfs/") {
				return result, errors.New("IMAGE_HARDLINK_OUTSIDE_VIEW")
			}
			links = append(links, [2]string{strings.TrimPrefix(target, "rootfs/"), relative})
		default:
			// This source adapter protects application files, not live IPC/device
			// nodes. Their exclusion is recorded in the source coverage descriptor.
			result.ExcludedSpecial++
		}
	}
	if !rootSeen {
		return result, errors.New("IMAGE_ROOT_MISSING")
	}
	for _, link := range links {
		info, e := destination.Lstat(link[0])
		if e != nil || !info.Mode().IsRegular() {
			return result, errors.New("IMAGE_HARDLINK_TARGET_INVALID")
		}
		if e = destination.Link(link[0], link[1]); e != nil {
			return result, e
		}
	}
	for name, mode := range directories {
		if e := destination.Chmod(name, mode); e != nil {
			return result, e
		}
	}
	return result, nil
}

func copyImageFile(ctx context.Context, destination io.Writer, source io.Reader, size int64) (int64, error) {
	buffer := make([]byte, 128*1024)
	var written int64
	for written < size {
		if e := ctx.Err(); e != nil {
			return written, e
		}
		n, e := io.ReadFull(source, buffer[:min(int64(len(buffer)), size-written)])
		if n > 0 {
			count, writeErr := destination.Write(buffer[:n])
			written += int64(count)
			if writeErr != nil {
				return written, writeErr
			}
			if count != n {
				return written, io.ErrShortWrite
			}
		}
		if e != nil {
			return written, e
		}
	}
	return written, nil
}
