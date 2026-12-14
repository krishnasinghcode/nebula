package store

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalidBucketName = errors.New("invalid bucket name")
	ErrInvalidObjectKey  = errors.New("invalid object key")
)

// ValidateBucketName enforces S3-style bucket naming: 3-63 chars, lowercase
// alphanumeric and hyphens, starting and ending with alphanumeric, no "..".
func ValidateBucketName(name string) error {
	if len(name) < 3 || len(name) > 63 {
		return ErrInvalidBucketName
	}
	if strings.Contains(name, "..") {
		return ErrInvalidBucketName
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		isHyphen := c == '-'
		if !isAlphaNum && !isHyphen {
			return ErrInvalidBucketName
		}
		if (i == 0 || i == len(name)-1) && !isAlphaNum {
			return ErrInvalidBucketName
		}
	}
	return nil
}

// ValidateObjectKey enforces non-empty UTF-8 keys <= 1024 bytes without null
// bytes, backslashes, or ".." path traversal segments.
func ValidateObjectKey(key string) error {
	if len(key) == 0 || len(key) > 1024 {
		return ErrInvalidObjectKey
	}
	if !utf8.ValidString(key) {
		return ErrInvalidObjectKey
	}
	if strings.ContainsRune(key, '\x00') || strings.ContainsRune(key, '\\') {
		return ErrInvalidObjectKey
	}
	if strings.HasPrefix(key, "/") {
		return ErrInvalidObjectKey
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == ".." || seg == "." {
			return ErrInvalidObjectKey
		}
	}
	return nil
}
