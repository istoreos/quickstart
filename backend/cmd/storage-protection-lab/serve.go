package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage"
	"github.com/istoreos/quickstart/backend/modules/storage/attention"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"github.com/julienschmidt/httprouter"
)

const systemFixtureID = "c1d2c883530ce96b400eecba"

func fixtureSource(owner, id string) bool {
	return owner == "system" && id == systemFixtureID || owner == "lighthost" && (id == sampleEnvironment || id != "" && id == fixtureGuestEnvironment())
}

type fixturePoints struct{ recovery.PointProvider }

func (p fixturePoints) Sources(ctx context.Context, session string) ([]recovery.Source, error) {
	sources, e := p.PointProvider.Sources(ctx, session)
	out := []recovery.Source{}
	for _, source := range sources {
		if fixtureSource(source.Owner, source.ID) {
			out = append(out, source)
		}
	}
	return out, e
}
func (p fixturePoints) ExecutePoint(ctx context.Context, session, key string, source recovery.Source, d recovery.Draft, accepted func(string) error) (any, error) {
	if !fixtureSource(source.Owner, source.ID) {
		return nil, errors.New("fixture source refused")
	}
	return p.PointProvider.ExecutePoint(ctx, session, key, source, d, accepted)
}
func fixtureDirectory(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && (strings.HasPrefix(path, "/mnt/quickstart-m07-3d0a/m10-3d0a/") || strings.HasPrefix(path, "/mnt/m05-3d0a-purpose-free-4k/m10-3d0a-") || strings.HasPrefix(path, faultMount+"/repo-"))
}
func fixtureBackup(p recovery.BackupParameters) bool {
	return fixtureSource(p.Source.Owner, p.Source.ID) && fixtureDirectory(p.Workspace.Path) && fixtureDirectory(p.Repository.Path)
}

func serveProtection(ctx context.Context) error {
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	owners := fixturePoints{recovery.PointOwners{LightHost: recovery.OwnerPoints{Native: hostapp.Native{Reader: reader}, Store: hostapp.Store{Path: hostapp.StatePath}}, System: recovery.SystemPoints{Reader: reader, Ownership: ownership.Store{Path: ownership.Path}}}}
	points := recovery.New(reader, tasks, owners).WithCache(recovery.PointCachePath)
	backups := recovery.NewBackups(reader, tasks, owners, recovery.Engine{Path: filepath.Join(toolsDir, "backuprepo")}, recovery.BackupStatePath)
	alerts := attention.New(attention.NativeSource{Reader: reader, Tasks: tasks}, tasks, nil, attention.StatePath)
	router := httprouter.New()
	storage.RegisterRoutes(router, reader)
	storage.RegisterTaskRoutes(router, tasks)
	storage.RegisterRecoveryRoutes(router, points)
	storage.RegisterBackupRoutes(router, backups)
	storage.RegisterAttentionRoutes(router, alerts, tasks)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			if r.Method != "POST" || r.Header.Get("X-Quickstart-Storage-Lab") != "3d0a" {
				http.Error(w, "fixture header required", 403)
				return
			}
			raw, e := io.ReadAll(io.LimitReader(r.Body, 512*1024+1))
			r.Body.Close()
			if e != nil || len(raw) > 512*1024 {
				http.Error(w, "body limit", 400)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			path := strings.TrimPrefix(r.URL.Path, "/cgi-bin/luci/istore/storage/v1/")
			allowed := false
			switch path {
			case "recovery/plans/":
				var d recovery.Draft
				allowed = json.Unmarshal(raw, &d) == nil && fixtureSource(d.Owner, d.SourceID)
			case "recovery/apply/":
				var d struct {
					Plan execution.Plan `json:"plan"`
				}
				var p struct {
					Draft recovery.Draft `json:"draft"`
				}
				allowed = json.Unmarshal(raw, &d) == nil && json.Unmarshal(d.Plan.Request.Parameters, &p) == nil && fixtureSource(p.Draft.Owner, p.Draft.SourceID)
			case "backups/plans/":
				var d recovery.BackupDraft
				allowed = json.Unmarshal(raw, &d) == nil && fixtureSource(d.Owner, d.SourceID) && fixtureDirectory(d.Workspace.Path) && fixtureDirectory(d.Repository.Path)
			case "backups/apply/":
				var d struct {
					Plan execution.Plan `json:"plan"`
				}
				var p recovery.BackupParameters
				allowed = json.Unmarshal(raw, &d) == nil && json.Unmarshal(d.Plan.Request.Parameters, &p) == nil && fixtureBackup(p)
			case "backups/restore/plans/":
				var d recovery.RestoreDraft
				if json.Unmarshal(raw, &d) == nil && fixtureDirectory(d.Destination.Path) {
					status, e := backups.Status(r.Context())
					if e == nil {
						for _, job := range status.State.Jobs {
							if job.ID == d.BackupID && fixtureBackup(job.Parameters) {
								allowed = true
							}
						}
					}
				}
			case "backups/restore/apply/":
				var d struct {
					Plan execution.Plan `json:"plan"`
				}
				var p recovery.RestoreParameters
				allowed = json.Unmarshal(raw, &d) == nil && json.Unmarshal(d.Plan.Request.Parameters, &p) == nil && fixtureBackup(p.Backup.Parameters) && fixtureDirectory(p.Destination.Path)
			case "backups/cancel/", "task/reconcile/":
				var d struct {
					ID string `json:"id"`
				}
				if json.Unmarshal(raw, &d) == nil {
					task, e := tasks.Get(d.ID)
					allowed = e == nil && (strings.HasPrefix(task.Plan.Request.Action, "backup-") || strings.HasPrefix(task.Plan.Request.Action, "recovery-"))
				}
			case "submission/cancel/":
				var d struct {
					Key string `json:"key"`
				}
				allowed = json.Unmarshal(raw, &d) == nil && strings.HasPrefix(d.Key, "m10-3d0a-")
			}
			if !allowed {
				http.Error(w, "outside fixed M10 test scope", 403)
				return
			}
		}
		sid, e := os.ReadFile(filepath.Join(toolsDir, "session"))
		if e != nil {
			http.Error(w, "fixture session missing", 503)
			return
		}
		r.Header.Set("X-Forwarded-Sid", strings.TrimSpace(string(sid)))
		router.ServeHTTP(w, r.WithContext(inventory.WithWriteAccess(r.Context(), r.Header.Get("X-Storage-Lab-Read-Only") != "1")))
	})
	server := http.Server{Addr: "127.0.0.1:9199", Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, IdleTimeout: 30 * time.Second}
	go backups.Run(ctx)
	go alerts.Run(ctx)
	go func() { <-ctx.Done(); server.Close() }()
	return server.ListenAndServe()
}
