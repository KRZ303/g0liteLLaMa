package account

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"g0litellama/internal/filelock"
)

const (
	fileName           = "account.json"
	fileLimit          = 16 * 1024
	saltSize           = 16
	keySize            = 32
	passwordIterations = 600_000
	maximumIterations  = 2_000_000
	minPasswordRunes   = 8
	MaxUsernameBytes   = 256
	MaxPasswordBytes   = 4096
)

var (
	ErrNoAccount          = errors.New("run g0litellama set-password to create an account")
	ErrAccountExists      = errors.New("an account already exists")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidInput       = errors.New("invalid username or password")
	ErrPasswordTooShort   = errors.New("password must be at least 8 characters")
	ErrPrivateStorage     = errors.New("cannot create an owner-only account file")
	errNotPrivate         = errors.New("account file must be regular and accessible only by its owner")
	errInvalidFile        = errors.New("invalid account file")
)

type Store struct {
	path string
}

func NewStore(root string) *Store {
	return &Store{path: filepath.Join(root, fileName)}
}

type passwordDigest struct {
	Salt       []byte `json:"salt"`
	Iterations int    `json:"iterations"`
	Hash       []byte `json:"passwordHash"`
}

type Record struct {
	Username string
	APIKey   string `json:"-"`
	password passwordDigest
}

type storedRecord struct {
	Username string `json:"username"`
	APIKey   string `json:"apiKey"`
	passwordDigest
}

func (s *Store) Load() (Record, error) {
	file, err := openPrivate(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return Record{}, ErrNoAccount
	}
	if err != nil {
		return Record{}, fmt.Errorf("open account file: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, fileLimit+1))
	if err != nil {
		return Record{}, fmt.Errorf("read account file: %w", err)
	}
	var stored storedRecord
	if len(data) > fileLimit || json.Unmarshal(data, &stored) != nil || !stored.valid() {
		return Record{}, errInvalidFile
	}
	return Record{Username: stored.Username, APIKey: stored.APIKey, password: stored.passwordDigest}, nil
}

func (r storedRecord) valid() bool {
	if !validUsername(r.Username) || r.Iterations < passwordIterations || r.Iterations > maximumIterations ||
		len(r.Salt) != saltSize || len(r.Hash) != sha256.Size {
		return false
	}
	key, err := base64.RawURLEncoding.Strict().DecodeString(r.APIKey)
	return err == nil && len(key) == keySize && base64.RawURLEncoding.EncodeToString(key) == r.APIKey
}

func (r Record) SessionVersion() string {
	return base64.RawURLEncoding.EncodeToString(r.password.Salt)
}

func (r Record) CheckPassword(password string) bool {
	// Existing accounts may have shorter passwords.
	if len(password) == 0 || len(password) > MaxPasswordBytes || len(r.password.Hash) != sha256.Size {
		return false
	}
	hash, err := pbkdf2.Key(sha256.New, password, r.password.Salt, r.password.Iterations, sha256.Size)
	return err == nil && subtle.ConstantTimeCompare(hash, r.password.Hash) == 1
}

func (s *Store) Create(username, password string) error {
	return s.CreateForSetup(username, password, nil)
}

// CreateForSetup prepares the workspace before publishing the new account.
// If the account rename fails, it rolls back the prepared changes while
// holding the account lock.
func (s *Store) CreateForSetup(username, password string, prepare func() (rollback func() error, err error)) error {
	return s.setPassword(username, password, true, prepare)
}

func (s *Store) SetPassword(username, password string) error {
	return s.setPassword(username, password, false, nil)
}

func (s *Store) setPassword(username, password string, createOnly bool, prepare func() (func() error, error)) error {
	username = strings.TrimSpace(username)
	if !validUsername(username) {
		return ErrInvalidInput
	}
	if err := validateNewPassword(password); err != nil {
		return err
	}
	return s.updateWithSetup(func(record *Record, exists bool) error {
		if exists && createOnly {
			return ErrAccountExists
		}
		if !exists {
			record.APIKey = newAPIKey()
		}
		record.Username = username
		return record.setPassword(password)
	}, prepare)
}

func (s *Store) ChangePassword(current, replacement string) error {
	if err := validateNewPassword(replacement); err != nil {
		return err
	}
	return s.update(func(record *Record, exists bool) error {
		if !exists {
			return ErrNoAccount
		}
		if !record.CheckPassword(current) {
			return ErrInvalidCredentials
		}
		return record.setPassword(replacement)
	})
}

func (s *Store) RotateAPIKey() (string, error) {
	var key string
	err := s.update(func(record *Record, exists bool) error {
		if !exists {
			return ErrNoAccount
		}
		key = newAPIKey()
		record.APIKey = key
		return nil
	})
	if err != nil {
		return "", err
	}
	return key, nil
}

func (r *Record) setPassword(password string) error {
	salt := make([]byte, saltSize)
	rand.Read(salt)
	hash, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, sha256.Size)
	if err != nil {
		return errors.New("derive password hash")
	}
	r.password = passwordDigest{Salt: salt, Iterations: passwordIterations, Hash: hash}
	return nil
}

func newAPIKey() string {
	var key [keySize]byte
	rand.Read(key[:])
	return base64.RawURLEncoding.EncodeToString(key[:])
}

func validUsername(username string) bool {
	return username != "" && len(username) <= MaxUsernameBytes && utf8.ValidString(username) &&
		strings.TrimSpace(username) == username && strings.IndexFunc(username, unicode.IsControl) < 0
}

func validateNewPassword(password string) error {
	if len(password) > MaxPasswordBytes || !utf8.ValidString(password) {
		return ErrInvalidInput
	}
	if utf8.RuneCountInString(password) < minPasswordRunes {
		return ErrPasswordTooShort
	}
	return nil
}

func (s *Store) update(change func(record *Record, exists bool) error) error {
	return s.updateWithSetup(change, nil)
}

func (s *Store) updateWithSetup(change func(record *Record, exists bool) error, prepare func() (func() error, error)) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create account directory: %w", err)
	}
	lock, err := filelock.Acquire(s.path+".lock", true)
	if err != nil {
		return fmt.Errorf("lock account file: %w", err)
	}
	defer lock.Close()
	record, err := s.Load()
	if err != nil && !errors.Is(err, ErrNoAccount) {
		return err
	}
	if err := change(&record, err == nil); err != nil {
		return err
	}
	temp, err := createPrivateTemp(dir)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrPrivateStorage, err)
	}
	defer os.Remove(temp.Name())
	if err := verifyPrivateFile(temp); err != nil {
		return errors.Join(fmt.Errorf("%w: %w", ErrPrivateStorage, err), temp.Close())
	}
	err = json.NewEncoder(temp).Encode(storedRecord{
		Username: record.Username, APIKey: record.APIKey, passwordDigest: record.password,
	})
	if err == nil {
		err = temp.Sync()
	}
	if err := errors.Join(err, temp.Close()); err != nil {
		return fmt.Errorf("write account file: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open account directory: %w", err)
	}
	defer root.Close()
	var rollback func() error
	if prepare != nil {
		rollback, err = prepare()
		if err != nil {
			return err
		}
	}
	if err := root.Rename(filepath.Base(temp.Name()), fileName); err != nil {
		err = fmt.Errorf("replace account file: %w", err)
		if rollback != nil {
			return errors.Join(err, rollback())
		}
		return err
	}
	return nil
}
