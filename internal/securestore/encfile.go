package securestore

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/runos-official/cli/internal/filelock"
)

// pbkdf2Iterations follows the OWASP 2023 figure for PBKDF2-HMAC-SHA256.
// The standard library has no scrypt or Argon2; a production build should
// use Argon2id (golang.org/x/crypto).
const pbkdf2Iterations = 600_000

type encItem struct {
	Nonce []byte `json:"n"`
	CT    []byte `json:"c"`
}

type encFile struct {
	V     int                `json:"v"`
	Salt  []byte             `json:"salt"`
	Iter  int                `json:"iter"`
	Items map[string]encItem `json:"items"`
}

// EncryptedFile is the opt-in headless store: one AES-256-GCM sealed value
// per item, with the item name as additional data so items cannot be
// swapped, under a key from PBKDF2 of the passphrase. Writes are atomic.
type EncryptedFile struct {
	path string
	salt []byte
	iter int
	aead cipher.AEAD
}

// NewEncryptedFile opens or creates the file. Reading or changing a stored
// item requires the passphrase that protects its ciphertext.
func NewEncryptedFile(path string, passphrase []byte) (Store, error) {
	if len(passphrase) == 0 {
		return nil, errors.New("securestore: empty passphrase")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := openEncryptedFile(path)
	if err != nil {
		return nil, err
	}
	key, err := pbkdf2.Key(sha256.New, string(passphrase), data.Salt, data.Iter, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &EncryptedFile{path: path, salt: data.Salt, iter: data.Iter, aead: aead}, nil
}

func openEncryptedFile(path string) (encFile, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return encFile{}, err
	}
	unlock, err := filelock.Lock(path + ".lock")
	if err != nil {
		return encFile{}, err
	}
	defer unlock()
	data, err := readEncryptedFile(path)
	if !errors.Is(err, os.ErrNotExist) {
		return data, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return encFile{}, err
	}
	data = encFile{V: 1, Salt: salt, Iter: pbkdf2Iterations, Items: map[string]encItem{}}
	// Commit the key parameters before another process can open the file.
	return data, writeEncryptedFile(path, &data)
}

func readEncryptedFile(path string) (encFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return encFile{}, err
	}
	var data encFile
	if err := json.Unmarshal(raw, &data); err != nil {
		return encFile{}, fmt.Errorf("securestore: unreadable encrypted file: %w", err)
	}
	if data.V != 1 || len(data.Salt) < 16 || data.Iter < 100_000 {
		return encFile{}, errors.New("securestore: unsupported encrypted file parameters")
	}
	if data.Items == nil {
		data.Items = map[string]encItem{}
	}
	return data, nil
}

func (e *EncryptedFile) withData(use func(*encFile) error) error {
	// Lock the sibling file because the credential file changes inode on write.
	unlock, err := filelock.Lock(e.path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	data, err := readEncryptedFile(e.path)
	if err != nil {
		return err
	}
	if data.Iter != e.iter || !bytes.Equal(data.Salt, e.salt) {
		return errors.New("securestore: encrypted file parameters changed since open")
	}
	return use(&data)
}

// Kind identifies the encrypted file backend.
func (e *EncryptedFile) Kind() string { return "encrypted-file" }

// Get reads the item from the latest committed file.
func (e *EncryptedFile) Get(item string) ([]byte, error) {
	if err := checkName("item", item); err != nil {
		return nil, err
	}
	var secret []byte
	err := e.withData(func(data *encFile) error {
		it, ok := data.Items[item]
		if !ok {
			return ErrNotFound
		}
		var err error
		secret, err = e.decrypt(item, it)
		return err
	})
	return secret, err
}

func (e *EncryptedFile) decrypt(item string, it encItem) ([]byte, error) {
	if len(it.Nonce) != e.aead.NonceSize() {
		return nil, errors.New("securestore: invalid encrypted item nonce")
	}
	pt, err := e.aead.Open(nil, it.Nonce, it.CT, []byte(item))
	if err != nil {
		return nil, errors.New("securestore: decrypt failed (wrong passphrase or tampered file)")
	}
	return pt, nil
}

// Set commits the item along with the other items in the latest file.
func (e *EncryptedFile) Set(item string, secret []byte) error {
	if err := checkName("item", item); err != nil {
		return err
	}
	nonce := make([]byte, e.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	return e.withData(func(data *encFile) error {
		if err := e.verifyItems(data); err != nil {
			return err
		}
		data.Items[item] = encItem{Nonce: nonce, CT: e.aead.Seal(nil, nonce, secret, []byte(item))}
		return writeEncryptedFile(e.path, data)
	})
}

// Delete removes the item from the latest file.
func (e *EncryptedFile) Delete(item string) error {
	return e.withData(func(data *encFile) error {
		if _, ok := data.Items[item]; !ok {
			return ErrNotFound
		}
		if err := e.verifyItems(data); err != nil {
			return err
		}
		delete(data.Items, item)
		return writeEncryptedFile(e.path, data)
	})
}

func (e *EncryptedFile) verifyItems(data *encFile) error {
	// Version 1 authenticates each item. Check every item before a mutation
	// so a wrong passphrase or a corrupt item cannot replace committed data.
	for name, it := range data.Items {
		secret, err := e.decrypt(name, it)
		if err != nil {
			return err
		}
		clear(secret)
	}
	return nil
}

func writeEncryptedFile(path string, data *encFile) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, raw, 0o600)
}
