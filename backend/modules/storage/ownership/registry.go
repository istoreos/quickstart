// Package ownership persists proof of structures created by the system storage
// module. A name or a legacy display-only owner label is never such proof.
package ownership

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
)

const Path = "/etc/quickstart/storage/system-volumes.json"
const maxBytes = 256 * 1024

func VolumeTag(id string) string { return "quickstart.volume." + id }

type Source struct {
	Key       string `json:"key"`
	Bytes     string `json:"bytes"`
	Sector    string `json:"sector"`
	ParentKey string `json:"parentKey,omitempty"`
	Start     string `json:"start,omitempty"`
	Length    string `json:"length,omitempty"`
}
type Pool struct {
	ID       string `json:"id"`
	Source   Source `json:"source"`
	Tag      string `json:"tag"`
	VGName   string `json:"vgName"`
	PoolName string `json:"poolName"`
	PVUUID   string `json:"pvUUID,omitempty"`
	VGUUID   string `json:"vgUUID,omitempty"`
	PoolUUID string `json:"poolUUID,omitempty"`
	State    string `json:"state"` // preparing, ready; failed intent is retained.
}
type Volume struct {
	ID               string `json:"id"`
	State            string `json:"state"`
	ReservationBytes string `json:"reservationBytes"`
	UUID             string `json:"uuid,omitempty"`
	PoolID           string `json:"poolId"`
	Name             string `json:"name"`
	Purpose          string `json:"purpose"`
	FSUUID           string `json:"fsUUID"`
	PendingFSUUID    string `json:"pendingFSUUID,omitempty"`  // One-time reformat intent; never replay mkfs after an interruption.
	Initialization   string `json:"initialization,omitempty"` // generic: raw, format, mount; empty preserves legacy format-only behavior.
	MountPoint       string `json:"mountPoint,omitempty"`
	AutoMount        bool   `json:"autoMount,omitempty"`
	InitialAlias     string `json:"initialAlias,omitempty"` // pending name, committed through the existing alias service.
}
type Registry struct {
	Version int      `json:"version"`
	Pools   []Pool   `json:"pools"`
	Volumes []Volume `json:"volumes"`
}

var name = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func quantity(value string, allowZero bool) bool {
	n, err := strconv.ParseUint(value, 10, 64)
	return err == nil && strconv.FormatUint(n, 10) == value && (allowZero || n != 0)
}

func Decode(raw []byte) (Registry, error) {
	var r Registry
	if len(raw) > maxBytes {
		return r, errors.New("OWNERSHIP_TOO_LARGE")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return r, err
	}
	if d.Decode(new(any)) != io.EOF {
		return r, errors.New("OWNERSHIP_TRAILING_DATA")
	}
	return r, r.Validate()
}
func (r Registry) Validate() error {
	if r.Version != 1 || r.Pools == nil || r.Volumes == nil || len(r.Pools) > 64 || len(r.Volumes) > 256 {
		return errors.New("OWNERSHIP_SCHEMA_INVALID")
	}
	pools, uuids, tags, sources := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, p := range r.Pools {
		if !name.MatchString(p.ID) || !name.MatchString(p.Tag) || !name.MatchString(p.VGName) || !name.MatchString(p.PoolName) || p.Source.Key == "" || len(p.Source.Key) > 512 || !quantity(p.Source.Bytes, false) || !quantity(p.Source.Sector, false) || (p.State != "preparing" && p.State != "ready") {
			return errors.New("OWNERSHIP_POOL_INVALID")
		}
		if p.Source.Sector != "512" && p.Source.Sector != "4096" {
			return errors.New("OWNERSHIP_SECTOR_INVALID")
		}
		if p.Source.ParentKey != "" && (len(p.Source.ParentKey) > 512 || !quantity(p.Source.Start, true) || !quantity(p.Source.Length, false)) {
			return errors.New("OWNERSHIP_RANGE_INVALID")
		}
		if p.State == "ready" && (p.PVUUID == "" || p.VGUUID == "" || p.PoolUUID == "") {
			return errors.New("OWNERSHIP_PROOF_INCOMPLETE")
		}
		if pools[p.ID] || tags[p.Tag] || sources[p.Source.Key] {
			return errors.New("OWNERSHIP_DUPLICATE")
		}
		pools[p.ID], tags[p.Tag], sources[p.Source.Key] = true, true, true
		for _, uuid := range []string{p.PVUUID, p.VGUUID, p.PoolUUID} {
			if uuid == "" {
				continue
			}
			if len(uuid) > 128 || uuids[uuid] {
				return errors.New("OWNERSHIP_UUID_DUPLICATE")
			}
			uuids[uuid] = true
		}
	}
	volumeIDs, volumeNames, filesystems := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, v := range r.Volumes {
		if !pools[v.PoolID] || !name.MatchString(v.ID) || volumeIDs[v.ID] || volumeNames[v.PoolID+":"+v.Name] || !quantity(v.ReservationBytes, false) || (v.State != "preparing" && v.State != "ready" && v.State != "growing" && v.State != "reformatting") || (v.State != "preparing" && v.UUID == "") || len(v.UUID) > 128 || v.UUID != "" && uuids[v.UUID] || !name.MatchString(v.Name) || v.FSUUID == "" || filesystems[v.FSUUID] || (v.Purpose != "docker" && v.Purpose != "lighthost-management" && v.Purpose != "generic") || (v.State == "reformatting") != (v.PendingFSUUID != "") || v.PendingFSUUID != "" && (v.PendingFSUUID == v.FSUUID || filesystems[v.PendingFSUUID]) {
			return errors.New("OWNERSHIP_VOLUME_INVALID")
		}
		if v.Purpose == "generic" {
			if v.Initialization != "raw" && v.Initialization != "format" && v.Initialization != "mount" {
				return errors.New("OWNERSHIP_VOLUME_INITIALIZATION_INVALID")
			}
			if v.Initialization == "mount" {
				if !filepath.IsAbs(v.MountPoint) || filepath.Clean(v.MountPoint) != v.MountPoint || !strings.HasPrefix(v.MountPoint, "/mnt/") || strings.ContainsAny(v.MountPoint, "\x00\r\n") {
					return errors.New("OWNERSHIP_VOLUME_MOUNT_INVALID")
				}
			} else if v.MountPoint != "" || v.AutoMount {
				return errors.New("OWNERSHIP_VOLUME_MOUNT_INVALID")
			}
		} else if v.Initialization != "" || v.MountPoint != "" || v.AutoMount || v.InitialAlias != "" {
			return errors.New("OWNERSHIP_LEGACY_VOLUME_FIELDS_INVALID")
		}
		if !ValidInitialAlias(v.InitialAlias) {
			return errors.New("OWNERSHIP_VOLUME_NAME_INVALID")
		}
		if v.UUID != "" {
			uuids[v.UUID] = true
		}
		volumeIDs[v.ID], volumeNames[v.PoolID+":"+v.Name], filesystems[v.FSUUID] = true, true, true
		if v.PendingFSUUID != "" {
			filesystems[v.PendingFSUUID] = true
		}
	}
	return nil
}

// Same bounded display-name rules as the existing alias service. The internal
// LVM name, UUID and backend-generated mount directory never derive from it.
func ValidInitialAlias(value string) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) == value && utf8.RuneCountInString(value) <= 48 && strings.IndexFunc(value, unicode.IsControl) < 0
}

type Store struct {
	Path       string
	VGListPath string // Optional in fixtures; enabled for the production registry.
}

func (s Store) vgListPath() string {
	if s.VGListPath != "" {
		return s.VGListPath
	}
	if s.Path == Path {
		return hotplug.SystemVGListPath
	}
	return ""
}

func poolVGs(r Registry) []string {
	var out []string
	for _, p := range r.Pools {
		if p.VGUUID != "" {
			out = append(out, p.VGUUID)
		}
	}
	return out
}

func (s Store) trusted() error {
	if !filepath.IsAbs(s.Path) || filepath.Clean(s.Path) != s.Path {
		return errors.New("OWNERSHIP_PATH_INVALID")
	}
	for path := filepath.Dir(s.Path); path != "/"; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		sticky := ok && stat.Uid == 0 && info.Mode()&os.ModeSticky != 0
		if !ok || (stat.Uid != 0 && stat.Uid != uint32(os.Geteuid())) || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || (info.Mode().Perm()&0022 != 0 && !sticky) {
			return errors.New("OWNERSHIP_DIRECTORY_UNTRUSTED")
		}
	}
	return nil
}
func (s Store) Load() (Registry, []byte, error) {
	if err := s.trusted(); err != nil {
		return Registry{}, nil, err
	}
	info, err := os.Lstat(s.Path)
	if os.IsNotExist(err) {
		return Registry{Version: 1, Pools: []Pool{}, Volumes: []Volume{}}, nil, nil
	}
	if err != nil {
		return Registry{}, nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxBytes {
		return Registry{}, nil, errors.New("OWNERSHIP_FILE_UNTRUSTED")
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return Registry{}, nil, err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		return Registry{}, nil, errors.New("OWNERSHIP_FILE_CHANGED")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return Registry{}, nil, err
	}
	r, err := Decode(raw)
	return r, raw, err
}

// Save is called under the shared host storage lease. The original bytes are
// compared again before rename, so an external edit is never silently replaced.
func (s Store) Save(r Registry, original []byte) error {
	if err := r.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(raw) > maxBytes {
		return errors.New("OWNERSHIP_TOO_LARGE")
	}
	prior, current, err := s.Load()
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return errors.New("OWNERSHIP_CHANGED")
	}
	f, err := os.CreateTemp(filepath.Dir(s.Path), ".system-volumes-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	_, current, err = s.Load()
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return errors.New("OWNERSHIP_CHANGED")
	}
	vgList := s.vgListPath()
	if vgList != "" {
		if current == nil {
			protected, readErr := hotplug.ReadOwnedVGList(vgList)
			if readErr != nil {
				return readErr
			}
			if len(protected) != 0 {
				return errors.New("OWNERSHIP_MISSING_WITH_PROTECTED_VGS")
			}
		}
		if err = hotplug.StageOwnedVGList(vgList, poolVGs(prior), poolVGs(r)); err != nil {
			return err
		}
	}
	if err = os.Rename(f.Name(), s.Path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(s.Path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return err
	}
	if vgList != "" {
		return hotplug.PublishOwnedVGList(vgList, poolVGs(r))
	}
	return nil
}
