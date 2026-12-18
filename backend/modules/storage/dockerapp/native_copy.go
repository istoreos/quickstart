package dockerapp

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"golang.org/x/sys/unix"
)

func (n Native) syncData(ctx context.Context, p Parameters, verify bool) error {
	if !stopped() {
		return errors.New("DOCKER_WRITERS_STILL_RUNNING")
	}
	if err := noNestedMounts(p.Source.Path, p.Target.Path); err != nil {
		return err
	}
	raw, path, err := n.config(ctx)
	if err != nil {
		return err
	}
	if path != p.Source.Path || digest(raw) != p.Runtime.ConfigDigest {
		return errors.New("DOCKER_SOURCE_CONFIG_CHANGED")
	}
	source, _, err := n.checked(ctx, p.Source, false)
	if err != nil {
		return err
	}
	defer source.Close()
	target, free, err := n.checked(ctx, p.Target, true)
	if err != nil {
		return err
	}
	defer target.Close()
	if free < 4*1024*1024 {
		return errors.New("DOCKER_SPACE_INSUFFICIENT")
	}
	args := []string{"-aHAXxS", "--numeric-ids", "--checksum"}
	if !verify {
		sourceBytes, e := directoryBytes(source)
		if e != nil {
			return e
		}
		stats, e := runSync(ctx, source, target, append(append([]string(nil), args...), "--dry-run", "--stats")...)
		if e != nil {
			return e
		}
		remaining, e := transferredBytes(stats)
		if e != nil {
			return e
		}
		_, free, e = appmount.Probe(target)
		if e != nil {
			return e
		}
		snapshot := n.Reader.Snapshot(ctx, true)
		if e = checkProof(snapshot, p.Target, true); e != nil {
			return e
		}
		for _, ancestor := range p.Target.Ancestry {
			id, _, _ := strings.Cut(ancestor, "|")
			resource, ok := snapshot.Resource(id)
			if ok && resource.Kind == "thin-pool" {
				physical, e := lvm.PoolAvailableBytes(resource)
				if e != nil {
					return e
				}
				if physical < free {
					free = physical
				}
			}
		}
		if e = copySpace(free, remaining, sourceBytes); e != nil {
			return e
		}
	}
	if verify {
		args = append(args, "--dry-run", "--itemize-changes", "--delete")
	}
	out, err := runSync(ctx, source, target, args...)
	if err != nil {
		return err
	}
	if verify && len(bytes.TrimSpace(out)) > 0 {
		return errors.New("DOCKER_COPY_VERIFICATION_FAILED: 内容或属性仍有差异，未切换data-root")
	}
	return unix.Syncfs(int(target.Fd()))
}
func (n Native) Copy(ctx context.Context, p Parameters) error   { return n.syncData(ctx, p, false) }
func (n Native) Verify(ctx context.Context, p Parameters) error { return n.syncData(ctx, p, true) }
func noNestedMounts(paths ...string) error {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	decode := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		target := decode(fields[4])
		for _, path := range paths {
			if target != path && appmount.Within(target, path) {
				return errors.New("DOCKER_NESTED_MOUNT: 目录内仍有独立挂载，请从所属应用处理后重新核对")
			}
		}
	}
	return nil
}

func runSync(ctx context.Context, source, target *os.File, args ...string) ([]byte, error) {
	// The fixed waiting shell retains the directory and task lease descriptors.
	script := `set -- /usr/bin/rsync "$@" -- "/proc/$$/fd/3/" "/proc/$$/fd/4/"; "$@" & child=$!; trap '' HUP INT TERM; wait "$child"`
	argv := append([]string{"-c", script, "quickstart-docker-copy"}, args...)
	var out []byte
	err := lease.Run(ctx, "核对空间、复制或校验已绑定的Docker目录", func() error {
		var e error
		out, e = command(ctx, []*os.File{source, target}, "/bin/sh", argv...)
		return e
	})
	return out, err
}

// --stats without -v/-i has bounded summary output even for large trees.
func transferredBytes(stats []byte) (uint64, error) {
	found := false
	var bytes uint64
	for _, line := range strings.Split(string(stats), "\n") {
		value, ok := strings.CutPrefix(line, "Total transferred file size: ")
		if !ok {
			continue
		}
		if found {
			return 0, errors.New("DOCKER_COPY_SIZE_UNKNOWN")
		}
		found = true
		value, ok = strings.CutSuffix(value, " bytes")
		if !ok {
			return 0, errors.New("DOCKER_COPY_SIZE_UNKNOWN")
		}
		value = strings.ReplaceAll(value, ",", "")
		var err error
		bytes, err = strconv.ParseUint(value, 10, 64)
		if err != nil {
			return 0, errors.New("DOCKER_COPY_SIZE_UNKNOWN")
		}
	}
	if !found {
		return 0, errors.New("DOCKER_COPY_SIZE_UNKNOWN")
	}
	return bytes, nil
}
func copySpace(free, remaining, sourceBytes uint64) error {
	reserve := sourceBytes/10 + 16*1024*1024
	if reserve > ^uint64(0)-remaining || free < remaining+reserve {
		return errors.New("DOCKER_SPACE_CHANGED: 停止后的实际剩余复制量与安全余量超过目标可用空间，未开始复制；请释放空间后核对原迁移")
	}
	return nil
}
