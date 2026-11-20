//go:build darwin

package swiftcover

/*
int swiftcover_write_profile(void);
*/
import "C"

import "fmt"

// WriteProfile explicitly flushes LLVM source coverage in a profile build.
// Other builds return an error. Set LLVM_PROFILE_FILE before process startup.
func WriteProfile() error {
	if status := int(C.swiftcover_write_profile()); status != 0 {
		return fmt.Errorf("write Swift profile: status %d", status)
	}
	return nil
}
