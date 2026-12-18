package service

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/nas/diskstatus"
	"github.com/istoreos/quickstart/backend/modules/nas/partedinfo"
	"github.com/istoreos/quickstart/backend/modules/raid/inventory"
	"github.com/istoreos/quickstart/backend/utils"
	"golang.org/x/sys/unix"
)

type partedInfoStore struct{}

func get_disk_info(device string) (*models.NasDiskInfo, error) {
	// if !canAccessPath("/dev/" + device) {
	// 	return nil, errors.New("设备不存在" + device)
	// }
	disk, err := get_parted_info(device, false)
	// if disk.TranName == "md" {

	// }
	return disk, err
}

func get_disk_info_include_free(device string) (*models.NasDiskInfo, error) {
	// if !canAccessPath("/dev/" + device) {
	// 	return nil, errors.New("设备不存在" + device)
	// }
	disk, err := get_parted_info(device, true)
	// if disk.TranName == "md" {

	// }
	return disk, err
}

func get_boot_parts(ctx context.Context) []string {
	rootPaths := []string{}
	for _, sp := range []string{"/overlay", "/rom", "/boot", "/"} {
		rootPath, err := utils.BatchOutputCmd(ctx, "findmnt -T "+sp+"  -o SOURCE|sed -n 2p", 0)
		if err != nil {
			continue
		}
		rootPathStr := strings.Replace(string(rootPath), "\n", "", -1)
		rootPaths = append(rootPaths, rootPathStr)
	}
	return rootPaths
}

func get_docker_part(ctx context.Context) string {
	dockerDevicePathStr := "NOTFOUND"
	dockerRootPath, err := utils.BatchOutputCmd(ctx, "uci get dockerd.globals.data_root", 0)
	if err == nil && len(dockerRootPath) > 0 {
		dockerRootStr := strings.Replace(string(dockerRootPath), "\n", "", -1)
		cmdStr := fmt.Sprintf("findmnt -T %v -v -o SOURCE|sed -n 2p", utils.ShellQuote(dockerRootStr))
		dockerDevicePath, err := utils.BatchOutputCmd(ctx, cmdStr, 0)
		if err == nil && len(dockerDevicePath) > 0 {
			dockerDevicePathStr = strings.Replace(string(dockerDevicePath), "\n", "", -1)
		}
		if strings.HasPrefix(dockerDevicePathStr, "overlayfs:") {
			dockerRootStr = strings.TrimPrefix(dockerDevicePathStr, "overlayfs:")
			cmdStr := fmt.Sprintf("findmnt -T %v -v -o SOURCE|sed -n 2p", utils.ShellQuote(dockerRootStr))
			dockerDevicePath, err := utils.BatchOutputCmd(ctx, cmdStr, 0)
			if err == nil && len(dockerDevicePath) > 0 {
				dockerDevicePathStr = strings.Replace(string(dockerDevicePath), "\n", "", -1)
			}
		}
	}
	return dockerDevicePathStr
}

func fill_part_status(ctx context.Context, disk *models.NasDiskInfo, partition *models.PartitionInfo, rootPaths []string, dockerDevicePathStr string) {
	//isReadOnly,isSystemRoot,isDockerRoot
	partition.IsReadOnly = !directoryWritable(partition.MountPoint)

	diskstatus.MarkSystemAndDocker(disk, partition, rootPaths, dockerDevicePathStr)
}

func directoryWritable(path string) bool {
	if path == "" {
		return false
	}
	f, err := os.CreateTemp(path, ".quickstart-readonly-*")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	return f.Close() == nil
}

// https://github.com/lisaac/luci-app-diskman/blob/6ba3005ebdf1faabc7e0c4889c95caa3c153cafb/applications/luci-app-diskman/luasrc/model/diskman.lua#L147
func get_parted_info(device string, includeFree bool) (*models.NasDiskInfo, error) {
	return partedinfo.NewService(partedInfoStore{}).Read(context.Background(), device, includeFree)
}

func (store partedInfoStore) RootPaths(ctx context.Context) []string {
	return get_boot_parts(ctx)
}

func (store partedInfoStore) DockerDevicePath(ctx context.Context) string {
	return get_docker_part(ctx)
}

func (store partedInfoStore) Parted(ctx context.Context, device string) string {
	cmdStr := fmt.Sprintf("parted -s -m %v unit s print free", utils.ShellQuote("/dev/"+device))
	stdout, _, _ := utils.BatchOutErr(ctx, []string{cmdStr}, 0)
	return stdout
}

func (store partedInfoStore) MountPoint(ctx context.Context, partitionName string) string {
	return get_mount_point(partitionName)
}

func (store partedInfoStore) UUID(ctx context.Context, partitionPath string) string {
	cmdStr := fmt.Sprintf(`block info %s | grep -F -m1 -- %s | sed -nE 's/^.* UUID="([^"]+)".*$/\1/p'`, utils.ShellQuote(partitionPath), utils.ShellQuote(partitionPath+":"))
	uuid, _, _ := utils.BatchOutErr(ctx, []string{cmdStr}, 0)
	if len(uuid) > 0 {
		return uuid
	}
	return ""
}

func (store partedInfoStore) PartitionUsage(ctx context.Context, partitionName string) (string, string) {
	used, _, usage := get_partition_usage(partitionName)
	return used, usage
}

func (store partedInfoStore) MarkMountedPartition(ctx context.Context, disk *models.NasDiskInfo, partition *models.PartitionInfo, rootPaths []string, dockerDevicePath string) {
	fill_part_status(ctx, disk, partition, rootPaths, dockerDevicePath)
}

func get_partition_usage(partition string) (string, string, string) {
	// A pinned RAID mount may be reported by df as /proc/self/fd/N. Filtering
	// for /dev/ silently turned its real usage into 0 B in the legacy reader.
	out, _ := utils.BatchOutputCmd(context.Background(), "df -k "+utils.ShellQuote("/dev/"+partition), 0)
	return inventory.ParsePartitionUsage(string(out))
}

func get_mount_point(partition string) string {
	var stat unix.Stat_t
	if err := unix.Stat("/dev/"+partition, &stat); err == nil && stat.Mode&unix.S_IFMT == unix.S_IFBLK {
		if raw, readErr := os.ReadFile("/proc/self/mountinfo"); readErr == nil {
			device := strconv.FormatUint(uint64(unix.Major(uint64(stat.Rdev))), 10) + ":" + strconv.FormatUint(uint64(unix.Minor(uint64(stat.Rdev))), 10)
			if mountPoint := inventory.ParseMountInfoPoint(string(raw), device); mountPoint != "" {
				return mountPoint
			}
		}
	}
	out, _ := utils.BatchOutputCmd(context.Background(), "mount", 0)
	mountPoint := inventory.ParseMountPoint(string(out), partition)
	if mountPoint != "" {
		return mountPoint
	}

	return is_raid_member(partition)
}

func is_raid_member(partition string) string {
	if canAccessPath("/proc/mdstat") {
		mdstat, _ := utils.BatchOutput(context.Background(), []string{"grep md /proc/mdstat | sed 's/[][]//g'"}, 0)
		return inventory.ParseRaidMember(string(mdstat), partition)
	}
	return ""
}

// parivate
func canAccessPath(path string) bool {
	_, err := os.Stat(path) //os.Stat获取文件信息
	if err != nil {
		return os.IsExist(err)
	}
	return true
}

func findFreeMd(min int) int {
	for i := min; i < 127; i++ {
		path := fmt.Sprintf("/dev/md%v", i)
		if !canAccessPath(path) {
			return i
		}
	}
	return -1
}

func mddetail(path string) map[string]string {
	match, _ := regexp.MatchString(`^/dev/md\d+$`, path)
	if !match {
		return map[string]string{}
	}
	mdadm, _, _ := utils.BatchOutErr(context.Background(), []string{fmt.Sprintf("mdadm -D %v", path)}, 0)
	return inventory.ParseMDDetail(path, mdadm)
}

func matchStringOnce(str string, pattern string) []string {
	reg := regexp.MustCompile(pattern)
	match := reg.FindStringSubmatch(str)
	return match
}
