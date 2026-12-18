package filebacking

import (
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func rawFile(t *testing.T) (*os.File, Image) {
	t.Helper()
	f, e := os.OpenFile(filepath.Join(t.TempDir(), "disk.img"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { f.Close() })
	if e = f.Truncate(int64(MinBytes)); e != nil {
		t.Fatal(e)
	}
	var st unix.Stat_t
	if e = unix.Fstat(int(f.Fd()), &st); e != nil {
		t.Fatal(e)
	}
	return f, Image{ID: "0123456789abcdef0123456789abcdef", Bytes: strconv.FormatUint(MinBytes, 10), Inode: st.Ino}
}
func TestRawIdentityRejectsReplacementLinksAndMode(t *testing.T) {
	f, image := rawFile(t)
	if e := unix.Fsetxattr(int(f.Fd()), Attribute, []byte(image.ID), 0); e != nil {
		t.Fatal(e)
	}
	if _, e := Inspect(f, image); e != nil {
		t.Fatal(e)
	}
	changed := image
	changed.Inode++
	if _, e := Inspect(f, changed); e == nil {
		t.Fatal("different inode accepted")
	}
	changed = image
	changed.ID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, e := Inspect(f, changed); e == nil {
		t.Fatal("different enrolment accepted")
	}
	if e := os.Link(f.Name(), f.Name()+".link"); e != nil {
		t.Fatal(e)
	}
	if _, e := Inspect(f, image); e == nil {
		t.Fatal("multiply linked file accepted")
	}
	if e := os.Remove(f.Name() + ".link"); e != nil {
		t.Fatal(e)
	}
	if e := f.Chmod(0666); e != nil {
		t.Fatal(e)
	}
	if _, e := Inspect(f, image); e == nil {
		t.Fatal("publicly writable file accepted")
	}
	if e := f.Chmod(0600); e != nil {
		t.Fatal(e)
	}
	if e := f.Truncate(int64(MinBytes + 512)); e != nil {
		t.Fatal(e)
	}
	if _, e := Inspect(f, image); e == nil {
		t.Fatal("size replacement accepted")
	}
}
func TestRecognizedContainersNeverTreatedAsRaw(t *testing.T) {
	for _, magic := range []string{"QFI\xfb", "KDMV", "# Disk DescriptorFile", "vhdxfile", "LUKS\xba\xbe", "\x1f\x8b", "PK\x03\x04"} {
		t.Run(magic, func(t *testing.T) {
			f, image := rawFile(t)
			image.Inode = 0
			if _, e := f.WriteAt([]byte(magic), 0); e != nil {
				t.Fatal(e)
			}
			if _, e := Inspect(f, image); e == nil {
				t.Fatal("container accepted as raw")
			}
		})
	}
	f, image := rawFile(t)
	image.Inode = 0
	if _, e := f.WriteAt([]byte("conectix"), int64(MinBytes)-512); e != nil {
		t.Fatal(e)
	}
	if _, e := Inspect(f, image); e == nil {
		t.Fatal("VHD accepted")
	}
}
func TestCompleteKernelBindingAndFlags(t *testing.T) {
	stat := unix.Stat_t{Dev: 23, Ino: 42}
	info := &unix.LoopInfo64{Device: 23, Inode: 42, Flags: unix.LO_FLAGS_PARTSCAN}
	image := Image{}
	if !Matches(info, stat) || !OptionsMatch(info, image) {
		t.Fatal("complete binding rejected")
	}
	for _, change := range []string{"device", "inode", "offset", "size", "encryption"} {
		copy := *info
		switch change {
		case "device":
			copy.Device++
		case "inode":
			copy.Inode++
		case "offset":
			copy.Offset = 512
		case "size":
			copy.Sizelimit = 512
		case "encryption":
			copy.Encrypt_type = 1
		}
		if Matches(&copy, stat) {
			t.Fatal(change, "accepted")
		}
	}
	info.Flags |= unix.LO_FLAGS_AUTOCLEAR
	if OptionsMatch(info, image) {
		t.Fatal("lazy detach presented as stable binding")
	}
	info.Flags = unix.LO_FLAGS_READ_ONLY | unix.LO_FLAGS_PARTSCAN
	if OptionsMatch(info, image) {
		t.Fatal("changed read mode accepted")
	}
	image.ReadOnly = true
	if !OptionsMatch(info, image) {
		t.Fatal("readonly binding rejected")
	}
}
