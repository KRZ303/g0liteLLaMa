package serviceconfig

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestServiceSavePreservesLinuxOwnerGroupAndPOSIXACL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	uid, gid := os.Geteuid(), os.Getegid()
	if uid == 0 {
		uid, gid = 65534, 65534
	} else {
		groups, err := os.Getgroups()
		if err != nil {
			t.Fatal(err)
		}
		for _, group := range groups {
			if group != gid {
				gid = group
				break
			}
		}
	}
	if err := os.Chown(path, uid, gid); err != nil {
		t.Fatal(err)
	}

	// Linux POSIX ACL xattrs contain a version followed by tag, permissions and ID.
	acl := binary.LittleEndian.AppendUint32(nil, 2)
	for _, entry := range []struct {
		tag, permission uint16
		id              uint32
	}{
		{1, 6, ^uint32(0)},      // owner: read and write
		{2, 4, uint32(uid + 1)}, // named user: read
		{4, 0, ^uint32(0)},      // owning group: none
		{16, 4, ^uint32(0)},     // mask: read
		{32, 0, ^uint32(0)},     // other: none
	} {
		acl = binary.LittleEndian.AppendUint16(acl, entry.tag)
		acl = binary.LittleEndian.AppendUint16(acl, entry.permission)
		acl = binary.LittleEndian.AppendUint32(acl, entry.id)
	}
	const aclName = "system.posix_acl_access"
	if err := unix.Setxattr(path, aclName, acl, 0); err != nil {
		if errors.Is(err, unix.EOPNOTSUPP) {
			t.Skipf("temporary filesystem does not support POSIX ACLs: %v", err)
		}
		t.Fatal(err)
	}
	if err := writeFile(path, []byte("old"), []byte("new"), 0640); err != nil {
		t.Fatal(err)
	}
	assertFileContents(t, path, "new")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Uid != uint32(uid) || stat.Gid != uint32(gid) || info.Mode().Perm() != 0640 {
		t.Fatalf("saved owner=%d, group=%d, mode=%o; want %d, %d, 0640", stat.Uid, stat.Gid, info.Mode().Perm(), uid, gid)
	}
	saved, err := readXattr(func(buf []byte) (int, error) { return unix.Getxattr(path, aclName, buf) })
	if err != nil || string(saved) != string(acl) {
		t.Fatalf("saved ACL = %x, %v; want %x", saved, err, acl)
	}
}
