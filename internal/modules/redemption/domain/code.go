package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const (
	// CodeAlphabet 32 进制无混淆字符集（去除 0/1/I/O，长度严格为 32 以支持 5-bit 无偏采样）。
	CodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	// CodePrefix 业务核销卡密前缀。
	CodePrefix = "NTCD"
	// GiftCardPrefix 余额礼品卡前缀，用于预检时识别并友好引导。
	GiftCardPrefix = "NTGC"
	// BatchNoPrefix 发行批次号前缀。
	BatchNoPrefix = "CDK"
	// codeBodyLength 有效随机体长度（12 位 = 32^12 熵）。
	codeBodyLength = 12
)

var validAlphabetLookup = func() [256]bool {
	var table [256]bool
	for i := 0; i < len(CodeAlphabet); i++ {
		table[CodeAlphabet[i]] = true
	}
	return table
}()

// GenerateCode 使用加密安全随机数生成 NTCD-XXXX-XXXX-XXXX 格式核销卡密。
func GenerateCode() (string, error) {
	body, err := randomAlphabet(codeBodyLength)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%s-%s-%s", CodePrefix, body[0:4], body[4:8], body[8:12]), nil
}

// GenerateBatchNo 生成 CDKYYYYMMDDXXXXXX 格式批次号。
func GenerateBatchNo(now time.Time) (string, error) {
	suffix, err := randomAlphabet(6)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%s%s", BatchNoPrefix, now.UTC().Format("20060102"), suffix), nil
}

// GenerateGuestPassword 生成游客免注册核销用的 16 位高强度随机查询密码。
func GenerateGuestPassword() (string, error) {
	return randomAlphabet(16)
}

// GenerateLockToken 生成 64 位十六进制随机锁令牌。
func GenerateLockToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func randomAlphabet(length int) (string, error) {
	if length <= 0 {
		return "", nil
	}
	buf := make([]byte, length)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, length)
	for i, b := range buf {
		// CodeAlphabet 长度恰好为 32 (2^5)，按 256 等分 8 组，b&31 完全无偏。
		out[i] = CodeAlphabet[b&31]
	}
	return string(out), nil
}

// NormalizeCode 清洗并标准化用户输入的卡密。
// 返回 canonical（如 NTCD-8F2K-7M3X-9Q4P）、isGiftCard（是否为 NTGC 余额礼品卡）、ok（是否为合法核销卡密）。
func NormalizeCode(raw string) (canonical string, isGiftCard bool, ok bool) {
	var compact strings.Builder
	compact.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsSpace(r) {
			continue
		}
		switch r {
		case '-', '‐', '‑', '‒', '–', '—', '―', '−', '－', '_':
			continue
		}
		if r > unicode.MaxASCII {
			return "", false, false
		}
		compact.WriteRune(unicode.ToUpper(r))
	}
	cleaned := compact.String()
	if cleaned == "" {
		return "", false, false
	}
	if strings.HasPrefix(cleaned, GiftCardPrefix) && len(cleaned) >= 8 {
		return "", true, false
	}
	if !strings.HasPrefix(cleaned, CodePrefix) || len(cleaned) != len(CodePrefix)+codeBodyLength {
		return "", false, false
	}
	body := cleaned[len(CodePrefix):]
	for i := 0; i < len(body); i++ {
		if !validAlphabetLookup[body[i]] {
			return "", false, false
		}
	}
	return fmt.Sprintf("%s-%s-%s-%s", CodePrefix, body[0:4], body[4:8], body[8:12]), false, true
}

// HashCode 计算标准卡密的 SHA-256 十六进制摘要（64 位小写），作为全表唯一检索键。
func HashCode(canonical string) string {
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// MaskCode 生成脱敏卡密展示串（如 NTCD-8F2K-****-9Q4P）。
func MaskCode(canonical string) string {
	parts := strings.Split(canonical, "-")
	if len(parts) == 4 && parts[0] == CodePrefix {
		return fmt.Sprintf("%s-%s-****-%s", parts[0], parts[1], parts[3])
	}
	trimmed := strings.TrimSpace(canonical)
	if len(trimmed) <= 8 {
		return "****"
	}
	return trimmed[:4] + "****" + trimmed[len(trimmed)-4:]
}

// MaskOrderNo 生成脱敏订单号，防止公开预检/查卡接口暴露完整订单号。
func MaskOrderNo(orderNo string) string {
	trimmed := strings.TrimSpace(orderNo)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	if len(runes) <= 6 {
		return "****"
	}
	if len(runes) <= 10 {
		return string(runes[:2]) + "****" + string(runes[len(runes)-2:])
	}
	return string(runes[:6]) + "****" + string(runes[len(runes)-4:])
}
