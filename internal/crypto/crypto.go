package crypto

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/openpgp"
	"golang.org/x/crypto/openpgp/armor"
)

func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func CheckPassword(hash, password string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
}

func HashCVV(cvv string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(cvv), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func CheckCVV(hash, cvv string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(cvv))
}

func ComputeHMAC(data string, secret []byte) string {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(data))
	return hex.EncodeToString(h.Sum(nil))
}

func EncryptPGP(plaintext, passphrase string) ([]byte, error) {
	buf := new(bytes.Buffer)
	w, err := armor.Encode(buf, "PGP MESSAGE", nil)
	if err != nil {
		return nil, fmt.Errorf("armor encode: %w", err)
	}
	encrypted, err := openpgp.SymmetricallyEncrypt(w, []byte(passphrase), nil, nil)
	if err != nil {
		return nil, fmt.Errorf("symmetric encrypt: %w", err)
	}
	if _, err := io.WriteString(encrypted, plaintext); err != nil {
		return nil, fmt.Errorf("write plaintext: %w", err)
	}
	if err := encrypted.Close(); err != nil {
		return nil, fmt.Errorf("close encrypted: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("close armor: %w", err)
	}
	return buf.Bytes(), nil
}

func DecryptPGP(ciphertext []byte, passphrase string) (string, error) {
	block, err := armor.Decode(bytes.NewReader(ciphertext))
	if err != nil {
		return "", fmt.Errorf("armor decode: %w", err)
	}
	md, err := openpgp.ReadMessage(block.Body, nil, func(keys []openpgp.Key, symmetric bool) ([]byte, error) {
		return []byte(passphrase), nil
	}, nil)
	if err != nil {
		return "", fmt.Errorf("read message: %w", err)
	}
	data, err := io.ReadAll(md.UnverifiedBody)
	if err != nil {
		return "", fmt.Errorf("read body: %w", err)
	}
	return string(data), nil
}

func GenerateCardNumber() (string, error) {
	prefix := "4"
	for len(prefix) < 15 {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		prefix += strconv.Itoa(int(n.Int64()))
	}
	checkDigit := luhnCheckDigit(prefix)
	return prefix + strconv.Itoa(checkDigit), nil
}

func luhnCheckDigit(number string) int {
	sum := 0
	alt := true
	for i := len(number) - 1; i >= 0; i-- {
		n, _ := strconv.Atoi(string(number[i]))
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return (10 - (sum % 10)) % 10
}

func ValidateLuhn(number string) bool {
	if len(number) < 13 || len(number) > 19 {
		return false
	}
	sum := 0
	alt := false
	for i := len(number) - 1; i >= 0; i-- {
		n, err := strconv.Atoi(string(number[i]))
		if err != nil {
			return false
		}
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return sum%10 == 0
}

func GenerateCVV() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%03d", n.Int64()), nil
}

func GenerateExpiry() string {
	now := time.Now()
	return fmt.Sprintf("%02d/%02d", now.Month(), now.Year()%100+5)
}
