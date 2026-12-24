package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/istoreos/quickstart/backend/utils"
)

type GuideDdnstoEnableInput struct {
	Token           string
	PreserveAccount bool
	VerifyOnly      bool
}

type GuideDdnstoAddressInput struct {
	Address string
}

type GuideDDNSWriter interface {
	EnableDdnsto(ctx context.Context, input GuideDdnstoEnableInput) (string, error)
	UpdateDdnstoAddress(ctx context.Context, input GuideDdnstoAddressInput) (string, error)
	ApplyDDNSConfig(ctx context.Context, cmds []string) error
	StartDDNSService(ctx context.Context, configName string) error
}

var writeGuideDDNSBatchOutErr = func(ctx context.Context, cmds []string, timeout int) (string, string, error) {
	return utils.BatchOutErr(ctx, cmds, timeout)
}

var writeGuideDDNSBatchRun = func(ctx context.Context, cmds []string, timeout int) error {
	return utils.BatchRun(ctx, cmds, timeout)
}

type defaultGuideDDNSWriter struct{}

func newDefaultGuideDDNSWriter() *defaultGuideDDNSWriter {
	return &defaultGuideDDNSWriter{}
}

// A missing option is not a read failure: confirm an existing DDNSTO section
// and an absent token through the structured UCI API before allowing first bind.
func ddnstoTokenIsAbsent(ctx context.Context) bool {
	data, err := readGuideDDNSUbusCall(ctx, `uci get {"config":"ddnsto","section":"@ddnsto[0]"}`)
	if err != nil || data == nil {
		return false
	}
	values, err := data.Get("values").Map()
	if err != nil || values[".type"] != "ddnsto" {
		return false
	}
	_, exists := values["token"]
	return !exists
}

var ddnstoBindingMu sync.Mutex // A different writer can handle each HTTP request.

func (writer *defaultGuideDDNSWriter) EnableDdnsto(ctx context.Context, input GuideDdnstoEnableInput) (string, error) {
	ddnstoBindingMu.Lock()
	defer ddnstoBindingMu.Unlock()
	if input.PreserveAccount || input.VerifyOnly {
		token, err := readGuideDDNSUciGet(ctx, "ddnsto.@ddnsto[0].token")
		if err != nil && (input.VerifyOnly || !ddnstoTokenIsAbsent(ctx)) {
			return "", errors.New("无法确认设备绑定账号，请检查 DDNSTO 配置")
		}
		if strings.TrimSpace(input.Token) == "" || (input.VerifyOnly && strings.TrimSpace(token) == "") || (strings.TrimSpace(token) != "" && strings.TrimSpace(token) != strings.TrimSpace(input.Token)) {
			return "", errors.New("扫码账号与本设备绑定账号不一致，请使用原账号重试")
		}
	}
	if input.VerifyOnly {
		return "", nil
	}
	cmds := []string{
		"uci set ddnsto.@ddnsto[0].enabled=1",
		fmt.Sprintf("uci set ddnsto.@ddnsto[0].token=%v", utils.ShellQuote(input.Token)),
		"uci commit ddnsto",
		"/etc/init.d/ddnsto restart",
	}
	_, stderr, err := writeGuideDDNSBatchOutErr(ctx, cmds, 0)
	return stderr, err
}

func (writer *defaultGuideDDNSWriter) UpdateDdnstoAddress(ctx context.Context, input GuideDdnstoAddressInput) (string, error) {
	cmds := []string{
		fmt.Sprintf("uci set ddnsto.@ddnsto[0].address=%v", utils.ShellQuote(input.Address)),
		"uci commit ddnsto",
	}
	_, stderr, err := writeGuideDDNSBatchOutErr(ctx, cmds, 0)
	return stderr, err
}

func (writer *defaultGuideDDNSWriter) ApplyDDNSConfig(ctx context.Context, cmds []string) error {
	return writeGuideDDNSBatchRun(ctx, cmds, 0)
}

func (writer *defaultGuideDDNSWriter) StartDDNSService(ctx context.Context, configName string) error {
	return writeGuideDDNSBatchRun(ctx, []string{
		fmt.Sprintf("/usr/lib/ddns/dynamic_dns_lucihelper.sh -S %v -- start", configName),
	}, 0)
}
