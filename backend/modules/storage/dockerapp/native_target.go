package dockerapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"golang.org/x/sys/unix"
)

const backupMarker = ".quickstart-docker-backup-intent"

var containerName = regexp.MustCompile(`^[a-f0-9]{64}$`)
var backupNamePattern = regexp.MustCompile(`^\.quickstart-docker-backup-[a-f0-9]{32}$`)

func directoryNames(f *os.File) ([]string, error) {
	names, err := f.Readdirnames(1025)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(names) > 1024 {
		return nil, errors.New("DOCKER_TARGET_TOO_MANY_ENTRIES")
	}
	sort.Strings(names)
	return names, nil
}

func dockerDirectory(f *os.File, name string) bool {
	child, err := appmount.OpenAt(f, name, false)
	if err != nil {
		return false
	}
	child.Close()
	return true
}

// InspectTarget classifies only a pinned directory on the verified EXT4 UUID.
// An unrelated nonempty folder is never silently treated as Docker data.
func (n Native) InspectTarget(ctx context.Context, b Binding, runtime Runtime) (TargetState, error) {
	state := TargetState{Empty: true, ContainerIDs: []string{}}
	if _, err := n.Check(ctx, b, false); err != nil && !os.IsNotExist(err) {
		return state, err
	}
	f, _, err := n.checked(ctx, b, true)
	if os.IsNotExist(err) {
		if b.Inode != 0 {
			return state, errors.New("DOCKER_TARGET_DIRECTORY_CHANGED")
		}
		_, err = n.Check(ctx, b, true)
		return state, err
	}
	if err != nil {
		return state, err
	}
	defer f.Close()
	state.Exists = true
	names, err := directoryNames(f)
	if err != nil {
		return state, err
	}
	state.Empty = len(names) == 0
	if state.Empty {
		return state, nil
	}
	state.DockerData = dockerDataLayout(f, runtime.Driver)
	if !state.DockerData {
		return state, nil
	}
	containers, err := appmount.OpenAt(f, "containers", false)
	if err != nil {
		return state, err
	}
	defer containers.Close()
	state.ContainerIDs, err = directoryNames(containers)
	if err != nil {
		return state, err
	}
	for _, id := range state.ContainerIDs {
		if !containerName.MatchString(id) {
			return state, errors.New("DOCKER_TARGET_CONTAINER_UNKNOWN")
		}
	}
	return state, nil
}

func dockerDataLayout(f *os.File, driver string) bool {
	imagePath := ""
	switch driver {
	case "overlay2":
		imagePath = "image/overlay2"
	case "overlayfs":
		imagePath = "containerd/daemon/io.containerd.snapshotter.v1.overlayfs"
	default:
		return false
	}
	return dockerDirectory(f, imagePath) && dockerDirectory(f, "containers") && dockerDirectory(f, "volumes")
}

func backupIntent(p Parameters) string {
	h := sha256.Sum256([]byte(p.Source.Path + "\x00" + p.Target.Path + "\x00" + p.Target.UUID + "\x00" + p.BackupPath + "\x00" + p.Runtime.ConfigDigest))
	return hex.EncodeToString(h[:]) + "\n"
}

// StageTarget moves top-level entries into a retained sibling directory, with
// no deletion. A partial move can resume under the same signed backup intent.
func (n Native) StageTarget(ctx context.Context, p Parameters) error {
	if effectiveMode(p.Mode) != "replace" || !validBackupPath(p.Target.Path, p.BackupPath) {
		return errors.New("DOCKER_BACKUP_PATH_INVALID")
	}
	if err := noNestedMounts(p.Target.Path, p.BackupPath); err != nil {
		return err
	}
	target, _, err := n.checked(ctx, p.Target, true)
	if err != nil {
		return err
	}
	defer target.Close()
	parent, err := appmount.Open(filepath.Dir(p.Target.Path), false)
	if err != nil {
		return err
	}
	defer parent.Close()
	targetMount, _, err := appmount.Probe(target)
	if err != nil {
		return err
	}
	parentMount, _, err := appmount.Probe(parent)
	if err != nil || targetMount.Device != parentMount.Device || targetMount.Target != parentMount.Target {
		return errors.New("DOCKER_BACKUP_MOUNT_CHANGED")
	}
	backupName := filepath.Base(p.BackupPath)
	var existing unix.Stat_t
	backupExists := unix.Fstatat(int(parent.Fd()), backupName, &existing, unix.AT_SYMLINK_NOFOLLOW) == nil
	names, err := directoryNames(target)
	if err != nil {
		return err
	}
	if !backupExists && len(names) == 0 {
		return errors.New("DOCKER_REPLACE_TARGET_DISAPPEARED")
	}
	if err = unix.Mkdirat(int(parent.Fd()), backupName, 0700); err != nil && err != unix.EEXIST {
		return err
	}
	backup, err := appmount.OpenAt(parent, backupName, false)
	if err != nil {
		return err
	}
	defer backup.Close()
	backupMount, _, err := appmount.Probe(backup)
	if err != nil || backupMount.Device != parentMount.Device || backupMount.Target != parentMount.Target {
		return errors.New("DOCKER_BACKUP_MOUNT_CHANGED")
	}
	var st unix.Stat_t
	if err = unix.Fstat(int(backup.Fd()), &st); err != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&0077 != 0 {
		return errors.New("DOCKER_BACKUP_UNTRUSTED")
	}
	if backupExists {
		var markerStat unix.Stat_t
		if unix.Fstatat(int(backup.Fd()), backupMarker, &markerStat, unix.AT_SYMLINK_NOFOLLOW) != nil {
			return errors.New("DOCKER_BACKUP_UNTRUSTED")
		}
	}
	marker, err := unix.Openat(int(backup.Fd()), backupMarker, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err == nil {
		file := os.NewFile(uintptr(marker), backupMarker)
		_, err = file.WriteString(backupIntent(p))
		if err == nil {
			err = file.Sync()
		}
		file.Close()
		if err != nil {
			return err
		}
		if err = backup.Sync(); err != nil {
			return err
		}
		if err = parent.Sync(); err != nil {
			return err
		}
	} else if err == unix.EEXIST {
		fd, e := unix.Openat(int(backup.Fd()), backupMarker, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e != nil {
			return e
		}
		file := os.NewFile(uintptr(fd), backupMarker)
		value, e := io.ReadAll(io.LimitReader(file, 128))
		file.Close()
		if e != nil || string(value) != backupIntent(p) {
			return errors.New("DOCKER_BACKUP_INTENT_CHANGED")
		}
	} else {
		return err
	}
	for _, name := range names {
		if err = ctx.Err(); err != nil {
			return err
		}
		if name == backupMarker {
			return errors.New("DOCKER_BACKUP_NAME_CONFLICT")
		}
		if err = unix.Renameat2(int(target.Fd()), name, int(backup.Fd()), name, unix.RENAME_NOREPLACE); err != nil {
			return err
		}
	}
	if err = backup.Sync(); err != nil {
		return err
	}
	if err = target.Sync(); err != nil {
		return err
	}
	if err = parent.Sync(); err != nil {
		return err
	}
	return nil
}

func validBackupPath(target, backup string) bool {
	return appmount.Clean(backup) && filepath.Dir(target) == filepath.Dir(backup) && backupNamePattern.MatchString(filepath.Base(backup)) && backup != target
}
