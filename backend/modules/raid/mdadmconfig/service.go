package mdadmconfig

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type Array struct {
	Device string `json:"device"`
	UUID   string `json:"uuid"`
}
type Store interface {
	Current(context.Context) ([]Array, error)
	Scan(context.Context) (string, error)
	DiscoverMemberUUIDs(context.Context) (string, error)
	FindFreeMd(min int) int
	// Update changes only the selected UUIDs and preserves other sections/arrays.
	Update(context.Context, []Array, string) error
	Enable(context.Context) error
	Restart(context.Context) error
	VerifyActive(context.Context, []string) error
}
type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store} }

var mdDevice = regexp.MustCompile(`^/dev/md(?:[0-9]+|/[A-Za-z0-9_.:-]+)$`)
var uuidHex = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

func NormalizeUUID(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	value := strings.ReplaceAll(strings.ReplaceAll(raw, ":", ""), "-", "")
	if !uuidHex.MatchString(value) {
		return "", errors.New("无效的MD阵列UUID")
	}
	value = strings.ToLower(value)
	return value[:8] + ":" + value[8:16] + ":" + value[16:24] + ":" + value[24:], nil
}
func NormalizeArray(array Array) (Array, error) {
	if !mdDevice.MatchString(array.Device) {
		return Array{}, errors.New("无效的MD设备位置")
	}
	uuid, err := NormalizeUUID(array.UUID)
	if err != nil {
		return Array{}, err
	}
	return Array{Device: array.Device, UUID: uuid}, nil
}
func ParseScan(stdout string) ([]Array, error) {
	if len(stdout) > 256*1024 {
		return nil, errors.New("阵列发现结果超出已验证范围")
	}
	arrays := []Array{}
	seenUUID := map[string]bool{}
	seenPath := map[string]bool{}
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != "ARRAY" || !mdDevice.MatchString(fields[1]) {
			return nil, errors.New("mdadm扫描结果不完整，保留原配置")
		}
		uuid := ""
		for _, field := range fields[2:] {
			if strings.HasPrefix(field, "UUID=") {
				if uuid != "" {
					return nil, errors.New("扫描结果重复UUID字段")
				}
				uuid = strings.TrimPrefix(field, "UUID=")
			}
		}
		normalized, err := NormalizeUUID(uuid)
		if err != nil {
			return nil, err
		}
		if seenUUID[normalized] || seenPath[fields[1]] {
			return nil, errors.New("扫描结果存在冲突阵列，保留原配置")
		}
		seenUUID[normalized] = true
		seenPath[fields[1]] = true
		arrays = append(arrays, Array{fields[1], normalized})
	}
	return arrays, nil
}
func (svc *Service) Generate(ctx context.Context, removedUUID ...string) error {
	if len(removedUUID) > 1 {
		return errors.New("删除对象必须唯一")
	}
	removed := ""
	var err error
	if len(removedUUID) == 1 && removedUUID[0] != "" {
		removed, err = NormalizeUUID(removedUUID[0])
		if err != nil {
			return err
		}
	}
	stdout, err := svc.store.Scan(ctx)
	if err != nil {
		return fmt.Errorf("mdadm -Ds 命令出错: %w", err)
	}
	arrays, err := ParseScan(stdout)
	if err != nil {
		return err
	}
	if removed != "" {
		for _, array := range arrays {
			if array.UUID == removed {
				return errors.New("待删除阵列仍活跃，保留原配置")
			}
		}
	}
	current, err := svc.store.Current(ctx)
	if err != nil {
		return fmt.Errorf("读取原mdadm配置失败: %w", err)
	}
	existing := map[string]string{}
	for _, array := range current {
		normalized, err := NormalizeArray(array)
		if err != nil {
			return err
		}
		if _, duplicate := existing[normalized.UUID]; duplicate {
			return errors.New("原mdadm配置存在重复UUID，暂停修改")
		}
		existing[normalized.UUID] = normalized.Device
	}
	for i := range arrays {
		if saved := existing[arrays[i].UUID]; saved != "" {
			arrays[i].Device = saved
		}
	}
	if err = svc.store.Update(ctx, arrays, removed); err != nil {
		return fmt.Errorf("保存mdadm配置失败: %w", err)
	}
	if err = svc.store.Enable(ctx); err != nil {
		return fmt.Errorf("配置已保存，但启用mdadm失败: %w", err)
	}
	return nil
}
func (svc *Service) AutoFix(ctx context.Context) error {
	stdout, err := svc.store.DiscoverMemberUUIDs(ctx)
	if err != nil {
		return fmt.Errorf("获取raid分区信息失败: %w", err)
	}
	uuids := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(stdout, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		uuid, err := NormalizeUUID(line)
		if err != nil {
			return err
		}
		if !seen[uuid] {
			seen[uuid] = true
			uuids = append(uuids, uuid)
		}
	}
	if len(uuids) == 0 {
		return errors.New("没有raid分区，保留原配置")
	}
	current, err := svc.store.Current(ctx)
	if err != nil {
		return fmt.Errorf("读取原mdadm配置失败: %w", err)
	}
	existing := map[string]string{}
	used := map[string]bool{}
	for _, array := range current {
		uuid, err := NormalizeUUID(array.UUID)
		if err != nil || !mdDevice.MatchString(array.Device) {
			return errors.New("原mdadm配置存在未核实记录，暂停修改")
		}
		if prior := existing[uuid]; prior != "" && prior != array.Device {
			return errors.New("原mdadm配置存在重复UUID位置")
		}
		if used[array.Device] && existing[uuid] != array.Device {
			return errors.New("原mdadm位置被多个UUID引用")
		}
		existing[uuid] = array.Device
		used[array.Device] = true
	}
	arrays := []Array{}
	min := 0
	for _, uuid := range uuids {
		device := existing[uuid]
		if device == "" {
			for {
				index := svc.store.FindFreeMd(min)
				if index < min || index < 0 {
					return errors.New("没有足够的空闲MD位置，原配置未改")
				}
				min = index + 1
				device = "/dev/md" + strconv.Itoa(index)
				if !used[device] {
					break
				}
			}
		}
		used[device] = true
		arrays = append(arrays, Array{device, uuid})
	}
	if err = svc.store.Update(ctx, arrays, ""); err != nil {
		return fmt.Errorf("保存mdadm配置失败: %w", err)
	}
	if err = svc.store.Restart(ctx); err != nil {
		return fmt.Errorf("配置已保存，但重新组装失败: %w", err)
	}
	if err = svc.store.VerifyActive(ctx, uuids); err != nil {
		return fmt.Errorf("PARTIAL_RAID_AUTOFIX: 配置已保存并请求恢复，但未核实全部预期阵列已激活；请核对当前状态: %w", err)
	}
	return nil
}
