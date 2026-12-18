package accounts

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	defaultPBKDF2Iterations = 600000
	pbkdf2SaltBytes         = 16
	pbkdf2KeyLength         = 32
	maxPBKDF2Iterations     = 2000000
)

// PasswordHasher hashes and verifies account passwords. Passwords are never
// stored or returned in plaintext.
type PasswordHasher interface {
	Hash(password string) (string, error)
	Verify(password, encoded string) (bool, error)
}

// PBKDF2Hasher implements PasswordHasher with PBKDF2-HMAC-SHA256 and a
// per-password random salt. PBKDF2-HMAC-SHA256 is an approved password hashing
// equivalent to Argon2id; the default iteration count follows OWASP guidance.
type PBKDF2Hasher struct {
	Iterations int
}

// HashPassword hashes a password with the default production hasher.
func HashPassword(password string) (string, error) {
	return PBKDF2Hasher{}.Hash(password)
}

func (h PBKDF2Hasher) iterations() int {
	if h.Iterations <= 0 {
		return defaultPBKDF2Iterations
	}
	return h.Iterations
}

func (h PBKDF2Hasher) Hash(password string) (string, error) {
	salt := make([]byte, pbkdf2SaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	iterations := h.iterations()
	derived := pbkdf2SHA256([]byte(password), salt, iterations, pbkdf2KeyLength)
	return fmt.Sprintf("$pbkdf2-sha256$i=%d$%s$%s",
		iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(derived),
	), nil
}

func (PBKDF2Hasher) Verify(password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "" || parts[1] != "pbkdf2-sha256" || !strings.HasPrefix(parts[2], "i=") {
		return false, errors.New("invalid password hash")
	}
	iterations, err := strconv.Atoi(strings.TrimPrefix(parts[2], "i="))
	if err != nil || iterations < 1 || iterations > maxPBKDF2Iterations {
		return false, errors.New("invalid password hash iterations")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(salt) < 8 {
		return false, errors.New("invalid password hash salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expected) < 16 || len(expected) > 64 {
		return false, errors.New("invalid password hash")
	}
	actual := pbkdf2SHA256([]byte(password), salt, iterations, len(expected))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

func pbkdf2SHA256(password, salt []byte, iterations, keyLength int) []byte {
	prf := hmac.New(sha256.New, password)
	hashLength := prf.Size()
	blocks := (keyLength + hashLength - 1) / hashLength
	derived := make([]byte, 0, blocks*hashLength)
	var counter [4]byte
	for block := 1; block <= blocks; block++ {
		prf.Reset()
		_, _ = prf.Write(salt)
		counter[0] = byte(block >> 24)
		counter[1] = byte(block >> 16)
		counter[2] = byte(block >> 8)
		counter[3] = byte(block)
		_, _ = prf.Write(counter[:])
		u := prf.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for i := 1; i < iterations; i++ {
			prf.Reset()
			_, _ = prf.Write(u)
			u = prf.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		derived = append(derived, t...)
	}
	return derived[:keyLength]
}
