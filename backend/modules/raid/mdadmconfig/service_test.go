package mdadmconfig

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const uuid1 = "11111111:22222222:33333333:44444444"
const uuid2 = "aaaaaaaa:bbbbbbbb:cccccccc:dddddddd"

type fakeStore struct {
	arrays                                                                    []Array
	scanOutput, uuidOutput                                                    string
	scanErr, uuidErr, currentErr, updateErr, enableErr, restartErr, verifyErr error
	freeMd                                                                    []int
	next                                                                      int
	events                                                                    []string
	upserts                                                                   []Array
	removed                                                                   string
}

func (s *fakeStore) Current(context.Context) ([]Array, error) {
	s.events = append(s.events, "current")
	return s.arrays, s.currentErr
}
func (s *fakeStore) Scan(context.Context) (string, error) {
	s.events = append(s.events, "scan")
	return s.scanOutput, s.scanErr
}
func (s *fakeStore) DiscoverMemberUUIDs(context.Context) (string, error) {
	s.events = append(s.events, "uuids")
	return s.uuidOutput, s.uuidErr
}
func (s *fakeStore) FindFreeMd(int) int {
	s.events = append(s.events, "find")
	if s.next >= len(s.freeMd) {
		return -1
	}
	n := s.freeMd[s.next]
	s.next++
	return n
}
func (s *fakeStore) Update(_ context.Context, a []Array, r string) error {
	s.events = append(s.events, "update")
	if s.updateErr != nil {
		return s.updateErr
	}
	s.upserts = append([]Array(nil), a...)
	s.removed = r
	return nil
}
func (s *fakeStore) Enable(context.Context) error {
	s.events = append(s.events, "enable")
	return s.enableErr
}
func (s *fakeStore) Restart(context.Context) error {
	s.events = append(s.events, "restart")
	return s.restartErr
}
func (s *fakeStore) VerifyActive(_ context.Context, uuids []string) error {
	s.events = append(s.events, "verify-active")
	return s.verifyErr
}
func TestGenerateValidatesScanBeforeAtomicUpdate(t *testing.T) {
	store := &fakeStore{scanOutput: "ARRAY /dev/md1 metadata=1.2 UUID=" + uuid1 + " name=one\n# comment\nARRAY /dev/md2 UUID=" + uuid2}
	if err := NewService(store).Generate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.events, []string{"scan", "current", "update", "enable"}) || len(store.upserts) != 2 {
		t.Fatal(store.events, store.upserts)
	}
}
func TestInvalidOrFailedScanDoesNotChangeConfiguration(t *testing.T) {
	for _, store := range []*fakeStore{{scanErr: errors.New("read failed")}, {scanOutput: "ARRAY /dev/md1 UUID=invalid"}, {scanOutput: "unexpected producer output"}, {scanOutput: "ARRAY /dev/md1 UUID=" + uuid1 + "\nARRAY /dev/md1 UUID=" + uuid2}} {
		if err := NewService(store).Generate(context.Background()); err == nil || !reflect.DeepEqual(store.events, []string{"scan"}) {
			t.Fatal(err, store.events)
		}
	}
}
func TestConfigurationAndServiceFailuresAreNotSuccessful(t *testing.T) {
	for _, stage := range []string{"update", "enable", "restart"} {
		cause := errors.New("injected " + stage)
		store := &fakeStore{scanOutput: "ARRAY /dev/md1 UUID=" + uuid1, uuidOutput: uuid1, freeMd: []int{1}}
		var err error
		switch stage {
		case "update":
			store.updateErr = cause
			err = NewService(store).Generate(context.Background())
		case "enable":
			store.enableErr = cause
			err = NewService(store).Generate(context.Background())
		case "restart":
			store.restartErr = cause
			err = NewService(store).AutoFix(context.Background())
		}
		if !errors.Is(err, cause) || store.events[len(store.events)-1] != stage {
			t.Fatal(stage, err, store.events)
		}
	}
}
func TestAutofixPreservesExistingUUIDPositionsAndDeduplicatesDiscovery(t *testing.T) {
	store := &fakeStore{arrays: []Array{{Device: "/dev/md3", UUID: uuid1}}, uuidOutput: uuid1 + "\n" + uuid2 + "\n" + uuid1 + "\n", freeMd: []int{4}}
	if err := NewService(store).AutoFix(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.upserts, []Array{{Device: "/dev/md3", UUID: uuid1}, {Device: "/dev/md4", UUID: uuid2}}) {
		t.Fatal(store.upserts)
	}
	if !reflect.DeepEqual(store.events, []string{"uuids", "current", "find", "update", "restart", "verify-active"}) {
		t.Fatal(store.events)
	}
}
func TestAutofixRejectsEmptyInvalidAndInsufficientSlotsWithoutWrites(t *testing.T) {
	for _, store := range []*fakeStore{{uuidOutput: "\n"}, {uuidOutput: "invalid"}, {uuidOutput: uuid1 + "\n" + uuid2, freeMd: []int{0, -1}}, {uuidErr: errors.New("block info failed")}, {uuidOutput: uuid1, currentErr: errors.New("config failed")}} {
		if err := NewService(store).AutoFix(context.Background()); err == nil {
			t.Fatal("bad discovery accepted")
		}
		for _, event := range store.events {
			if event == "update" || event == "restart" {
				t.Fatal("failed discovery mutated configuration", store.events)
			}
		}
	}
}
func TestUUIDRepresentationsNormalizeWithoutChangingIdentity(t *testing.T) {
	normalized, err := NormalizeUUID("11111111-2222-2222-3333-333344444444")
	if err != nil || normalized != uuid1 {
		t.Fatal(normalized, err)
	}
	for _, value := range []string{"", "uuid-1", "11111111:22222222:33333333:4444444g", "/dev/md0; reboot"} {
		if _, err = NormalizeUUID(value); err == nil {
			t.Fatal(value)
		}
	}
	if _, err = NormalizeArray(Array{Device: "/dev/sda", UUID: uuid1}); err == nil {
		t.Fatal("physical disk was accepted as MD output")
	}
}
func TestGeneratePassesOnlyConfirmedRemovalUUID(t *testing.T) {
	store := &fakeStore{}
	if err := NewService(store).Generate(context.Background(), strings.ReplaceAll(uuid1, ":", "")); err != nil || store.removed != uuid1 {
		t.Fatal(err, store.removed)
	}
}

func TestGenerateKeepsSavedNamedDeviceForExistingActiveUUID(t *testing.T) {
	store := &fakeStore{arrays: []Array{{Device: "/dev/md/data", UUID: uuid1}}, scanOutput: "ARRAY /dev/md127 UUID=" + uuid1 + "\nARRAY /dev/md2 UUID=" + uuid2}
	if err := NewService(store).Generate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.upserts, []Array{{Device: "/dev/md/data", UUID: uuid1}, {Device: "/dev/md2", UUID: uuid2}}) {
		t.Fatal("scan changed an existing saved path", store.upserts)
	}
}
func TestAutofixZeroExitWithMissingActualArrayReportsPartialCompletion(t *testing.T) {
	cause := errors.New("expected UUID absent in kernel")
	store := &fakeStore{uuidOutput: uuid1, freeMd: []int{2}, verifyErr: cause}
	err := NewService(store).AutoFix(context.Background())
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "PARTIAL_RAID_AUTOFIX") || len(store.upserts) != 1 || store.events[len(store.events)-1] != "verify-active" {
		t.Fatal(err, store.events, store.upserts)
	}
}

func TestGeneratePreservesConfigurationWhenCurrentReadFailsAfterValidScan(t *testing.T) {
	cause := errors.New("saved configuration unreadable")
	store := &fakeStore{scanOutput: "ARRAY /dev/md2 UUID=" + uuid1, currentErr: cause}
	err := NewService(store).Generate(context.Background())
	if !errors.Is(err, cause) || !reflect.DeepEqual(store.events, []string{"scan", "current"}) {
		t.Fatal(err, store.events)
	}
}
