package service

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

var raidBootLinkName = regexp.MustCompile(`^[SK][0-9][0-9]mdadm$`)

func verifyRaidBootLinks(dir, script string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	start, stop := 0, 0
	for _, entry := range entries {
		if !raidBootLinkName.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		target, err := os.Readlink(path)
		if err != nil {
			return errors.New("MDADM_BOOT_LINK_INVALID: 阵列启动项不是有效链接")
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		if filepath.Clean(target) != script {
			return errors.New("MDADM_BOOT_LINK_INVALID: 阵列启动项指向其他脚本")
		}
		if entry.Name()[0] == 'S' {
			start++
		} else {
			stop++
		}
	}
	if start == 0 || stop == 0 {
		return errors.New("MDADM_BOOT_LINK_MISSING: 阵列开机启动或关机停止项未建立")
	}
	return nil
}
