package guestfs

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestVMArchiveAcceptsOneBoundedRegularDiskOnly(t *testing.T) {
	for _, names := range [][]string{{"metadata.yaml", "rootfs.img"}, {"rootfs.img", "rootfs.qcow2"}, {"../rootfs.img"}, {"rootfs/data"}} {
		var input bytes.Buffer
		writer := tar.NewWriter(&input)
		for _, name := range names {
			if err := writer.WriteHeader(&tar.Header{Name: name, Size: 4, Typeflag: tar.TypeReg, Mode: 0600}); err != nil {
				t.Fatal(err)
			}
			writer.Write([]byte("disk"))
		}
		writer.Close()
		file, err := os.OpenFile(filepath.Join(t.TempDir(), "disk"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			t.Fatal(err)
		}
		err = ExtractDisk(context.Background(), &input, file, 1024)
		file.Close()
		if (err == nil) != (len(names) == 2 && names[0] == "metadata.yaml") {
			t.Fatal(names, err)
		}
	}
}
