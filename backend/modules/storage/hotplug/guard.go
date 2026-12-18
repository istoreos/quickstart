package hotplug

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"
)

// Guard keeps any foreign DM mapping admitted to the legacy tool open until
// that tool exits. Owned mappings are excluded before opening a block FD.
type Guard struct {
	ReadFile  func(string) ([]byte, error)
	OwnedVGs  func() ([]string, error)
	Pin       func(string) (*os.File, error)
	LoopOwned func(*os.File) (bool, error)
}

func pinDM(device string) (*os.File, error) {
	if !dmBlockName.MatchString(device) && !loopBlockName.MatchString(device) {
		return nil, errors.New("invalid virtual block name")
	}
	fd, err := unix.Open("/dev/"+device, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), device)
	var st unix.Stat_t
	deviceID, readError := os.ReadFile("/sys/class/block/" + device + "/dev")
	err = unix.Fstat(fd, &st)
	if err != nil || readError != nil || st.Mode&unix.S_IFMT != unix.S_IFBLK || strings.TrimSpace(string(deviceID)) != fmt.Sprintf("%d:%d", unix.Major(st.Rdev), unix.Minor(st.Rdev)) {
		file.Close()
		return nil, errors.New("DM mapping changed before hotplug admission")
	}
	return file, nil
}

func (g Guard) Run(action, device string, legacy func(*os.File) error) error {
	if loopBlockName.MatchString(device) {
		return g.runLoop(action, device, legacy)
	}
	skip, err := Suppress(action, device, g.ReadFile, g.OwnedVGs)
	if err != nil || skip {
		return err
	}
	if !dmBlockName.MatchString(device) {
		return legacy(nil)
	}
	pin := g.Pin
	if pin == nil {
		pin = pinDM
	}
	file, err := pin(device)
	if err != nil {
		return err
	}
	if file == nil {
		return errors.New("DM mapping pin unavailable")
	}
	defer file.Close()
	// Re-read both identity and registration after pinning, so an external DM
	// replaced by an owned LV during the first check is never auto-mounted.
	skip, err = Suppress(action, device, g.ReadFile, g.OwnedVGs)
	if err != nil || skip {
		return err
	}
	return legacy(file)
}

var guestLoopLabel = regexp.MustCompile(`^quickstart-guest-[a-f0-9]{32}$`)

func ownedGuestLoop(file *os.File) (bool, error) {
	info, err := unix.IoctlLoopGetStatus64(int(file.Fd()))
	if err != nil {
		return false, err
	}
	label := strings.TrimRight(string(info.File_name[:]), "\x00")
	if !guestLoopLabel.MatchString(label) {
		return false, nil
	}
	if info.Flags&unix.LO_FLAGS_READ_ONLY == 0 || info.Flags&unix.LO_FLAGS_AUTOCLEAR == 0 {
		return false, errors.New("private guest loop flags unverified")
	}
	return true, nil
}

func (g Guard) runLoop(action, device string, legacy func(*os.File) error) error {
	// A remove name has the same reuse ambiguity as DM. Loop owners unmount
	// before releasing their mapping. Ordinary physical/MD handling is unchanged.
	if action != "add" {
		return nil
	}
	pin := g.Pin
	if pin == nil {
		pin = pinDM
	}
	file, err := pin(device)
	if err != nil {
		return err
	}
	if file == nil {
		return errors.New("loop pin unavailable")
	}
	defer file.Close()
	owned := g.LoopOwned
	if owned == nil {
		owned = ownedGuestLoop
	}
	skip, err := owned(file)
	if err != nil || skip {
		return err
	}
	return legacy(file)
}
