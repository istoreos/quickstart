package service

import (
	"context"
	"errors"
	"testing"

	"github.com/istoreos/quickstart/backend/models"
)

func TestShareQuickSetupCreatesUserAndIdempotentShare(t *testing.T) {
	originalUser, originalShare := newShareUserService, newShareService
	defer func() { newShareUserService, newShareService = originalUser, originalShare }()
	users := &fakeShareUserFacade{}
	shares := &fakeShareServiceFacade{}
	newShareUserService = func() shareUserFacade { return users }
	newShareService = func() shareServiceFacade { return shares }

	request := models.ShareQuickSetupRequest{Name: "photos", Path: "/mnt/data/photos", Samba: true, Webdav: true, UserName: "alice", Password: "secret", Permission: "rw"}
	if _, err := ShareQuickSetup(context.Background(), request); err != nil {
		t.Fatalf("ShareQuickSetup returned error: %v", err)
	}
	if users.createInput.UserName != "alice" || users.createInput.Password != "secret" {
		t.Fatalf("created user = %#v", users.createInput)
	}
	if shares.ensureInput.Name != "photos" || !shares.ensureInput.Samba || !shares.ensureInput.Webdav || len(shares.ensureInput.Users) != 1 || !shares.ensureInput.Users[0].Rw {
		t.Fatalf("ensured share = %#v", shares.ensureInput)
	}
}

func TestShareQuickSetupReusesUserAndPreservesExistingAccess(t *testing.T) {
	originalUser, originalShare := newShareUserService, newShareService
	defer func() { newShareUserService, newShareService = originalUser, originalShare }()
	users := &fakeShareUserFacade{listResult: []*models.ShareUserInfo{{UserName: "alice"}}}
	shares := &fakeShareServiceFacade{listResult: []*models.ShareServiceInfo{{Name: "photos", Path: "/mnt/data/photos", Samba: true, Users: []*models.ShareServiceUserPermission{{UserName: "bob", Ro: true}}}}}
	newShareUserService = func() shareUserFacade { return users }
	newShareService = func() shareServiceFacade { return shares }

	request := models.ShareQuickSetupRequest{Name: "photos", Path: "/mnt/data/photos", Webdav: true, UserName: "alice", Permission: "ro"}
	if _, err := ShareQuickSetup(context.Background(), request); err != nil {
		t.Fatalf("ShareQuickSetup returned error: %v", err)
	}
	if users.createInput.UserName != "" {
		t.Fatalf("existing user must not be recreated: %#v", users.createInput)
	}
	if len(shares.ensureInput.Users) != 2 || shares.ensureInput.Users[0].UserName != "bob" || shares.ensureInput.Users[1].UserName != "alice" || !shares.ensureInput.Users[1].Ro {
		t.Fatalf("permissions were not merged: %#v", shares.ensureInput.Users)
	}
	if !shares.ensureInput.Samba || !shares.ensureInput.Webdav {
		t.Fatalf("protocols were not preserved/merged: %#v", shares.ensureInput)
	}
}

func TestShareQuickSetupCompensatesNewUserWhenShareFails(t *testing.T) {
	originalUser, originalShare := newShareUserService, newShareService
	defer func() { newShareUserService, newShareService = originalUser, originalShare }()
	users := &fakeShareUserFacade{}
	writeErr := errors.New("share write failed")
	shares := &fakeShareServiceFacade{ensureErr: writeErr}
	newShareUserService = func() shareUserFacade { return users }
	newShareService = func() shareServiceFacade { return shares }

	request := models.ShareQuickSetupRequest{Name: "photos", Path: "/mnt/data/photos", Samba: true, UserName: "alice", Password: "secret", Permission: "rw"}
	if _, err := ShareQuickSetup(context.Background(), request); !errors.Is(err, writeErr) {
		t.Fatalf("error = %v, want writeErr", err)
	}
	if users.deleteInput.UserName != "alice" {
		t.Fatalf("new user was not compensated: %#v", users.deleteInput)
	}
}

func TestShareQuickSetupRejectsAmbiguousOrIncompleteRequests(t *testing.T) {
	originalUser, originalShare := newShareUserService, newShareService
	defer func() { newShareUserService, newShareService = originalUser, originalShare }()
	users := &fakeShareUserFacade{}
	shares := &fakeShareServiceFacade{listResult: []*models.ShareServiceInfo{{Name: "photos", Path: "/mnt/other"}}}
	newShareUserService = func() shareUserFacade { return users }
	newShareService = func() shareServiceFacade { return shares }

	if _, err := ShareQuickSetup(context.Background(), models.ShareQuickSetupRequest{Permission: "none"}); err == nil {
		t.Fatal("invalid permission accepted")
	}
	if _, err := ShareQuickSetup(context.Background(), models.ShareQuickSetupRequest{Name: "new", Path: "/mnt/data", Samba: true, UserName: "alice", Permission: "rw"}); err == nil {
		t.Fatal("new user without password accepted")
	}
	if _, err := ShareQuickSetup(context.Background(), models.ShareQuickSetupRequest{Name: "photos", Path: "/mnt/data", Samba: true, UserName: "alice", Password: "pw", Permission: "rw"}); err == nil {
		t.Fatal("same share name on another path accepted")
	}
}
