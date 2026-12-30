package egress

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
)

const hotplugPath = "/etc/hotplug.d/iface/95-quickstart-egress"

func (s *Service) run(ctx context.Context, name string, args ...string) error {
	output, err := s.runner().Run(ctx, name, args...)
	if err != nil {
		return fmt.Errorf("%s %v: %w: %s", name, args, err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (s *Service) output(ctx context.Context, name string, args ...string) (string, error) {
	output, err := s.runner().Run(ctx, name, args...)
	if err != nil {
		return "", fmt.Errorf("%s %v: %w", name, args, err)
	}
	return string(output), nil
}

func (s *Service) firewall(ctx context.Context, content string) error {
	_, path := s.paths()
	previous, readErr := os.ReadFile(path)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	if err := writeBytesAtomic(path, []byte(content)); err != nil {
		return err
	}
	if err := s.run(ctx, "/sbin/fw4", "check"); err != nil {
		if readErr == nil {
			_ = writeBytesAtomic(path, previous)
		} else {
			_ = os.Remove(path)
		}
		return err
	}
	if err := s.run(ctx, "/sbin/fw4", "reload"); err != nil {
		if readErr == nil {
			_ = writeBytesAtomic(path, previous)
		} else {
			_ = os.Remove(path)
		}
		return err
	}
	return nil
}

func (s *Service) activate(ctx context.Context, catalog Catalog, state State) error {
	// The first firewall reload blocks all enrolled sources before touching
	// route tables. A failed route or reload leaves this blocking include.
	if err := s.firewall(ctx, RenderFirewall(catalog, withRetiringPolicies(state), true)); err != nil {
		return err
	}
	if err := s.routes(ctx, catalog, state); err != nil {
		return err
	}
	if err := s.installHotplug(); err != nil {
		return err
	}
	if err := s.firewall(ctx, RenderFirewall(catalog, state, false)); err != nil {
		return err
	}
	return nil
}

func (s *Service) routes(ctx context.Context, catalog Catalog, state State) error {
	for _, policy := range state.Policies {
		if err := s.ensureRule(ctx, policy.Slot); err != nil {
			return err
		}
		// iproute2 returns exit 2 for flushing a table that has never existed.
		// Seed the table first; the blocking firewall stage is already active.
		if err := s.run(ctx, "/sbin/ip", "-4", "route", "replace", "unreachable", "default", "table", table(policy.Slot), "metric", "4278198272"); err != nil {
			return err
		}
		if err := s.run(ctx, "/sbin/ip", "-4", "route", "flush", "table", table(policy.Slot)); err != nil {
			return err
		}
		if err := s.run(ctx, "/sbin/ip", "-4", "route", "replace", "unreachable", "default", "table", table(policy.Slot), "metric", "4278198272"); err != nil {
			return err
		}
		if catalog.Validate(policy) != nil {
			continue
		}
		wan := wanFor(catalog, policy.WANID)
		args := []string{"-4", "route", "replace", "default"}
		gateway := wan.Gateway
		if policy.Gateway != "" {
			gateway = policy.Gateway
		}
		if gateway != "" {
			args = append(args, "via", gateway)
		}
		args = append(args, "dev", wan.Device, "src", wan.Address, "table", table(policy.Slot), "metric", "100")
		if gateway != "" {
			args = append(args, "onlink")
		}
		if err := s.run(ctx, "/sbin/ip", args...); err != nil {
			return err
		}
	}
	seenRetired := map[int]bool{}
	for _, slot := range state.RetiredSlots {
		if seenRetired[slot] {
			continue
		}
		seenRetired[slot] = true
		stillUsed := false
		for _, policy := range state.Policies {
			if policy.Slot == slot {
				stillUsed = true
			}
		}
		if !stillUsed {
			if err := s.removeRule(ctx, slot); err != nil {
				return err
			}
			if err := s.run(ctx, "/sbin/ip", "-4", "route", "replace", "unreachable", "default", "table", table(slot), "metric", "4278198272"); err != nil {
				return err
			}
			if err := s.run(ctx, "/sbin/ip", "-4", "route", "flush", "table", table(slot)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) ensureRule(ctx context.Context, slot int) error {
	output, err := s.output(ctx, "/sbin/ip", "-4", "rule", "show")
	if err != nil {
		return err
	}
	want := "fwmark " + mark(slot) + " lookup " + table(slot)
	priority := table(slot) + ":"
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, priority) {
			continue
		}
		if strings.Contains(line, want) {
			return nil
		}
		return fmt.Errorf("routing priority %s is already occupied", table(slot))
	}
	return s.run(ctx, "/sbin/ip", "-4", "rule", "add", "fwmark", mark(slot)+"/0xffffffff", "lookup", table(slot), "priority", table(slot))
}

func (s *Service) removeRule(ctx context.Context, slot int) error {
	output, err := s.output(ctx, "/sbin/ip", "-4", "rule", "show")
	if err != nil {
		return err
	}
	priority := table(slot) + ":"
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, priority) {
			continue
		}
		if !strings.Contains(line, "fwmark "+mark(slot)+" lookup "+table(slot)) {
			return ErrConflict
		}
		return s.run(ctx, "/sbin/ip", "-4", "rule", "del", "fwmark", mark(slot)+"/0xffffffff", "lookup", table(slot), "priority", table(slot))
	}
	return nil
}

// Reconcile is called on daemon start and by netifd hotplug. The saved
// identity is preserved, but WAN address/gateway/device are always re-read.
func (s *Service) Reconcile(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.withLock(func() error {
		status, err := s.read(ctx)
		if err != nil {
			return err
		}
		if len(status.State.Policies) == 0 && len(status.State.RetiredSlots) == 0 && len(status.State.RetiringPolicies) == 0 && !status.State.Blocked {
			return nil
		}
		_, err = s.finishPending(ctx, status)
		return err
	})
}

func (s *Service) finishPending(ctx context.Context, status Status) (Status, error) {
	pending := status.State
	if err := s.activate(ctx, status.Catalog, status.State); err != nil {
		return Status{}, err
	}
	status.State.Blocked = false
	status.State.RetiredSlots = nil
	status.State.RetiringPolicies = nil
	path, _ := s.paths()
	if err := writeAtomic(path, status.State); err != nil {
		_ = s.firewall(ctx, RenderFirewall(status.Catalog, withRetiringPolicies(pending), true))
		return Status{}, err
	}
	status.Catalog.SetVersion(status.State)
	status.Observations = s.observe(ctx, status)
	return status, nil
}

func (s *Service) installHotplug() error {
	if s.StatePath != "" || s.IncludePath != "" {
		return nil
	} // test instances never touch system hook
	script := "#!/bin/sh\ncase \"$ACTION\" in ifup|ifdown|ifupdate) /usr/sbin/quickstart egress-reconcile >/dev/null 2>&1 & ;; esac\n"
	if err := writeBytesAtomic(hotplugPath, []byte(script)); err != nil {
		return err
	}
	return os.Chmod(hotplugPath, 0755)
}

func (s *Service) withLock(work func() error) error {
	if s.StatePath != "" {
		return work()
	} // isolated tests
	if err := os.MkdirAll("/var/lock", 0755); err != nil {
		return err
	}
	file, err := os.OpenFile("/var/lock/quickstart-egress.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	return work()
}
