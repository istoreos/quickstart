package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"math"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type applyDomain struct {
	Plan         execution.Plan `json:"plan"`
	Key          string         `json:"idempotencyKey"`
	Confirmation string         `json:"confirmation"`
	Acknowledged bool           `json:"acknowledged"`
}

func TestGeneratedApplyPreservesSignedParametersAndQuantities(t *testing.T) {
	before := applyDomain{Plan: execution.Plan{Request: writeguard.Request{
		Action: "system-lvm", Parameters: json.RawMessage(`{ "z":9007199254740993, "a":"18446744073709551615" }`),
		Targets: []writeguard.Target{{ID: "serial:test", Mode: "use"}}, Capabilities: []string{"lvm"},
	}, ExpiresAt: time.Date(2026, 12, 5, 8, 0, 0, 123456789, time.UTC), Signature: strings.Repeat("b", 64)},
		Key: "owned-original-key", Confirmation: "确认", Acknowledged: true}
	raw, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	after, err := decodeStorageModel[models.StorageApplyRequest, applyDomain](httptest.NewRequest("POST", "/", bytes.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}
	first, _ := json.Marshal(before.Plan.Request)
	second, _ := json.Marshal(after.Plan.Request)
	if !bytes.Equal(first, second) || sha256.Sum256(first) != sha256.Sum256(second) || before.Key != after.Key || before.Plan.Signature != after.Plan.Signature || !after.Acknowledged {
		t.Fatalf("signed request or original receipt changed: %s -> %s", first, second)
	}
	if before.Plan.ExpiresAt != after.Plan.ExpiresAt {
		t.Fatal("expiry precision changed")
	}
}

func TestGeneratedApplyRetainsZeroValueAndStrictNestedPlanBehavior(t *testing.T) {
	for _, body := range []string{`{}`, `{"plan":{}}`, `{"plan":null}`} {
		if _, err := decodeStorageModel[models.StorageApplyRequest, applyDomain](httptest.NewRequest("POST", "/", strings.NewReader(body))); err != nil {
			t.Fatalf("zero plan must reach original domain refusal: %s: %v", body, err)
		}
	}
	for _, body := range []string{`{"unknown":true}`, `{"plan":{"unknown":true}}`, `{} {}`, `{`} {
		if _, err := decodeStorageModel[models.StorageApplyRequest, applyDomain](httptest.NewRequest("POST", "/", strings.NewReader(body))); err == nil {
			t.Fatalf("invalid/unknown JSON accepted: %s", body)
		}
	}
}

func TestGeneratedRAIDPreparationKeepsExactNestedBodyBytes(t *testing.T) {
	body := `{ "level":"raid1", "devicePaths":[ "/dev/sdb", "/dev/sdc" ] }`
	input, err := decodeStorage[models.StorageRAIDPrepareRequest](httptest.NewRequest("POST", "/", strings.NewReader(`{"action":"raid/create","body":`+body+`}`)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(storageRaw(input.Body), []byte(body)) {
		t.Fatalf("RAID digest input normalized: %s", storageRaw(input.Body))
	}
}

func TestGeneratedLVMModelRetainsOptionalMountChoice(t *testing.T) {
	for _, choice := range []string{"", `,"autoMount":null`, `,"autoMount":false`, `,"autoMount":true`} {
		body := `{"operations":[{"kind":"create-volume","resourceId":"pool:owned","bytes":"18446744073709551615","initialization":"raw"` + choice + `}]}`
		type domain struct {
			Operations []lvm.Draft `json:"operations"`
		}
		var before domain
		if err := json.Unmarshal([]byte(body), &before); err != nil {
			t.Fatal(err)
		}
		after, err := decodeStorageModel[models.StorageLVMPlanRequest, domain](httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("mount tri-state or decimal changed: %s: %v", body, err)
		}
	}
}

func TestGeneratedOrdinaryAndEditorModelsRetainOptionalMountChoice(t *testing.T) {
	for _, choice := range []string{"", `,"autoMount":null`, `,"autoMount":false`, `,"autoMount":true`} {
		body := `{"operations":[{"kind":"mount-existing-ext4","resourceId":"part","mountPoint":"/mnt/files"` + choice + `}]}`
		type ordinary struct {
			Operations []ext4.Draft `json:"operations"`
		}
		var before ordinary
		_ = json.Unmarshal([]byte(body), &before)
		after, err := decodeStorageModel[models.StorageOrdinaryPlanRequest, ordinary](httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("ordinary policy tri-state changed: %s: %v", body, err)
		}
		body = `{"ready":{},"operations":[{"id":"new","kind":"create","startSector":"9007199254740993","bytes":"16777216","filesystem":"ext4","ext4Journal":false` + choice + `}]}`
		type editor struct {
			Ready      execution.Plan     `json:"ready"`
			Operations []ext4.EditorDraft `json:"operations"`
		}
		var original editor
		_ = json.Unmarshal([]byte(body), &original)
		decoded, err := decodeStorageModel[models.StorageEditorPlanRequest, editor](httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if err != nil || !reflect.DeepEqual(original, decoded) {
			t.Fatalf("editor policy or sector precision changed: %s: %v", body, err)
		}
	}
}

func TestGeneratedEditorResponseDescribesOperationsInsteadOfOrdinaryImpacts(t *testing.T) {
	const raw = `{"success":0,"result":{"plan":{},"operations":[{"id":"new","kind":"create","bounds":{"start":"9007199254740993","end":"18446744073709551615"},"bytes":"16777216","number":1,"expectedPath":"/dev/sdb1","oldUUIDs":[],"dependsOn":[],"purpose":"files","autoMount":false}],"preserved":[],"confirmation":"","initializeGPT":false,"steps":[]}}`
	var response models.StorageEditorPlansResponse
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		t.Fatal(err)
	}
	if response.Result == nil || len(response.Result.Operations) != 1 {
		t.Fatal("editor operations lost from generated response")
	}
	op := response.Result.Operations[0]
	if op.AutoMount == nil || *op.AutoMount || op.Bounds == nil || op.Bounds.Start == nil || *op.Bounds.Start != "9007199254740993" {
		t.Fatal("editor policy or decimal bounds lost from generated response")
	}
}

func TestGeneratedSuccessEnvelopeDoesNotCoerceDomainResults(t *testing.T) {
	for _, value := range []any{nil, []execution.Task{}, map[string]any{"bytes": uint64(math.MaxUint64), "raw": json.RawMessage(`{"z":1,"a":2}`)}} {
		before, _ := json.Marshal(map[string]any{"success": 0, "result": value})
		after, err := json.Marshal(storageResponse(value))
		if err != nil {
			t.Fatal(err)
		}
		var a, b any
		da, db := json.NewDecoder(bytes.NewReader(before)), json.NewDecoder(bytes.NewReader(after))
		da.UseNumber()
		db.UseNumber()
		if da.Decode(&a) != nil || db.Decode(&b) != nil || !reflect.DeepEqual(a, b) {
			t.Fatalf("response shape/precision changed: %s -> %s", before, after)
		}
	}
}
