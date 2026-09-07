#ifdef SWIFTCOVER_PROFILE
int __llvm_profile_write_file(void);
#endif

int swiftcover_write_profile(void) {
#ifdef SWIFTCOVER_PROFILE
    return __llvm_profile_write_file();
#else
    return -1;
#endif
}
