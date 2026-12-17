package inventory

import (
	"fmt"
	"regexp"
)

type FstabMount struct{ Section, UUID, Label, Device, Target, Enabled, Options, Filesystem string }

var sectionName = regexp.MustCompile(`^(?:[A-Za-z0-9_]+|@mount\[[0-9]+\])$`)

// ParseFstab never returns unrelated options such as network credentials.
func ParseFstab(raw []byte) ([]FstabMount, error) {
	lines, err := uciLines(string(raw))
	if err != nil {
		return nil, err
	}
	mounts := []FstabMount{}
	pkg := "fstab"
	index := -1
	active := -1
	for _, line := range lines {
		tokens, err := uciTokens(line)
		if err != nil {
			return nil, err
		}
		if len(tokens) == 0 {
			continue
		}
		if tokens[0] == "package" && len(tokens) == 2 {
			pkg = tokens[1]
			active = -1
			continue
		}
		if pkg != "fstab" {
			continue
		}
		if tokens[0] == "config" {
			active = -1
			if len(tokens) >= 2 && tokens[1] == "mount" {
				index++
				section := fmt.Sprintf("@mount[%d]", index)
				if len(tokens) == 3 {
					section = tokens[2]
				}
				if !sectionName.MatchString(section) {
					return nil, fmt.Errorf("invalid fstab section")
				}
				mounts = append(mounts, FstabMount{Section: section})
				active = len(mounts) - 1
			}
		}
		if active >= 0 && len(tokens) == 3 && tokens[0] == "option" {
			mount := &mounts[active]
			switch tokens[1] {
			case "uuid":
				mount.UUID = tokens[2]
			case "label":
				mount.Label = tokens[2]
			case "device":
				mount.Device = tokens[2]
			case "target":
				mount.Target = tokens[2]
			case "options":
				mount.Options = tokens[2]
			case "enabled":
				mount.Enabled = tokens[2]
			case "fstype":
				mount.Filesystem = tokens[2]
			}
		}
	}
	return mounts, nil
}
