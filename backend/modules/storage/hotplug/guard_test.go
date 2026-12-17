package hotplug

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestHotplugRechecksReplacementMappingWhileHoldingPin(t *testing.T) {
	const uuid = "LVM-OJ8QoQE10kbSE7023XZOWniszNhWBVj0gTbfo9kPodafBDVf9BVxUIT0X782hrZY"
	for _, replacement := range []bool{true, false} {
		t.Run(map[bool]string{true: "replaced-by-owned", false: "still-foreign"}[replacement], func(t *testing.T) {
			pinned, reads, executed := false, 0, false
			var file *os.File
			guard := Guard{ReadFile: func(string) ([]byte, error) { reads++; return []byte(uuid), nil }, OwnedVGs: func() ([]string, error) {
				if pinned && replacement {
					return []string{"OJ8QoQ-E10k-bSE7-023X-ZOWn-iszN-hWBVj0"}, nil
				}
				return []string{strings.Repeat("a", 32)}, nil
			}, Pin: func(string) (*os.File, error) {
				pinned = true
				var err error
				file, err = os.CreateTemp(t.TempDir(), "pin")
				return file, err
			}}
			err := guard.Run("add", "dm-39", func(pin *os.File) error {
				executed = true
				if pin != file {
					t.Fatal("legacy tool did not retain mapping pin")
				}
				if _, err := pin.Stat(); err != nil {
					t.Fatal("pin closed before legacy tool", err)
				}
				return nil
			})
			if err != nil || !pinned || reads != 2 || executed == replacement {
				t.Fatal(pinned, reads, executed, err)
			}
			if _, err = file.Stat(); !errors.Is(err, os.ErrClosed) {
				t.Fatal("mapping pin leaked", err)
			}
		})
	}
}

func TestPrivateGuestLoopsNeverReachAutomaticMountAndForeignLoopsRetainPin(t *testing.T) {
	for _, owned := range []bool{true, false} {
		called := false
		guard := Guard{Pin: func(string) (*os.File, error) { return os.CreateTemp(t.TempDir(), "loop-pin") }, LoopOwned: func(*os.File) (bool, error) { return owned, nil }}
		if err := guard.Run("add", "loop51", func(f *os.File) error {
			called = true
			if f == nil {
				t.Fatal("foreign loop lost its identity pin")
			}
			_, err := f.Stat()
			return err
		}); err != nil || called == owned {
			t.Fatal(owned, called, err)
		}
		guard.Pin = func(string) (*os.File, error) {
			t.Fatal("remove must not reinterpret a replacement loop")
			return nil, nil
		}
		if err := guard.Run("remove", "loop51", func(*os.File) error { t.Fatal("late remove reached old block command"); return nil }); err != nil {
			t.Fatal(err)
		}
	}
}
