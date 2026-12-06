package sec

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
)

const EncryptionPrefix = "enc:v1:"

var ErrInvalidToken = errors.New("invalid fernet token")

type SecretBox struct {
	keys [][]byte
}

func NewSecretBox(keyStrings []string) (*SecretBox, error) {
	keys := make([][]byte, 0, len(keyStrings))
	for _, item := range keyStrings {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key, err := base64.RawURLEncoding.DecodeString(strings.TrimSuffix(item, "="))
		if err != nil {
			key, err = base64.URLEncoding.DecodeString(item)
		}
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("invalid Fernet key")
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("MHY_SECRET_KEY is required")
	}
	return &SecretBox{keys: keys}, nil
}

func GenerateKey() (string, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(key), nil
}

func IsEncrypted(value string) bool { return strings.HasPrefix(value, EncryptionPrefix) }

func (b *SecretBox) EncryptSecret(plain string) (string, error) {
	if plain == "" {
		return plain, nil
	}
	token, err := b.encryptWithKey([]byte(plain), b.keys[0])
	if err != nil {
		return "", err
	}
	return EncryptionPrefix + token, nil
}

func (b *SecretBox) DecryptSecret(ciphertext string) (string, error) {
	if ciphertext == "" {
		return ciphertext, nil
	}
	if !IsEncrypted(ciphertext) {
		return "", fmt.Errorf("secret lacks enc:v1 envelope")
	}
	token := strings.TrimPrefix(ciphertext, EncryptionPrefix)
	var last error
	for _, key := range b.keys {
		plain, err := b.decryptWithKey(token, key)
		if err == nil {
			return string(plain), nil
		}
		last = err
	}
	return "", fmt.Errorf("%w: %v", ErrInvalidToken, last)
}

func (b *SecretBox) encryptWithKey(plain, key []byte) (string, error) {
	signing, encryption := key[:16], key[16:]
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	padded := pkcs7Pad(plain, aes.BlockSize)
	block, err := aes.NewCipher(encryption)
	if err != nil {
		return "", err
	}
	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ciphertext, padded)

	body := make([]byte, 1+8+len(iv)+len(ciphertext))
	body[0] = 0x80
	binary.BigEndian.PutUint64(body[1:9], uint64(time.Now().Unix()))
	copy(body[9:25], iv)
	copy(body[25:], ciphertext)
	mac := hmac.New(sha256.New, signing)
	mac.Write(body)
	token := append(body, mac.Sum(nil)...)
	return base64.URLEncoding.EncodeToString(token), nil
}

func (b *SecretBox) decryptWithKey(token string, key []byte) ([]byte, error) {
	raw, err := base64.URLEncoding.DecodeString(token)
	if err != nil {
		return nil, err
	}
	if len(raw) < 1+8+16+16+32 || raw[0] != 0x80 {
		return nil, ErrInvalidToken
	}
	signing, encryption := key[:16], key[16:]
	body, sig := raw[:len(raw)-32], raw[len(raw)-32:]
	mac := hmac.New(sha256.New, signing)
	mac.Write(body)
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return nil, ErrInvalidToken
	}
	iv, ciphertext := raw[9:25], raw[25:len(raw)-32]
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, ErrInvalidToken
	}
	block, err := aes.NewCipher(encryption)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)
	return pkcs7Unpad(plain, aes.BlockSize)
}

func pkcs7Pad(in []byte, size int) []byte {
	pad := size - len(in)%size
	out := make([]byte, len(in)+pad)
	copy(out, in)
	for i := len(in); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func pkcs7Unpad(in []byte, size int) ([]byte, error) {
	if len(in) == 0 || len(in)%size != 0 {
		return nil, ErrInvalidToken
	}
	pad := int(in[len(in)-1])
	if pad == 0 || pad > size || pad > len(in) {
		return nil, ErrInvalidToken
	}
	for _, b := range in[len(in)-pad:] {
		if int(b) != pad {
			return nil, ErrInvalidToken
		}
	}
	return in[:len(in)-pad], nil
}
