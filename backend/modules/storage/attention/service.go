package attention

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

type Service struct {
	source       Source
	locker       Locker
	sender       Sender
	store        statefile.Store
	mu           sync.Mutex
	sampleFailed bool
	now          func() time.Time
}

func New(source Source, locker Locker, sender Sender, path string) *Service {
	if sender == nil {
		sender = HTTPSender{}
	}
	return &Service{source: source, locker: locker, sender: sender, store: statefile.Store{Path: path, Limit: 1024 * 1024}, now: func() time.Time { return time.Now().UTC() }}
}
func hash(value string) string { v := sha256.Sum256([]byte(value)); return hex.EncodeToString(v[:]) }
func randomID() string {
	var raw [16]byte
	if _, e := rand.Read(raw[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(raw[:])
}
func (s *Service) load() (document, []byte, error) {
	var d document
	raw, e := s.store.Load(&d)
	if e != nil {
		return d, nil, e
	}
	if raw == nil {
		d = document{Version: 1, Events: []Event{}, Aliases: []Alias{}, Expected: []Binding{}, Deliveries: []Delivery{}, ObservationState: "unknown"}
	}
	if d.Version != 1 || len(d.Events) > 256 || len(d.Aliases) > 256 || len(d.Expected) > 512 || len(d.Deliveries) > 512 || len(d.Rebuilds) > 256 {
		return d, nil, errors.New("ATTENTION_STATE_INVALID")
	}
	return d, raw, nil
}
func (s *Service) update(ctx context.Context, f func(*document) error) error {
	run := func(context.Context) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		d, raw, e := s.load()
		if e != nil {
			return e
		}
		if d.Salt == "" {
			d.Salt = randomID()
		}
		if e = f(&d); e != nil {
			return e
		}
		if len(d.Events) > 256 || len(d.Aliases) > 256 || len(d.Expected) > 512 || len(d.Deliveries) > 512 || len(d.Rebuilds) > 256 {
			return errors.New("ATTENTION_HISTORY_FULL: 保留现有记录，无法登记更多事件")
		}
		next, e := json.Marshal(d)
		if e != nil {
			return e
		}
		if bytes.Equal(bytes.TrimSpace(raw), next) {
			return nil
		}
		_, e = s.store.Save(d, raw)
		return e
	}
	if lease.Held(ctx) {
		return lease.Run(ctx, "保存存储名称与提醒登记", func() error { return run(ctx) })
	}
	return s.locker.WithHostLease(ctx, run)
}

// InitialAlias reuses an admitted creation task's host lease and alias store.
// A later explicit rename always wins over retrying an interrupted creation.
func (s *Service) InitialAlias(ctx context.Context, b Binding, name string) error {
	if !lease.Held(ctx) {
		return errors.New("ALIAS_CREATION_LEASE_REQUIRED")
	}
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 48 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("ALIAS_INVALID")
	}
	return s.update(ctx, func(d *document) error {
		o, e := s.source.Observe(ctx)
		if e != nil || o.Snapshot.ReadState != "fresh" || !unique(o.Snapshot, b) {
			return errors.New("ALIAS_IDENTITY_UNKNOWN")
		}
		for _, alias := range d.Aliases {
			if alias.Binding == b {
				return nil
			}
		}
		d.Aliases = append(d.Aliases, Alias{b, name})
		return nil
	})
}
func view(d document) State {
	c := ChannelView{Enabled: d.Channel.Enabled, Configured: d.Channel.URL != "", HasSecret: d.Channel.Secret != ""}
	if u, e := url.Parse(d.Channel.URL); e == nil && u.Host != "" {
		c.Destination = u.Scheme + "://" + u.Host
	}
	return State{1, c, d.Events, d.Aliases, d.Deliveries, d.SampledAt, d.ObservationState}
}
func (s *Service) State() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, _, e := s.load()
	v := view(d)
	if s.sampleFailed || s.now().Sub(d.SampledAt) > 7*time.Minute {
		v.ObservationState = "unknown"
	}
	return v, e
}
func queue(d *document, event Event, transition string, now time.Time) {
	state := "pending"
	if !d.Channel.Enabled {
		state = "disabled"
	}
	d.Deliveries = append(d.Deliveries, Delivery{ID: randomID(), EventID: event.ID, Occurrence: event.Occurrence, Transition: transition, State: state, CreatedAt: now, NextAt: now, UpdatedAt: now, Message: "等待通知通道；HTTP接收不等于最终送达"})
}
func merge(d *document, values []Signal, now time.Time) {
	for _, v := range coalesce(values) {
		if !v.Known || v.Binding.ID == "" || v.Binding.Identity == "" {
			continue
		}
		id := hash(v.Binding.ID + "|" + v.Binding.Identity + "|" + v.Kind)
		index := -1
		for i := range d.Events {
			if d.Events[i].ID == id {
				index = i
				break
			}
		}
		if index < 0 {
			if !v.Active {
				continue
			}
			d.Events = append(d.Events, Event{ID: id, Binding: v.Binding, Kind: v.Kind, Message: v.Message, Active: true, Occurrence: 1, FirstAt: now, ChangedAt: now})
			queue(d, d.Events[len(d.Events)-1], "active", now)
			continue
		}
		e := &d.Events[index]
		if e.Active == v.Active {
			if v.Active && e.Message != v.Message {
				e.Message = v.Message
				e.ChangedAt = now
			}
			continue
		}
		e.Active = v.Active
		e.ChangedAt = now
		if v.Active {
			e.Read = false
			e.Occurrence++
			e.Message = v.Message
			e.RecoveredAt = nil
			e.Resolution = ""
			queue(d, *e, "active", now)
		} else {
			e.RecoveredAt = &now
			queue(d, *e, "recovered", now)
		}
	}
}
func (s *Service) Sample(ctx context.Context) (resultErr error) {
	defer func() { s.mu.Lock(); s.sampleFailed = resultErr != nil; s.mu.Unlock() }()
	o, e := s.source.Observe(ctx)
	if e != nil {
		return s.update(ctx, func(d *document) error { d.ObservationState = "unknown"; return nil })
	}
	return s.update(ctx, func(d *document) error {
		// A stale snapshot can carry history, but must not resolve any condition.
		if o.Snapshot.ReadState != "fresh" {
			knownFailures := []Signal{}
			for _, v := range o.Signals {
				if v.Known && v.Active {
					knownFailures = append(knownFailures, v)
				}
			}
			merge(d, knownFailures, s.now())
			d.ObservationState = "unknown"
			return nil
		}
		for _, r := range o.Snapshot.Resources {
			b := Binding{r.ID, r.Identity.Key}
			if r.Kind != "disk" || !unique(o.Snapshot, b) {
				continue
			}
			found := false
			for _, old := range d.Expected {
				if old == b {
					found = true
					break
				}
			}
			if !found {
				d.Expected = append(d.Expected, b)
			}
		}
		// A fresh inventory plus a verified retirement receipt can stop expecting
		// this exact image. Keep its event/history, and never retire a present or
		// ambiguous binding, a physical disk, or another alert kind.
		expected := d.Expected[:0]
		for _, b := range d.Expected {
			reason := o.RetiredImages[b.Identity]
			absent := strings.HasPrefix(b.Identity, "file-image:") && reason != ""
			for _, r := range o.Snapshot.Resources {
				if r.Kind == "disk" && (r.ID == b.ID || r.Identity.Key == b.Identity || strings.HasPrefix(r.Identity.Key, b.Identity+":")) {
					absent = false
				}
			}
			if absent {
				resolveCondition(d, b, "device-missing", reason, s.now())
			} else {
				expected = append(expected, b)
			}
		}
		d.Expected = expected
		values := signals(o, d.Expected)
		for _, r := range o.Snapshot.Resources {
			b := Binding{r.ID, r.Identity.Key}
			if r.Kind != "md" || !unique(o.Snapshot, b) || r.Details["mdActivityState"] != "fresh" {
				continue
			}
			index := -1
			for i, v := range d.Rebuilds {
				if v == b {
					index = i
					break
				}
			}
			action := r.Details["mdSyncAction"]
			if action == "recover" || action == "recovery" {
				if index < 0 {
					d.Rebuilds = append(d.Rebuilds, b)
				}
				continue
			}
			degraded, e := strconv.ParseUint(r.Details["mdDegraded"], 10, 64)
			if action != "idle" || e != nil {
				continue
			}
			if index >= 0 || degraded == 0 {
				values = append(values, Signal{b, "md-rebuild-failed", true, degraded > 0, "重建已停止但阵列仍降级；核对成员与原内核任务，不推断原因"})
			}
			if index >= 0 {
				d.Rebuilds = append(d.Rebuilds[:index], d.Rebuilds[index+1:]...)
			}
		}
		merge(d, values, s.now())
		for _, b := range o.BackupCorrections {
			for _, event := range d.Events {
				if event.Binding == b.Binding && event.Kind == "backup-failed" && !event.ChangedAt.Before(b.NotBefore) {
					resolveCondition(d, b.Binding, "backup-failed", "已更正提醒归属：此资源仅作为工作目录或仓库；原任务结果未因此改变", s.now())
					break
				}
			}
		}
		if s.now().Sub(d.SampledAt) >= 5*time.Minute {
			d.SampledAt = s.now()
		}
		d.ObservationState = "fresh"
		if o.Partial {
			d.ObservationState = "unknown"
		}
		return nil
	})
}
func (s *Service) MarkRead(ctx context.Context, id string, allowed bool) error {
	if !allowed {
		return errors.New("PERMISSION_DENIED")
	}
	return s.update(ctx, func(d *document) error {
		for i := range d.Events {
			if d.Events[i].ID == id {
				d.Events[i].Read = true
				return nil
			}
		}
		return errors.New("EVENT_NOT_FOUND")
	})
}
func (s *Service) SaveAlias(ctx context.Context, b Binding, name string, allowed bool) error {
	if !allowed {
		return errors.New("PERMISSION_DENIED")
	}
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 48 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("ALIAS_INVALID")
	}
	return s.update(ctx, func(d *document) error {
		o, e := s.source.Observe(ctx)
		if e != nil || o.Snapshot.ReadState != "fresh" || !unique(o.Snapshot, b) {
			return errors.New("ALIAS_IDENTITY_UNKNOWN")
		}
		for i := range d.Aliases {
			if d.Aliases[i].Binding == b {
				d.Aliases[i].Name = name
				return nil
			}
		}
		d.Aliases = append(d.Aliases, Alias{b, name})
		return nil
	})
}
func (s *Service) Configure(ctx context.Context, in ChannelUpdate, allowed bool) error {
	if !allowed {
		return errors.New("PERMISSION_DENIED")
	}
	return s.update(ctx, func(d *document) error {
		c := d.Channel
		c.Enabled = in.Enabled
		if in.URL != "" {
			c.URL = in.URL
		}
		if in.Secret != "" {
			c.Secret = in.Secret
		}
		if in.ClearSecret {
			c.Secret = ""
		}
		if e := ValidateChannel(c); e != nil {
			return e
		}
		d.Channel = c
		return nil
	})
}
func (s *Service) Test(ctx context.Context, allowed bool) (string, error) {
	if !allowed {
		return "", errors.New("PERMISSION_DENIED")
	}
	id := ""
	e := s.update(ctx, func(d *document) error {
		if !d.Channel.Enabled {
			return errors.New("CHANNEL_DISABLED")
		}
		if e := ValidateChannel(d.Channel); e != nil {
			return e
		}
		queue(d, Event{ID: "test", Occurrence: 1}, "test", s.now())
		id = d.Deliveries[len(d.Deliveries)-1].ID
		return nil
	})
	return id, e
}
func (s *Service) Retry(ctx context.Context, id string, allowed bool) error {
	if !allowed {
		return errors.New("PERMISSION_DENIED")
	}
	return s.update(ctx, func(d *document) error {
		if !d.Channel.Enabled {
			return errors.New("CHANNEL_DISABLED")
		}
		for i := range d.Deliveries {
			v := &d.Deliveries[i]
			if v.ID != id {
				continue
			}
			if v.State != "failed" && v.State != "unknown" && v.State != "disabled" {
				return errors.New("DELIVERY_NOT_RETRYABLE")
			}
			v.State = "pending"
			v.RoundAttempts = 0
			v.NextAt = s.now()
			v.Message = "显式重试；同投递ID可能被接收方再次收到"
			return nil
		}
		return errors.New("DELIVERY_NOT_FOUND")
	})
}
func (s *Service) Deliver(ctx context.Context) error {
	var item Delivery
	var channel Channel
	var payload Payload
	e := s.update(ctx, func(d *document) error {
		if !d.Channel.Enabled {
			return nil
		}
		for i := range d.Deliveries {
			v := &d.Deliveries[i]
			if v.NextAt.After(s.now()) {
				continue
			}
			if v.State == "sending" {
				v.State = "unknown"
				v.Message = "上次进程中断，接收结果未知；以同一投递ID重试"
			}
			if v.State != "pending" && v.State != "unknown" {
				continue
			}
			if v.RoundAttempts >= 5 {
				v.State = "failed"
				continue
			}
			v.State = "sending"
			v.Attempts++
			v.RoundAttempts++
			v.UpdatedAt = s.now()
			v.NextAt = s.now().Add(time.Minute)
			item = *v
			channel = d.Channel
			payload = Payload{Version: 1, DeliveryID: v.ID, EventID: v.EventID, Kind: "test", Transition: v.Transition, Occurrence: v.Occurrence, At: v.CreatedAt}
			for _, event := range d.Events {
				if event.ID == v.EventID {
					payload.Resource = hash(d.Salt + event.Binding.Identity)[:24]
					payload.Kind = event.Kind
					break
				}
			}
			break
		}
		return nil
	})
	if e != nil || item.ID == "" {
		return e
	}
	callCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	sendErr := s.sender.Send(callCtx, channel, payload)
	return s.update(ctx, func(d *document) error {
		for i := range d.Deliveries {
			v := &d.Deliveries[i]
			if v.ID != item.ID || v.State != "sending" || v.Attempts != item.Attempts {
				continue
			}
			v.UpdatedAt = s.now()
			if sendErr == nil {
				v.State = "accepted"
				v.Message = "接收方HTTP已确认；未证明最终送达"
			} else {
				v.State = "pending"
				if v.RoundAttempts >= 5 {
					v.State = "failed"
				}
				v.Message = "投递失败或确认丢失；接收方可能已收到，以同一投递ID重试"
				v.NextAt = s.now().Add(time.Duration(1<<min(v.RoundAttempts, 6)) * time.Minute)
			}
			break
		}
		return nil
	})
}
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		_ = s.Sample(ctx)
		_ = s.Deliver(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
