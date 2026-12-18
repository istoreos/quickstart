package sandboxboot

import (
	"errors"
	"os"
)

// CheckRootMode is separate from private control directory trust. An upper
// root is also the system '/', which native unprivileged services must traverse.
func CheckRootMode(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0755 || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return errors.New("SANDBOX_ROOT_MODE_INVALID: 根upper必须为0755，不能使用私有控制目录的0700权限")
	}
	return nil
}
