//go:build windows

package supervisor

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const liteRTCacheFullAccess = windows.STANDARD_RIGHTS_REQUIRED | windows.SYNCHRONIZE | 0x1ff

func createPrivateLiteRTCacheDirectory(path string) error {
	descriptor, _, err := privateLiteRTCacheSecurityDescriptor()
	if err != nil {
		return err
	}
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attributes := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: descriptor,
	}
	return windows.CreateDirectory(pathPointer, &attributes)
}

func securePrivateLiteRTCacheDirectory(path string) error {
	descriptor, currentSID, err := privateLiteRTCacheSecurityDescriptor()
	if err != nil {
		return err
	}
	owner, _, err := descriptor.Owner()
	if err != nil {
		return fmt.Errorf("read private cache owner: %w", err)
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return fmt.Errorf("read private cache DACL: %w", err)
	}
	if err := windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner,
		nil,
		dacl,
		nil,
	); err != nil {
		return fmt.Errorf("apply private cache ACL: %w", err)
	}
	return validatePrivateLiteRTCacheDirectory(path, currentSID)
}

func InspectLiteRTCacheSecurity(path string) (LiteRTCacheSecurityState, error) {
	_, currentSID, err := privateLiteRTCacheSecurityDescriptor()
	if err != nil {
		return LiteRTCacheSecurityState{}, err
	}
	if err := validatePrivateLiteRTCacheDirectory(path, currentSID); err != nil {
		return LiteRTCacheSecurityState{}, err
	}
	return LiteRTCacheSecurityState{OwnerOnlyProtectedACL: true}, nil
}

func privateLiteRTCacheSecurityDescriptor() (*windows.SECURITY_DESCRIPTOR, *windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, nil, fmt.Errorf("read current user SID: %w", err)
	}
	currentSID := user.User.Sid
	descriptor, err := windows.SecurityDescriptorFromString(
		fmt.Sprintf("O:%sD:P(A;OICI;FA;;;%s)", currentSID.String(), currentSID.String()),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("build private cache security descriptor: %w", err)
	}
	return descriptor, currentSID, nil
}

func validatePrivateLiteRTCacheDirectory(path string, currentSID *windows.SID) error {
	descriptor, err := windows.GetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		return fmt.Errorf("read private cache ACL: %w", err)
	}
	if descriptor == nil {
		return errors.New("private cache security descriptor is missing")
	}
	owner, _, err := descriptor.Owner()
	if err != nil {
		return fmt.Errorf("read private cache owner: %w", err)
	}
	if owner == nil || !owner.Equals(currentSID) {
		return errors.New("private cache owner does not match the current user")
	}
	control, _, err := descriptor.Control()
	if err != nil {
		return fmt.Errorf("read private cache DACL control: %w", err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		return errors.New("private cache DACL is not protected")
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return fmt.Errorf("read private cache DACL: %w", err)
	}
	if dacl == nil || dacl.AceCount != 1 {
		return fmt.Errorf("private cache DACL has %d ACEs; want one", aclEntryCount(dacl))
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		return fmt.Errorf("read private cache ACE: %w", err)
	}
	if ace == nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
		return errors.New("private cache DACL does not contain one allowed ACE")
	}
	aceSID := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
	if !aceSID.Equals(currentSID) {
		return errors.New("private cache ACE does not match the current user")
	}
	wantInheritance := uint8(windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE)
	if ace.Header.AceFlags&wantInheritance != wantInheritance {
		return errors.New("private cache ACE does not inherit to objects and containers")
	}
	if ace.Mask&liteRTCacheFullAccess != liteRTCacheFullAccess {
		return errors.New("private cache ACE does not grant full access")
	}
	return nil
}

func aclEntryCount(acl *windows.ACL) uint16 {
	if acl == nil {
		return 0
	}
	return acl.AceCount
}
