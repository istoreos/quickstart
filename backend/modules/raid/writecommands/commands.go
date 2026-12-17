package writecommands

import (
	"errors"
	"fmt"
	"strings"

	"github.com/istoreos/quickstart/backend/utils"
)

func NormalizeLevel(level string) string {
	switch level {
	case "linear", "jbod":
		return "linear"
	case "raid0":
		return "0"
	case "raid1":
		return "1"
	case "raid5":
		return "5"
	case "raid6":
		return "6"
	case "raid10":
		return "10"
	default:
		return ""
	}
}

func ValidateMemberCount(level string, count int) error {
	if level == "" {
		return errors.New("不支持的RAID级别")
	}
	if level == "6" && count < 4 {
		return errors.New("没有足够的成员设备")
	}
	if level == "5" || level == "6" {
		if count < 3 {
			return errors.New("没有足够的成员设备")
		}
		return nil
	}
	if level == "10" {
		if count < 4 {
			return errors.New("没有足够的成员设备")
		}
		return nil
	}
	if count < 2 {
		return errors.New("没有足够的成员设备")
	}
	return nil
}

func BuildCreateCommand(device string, level string, memberPaths []string) string {
	return fmt.Sprintf(
		"mdadm -C %v --run --quiet --homehost=any -n %v -l %v %v",
		utils.ShellQuote(device),
		len(memberPaths),
		utils.ShellQuote(level),
		quotePaths(memberPaths),
	)
}

func BuildDeleteCommands(path string, members []string) []string {
	memberPaths := quotePaths(members)
	return []string{
		fmt.Sprintf("mdadm --stop %v", utils.ShellQuote(path)),
		fmt.Sprintf("mdadm --remove %v", utils.ShellQuote(path)),
		fmt.Sprintf("mdadm --zero-superblock %v", memberPaths),
	}
}

func BuildAddCommand(path string, memberPath string) string {
	return fmt.Sprintf("mdadm -a %v %v", utils.ShellQuote(path), utils.ShellQuote(memberPath))
}

func BuildGrowCommand(path string, count uint64) string {
	return fmt.Sprintf("mdadm -G %v -n %v", utils.ShellQuote(path), count)
}

func BuildRemoveCommands(path string, memberPath string) []string {
	return []string{
		fmt.Sprintf("mdadm --manage %v --fail %v", utils.ShellQuote(path), utils.ShellQuote(memberPath)),
		fmt.Sprintf("mdadm --manage %v --remove %v", utils.ShellQuote(path), utils.ShellQuote(memberPath)),
	}
}

func BuildRecoverCommands(path string, memberPath string) []string {
	return []string{BuildAddCommand(path, memberPath)}
}

func quotePaths(paths []string) string {
	quoted := make([]string, len(paths))
	for i, path := range paths {
		quoted[i] = utils.ShellQuote(path)
	}
	return strings.Join(quoted, " ")
}
