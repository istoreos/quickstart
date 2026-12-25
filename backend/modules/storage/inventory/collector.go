package inventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Host is the read-only seam shared by the device collector and fixture tests.
type Host interface {
	Output(context.Context, string, ...string) ([]byte, error)
	ReadFile(string) ([]byte, error)
	ReadDir(string) ([]string, error)
	LookPath(string) bool
	Resolve(string) string
}
type SystemHost struct{}

func (SystemHost) BlockDeviceKey(path string) string {
	var stat unix.Stat_t
	if err := unix.Stat(path, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFBLK {
		return ""
	}
	return fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev)))
}

func (SystemHost) LoopIdentity(name string) (Identity, error) {
	key, err := labsource.Verify(name)
	if err == nil {
		return Identity{Key: key, Reliable: true}, nil
	}
	image, e := filebacking.VerifyLoop(name)
	return Identity{Key: "file-image:" + image.ID, Reliable: e == nil}, e
}

func (SystemHost) Output(ctx context.Context, tool string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	release, err := blockprobe.Read(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	cmd := exec.CommandContext(ctx, tool, args...)
	// Run owns the copy goroutine and pipe lifetime. Reading StdoutPipe before
	// Wait can outlive the context when a descendant keeps the pipe open.
	cmd.WaitDelay = 200 * time.Millisecond
	out := &probeOutput{}
	cmd.Stdout = out
	err = cmd.Run()
	if out.overflow {
		return nil, fmt.Errorf("%s output too large", tool)
	}
	return out.Bytes(), err
}

type probeOutput struct {
	bytes.Buffer
	overflow bool
}

func (o *probeOutput) Write(p []byte) (int, error) {
	const limit = 4 * 1024 * 1024
	if len(p) > limit-o.Len() {
		o.overflow = true
		return 0, errors.New("probe output limit")
	}
	return o.Buffer.Write(p)
}
func (SystemHost) ReadFile(path string) ([]byte, error) {
	if path == ownership.SandboxPath {
		_, raw, err := (ownership.SandboxStore{}).Load()
		if err == nil && raw == nil {
			return nil, os.ErrNotExist
		}
		return raw, err
	}
	if path == ownership.Path {
		_, raw, err := (ownership.Store{Path: path}).Load()
		if err == nil && raw == nil {
			return nil, os.ErrNotExist
		}
		return raw, err
	}
	return os.ReadFile(path)
}
func (c *Collector) systemRegistry(s *Snapshot) (ownership.Registry, error) {
	var registry ownership.Registry
	raw, err := c.host.ReadFile(ownership.Path)
	if err == nil {
		registry, err = ownership.Decode(raw)
	}
	c.source(s, "system-ownership", err)
	c.source(s, "system-volumes", err)
	if err != nil {
		return ownership.Registry{}, err
	}
	return registry, err
}
func (SystemHost) ReadDir(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names, nil
}
func (SystemHost) LookPath(name string) bool { _, err := exec.LookPath(name); return err == nil }
func (SystemHost) Resolve(path string) string {
	if path == "" {
		return ""
	}
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return p
}

type Collector struct {
	host   Host
	mu     sync.Mutex
	last   *Snapshot
	lastAt time.Time
}

func New(host Host) *Collector { return &Collector{host: host} }
func (c *Collector) Snapshot(ctx context.Context, force bool) Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil {
		s := Snapshot{SchemaVersion: 1, SampledAt: timestamp(), Sources: []Source{}, Capabilities: []Capability{}}
		c.source(&s, "collection", ctx.Err())
		seal(&s)
		return c.unavailable(s)
	}
	if !force && c.last != nil && time.Since(c.lastAt) < 3*time.Second {
		return clone(*c.last)
	}
	s := c.collect(ctx)
	// A disconnected reader can cancel individual probes after lsblk already
	// succeeded. Its partial facts must never replace the shared snapshot.
	if ctx.Err() != nil || s.ReadState == Unavailable {
		return c.unavailable(s)
	}
	c.retainDependentFacts(&s)
	if c.last != nil {
		oldByID := map[string]Resource{}
		currentBlocks := map[string]bool{}
		for _, old := range c.last.Resources {
			oldByID[old.ID] = old
		}
		for _, current := range s.Resources {
			if current.Capacity.Source == "lsblk" && current.Details["majorMinor"] != "" {
				currentBlocks[current.ID] = true
			}
		}
		backingState := map[string]int{}
		var backingPresent func(string) bool
		backingPresent = func(id string) bool {
			if currentBlocks[id] {
				return true
			}
			if state := backingState[id]; state != 0 {
				return state == 2
			}
			backingState[id] = 1
			old, ok := oldByID[id]
			if !ok || len(old.Parents) == 0 {
				backingState[id] = 3
				return false
			}
			for _, parent := range old.Parents {
				if backingPresent(parent) {
					backingState[id] = 2
					return true
				}
			}
			backingState[id] = 3
			return false
		}
		// Keep the historical graph when at least one source remains. Missing
		// roots remain explicit facts, never live resources or write authority.
		missingBacking := func(id string) []string {
			visited := map[string]bool{}
			missing := []string{}
			var visit func(string)
			visit = func(id string) {
				if visited[id] || currentBlocks[id] {
					return
				}
				visited[id] = true
				old, ok := oldByID[id]
				if !ok || len(old.Parents) == 0 {
					missing = append(missing, id)
					return
				}
				for _, parent := range old.Parents {
					visit(parent)
				}
			}
			visit(id)
			sort.Strings(missing)
			return missing
		}
		failedLVM := false
		allRangesFailed := false
		failedRanges := map[string]bool{}
		for _, source := range s.Sources {
			if source.ReadState != Fresh {
				if source.ID == "partition-ranges" {
					allRangesFailed = true
				}
				if source.ID == "lvm" {
					failedLVM = true
				}
				if strings.HasPrefix(source.ID, "ranges:") {
					failedRanges[strings.TrimPrefix(source.ID, "ranges:")] = true
				}
			}
		}
		for _, old := range c.last.Resources {
			retain := failedLVM && (old.Capacity.Source == "lvs" || old.Capacity.Source == "lvs+dmsetup" || old.Capacity.Source == "vgs") && backingPresent(old.ID)
			if old.Kind == "unallocated-range" && len(old.Parents) > 0 && (allRangesFailed || failedRanges[old.Parents[0]]) {
				_, parentPresent := s.Resource(old.Parents[0])
				retain = parentPresent
			}
			if _, ok := s.Resource(old.ID); retain && !ok {
				old.ReadState = Stale
				old.Details = ensure(old.Details)
				missing, _ := json.Marshal(missingBacking(old.ID))
				old.Details["missingBackingResourceIDs"] = string(missing)
				old.Operations = blocked("STALE_SOURCE", "此来源读取失败，保留上次记录")
				s.Resources = append(s.Resources, old)
				s.ReadState = Stale
			}
		}
	}
	c.fileImageFacts(&s)
	seal(&s)
	if ctx.Err() != nil {
		return c.unavailable(s)
	}
	if s.ReadState != Unavailable {
		saved := clone(s)
		c.last = &saved
		c.lastAt = time.Now()
	}
	return s
}

// unavailable returns retained history without publishing it or granting write
// authority to this failed caller. The next active reader keeps its own state.
func (c *Collector) unavailable(s Snapshot) Snapshot {
	if c.last == nil {
		s.ReadState = Unavailable
		s.Resources = []Resource{}
		seal(&s)
		return s
	}
	old := clone(*c.last)
	old.ReadState = Stale
	old.Sources = s.Sources
	old.Capabilities = s.Capabilities
	old.CapabilityRevision = s.CapabilityRevision
	for i := range old.Resources {
		old.Resources[i].ReadState = Stale
		old.Resources[i].Operations = blocked("STALE_INVENTORY", "上次库存已过期，请重新读取")
	}
	return old
}

func sourceState(s Snapshot, id string) State {
	for _, source := range s.Sources {
		if source.ID == id {
			return source.ReadState
		}
	}
	return Unavailable
}

func (c *Collector) retainDependentFacts(s *Snapshot) {
	dependenciesUnknown := sourceState(*s, "mounts") != Fresh || sourceState(*s, "swap") != Fresh
	ownerUnknown := sourceState(*s, "incus") != Fresh || sourceState(*s, "ownership") != Fresh || sourceState(*s, "system-ownership") != Fresh
	for i := range s.Resources {
		r := &s.Resources[i]
		var old Resource
		hadOld := false
		if c.last != nil {
			old, hadOld = c.last.Resource(r.ID)
		}
		if dependenciesUnknown {
			r.ReadState = Unavailable
			r.Details = ensure(r.Details)
			r.Details["dependencyState"] = "unknown"
			if hadOld {
				r.ReadState = Stale
				r.Protected = r.Protected || old.Protected
				r.ReadOnly = r.ReadOnly || old.ReadOnly
				r.Mounts = unique(append(r.Mounts, old.Mounts...))
				r.Consumers = append(r.Consumers, old.Consumers...)
				r.Details["dependencySampledAt"] = old.Details["dependencySampledAt"]
				if r.Details["dependencySampledAt"] == "" {
					r.Details["dependencySampledAt"] = c.last.SampledAt
				}
				if old.Protected {
					r.Owner = "system"
				}
			}
			r.Operations = blocked("DEPENDENCIES_UNKNOWN", "系统和使用者信息尚未核实，保留已知信息并暂停操作")
			s.ReadState = Stale
		}
		if sourceState(*s, "incus") != Fresh && hadOld {
			for _, consumer := range old.Consumers {
				if strings.HasPrefix(consumer.ID, "app:incus:") {
					r.Consumers = append(r.Consumers, consumer)
					r.ReadState = Stale
					r.Operations = blocked("OWNER_USAGE_UNKNOWN", "Incus占用读取失败，保留已知使用者并暂停修改")
					s.ReadState = Stale
				}
			}
		}

		if ownerUnknown && hadOld && (old.Owner == "incus" || old.Owner == "system") && r.Owner != old.Owner && (r.Kind == "vg" || r.Kind == "lv" || r.Kind == "thin-pool" || old.Details["pvUUID"] != "") {
			r.Owner = old.Owner
			r.ReadState = Stale
			r.Details = ensure(r.Details)
			r.Details["ownerSampledAt"] = old.Details["ownerSampledAt"]
			if r.Details["ownerSampledAt"] == "" {
				r.Details["ownerSampledAt"] = c.last.SampledAt
			}
			r.Operations = blocked("OWNERSHIP_UNKNOWN", "所有者信息读取失败，保留上次归属，暂停修改")
			s.ReadState = Stale
		}
	}
}

func seal(s *Snapshot) {
	capabilityFacts := []string{}
	for _, cap := range s.Capabilities {
		capabilityFacts = append(capabilityFacts, cap.Feature+":"+cap.State+":"+cap.ReasonCode)
	}
	sort.Strings(capabilityFacts)
	s.CapabilityRevision = digest(capabilityFacts)
	facts := []string{}
	for i := range s.Resources {
		r := &s.Resources[i]
		r.Parents = unique(r.Parents)
		r.Mounts = unique(r.Mounts)
		seen := map[string]bool{}
		consumers := []Consumer{}
		for _, consumer := range r.Consumers {
			if !seen[consumer.ID] {
				seen[consumer.ID] = true
				consumers = append(consumers, consumer)
			}
		}
		r.Consumers = consumers
		r.Revision = digest([]any{r.ID, r.Identity, r.Parents, r.Owner, r.Capacity.BlockBytes, r.Extent, r.Filesystem, r.PartitionTable, r.ReadOnly, r.Protected, r.Details["logicalSectorBytes"], r.Details["filesystemUUID"], r.Details["mdLevel"], r.Details["mdRaidDevices"], r.Details["mdComponentKiB"], r.Details["mdLayout"], lvmLayout(*r)})
		facts = append(facts, r.ID+":"+r.Revision)
	}
	sort.Strings(facts)
	s.TopologyRevision = digest(facts)
}
func clone(s Snapshot) Snapshot {
	b, _ := json.Marshal(s)
	var result Snapshot
	_ = json.Unmarshal(b, &result)
	result.UsageFacts = append([]UsageFact(nil), s.UsageFacts...)
	result.RootSandboxTask = s.RootSandboxTask
	return result
}
func digest(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}
func quantity(v any) *string {
	var text string
	switch x := v.(type) {
	case json.Number:
		text = x.String()
	case string:
		text = strings.TrimSpace(x)
	default:
		return nil
	}
	if _, err := strconv.ParseUint(text, 10, 64); err != nil {
		return nil
	}
	return &text
}
func text(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}
func number(v any) uint64 {
	q := quantity(v)
	if q == nil {
		return 0
	}
	n, _ := strconv.ParseUint(*q, 10, 64)
	return n
}
func yes(v any) bool { return v == true || text(v) == "1" || number(v) == 1 }
func unique(values []string) []string {
	sort.Strings(values)
	result := []string{}
	for _, v := range values {
		if v != "" && (len(result) == 0 || result[len(result)-1] != v) {
			result = append(result, v)
		}
	}
	return result
}
func blankResource(id, kind, name, at string) Resource {
	return Resource{ID: id, Kind: kind, Name: name, Owner: "unknown", Parents: []string{}, Consumers: []Consumer{}, Mounts: []string{}, Operations: blocked("BACKEND_NOT_CONNECTED", "此操作尚未接入生产执行服务"), ReadState: Fresh, Capacity: Capacity{Source: "lsblk", SampledAt: at}}
}
func blocked(code, message string) []Operation {
	result := []Operation{}
	for _, name := range []string{"prepare", "format", "delete", "mount", "unmount", "grow", "create-volume"} {
		result = append(result, Operation{Name: name, Reasons: []Reason{{code, message}}})
	}
	return result
}
func (c *Collector) source(s *Snapshot, id string, err error) {
	state := Fresh
	message := ""
	if err != nil {
		state = Unavailable
		message = err.Error()
	}
	lastSuccess := s.SampledAt
	if err != nil {
		lastSuccess = ""
		if c.last != nil {
			for _, old := range c.last.Sources {
				if old.ID == id {
					lastSuccess = old.LastSuccessfulAt
					if lastSuccess == "" && old.ReadState == Fresh {
						lastSuccess = old.SampledAt
					}
				}
			}
		}
	}
	s.Sources = append(s.Sources, Source{ID: id, ReadState: state, LastError: message, SampledAt: s.SampledAt, LastSuccessfulAt: lastSuccess})
}
func (c *Collector) collect(ctx context.Context) Snapshot {
	at := timestamp()
	s := Snapshot{SchemaVersion: 1, SampledAt: at, ReadState: Fresh, Resources: []Resource{}, Sources: []Source{}}
	s.Capabilities = c.capabilities(ctx, at)
	raw, err := c.host.Output(ctx, "lsblk", "--json", "--bytes", "--output", "NAME,KNAME,PATH,PKNAME,MAJ:MIN,TYPE,SIZE,RO,WWN,SERIAL,MODEL,TRAN,PTTYPE,PARTUUID,PARTLABEL,FSTYPE,UUID,LABEL,LOG-SEC,FSSIZE,FSUSED,FSAVAIL,MOUNTPOINTS")
	var devices struct {
		Devices []map[string]any `json:"blockdevices"`
	}
	if err == nil {
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.UseNumber()
		err = dec.Decode(&devices)
		if err == nil && devices.Devices == nil {
			err = fmt.Errorf("lsblk blockdevices missing")
		}
	}
	c.source(&s, "blocks", err)
	if err != nil {
		s.ReadState = Unavailable
		seal(&s)
		return s
	}
	indices := map[string]int{}
	deviceNames := map[string]string{}
	uuidIndices := map[string][]int{}
	identities := map[string]map[string]bool{}
	registeredLoops := map[string]Identity{}
	var countIdentities func(map[string]any)
	countIdentities = func(d map[string]any) {
		candidate := ""
		if w := text(d["wwn"]); w != "" {
			candidate = "wwn:" + w
		} else if serial := text(d["serial"]); serial != "" {
			candidate = "serial:" + serial
		}
		if text(d["type"]) == "loop" {
			if verifier, ok := c.host.(interface {
				LoopIdentity(string) (Identity, error)
			}); ok {
				if registered, err := verifier.LoopIdentity(text(d["kname"])); err == nil {
					candidate = registered.Key
					registeredLoops[text(d["path"])] = registered
				}
			}
		}
		if candidate != "" && (text(d["type"]) == "disk" || text(d["type"]) == "loop") {
			if identities[candidate] == nil {
				identities[candidate] = map[string]bool{}
			}
			identities[candidate][text(d["path"])] = true
		}
		if children, ok := d["children"].([]any); ok {
			for _, child := range children {
				if ch, ok := child.(map[string]any); ok {
					countIdentities(ch)
				}
			}
		}
	}
	for _, d := range devices.Devices {
		countIdentities(d)
	}
	var visit func(map[string]any, string)
	visit = func(d map[string]any, parent string) {
		path := text(d["path"])
		if !strings.HasPrefix(path, "/dev/") {
			return
		}
		kind := text(d["type"])
		if number(d["size"]) == 0 {
			return
		}
		if strings.HasPrefix(kind, "raid") || kind == "md" {
			kind = "md"
		} else if kind == "linear" {
			// lsblk calls MD JBOD "linear". A device-mapper linear mapping is
			// not an MD array: require the actual MD sysfs identity/level.
			base := "/sys/class/block/" + text(d["kname"]) + "/md/"
			level, levelErr := c.host.ReadFile(base + "level")
			uuid, uuidErr := c.host.ReadFile(base + "uuid")
			if levelErr == nil && uuidErr == nil && strings.TrimSpace(string(level)) == "linear" && strings.TrimSpace(string(uuid)) != "" {
				kind = "md"
			}
		} else if kind == "part" {
			kind = "partition"
		} else if kind == "lvm" {
			kind = "lv"
		} else if kind == "loop" {
			kind = "disk"
		}
		key := text(d["maj:min"])
		if key == "" {
			key = path
		}
		index, exists := indices[key]
		if !exists {
			wwn, serial, uuid := text(d["wwn"]), text(d["serial"]), text(d["partuuid"])
			identity := Identity{Key: path, Reliable: false, WWN: wwn, Serial: serial, UUID: uuid, Reason: "IDENTITY_UNRELIABLE"}
			if wwn != "" {
				identity.Key = "wwn:" + wwn
				identity.Reliable = true
			} else if serial != "" {
				identity.Key = "serial:" + serial
				identity.Reliable = true
			}
			if registered, ok := registeredLoops[path]; ok {
				identity = registered
			}
			if len(identities[identity.Key]) > 1 {
				identity.Key += ":" + path
				identity.Reliable = false
				identity.Reason = "DUPLICATE_IDENTITY"
			}
			identity = c.diskInstance(d, identity)
			if kind == "partition" && parent != "" {
				identity.Key = parent + ":" + uuid
				if uuid == "" {
					identity.Key += ":" + path
				}
				if p, ok := s.Resource(parent); ok {
					identity.Reliable = p.Identity.Reliable && uuid != ""
					identity.Scope, identity.BootID, identity.DiskSequence = p.Identity.Scope, p.Identity.BootID, p.Identity.DiskSequence
				}
			}
			if kind == "md" {
				if b, e := c.host.ReadFile("/sys/class/block/" + text(d["kname"]) + "/md/uuid"); e == nil && strings.TrimSpace(string(b)) != "" {
					identity.UUID = strings.TrimSpace(string(b))
					identity.Key = "md:" + identity.UUID
					identity.Reliable = true
				}
			}
			if identity.Reliable {
				identity.Reason = ""
			}
			id := kind + ":" + digest(identity.Key)
			r := blankResource(id, kind, text(d["name"]), at)
			r.Identity = identity
			r.CurrentPath = path
			r.Model = text(d["model"])
			r.Transport = text(d["tran"])
			r.ReadOnly = yes(d["ro"])
			r.PartitionTable = text(d["pttype"])
			r.Filesystem = text(d["fstype"])
			r.Capacity.BlockBytes = quantity(d["size"])
			r.Details = map[string]string{"majorMinor": key, "kernelName": text(d["kname"]), "logicalSectorBytes": strconv.FormatUint(number(d["log-sec"]), 10)}
			r.Details["filesystemUUID"] = text(d["uuid"])
			if kind == "partition" {
				r.Details["partitionName"] = text(d["partlabel"])
			}
			if kind == "disk" {
				if raw, e := c.host.ReadFile("/sys/class/block/" + text(d["kname"]) + "/diskseq"); e == nil {
					value := strings.TrimSpace(string(raw))
					if n, e := strconv.ParseUint(value, 10, 64); e == nil && n > 0 {
						r.Details["diskSequence"] = value
					}
				}
				if raw, e := c.host.ReadFile("/proc/sys/kernel/random/boot_id"); e == nil {
					r.Details["bootID"] = strings.TrimSpace(string(raw))
				}
			}
			if raw, e := c.host.ReadFile("/sys/class/block/" + text(d["kname"]) + "/queue/physical_block_size"); e == nil {
				value := strings.TrimSpace(string(raw))
				if _, e = strconv.ParseUint(value, 10, 64); e == nil {
					r.Details["physicalSectorBytes"] = value
				}
			}
			r.Details["blockType"] = text(d["type"])
			if kind == "lv" {
				base := "/sys/class/block/" + text(d["kname"]) + "/dm/"
				if raw, err := c.host.ReadFile(base + "uuid"); err == nil {
					r.Details["dmUUID"] = strings.TrimSpace(string(raw))
				}
				if raw, err := c.host.ReadFile(base + "name"); err == nil {
					r.Details["dmName"] = strings.TrimSpace(string(raw))
				}
			}
			if kind == "partition" {
				start, startErr := c.host.ReadFile("/sys/class/block/" + text(d["kname"]) + "/start")
				size, sizeErr := c.host.ReadFile("/sys/class/block/" + text(d["kname"]) + "/size")
				_, startParse := strconv.ParseUint(strings.TrimSpace(string(start)), 10, 64)
				n, sizeParse := strconv.ParseUint(strings.TrimSpace(string(size)), 10, 64)
				r.Details["kernelRangeState"] = "unknown"
				if startErr == nil && sizeErr == nil && startParse == nil && sizeParse == nil && n > 0 {
					r.Details["kernelRangeState"] = "fresh"
					r.Details["kernelStart512"] = strings.TrimSpace(string(start))
					r.Details["kernelLength512"] = strings.TrimSpace(string(size))
				}
			}

			if r.Filesystem == "LVM2_member" || r.Filesystem == "linux_raid_member" || r.Filesystem == "crypto_LUKS" {
				r.Owner = "foreign"
				r.Consumers = append(r.Consumers, Consumer{ID: "signature", Purpose: "已有 " + r.Filesystem + " 结构，未获准接管"})
			}
			if mounts, ok := d["mountpoints"].([]any); ok {
				for _, m := range mounts {
					if text(m) != "" {
						r.Mounts = append(r.Mounts, text(m))
					}
				}
			}
			holders, e := c.host.ReadDir("/sys/class/block/" + text(d["kname"]) + "/holders")
			if e != nil {
				r.Details["holdersState"] = "unknown"
			} else {
				r.Details["holdersState"] = "fresh"
				for _, h := range holders {
					r.Consumers = append(r.Consumers, Consumer{ID: "holder:" + h, Purpose: "块设备被 " + h + " 使用"})
				}
			}
			index = len(s.Resources)
			indices[key] = index
			s.Resources = append(s.Resources, r)
			if fs := text(d["fstype"]); fs != "" && fs != "LVM2_member" && fs != "linux_raid_member" {
				fsid := "filesystem:" + digest(id+":"+text(d["uuid"]))
				f := blankResource(fsid, "filesystem", fs, at)
				f.Details = map[string]string{"majorMinor": key, "kernelName": text(d["kname"])}
				if label, ok := d["label"].(string); ok {
					f.Details["label"] = label
				}
				f.Parents = []string{id}
				f.CurrentPath = path
				f.Filesystem = fs
				f.Identity = identity
				f.Identity.UUID = text(d["uuid"])
				f.Mounts = append([]string{}, r.Mounts...)
				f.Owner = r.Owner
				f.Capacity = Capacity{BlockBytes: quantity(d["size"]), FilesystemBytes: quantity(d["fssize"]), UsedBytes: quantity(d["fsused"]), AvailableBytes: quantity(d["fsavail"]), Source: "lsblk-filesystem", SampledAt: at}
				f.ReadOnly = r.ReadOnly
				if fs == "ext4" {
					f.Owner = "system"
				}
				s.Resources = append(s.Resources, f)
				if f.Identity.UUID != "" {
					uuidIndices[f.Identity.UUID] = append(uuidIndices[f.Identity.UUID], len(s.Resources)-1)
				}
			}
		}
		if parent != "" {
			s.Resources[index].Parents = unique(append(s.Resources[index].Parents, parent))
		}
		deviceNames[path] = s.Resources[index].ID
		if children, ok := d["children"].([]any); ok {
			for _, ch := range children {
				if value, ok := ch.(map[string]any); ok {
					visit(value, s.Resources[index].ID)
				}
			}
		}
	}
	for _, d := range devices.Devices {
		visit(d, "")
	}
	for _, duplicates := range uuidIndices {
		if len(duplicates) > 1 {
			for _, i := range duplicates {
				s.Resources[i].Identity.Reliable = false
				s.Resources[i].Identity.Reason = "DUPLICATE_UUID"
			}
		}
	}
	c.mounts(&s, deviceNames)
	c.partitionRanges(ctx, &s)
	systemRegistry, systemRegistryErr := c.systemRegistry(&s)
	owners, ownerPaths := c.incus(ctx, &s)
	c.lvm(ctx, &s, owners, systemRegistry)
	c.applications(ctx, &s, ownerPaths)
	c.sandboxClaims(&s)
	c.activities(&s)
	c.maintenance(&s)
	c.ext4Geometry(ctx, &s)
	c.systemVolumes(&s, systemRegistry, systemRegistryErr)
	c.recoveryProtection(&s)
	c.rootPointProtection(&s)
	seal(&s)
	return s
}
