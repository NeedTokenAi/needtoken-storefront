package domain

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var (
	// ErrInvalidMoinCashSecretRef 表示使用了不受白名单允许的 env: 密钥引用。
	ErrInvalidMoinCashSecretRef = errors.New("moincash secret env reference is invalid")
	// ErrMoinCashSecretEnvNotSet 表示 env:MOINCASH_* 引用的环境变量未设置或为空。
	ErrMoinCashSecretEnvNotSet = errors.New("moincash secret environment variable is not set")
)

var moinCashEnvSecretPattern = regexp.MustCompile(`^env:MOINCASH_[A-Z0-9_]+$`)

// IsMoinCashEnvSecretRef 判断字符串是否为受控的 env:MOINCASH_* 环境变量引用。
func IsMoinCashEnvSecretRef(raw string) bool {
	return moinCashEnvSecretPattern.MatchString(strings.TrimSpace(raw))
}

// ResolveMoinCashSecret 解析双模密钥（明文直传或 env:MOINCASH_* 受控环境变量引用）。
// 解析结果只在调用栈内存瞬时使用，严禁回写数据库、日志或返回给前端。
func ResolveMoinCashSecret(raw string) (string, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false, nil
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "env:") {
		if !moinCashEnvSecretPattern.MatchString(trimmed) {
			return "", true, fmt.Errorf("%w: must match ^env:MOINCASH_[A-Z0-9_]+$", ErrInvalidMoinCashSecretRef)
		}
		envName := strings.TrimPrefix(trimmed, "env:")
		val := strings.TrimSpace(os.Getenv(envName))
		if val == "" {
			return "", true, fmt.Errorf("%w: %s", ErrMoinCashSecretEnvNotSet, envName)
		}
		return val, true, nil
	}
	return trimmed, false, nil
}

// ResolveMoinCashSecretList 解析单个或逗号分隔的多个密钥（用于 Webhook 密钥轮换）。
func ResolveMoinCashSecretList(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parts := strings.Split(trimmed, ",")
	secrets := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		resolved, _, err := ResolveMoinCashSecret(item)
		if err != nil {
			return nil, err
		}
		if resolved != "" {
			secrets = append(secrets, resolved)
		}
	}
	return secrets, nil
}
