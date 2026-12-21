package dockerapp

import (
	"context"
	"errors"
	"slices"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
)

func (s *Service) steps(p Parameters) []execution.Step {
	var state State
	var raw []byte
	save := func(phase string) error {
		state.Phase = phase
		state.Parameters = p
		var err error
		raw, err = s.store.Save(state, raw)
		return err
	}
	beforeSwitch := func() bool {
		switch state.Phase {
		case "blocked", "staging", "stopped", "copying", "copied", "verified":
			return true
		}
		return false
	}
	steps := []execution.Step{
		{Name: stepNames[0], Run: func(ctx context.Context) error {
			var err error
			state, raw, err = s.store.Load()
			if err != nil {
				return err
			}
			if digest(raw) != p.StateDigest {
				return errors.New("DOCKER_STATE_CHANGED")
			}
			if err = checkProof(s.reader.Snapshot(ctx, true), p.Target, true); err != nil {
				return err
			}
			if p.Kind == "resume" {
				if err = s.checkConfiguration(ctx, state); err != nil {
					return err
				}
			}
			if p.Kind == "migrate" {
				if len(raw) > 0 && state.Phase != "active" {
					return errors.New("DOCKER_HANDOFF_REVIEW_REQUIRED")
				}
				runtime, err := s.provider.Inspect(ctx)
				if err != nil {
					return err
				}
				if !runtime.Running || runtime.Driver != p.Runtime.Driver || runtime.ContainerdSnapshotter != p.Runtime.ContainerdSnapshotter || runtime.ContainerdRoot != p.Runtime.ContainerdRoot || runtime.ConfigDigest != p.Runtime.ConfigDigest || runtime.Path != p.Source.Path || runtime.LiveRestore || !sameContainers(runtime, p.Runtime) {
					return errors.New("DOCKER_SOURCE_CHANGED")
				}
				if effectiveMode(p.Mode) == "switch" && p.TargetContents == "empty" && p.Runtime.WorkloadEmpty && (!runtime.WorkloadKnown || !runtime.WorkloadEmpty) {
					return errors.New("DOCKER_SOURCE_CHANGED: 当前 Docker 已有数据，请重新核对迁移方式")
				}
				if err = checkProof(s.reader.Snapshot(ctx, true), p.Source, false); err != nil {
					return err
				}
				if err = s.provider.VerifyStorage(ctx, p.Source, runtime.Driver, false); err != nil {
					return err
				}
				contents, err := s.provider.InspectTarget(ctx, p.Target, runtime)
				if err != nil {
					return err
				}
				mode := effectiveMode(p.Mode)
				if mode == "copy" && !contents.Empty || mode == "replace" && (contents.Empty || contents.DockerData != (p.TargetContents == "docker")) || mode == "switch" && (contents.Empty != (p.TargetContents == "empty") || !contents.Empty && (!contents.DockerData || !slices.Equal(contents.ContainerIDs, p.TargetContainerIDs))) {
					return errors.New("DOCKER_TARGET_CONTENTS_CHANGED")
				}
				available, err := s.provider.Check(ctx, p.Target, contents.Empty)
				if err != nil {
					return err
				}
				if err = enough(available, p.RequiredBytes); err != nil {
					return err
				}
				state = State{Version: 1, Parameters: p}
				return save("blocked")
			}
			if len(raw) == 0 || state.Phase == "active" {
				return errors.New("DOCKER_HANDOFF_REVIEW_REQUIRED")
			}
			return nil
		}},
		{Name: stepNames[1], Run: func(ctx context.Context) error {
			if !beforeSwitch() {
				_, err := s.provider.Check(ctx, p.Target, false)
				return err
			}
			if state.Phase == "blocked" || state.Phase == "staging" {
				mode := effectiveMode(p.Mode)
				if mode == "replace" {
					if state.Phase == "blocked" {
						if err := save("staging"); err != nil {
							return err
						}
					}
					if err := s.provider.StageTarget(ctx, p); err != nil {
						return err
					}
				}
				var target Binding
				var err error
				if mode == "switch" && p.TargetContents == "docker" {
					target, err = s.provider.PrepareExisting(ctx, p)
				} else {
					target, err = s.provider.Prepare(ctx, p)
				}
				if err != nil {
					return err
				}
				p.Target = target
				available, err := s.provider.Check(ctx, p.Target, mode != "switch" || p.TargetContents == "empty")
				if err != nil {
					return err
				}
				if err = enough(available, p.RequiredBytes); err != nil {
					return err
				}
				return save("blocked")
			}
			_, err := s.provider.Check(ctx, p.Target, false)
			return err
		}},
		{Name: stepNames[2], Run: func(ctx context.Context) error {
			if !beforeSwitch() {
				return nil
			}
			if err := checkProof(s.reader.Snapshot(ctx, true), p.Source, false); err != nil {
				return err
			}
			if err := s.provider.Stop(ctx); err != nil {
				return err
			}
			if state.Phase == "blocked" {
				return save("stopped")
			}
			return nil
		}},
		{Name: stepNames[3], Run: func(ctx context.Context) error {
			if !beforeSwitch() {
				return nil
			}
			if effectiveMode(p.Mode) == "switch" {
				return save("verified")
			}
			if err := save("copying"); err != nil {
				return err
			}
			if err := s.provider.Copy(ctx, p); err != nil {
				return err
			}
			return save("copied")
		}},
		{Name: stepNames[4], Run: func(ctx context.Context) error {
			if !beforeSwitch() {
				return nil
			}
			if effectiveMode(p.Mode) == "switch" {
				return nil
			}
			if err := s.provider.Verify(ctx, p); err != nil {
				return err
			}
			return save("verified")
		}},
		{Name: stepNames[5], Run: func(ctx context.Context) error {
			if beforeSwitch() {
				if err := save("switching"); err != nil {
					return err
				}
			}
			if state.Phase == "switching" {
				digest, err := s.provider.Switch(ctx, p)
				if digest != "" {
					state.ConfiguredDigest = digest
					if e := save("switched"); e != nil {
						return e
					}
				}
				if err != nil {
					return err
				}
				if digest == "" {
					return registrationChanged()
				}
				return nil
			}
			return nil
		}},
		{Name: stepNames[6], Run: func(ctx context.Context) error {
			if err := save("starting"); err != nil {
				return err
			}
			return s.provider.Start(ctx, p.Target)
		}},
		{Name: stepNames[7], Verify: true, Run: func(ctx context.Context) error {
			actual, err := s.provider.Inspect(ctx)
			if err != nil {
				return err
			}
			containersOK := sameContainers(actual, p.Runtime)
			if effectiveMode(p.Mode) == "switch" {
				containersOK = slices.Equal(actual.ContainerIDs, p.TargetContainerIDs)
			}
			if !actual.Running || actual.LiveRestore || actual.Driver != p.Runtime.Driver || actual.Path != p.Target.Path || !containersOK || supportedRuntime(actual) != nil {
				return errors.New("DOCKER_RUNTIME_VERIFICATION_FAILED")
			}
			if _, err = s.provider.Check(ctx, p.Target, false); err != nil {
				return err
			}
			if err = s.provider.VerifyStorage(ctx, p.Target, actual.Driver, true); err != nil {
				return err
			}
			return save("active")
		}},
	}
	// Recheck accepted configuration at each boundary before stop/copy/switch/start.
	for i := 1; i < len(steps); i++ {
		run := steps[i].Run
		steps[i].Run = func(ctx context.Context) error {
			if err := s.checkConfiguration(ctx, state); err != nil {
				return err
			}
			return run(ctx)
		}
	}
	if effectiveMode(p.Mode) == "switch" {
		steps[0].Name = "登记并核对目标Docker目录"
		steps[3].Name = "确认无需复制，原目录保留"
		steps[7].Name = "核对新目录与目标容器清单"
	}
	if p.Kind == "resume" {
		old, _, err := s.store.Load()
		if err == nil && afterSwitch(old.Phase) {
			steps[0].Name = "核对原迁移记录，继续新目录"
			steps[1].Name = "核对目标UUID真实挂载（不再复制旧目录）"
			return []execution.Step{steps[0], steps[1], steps[5], steps[6], steps[7]}
		}
	}
	if effectiveMode(p.Mode) == "switch" {
		// The state transition in step 3 is required, but a switch has no copy or
		// file verification phase. Do not report either as completed work.
		return []execution.Step{steps[0], steps[1], steps[2], steps[3], steps[5], steps[6], steps[7]}
	}
	return steps
}

func afterSwitch(phase string) bool {
	return phase == "switching" || phase == "switched" || phase == "starting" || phase == "active"
}
