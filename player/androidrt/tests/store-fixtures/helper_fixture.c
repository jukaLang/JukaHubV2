/* A Java APK can still carry a helper library that is not its entry. This one
 * deliberately exports no NativeActivity/SDL entry: the store must keep the
 * profile on the Java tier and the runner must put the helper in
 * lib/<abi>/libhelper.so, giving the interpreter a real staged lib/<abi> dir. */
__attribute__((visibility("default"))) int androidrt_fixture_helper(void) {
    return 0;
}