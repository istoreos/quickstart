package attention

import (
	"context"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/maintenance"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type NativeSource struct {
	Reader Reader
	Tasks  TaskReader
	// Optional private registration paths for isolated integration fixtures.
	// Production wiring leaves these empty and uses the owning modules' paths.
	DockerStatePath     string
	HostStatePath       string
	FileImagesStatePath string
}

func (n NativeSource) Observe(ctx context.Context) (Observation, error) {
	o := Observation{Snapshot: n.Reader.Snapshot(ctx, true)}
	dockerPath, hostPath := n.DockerStatePath, n.HostStatePath
	if dockerPath == "" {
		dockerPath = dockerapp.StatePath
	}
	if hostPath == "" {
		hostPath = hostapp.StatePath
	}
	uncertainMounts := false
	// Registration errors are unknown, rather than evidence of a healthy mount.
	addMount := func(b appvolume.Binding, e error, message string) {
		if !appvolume.ValidBinding(b) {
			return
		}
		o.Signals = append(o.Signals, Signal{Binding{b.ResourceID, b.Identity}, "mount-failed", true, e != nil, message})
	}
	if d, raw, e := (dockerapp.Store{Path: dockerPath}).Load(); e != nil {
		uncertainMounts = true
	} else if raw != nil && d.Phase == "active" {
		_, e := (dockerapp.Native{Reader: n.Reader}).Check(ctx, d.Parameters.Target, false)
		addMount(d.Parameters.Target, e, "Docker数据挂载未就绪；核对原接入与启动守卫")
	} else if raw != nil {
		uncertainMounts = true
	}
	if d, raw, e := (hostapp.Store{Path: hostPath}).Load(); e != nil {
		uncertainMounts = true
	} else if raw != nil && d.Phase == "active" {
		_, e := (hostapp.Native{Reader: n.Reader}).Check(ctx, d.Management)
		addMount(d.Management, e, "LightHost管理目录挂载未就绪；核对原接入与启动守卫")
		if d.Pool != nil {
			e := (hostapp.Native{Reader: n.Reader}).CheckPool(ctx, *d.Pool)
			o.Signals = append(o.Signals, Signal{Binding{d.Pool.SourceID, d.Pool.Identity}, "mount-failed", true, e != nil, "LightHost主机池未就绪；核对原所有者池与来源身份"})
		}
	} else if raw != nil {
		uncertainMounts = true
	}
	if uncertainMounts {
		// An unreadable owner registration may share any of these filesystems.
		// A different owner's healthy check cannot prove the whole group healthy.
		o.Partial = true
		for i := range o.Signals {
			if o.Signals[i].Kind == "mount-failed" && !o.Signals[i].Active {
				o.Signals[i].Known = false
			}
		}
	}
	var m maintenance.State
	if _, e := (statefile.Store{Path: maintenance.StatePath, Limit: 512 * 1024}).Load(&m); e == nil {
		o.Signals = append(o.Signals, maintenanceSignals(m)...)
	} else {
		o.Partial = true
	}
	for _, r := range o.Snapshot.Resources {
		if r.Kind == "thin-pool" && r.Details["thinStatusState"] != "fresh" {
			o.Partial = true
		}
	}
	// Backup owners use the common persistent task journal. The latest terminal
	// outcome for each stable target wins; an in-flight/unknown task never clears it.
	if n.Tasks != nil {
		if tasks, e := n.Tasks.List(); e == nil {
			values, corrections := backupOutcomes(tasks)
			o.Signals = append(o.Signals, values...)
			o.BackupCorrections = corrections
			imagePath := n.FileImagesStatePath
			if imagePath == "" {
				imagePath = filebacking.RegistryPath
			}
			if images, _, err := (filebacking.Store{Path: imagePath}).Load(); err == nil {
				o.RetiredImages = retiredImages(tasks)
				for id := range images.Images {
					delete(o.RetiredImages, "file-image:"+id)
				}
			} else {
				o.Partial = true
			}
		} else {
			o.Partial = true
		}
	}
	return o, nil
}

func maintenanceSignals(state maintenance.State) []Signal {
	latest := map[Binding]maintenance.Sample{}
	ambiguous := map[Binding]bool{}
	for _, sample := range state.Samples {
		b := Binding{sample.Binding.ID, sample.Binding.Identity}
		old, ok := latest[b]
		if !ok || old.Report.SampledAt.Before(sample.Report.SampledAt) {
			latest[b] = sample
			ambiguous[b] = false
		} else if old.Report.SampledAt.Equal(sample.Report.SampledAt) && old.Report.State != sample.Report.State {
			ambiguous[b] = true
		}
	}
	out := []Signal{}
	for b, sample := range latest {
		kind := "maintenance-failed"
		if strings.HasPrefix(b.Identity, "md:") {
			kind = "md-maintenance-failed"
		}
		known := !ambiguous[b] && (sample.Report.State == "failed" || sample.Report.State == "completed")
		out = append(out, Signal{b, kind, known, sample.Report.State == "failed", "最近维护失败；查看原维护任务与设备报告"})
	}
	return out
}
func backupSignals(tasks []execution.Task) []Signal {
	values, _ := backupOutcomes(tasks)
	return values
}
