package account

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAccountLifecycle(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	password := rand.Text()
	nextPassword := rand.Text()
	if _, err := store.Load(); !errors.Is(err, ErrNoAccount) {
		t.Fatal("missing account must report ErrNoAccount")
	}
	if err := store.Create("operator", password); err != nil {
		t.Fatal(err)
	}
	if err := store.Create("other", nextPassword); !errors.Is(err, ErrAccountExists) {
		t.Fatal("create must preserve the existing account")
	}
	initial := readAccount(t, root)
	if initial.Username != "operator" || !initial.CheckPassword(password) || initial.CheckPassword(nextPassword) {
		t.Fatal("account credentials do not match")
	}
	if err := store.ChangePassword(nextPassword, nextPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("password change accepted invalid credentials")
	}
	if err := store.ChangePassword(password, nextPassword); err != nil {
		t.Fatal(err)
	}
	changed := readAccount(t, root)
	if changed.APIKey != initial.APIKey || changed.SessionVersion() == initial.SessionVersion() || !changed.CheckPassword(nextPassword) {
		t.Fatal("password change must rotate the session version and preserve the API key")
	}
	newKey, err := store.RotateAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	rotated := readAccount(t, root)
	if newKey == changed.APIKey || rotated.APIKey != newKey || rotated.SessionVersion() != changed.SessionVersion() {
		t.Fatal("key rotation must preserve the password and generate a different key")
	}
	path := filepath.Join(root, fileName)
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal("account file permissions must be 0600")
		}
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Load(); !errors.Is(err, errNotPrivate) {
			t.Fatal("load accepted an account file readable by another user")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, ErrNoAccount) {
		t.Fatal("deleting the account file must reset the account")
	}
}

func TestConcurrentUpdatesPreserveAccountFields(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	if err := store.SetPassword("operator", rand.Text()); err != nil {
		t.Fatal(err)
	}
	nextPassword := rand.Text()
	changed := make(chan error, 1)
	go func() {
		changed <- NewStore(root).SetPassword("renamed", nextPassword)
	}()
	key, rotateErr := store.RotateAPIKey()
	if err := errors.Join(<-changed, rotateErr); err != nil {
		t.Fatal(err)
	}
	account := readAccount(t, root)
	if account.Username != "renamed" || !account.CheckPassword(nextPassword) || account.APIKey != key {
		t.Fatal("concurrent account updates lost a change")
	}
}

func TestNewPasswordPolicy(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	short := strings.Repeat("界", minPasswordRunes-2) + rand.Text()[:1]
	minimum := short + "界"
	if err := store.Create("operator", short); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatal("create must enforce the character minimum")
	}
	if err := store.SetPassword("operator", short); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatal("set-password must enforce the character minimum")
	}
	if err := store.Create("operator", minimum); err != nil {
		t.Fatal(err)
	}
	if err := store.ChangePassword(minimum, short); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatal("password change must enforce the character minimum")
	}
	tooLong := strings.Repeat("界", MaxPasswordBytes/len("界")+1)
	if err := store.SetPassword("operator", tooLong); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("set-password must enforce the byte limit")
	}
	if !readAccount(t, root).CheckPassword(minimum) {
		t.Fatal("rejected password changes must preserve the current password")
	}
}

func TestExistingShortPasswordStillWorks(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	previous := rand.Text()[:minPasswordRunes-1]
	// Write the record through the persistence path used before the minimum was added.
	if err := store.update(func(record *Record, _ bool) error {
		record.Username = "operator"
		record.APIKey = newAPIKey()
		return record.setPassword(previous)
	}); err != nil {
		t.Fatal(err)
	}
	if !readAccount(t, root).CheckPassword(previous) {
		t.Fatal("an existing short password must still authenticate")
	}
	replacement := rand.Text()
	if err := store.ChangePassword(previous, replacement); err != nil {
		t.Fatal(err)
	}
	if !readAccount(t, root).CheckPassword(replacement) {
		t.Fatal("the replacement password must authenticate")
	}
}

func TestVerifyPrivateFileRejectsSharedPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows account creation checks the owner and protected DACL")
	}
	temp, err := createPrivateTemp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer temp.Close()
	if err := verifyPrivateFile(temp); err != nil {
		t.Fatalf("private account handle: %v", err)
	}
	if err := temp.Chmod(0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyPrivateFile(temp); !errors.Is(err, errNotPrivate) {
		t.Fatalf("shared account handle: got %v, want %v", err, errNotPrivate)
	}
}

func readAccount(t *testing.T, root string) Record {
	t.Helper()
	account, err := NewStore(root).Load()
	if err != nil {
		t.Fatal(err)
	}
	return account
}
