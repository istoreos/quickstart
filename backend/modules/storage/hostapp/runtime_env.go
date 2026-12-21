package hostapp

import (
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"path/filepath"
	"strings"
)

type ownerRuntime struct {
	root   string
	state  string
	layout string
}

func readOwnerRuntime() (ownerRuntime, error) {
	raw, err := trusted("/etc/lighthost/runtime.env", 16384)
	if err != nil {
		return ownerRuntime{}, errors.New("LIGHTHOST_RUNTIME_NOT_INSTALLED")
	}
	return parseOwnerRuntime(raw)
}

func parseOwnerRuntime(raw []byte) (ownerRuntime, error) {
	values := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pair := strings.SplitN(line, "=", 2)
		if len(pair) != 2 || (pair[0] != "LIGHTHOST_CURRENT_LINK" && pair[0] != "LIGHTHOST_STATE_DIR" && pair[0] != "LIGHTHOST_RUNTIME_LAYOUT") || values[pair[0]] != "" {
			return ownerRuntime{}, errors.New("LIGHTHOST_RUNTIME_CONFIG_UNSUPPORTED")
		}
		values[pair[0]] = pair[1]
	}
	link := values["LIGHTHOST_CURRENT_LINK"]
	if !strings.HasSuffix(link, "/current") {
		return ownerRuntime{}, errors.New("LIGHTHOST_RUNTIME_CONFIG_UNSUPPORTED")
	}
	root := strings.TrimSuffix(link, "/current")
	if !appmount.Clean(root) || !strings.HasPrefix(root, "/mnt/") || !strings.HasSuffix(root, "/lighthost") || filepath.Clean(root) != root || values["LIGHTHOST_STATE_DIR"] != root+"/state" || values["LIGHTHOST_RUNTIME_LAYOUT"] != "" && values["LIGHTHOST_RUNTIME_LAYOUT"] != "apk" {
		return ownerRuntime{}, errors.New("LIGHTHOST_RUNTIME_CONFIG_UNSUPPORTED")
	}
	return ownerRuntime{root: root, state: values["LIGHTHOST_STATE_DIR"], layout: values["LIGHTHOST_RUNTIME_LAYOUT"]}, nil
}
