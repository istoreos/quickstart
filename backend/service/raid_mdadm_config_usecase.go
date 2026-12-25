package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/digineo/go-uci"
	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
	"github.com/istoreos/quickstart/backend/utils"
	"golang.org/x/sys/unix"
)

type raidMdadmConfigStore struct {
	dir            string
	session        *raidexec.ConfigSession
	expectedConfig *[]byte
}

func newRaidMdadmConfigService() *mdadmconfig.Service {
	return mdadmconfig.NewService(raidMdadmConfigStore{})
}
func (store raidMdadmConfigStore) configDir() string {
	if store.dir != "" {
		return store.dir
	}
	return "/etc/config"
}
func readMdadmArrays(tree uci.Tree) ([]mdadmconfig.Array, error) {
	sections, ok := tree.GetSections("mdadm", "array")
	if !ok {
		return nil, errors.New("无法读取mdadm配置")
	}
	arrays := []mdadmconfig.Array{}
	seenUUID := map[string]bool{}
	seenDevice := map[string]bool{}
	for _, section := range sections {
		devices, _ := tree.Get("mdadm", section, "device")
		uuids, _ := tree.Get("mdadm", section, "uuid")
		if len(devices) != 1 || len(uuids) != 1 {
			return nil, errors.New("已有阵列配置来源不唯一，暂停修改")
		}
		normalizedArray, err := mdadmconfig.NormalizeArray(mdadmconfig.Array{Device: devices[0], UUID: uuids[0]})
		normalized := normalizedArray.UUID
		if err != nil {
			return nil, errors.New("已有阵列配置来源或UUID未核实，暂停修改")
		}
		if !utils.ValidDevicePath(devices[0]) || seenUUID[normalized] || seenDevice[devices[0]] {
			return nil, errors.New("已有阵列配置冲突，暂停修改")
		}
		seenUUID[normalized] = true
		seenDevice[devices[0]] = true
		arrays = append(arrays, mdadmconfig.Array{Device: devices[0], UUID: normalized})
	}
	return arrays, nil
}
func (store raidMdadmConfigStore) Current(ctx context.Context) ([]mdadmconfig.Array, error) {
	if store.session != nil {
		if err := store.session.Verify(ctx); err != nil {
			return nil, err
		}
	}
	if _, err := os.Lstat(filepath.Join(store.configDir(), "mdadm")); os.IsNotExist(err) {
		return []mdadmconfig.Array{}, nil
	} else if err != nil {
		return nil, err
	}
	tree := uci.NewTree(store.configDir())
	if err := tree.LoadConfig("mdadm", true); err != nil {
		return nil, errors.New("mdadm配置无法完整解析")
	}
	return readMdadmArrays(tree)
}
func (store raidMdadmConfigStore) Scan(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	stdout, _, err := utils.BatchOutErr(ctx, []string{"mdadm -Ds"}, 0)
	return stdout, err
}
func (store raidMdadmConfigStore) DiscoverMemberUUIDs(ctx context.Context) (string, error) {
	if store.session != nil {
		if err := store.session.Verify(ctx); err != nil {
			return "", err
		}
	}
	// Read the producer's status directly: a trailing successful sed must never
	// hide a failed block-info command as a valid empty inventory.
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	stdout, _, err := utils.BatchOutErr(ctx, []string{"block info"}, 0)
	if err != nil {
		return "", err
	}
	return raidMemberUUIDs(stdout)
}
func raidMemberUUIDs(stdout string) (string, error) {
	if len(stdout) > 256*1024 {
		return "", errors.New("成员发现结果超出已验证范围")
	}
	uuids := []string{}
	for _, line := range strings.Split(stdout, "\n") {
		fields := strings.Fields(line)
		member := false
		values := []string{}
		for _, field := range fields {
			if field == `TYPE="linux_raid_member"` {
				member = true
			}
			if strings.HasPrefix(field, `UUID="`) {
				values = append(values, field)
			}
		}
		if !member {
			continue
		}
		if len(fields) == 0 || !utils.ValidDevicePath(strings.TrimSuffix(fields[0], ":")) {
			return "", errors.New("成员设备来源不完整")
		}
		if len(values) != 1 || !strings.HasSuffix(values[0], `"`) {
			return "", errors.New("成员UUID来源不唯一或不完整")
		}
		value := strings.TrimSuffix(strings.TrimPrefix(values[0], `UUID="`), `"`)
		uuid, err := mdadmconfig.NormalizeUUID(value)
		if err != nil {
			return "", err
		}
		uuids = append(uuids, uuid)
	}
	return strings.Join(uuids, "\n"), nil
}

func (store raidMdadmConfigStore) FindFreeMd(min int) int {
	current, err := store.Current(context.Background())
	if err != nil {
		return -1
	}
	reserved := map[string]bool{}
	for _, array := range current {
		reserved[array.Device] = true
	}
	for index := min; index < 256; index++ {
		path := fmt.Sprintf("/dev/md%d", index)
		if reserved[path] {
			continue
		}
		_, devErr := os.Lstat(path)
		_, sysErr := os.Stat("/sys/class/block/" + filepath.Base(path))
		if os.IsNotExist(devErr) && os.IsNotExist(sysErr) {
			return index
		}
	}
	return -1
}
func (store raidMdadmConfigStore) pending(ctx context.Context) error {
	if store.configDir() != "/etc/config" {
		return nil
	} // Private lab/test trees have no global UCI delta.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	stdout, _, err := utils.BatchOutErr(ctx, []string{"uci -q changes mdadm"}, 0)
	if err != nil {
		return errors.New("无法核对未提交的mdadm变更")
	}
	if strings.TrimSpace(stdout) != "" {
		return errors.New("存在未提交的mdadm变更，请先处理；原配置未改")
	}
	return nil
}
func (store raidMdadmConfigStore) Update(ctx context.Context, upserts []mdadmconfig.Array, removedUUID string) error {
	return lease.Run(ctx, "原子保存阵列配置", func() error {
		if store.session != nil {
			if err := store.session.Verify(ctx); err != nil {
				return err
			}
		}
		dir := store.configDir()
		if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
			return errors.New("mdadm配置目录必须为规范绝对路径")
		}
		path := filepath.Join(dir, "mdadm")
		for parent := dir; parent != "/"; parent = filepath.Dir(parent) {
			info, err := os.Lstat(parent)
			if err != nil {
				return err
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return errors.New("mdadm配置目录不安全")
			}
		}
		if err := store.pending(ctx); err != nil {
			return err
		}
		original, err := os.ReadFile(path)
		exists := true
		mode := os.FileMode(0644)
		if os.IsNotExist(err) {
			original = []byte{}
			exists = false
		} else if err != nil {
			return err
		}
		if exists {
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 256*1024 {
				return errors.New("mdadm配置文件无法安全修改")
			}
			mode = info.Mode().Perm()
		}
		stage, err := os.MkdirTemp(dir, ".quickstart-mdadm-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		if err = os.WriteFile(filepath.Join(stage, "mdadm"), original, 0600); err != nil {
			return err
		}
		tree := uci.NewTree(stage)
		if err = tree.LoadConfig("mdadm", true); err != nil {
			return errors.New("mdadm原配置无法完整解析")
		}
		if _, err = readMdadmArrays(tree); err != nil {
			return err
		}
		sections, _ := tree.GetSections("mdadm", "array")
		slices.Reverse(sections)
		for _, section := range sections {
			value, _ := tree.GetLast("mdadm", section, "uuid")
			uuid, err := mdadmconfig.NormalizeUUID(value)
			if err != nil {
				return err
			}
			if removedUUID != "" && uuid == removedUUID {
				tree.DelSection("mdadm", section)
			}
		}
		for _, array := range upserts {
			uuid, err := mdadmconfig.NormalizeUUID(array.UUID)
			if err != nil {
				return err
			}
			if uuid == removedUUID {
				return errors.New("待删除阵列仍活跃，配置未移除")
			}
			if _, err = mdadmconfig.NormalizeArray(array); err != nil {
				return err
			}
			sections, _ = tree.GetSections("mdadm", "array")
			section := ""
			for _, candidate := range sections {
				value, _ := tree.GetLast("mdadm", candidate, "uuid")
				prior, _ := mdadmconfig.NormalizeUUID(value)
				if prior == uuid {
					section = candidate
					break
				}
			}
			if section == "" {
				section = "quickstart_" + strings.ReplaceAll(uuid, ":", "")
				for _, candidate := range sections {
					if candidate == section {
						return errors.New("阵列配置段名称冲突")
					}
				}
				if err = tree.AddSection("mdadm", section, "array"); err != nil {
					return err
				}
			}
			if !tree.Set("mdadm", section, "device", array.Device) || !tree.Set("mdadm", section, "uuid", uuid) {
				return errors.New("无法准备完整阵列配置")
			}
		}
		if _, err = readMdadmArrays(tree); err != nil {
			return err
		}
		if err = tree.Commit(); err != nil {
			return fmt.Errorf("准备阵列配置失败: %w", err)
		}
		updated, err := os.ReadFile(filepath.Join(stage, "mdadm"))
		if err != nil {
			return err
		}
		if bytes.Equal(updated, original) {
			if store.expectedConfig != nil {
				*store.expectedConfig = bytes.Clone(updated)
			}
			return nil
		}
		if err = store.pending(ctx); err != nil {
			return err
		}
		file, err := os.CreateTemp(dir, ".quickstart-mdadm-commit-*")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		if err = file.Chmod(mode); err == nil {
			_, err = file.Write(updated)
		}
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		current, err := os.ReadFile(path)
		if exists {
			if err != nil || !bytes.Equal(current, original) {
				return errors.New("mdadm配置已被其他操作改变，未覆盖")
			}
		} else if !os.IsNotExist(err) {
			return errors.New("mdadm配置已由其他操作创建，未覆盖")
		}
		if err = os.Rename(file.Name(), path); err != nil {
			return err
		}
		directory, err := os.Open(dir)
		if err != nil {
			return err
		}
		defer directory.Close()
		if err = directory.Sync(); err != nil {
			return err
		}
		if store.expectedConfig != nil {
			*store.expectedConfig = bytes.Clone(updated)
		}
		return nil
	})
}
func (store raidMdadmConfigStore) Enable(ctx context.Context) error {
	if err := utils.StorageRun(ctx, []string{"/etc/init.d/mdadm enable"}, 0); err != nil {
		return err
	}
	return lease.Run(ctx, "核实阵列开机启用", func() error {
		checkCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if _, _, err := utils.BatchOutErr(checkCtx, []string{"/etc/init.d/mdadm enabled"}, 0); err != nil {
			return errors.New("MDADM_ENABLE_NOT_VERIFIED: 配置已保存，但未核实开机启用成功")
		}
		return verifyRaidBootLinks("/etc/rc.d", "/etc/init.d/mdadm")
	})
}
func (store raidMdadmConfigStore) Restart(ctx context.Context) error {
	if store.session != nil {
		if store.expectedConfig == nil || *store.expectedConfig == nil {
			return errors.New("RAID_CONFIG_NOT_VERIFIED_FOR_RESTART")
		}
		raw, err := os.ReadFile(filepath.Join(store.configDir(), "mdadm"))
		if err != nil || !bytes.Equal(raw, *store.expectedConfig) {
			return errors.New("RAID_CONFIG_CHANGED_BEFORE_RESTART")
		}
		return store.session.Restart(ctx)
	}
	return utils.StorageRun(ctx, []string{"/etc/init.d/mdadm restart"}, 0)
}

func activeKernelArrayUUID(path string) (string, error) {
	var stat unix.Stat_t
	if err := unix.Stat(path, &stat); err != nil {
		return "", err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFBLK {
		return "", errors.New("阵列位置不是块设备")
	}
	base := fmt.Sprintf("/sys/dev/block/%d:%d/md/", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev)))
	state, err := os.ReadFile(base + "array_state")
	if err != nil {
		return "", err
	}
	switch strings.TrimSpace(string(state)) {
	case "active", "active-idle", "clean", "read-auto", "readonly", "write-pending":
	default:
		return "", errors.New("内核阵列尚未激活")
	}
	raw, err := os.ReadFile(base + "uuid")
	if err != nil {
		return "", err
	}
	return mdadmconfig.NormalizeUUID(string(raw))
}
func (store raidMdadmConfigStore) VerifyActive(ctx context.Context, wanted []string) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for {
		raw, err := store.Scan(ctx)
		if err != nil {
			return err
		}
		arrays, err := mdadmconfig.ParseScan(raw)
		if err != nil {
			return err
		}
		found := map[string]bool{}
		for _, array := range arrays {
			uuid, err := activeKernelArrayUUID(array.Device)
			if err == nil && uuid == array.UUID {
				found[uuid] = true
			}
		}
		missing := []string{}
		for _, uuid := range wanted {
			if !found[uuid] {
				missing = append(missing, uuid)
			}
		}
		if len(missing) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("未确认激活的阵列UUID: %s", strings.Join(missing, ", "))
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// RaidConfiguredArrays and SaveSelectedRaidConfiguration are the selected-UUID
// recovery adapter; they never invoke global mdadm restart/Autofix.
func RaidConfiguredArrays(ctx context.Context) ([]mdadmconfig.Array, error) {
	return (raidMdadmConfigStore{}).Current(ctx)
}
func SaveSelectedRaidConfiguration(ctx context.Context, array mdadmconfig.Array) error {
	if !lease.Held(ctx) {
		return errors.New("RAID_SELECTED_LEASE_REQUIRED")
	}
	normalized, err := mdadmconfig.NormalizeArray(array)
	if err != nil {
		return err
	}
	actual, err := activeKernelArrayUUID(normalized.Device)
	if err != nil || actual != normalized.UUID {
		return errors.New("RAID_SELECTED_UUID_NOT_ACTIVE")
	}
	store := raidMdadmConfigStore{}
	if err = store.Update(ctx, []mdadmconfig.Array{normalized}, ""); err != nil {
		return err
	}
	return store.Enable(ctx)
}
