package guestfs

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
)

// ExtractDisk copies one owner-exported QCOW2, never a host-supplied path.
// Container rootfs directories and additional disk images are rejected.
func ExtractDisk(ctx context.Context, input io.Reader, destination *os.File, limit int64) error {
	if destination == nil || limit <= 0 {
		return errors.New("GUEST_IMAGE_BUDGET_INVALID")
	}
	buffer := bufio.NewReader(input)
	var stream io.Reader = buffer
	if prefix, err := buffer.Peek(2); err == nil && bytes.Equal(prefix, []byte{0x1f, 0x8b}) {
		z, err := gzip.NewReader(buffer)
		if err != nil {
			return err
		}
		defer z.Close()
		stream = z
	}
	reader := tar.NewReader(stream)
	found := false
	metadataBytes := int64(0)
	for count := 0; ; count++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if count > 1024 {
			return errors.New("GUEST_IMAGE_ENTRY_LIMIT")
		}
		h, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(h.Name, "./")
		if name == "rootfs.img" || name == "rootfs.qcow2" {
			if found {
				return unsupported("导出包包含多个磁盘")
			}
			found = true
			if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA && h.Typeflag != tar.TypeGNUSparse || h.Size <= 0 || h.Size > limit {
				return errors.New("GUEST_IMAGE_CAPACITY: 来宾导出磁盘超过工作区预算或不是普通文件")
			}
			if err = copyFile(ctx, destination, reader, h.Size); err != nil {
				return err
			}
			continue
		}
		if name != "metadata.yaml" && name != "templates" && !strings.HasPrefix(name, "templates/") {
			return unsupported("未识别的 VM 导出包结构")
		}
		if h.Size < 0 || h.Size > 1024*1024-metadataBytes {
			return errors.New("GUEST_IMAGE_METADATA_LIMIT")
		}
		metadataBytes += h.Size
	}
	if !found {
		return errors.New("GUEST_IMAGE_DISK_MISSING")
	}
	return destination.Sync()
}

func copyFile(ctx context.Context, dest io.Writer, source io.Reader, size int64) error {
	buffer := make([]byte, 128*1024)
	for size > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.ReadFull(source, buffer[:min(size, int64(len(buffer)))])
		if n > 0 {
			written, e := dest.Write(buffer[:n])
			if e != nil {
				return e
			}
			if written != n {
				return io.ErrShortWrite
			}
			size -= int64(n)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// QCOWSize validates linkage/encryption/features before QEMU can interpret the
// export. Force qcow2 when invoking QEMU: never auto-probe arbitrary protocols.
func QCOWSize(reader io.ReaderAt, limit uint64) (uint64, error) {
	h := make([]byte, 104)
	if _, err := reader.ReadAt(h, 0); err != nil {
		return 0, err
	}
	version := binary.BigEndian.Uint32(h[4:8])
	if string(h[:4]) != "QFI\xfb" || version != 2 && version != 3 {
		return 0, unsupported("磁盘封装不是 QCOW2 v2/v3")
	}
	if binary.BigEndian.Uint64(h[8:16]) != 0 || binary.BigEndian.Uint32(h[16:20]) != 0 {
		return 0, unsupported("外部 backing file")
	}
	if binary.BigEndian.Uint32(h[32:36]) != 0 {
		return 0, unsupported("QCOW2 加密")
	}
	if version == 3 && binary.BigEndian.Uint64(h[72:80]) & ^uint64(0x18) != 0 {
		return 0, unsupported("脏、损坏、外部 data file 或未知 QCOW2 特性")
	}
	size := binary.BigEndian.Uint64(h[24:32])
	if size < 4096 || size%512 != 0 || size > limit {
		return 0, errors.New("GUEST_IMAGE_CAPACITY: 来宾磁盘逻辑容量超过可核实的工作区预算")
	}
	return size, nil
}
