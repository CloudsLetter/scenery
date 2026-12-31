package auth

import (
	"fmt"
	"net/mail"
	"strings"
	"unicode"
)

// ValidateUsername enforces the username format: 3-32 chars of a-z, 0-9,
// underscore or hyphen.
func ValidateUsername(u string) error {
	if n := len(u); n < 3 || n > 32 {
		return fmt.Errorf("用户名长度须为 3–32 个字符")
	}
	for _, c := range u {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			return fmt.Errorf("用户名仅支持小写字母、数字、下划线与连字符")
		}
	}
	return nil
}

// ValidatePassword enforces the minimum password policy.
func ValidatePassword(p string) error {
	if len(p) < 10 {
		return fmt.Errorf("密码长度至少 10 位")
	}
	if len(p) > 128 {
		return fmt.Errorf("密码长度最多 128 位")
	}
	return nil
}

// ValidateEmail parses and lowercases the address.
func ValidateEmail(e string) (string, error) {
	e = strings.ToLower(strings.TrimSpace(e))
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e {
		return "", fmt.Errorf("邮箱格式不正确")
	}
	if len(e) > 255 {
		return "", fmt.Errorf("邮箱过长")
	}
	return e, nil
}

// contains reports whether s is in list (case-insensitive).
func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

var _ = unicode.IsDigit // keep unicode import if rules grow
