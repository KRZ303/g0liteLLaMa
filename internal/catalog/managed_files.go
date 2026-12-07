package catalog

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const managedModelReceipts = ".g0litellama-managed"

var ErrModelDestinationOccupied = errors.New("model destination has a different file")

type managedModelReceipt struct {
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"`
	SHA256  string `json:"sha256"`
}

type managedModelFile struct {
	relative string
	info     fs.FileInfo
}

func sameModelFile(a, b fs.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func modelReceiptPath(relative string) string {
	digest := sha256.Sum256([]byte(modelPathKey(relative)))
	return filepath.Join(managedModelReceipts, hex.EncodeToString(digest[:])+".json")
}

func recordManagedModel(root *os.Root, relative string, info fs.FileInfo, digest string) error {
	if err := root.MkdirAll(managedModelReceipts, 0o700); err != nil {
		return err
	}
	name := modelReceiptPath(relative)
	temporary := name + "." + rand.Text() + ".part"
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	writeErr := json.NewEncoder(file).Encode(managedModelReceipt{
		Size: info.Size(), ModTime: info.ModTime().UnixNano(), SHA256: digest,
	})
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return root.Rename(temporary, name)
}

func readManagedModel(root *os.Root, relative string) (managedModelReceipt, error) {
	name := modelReceiptPath(relative)
	info, err := root.Lstat(name)
	if err != nil {
		return managedModelReceipt{}, err
	}
	if !info.Mode().IsRegular() {
		return managedModelReceipt{}, errors.New("model receipt is not a regular file")
	}
	file, err := root.Open(name)
	if err != nil {
		return managedModelReceipt{}, err
	}
	defer file.Close()
	var receipt managedModelReceipt
	err = json.NewDecoder(io.LimitReader(file, 1024)).Decode(&receipt)
	return receipt, err
}

func (c *Catalog) managedFiles(root *os.Root, entry Entry, verify bool) ([]managedModelFile, error) {
	var owned []managedModelFile
	for _, artifact := range append([]Entry{entry}, companionEntries(entry)...) {
		if err := ensureInside(c.modelRoot, artifact.TargetPath); err != nil {
			return nil, err
		}
		relative := c.modelRelativePath(artifact)
		info, err := root.Lstat(relative)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		receipt, err := readManagedModel(root, relative)
		if err != nil || !info.Mode().IsRegular() || receipt.Size != info.Size() || receipt.ModTime != info.ModTime().UnixNano() {
			return nil, fmt.Errorf("%q is not an unchanged app download", relative)
		}
		c.mu.Lock()
		cached := c.digests[artifact.TargetPath]
		c.mu.Unlock()
		if cached.matches(info) && cached.sum != receipt.SHA256 {
			return nil, fmt.Errorf("%q is not an unchanged app download", relative)
		}
		if verify {
			file, err := root.Open(relative)
			if err != nil {
				return nil, err
			}
			digest, err := digestModelFile(file, artifact, fileDigest{})
			if err != nil {
				return nil, err
			}
			if digest.sum != receipt.SHA256 {
				return nil, fmt.Errorf("%q is not an unchanged app download", relative)
			}
		}
		owned = append(owned, managedModelFile{relative: relative, info: info})
	}
	return owned, nil
}

func (c *Catalog) checkDownloadTargets(root *os.Root, entry Entry) error {
	for _, artifact := range append([]Entry{entry}, companionEntries(entry)...) {
		if _, err := c.reusableModel(root, artifact); err != nil {
			return err
		}
	}
	return nil
}

// reusableModel allows an exact pinned file to satisfy the request without
// granting the app ownership. Publication always requires a vacant path.
func (c *Catalog) reusableModel(root *os.Root, entry Entry) (fileDigest, error) {
	if err := ensureInside(c.modelRoot, entry.TargetPath); err != nil {
		return fileDigest{}, err
	}
	relative := c.modelRelativePath(entry)
	info, err := root.Lstat(relative)
	if errors.Is(err, os.ErrNotExist) {
		return fileDigest{}, nil
	}
	if err != nil {
		return fileDigest{}, err
	}
	if !info.Mode().IsRegular() {
		return fileDigest{}, fmt.Errorf("%w at %q", ErrModelDestinationOccupied, relative)
	}
	file, err := root.Open(relative)
	if err != nil {
		return fileDigest{}, err
	}
	c.mu.Lock()
	cached := c.digests[entry.TargetPath]
	c.mu.Unlock()
	digest, err := digestModelFile(file, entry, cached)
	if err != nil {
		return fileDigest{}, err
	}
	if digest.sum != pinnedDigest(entry) {
		return fileDigest{}, fmt.Errorf("%w at %q", ErrModelDestinationOccupied, relative)
	}
	c.mu.Lock()
	c.digests[entry.TargetPath] = digest
	c.mu.Unlock()
	return digest, nil
}
