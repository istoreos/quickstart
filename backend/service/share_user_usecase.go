package service

import (
	"context"
	"fmt"

	"github.com/digineo/go-uci"
	"github.com/istoreos/quickstart/backend/models"
	shareuser "github.com/istoreos/quickstart/backend/modules/share/user"
	"github.com/istoreos/quickstart/backend/utils"
)

type shareUserFacade interface {
	List(ctx context.Context) ([]*models.ShareUserInfo, error)
	Create(ctx context.Context, input shareuser.CreateInput) error
	Ensure(ctx context.Context, input shareuser.CreateInput) error
	Update(ctx context.Context, input shareuser.UpdateInput) error
	Delete(ctx context.Context, input shareuser.DeleteInput) error
}

var newShareUserService = func() shareUserFacade {
	return shareuser.NewService(defaultShareUserStore{})
}

type defaultShareUserStore struct{}

func (store defaultShareUserStore) ReadUsers(ctx context.Context) ([]*models.ShareUserInfo, error) {
	err := uci.LoadConfig("unishare", true)
	if err != nil {
		return nil, err
	}
	users := make([]*models.ShareUserInfo, 0)
	if sections, ok := uci.GetSections("unishare", "user"); ok {
		for _, section := range sections {
			usr := &models.ShareUserInfo{}
			if value, ok := uci.GetLast("unishare", section, "username"); ok {
				usr.UserName = value
			}
			if value, ok := uci.GetLast("unishare", section, "password"); ok {
				usr.Password = value
			}
			if value, ok := uci.GetLast("unishare", section, "comment"); ok {
				usr.Comment = value
			}
			users = append(users, usr)
		}
	}
	return users, nil
}

func (store defaultShareUserStore) CreateUser(ctx context.Context, index int, input shareuser.CreateInput) error {
	target := fmt.Sprintf("@user[%v]", index)
	ucicmdList := []string{
		"add unishare user ",
		fmt.Sprintf("set unishare.%v=%v", target, "user"),
		fmt.Sprintf("set unishare.%v.username=%v", target, input.UserName),
		fmt.Sprintf("set unishare.%v.password=%v", target, utils.UCIQuote(input.Password)),
	}
	if input.Comment != "" {
		ucicmdList = append(ucicmdList, fmt.Sprintf("set unishare.%v.comment=%v", target, utils.UCIQuote(input.Comment)))
	}
	ucicmdList = append(ucicmdList, "commit unishare")
	return utils.UCIBatchRun(ctx, ucicmdList, "/etc/init.d/unishare reload", 0)
}

func (store defaultShareUserStore) UpdateUser(ctx context.Context, index int, password, comment string) error {
	target := fmt.Sprintf("@user[%v]", index)
	ucicmdList := make([]string, 0, 3)
	if password != "" {
		ucicmdList = append(ucicmdList, fmt.Sprintf("set unishare.%v.password=%v", target, utils.UCIQuote(password)))
	}
	if comment == "" {
		ucicmdList = append(ucicmdList, fmt.Sprintf("del unishare.%v.comment", target))
	} else {
		ucicmdList = append(ucicmdList, fmt.Sprintf("set unishare.%v.comment=%v", target, utils.UCIQuote(comment)))
	}
	ucicmdList = append(ucicmdList, "commit unishare")
	return utils.UCIBatchRun(ctx, ucicmdList, "/etc/init.d/unishare reload", 0)
}

func (store defaultShareUserStore) DeleteUser(ctx context.Context, index int, userName string) error {
	target := fmt.Sprintf("@user[%v]", index)
	ucicmdList := []string{
		fmt.Sprintf("del unishare.%v", target),
	}
	if sections, ok := uci.GetSections("unishare", "share"); ok {
		for _, section := range sections {
			ucicmdList = append(ucicmdList,
				fmt.Sprintf("del_list unishare.%v.ro=%v", section, utils.UCIQuote(userName)),
				fmt.Sprintf("del_list unishare.%v.rw=%v", section, utils.UCIQuote(userName)),
			)
		}
	}
	ucicmdList = append(ucicmdList, "commit unishare")
	return utils.UCIBatchRun(ctx, ucicmdList, "/etc/init.d/unishare reload", 0)
}

func ShareUserEnsureTyped(ctx context.Context, req models.ShareUserCreateRequest) (*models.SDKNormalResponse, error) {
	if err := newShareUserService().Ensure(ctx, shareuser.CreateInput{UserName: req.UserName, Password: req.Password, Comment: req.Comment}); err != nil {
		return nil, err
	}
	success := models.ResponseSuccess(int64(0))
	return &models.SDKNormalResponse{Success: &success}, nil
}
