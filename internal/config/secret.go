package config

import (
	"errors"

	"github.com/zalando/go-keyring"
)

const service = "RobloxLive"

// Secret names.
func KeyName(platform string) string   { return platform + ".streamkey" }
func TokenName(platform string) string { return platform + ".token" }
func AppSecretName(platform string) string {
	return platform + ".appsecret"
}

// GetSecret trả về "" nếu chưa có.
func GetSecret(name string) (string, error) {
	v, err := keyring.Get(service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return v, err
}

// SetSecret lưu; giá trị rỗng = xoá.
func SetSecret(name, value string) error {
	if value == "" {
		err := keyring.Delete(service, name)
		if errors.Is(err, keyring.ErrNotFound) {
			return nil
		}
		return err
	}
	return keyring.Set(service, name, value)
}
