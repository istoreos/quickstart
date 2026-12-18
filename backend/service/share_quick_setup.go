package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/istoreos/quickstart/backend/models"
	shareservice "github.com/istoreos/quickstart/backend/modules/share/service"
	shareuser "github.com/istoreos/quickstart/backend/modules/share/user"
)

func ShareQuickSetup(ctx context.Context, req models.ShareQuickSetupRequest) (*models.SDKNormalResponse, error) {
	if req.Permission != "rw" && req.Permission != "ro" {
		return nil, errors.New("permission must be rw or ro")
	}
	userService := newShareUserService()
	users, err := userService.List(ctx)
	if err != nil {
		return nil, err
	}
	userExists := false
	for _, user := range users {
		if user != nil && user.UserName == req.UserName {
			userExists = true
			break
		}
	}
	if !userExists && req.Password == "" {
		return nil, errors.New("password is required for a new share user")
	}

	service := newShareService()
	shares, err := service.List(ctx)
	if err != nil {
		return nil, err
	}
	var existing *models.ShareServiceInfo
	for _, share := range shares {
		if share != nil && share.Name == req.Name {
			existing = share
			break
		}
	}
	if existing != nil && existing.Path != req.Path {
		return nil, errors.New("share name already belongs to another path")
	}

	createdUser := false
	if !userExists {
		if err := userService.Create(ctx, shareuser.CreateInput{UserName: req.UserName, Password: req.Password, Comment: req.Comment}); err != nil {
			return nil, err
		}
		createdUser = true
	}

	permissions := make([]*models.ShareServiceUserPermission, 0, 1)
	if existing != nil {
		for _, permission := range existing.Users {
			if permission != nil && permission.UserName != req.UserName {
				copy := *permission
				permissions = append(permissions, &copy)
			}
		}
	}
	permissions = append(permissions, &models.ShareServiceUserPermission{
		UserName: req.UserName,
		Rw:       req.Permission == "rw",
		Ro:       req.Permission == "ro",
	})
	input := shareservice.CreateInput{
		Name: req.Name, Path: req.Path,
		Samba:  req.Samba || existing != nil && existing.Samba,
		Webdav: req.Webdav || existing != nil && existing.Webdav,
		Users:  permissions,
	}
	if err := service.Ensure(ctx, input); err != nil {
		if createdUser {
			if cleanupErr := userService.Delete(ctx, shareuser.DeleteInput{UserName: req.UserName}); cleanupErr != nil {
				return nil, fmt.Errorf("create share: %w; remove new user: %v", err, cleanupErr)
			}
		}
		return nil, err
	}
	success := models.ResponseSuccess(int64(0))
	return &models.SDKNormalResponse{Success: &success}, nil
}
