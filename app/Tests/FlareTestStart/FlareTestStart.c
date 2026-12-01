// The test bundle must draw text as the app does, with no font smoothing
// (`drawTextWithoutSmoothing` in FlareKit). macOS reads that value only once,
// when the process makes its first font, window or application object, and
// Swift Testing runs the tests in parallel with no global setup, so any test
// could make the first font. A constructor runs when the test bundle loads,
// before Swift Testing finds or starts a test, and Swift has no constructor
// of its own, so this C target holds one. It calls back into the test target
// (`flareTestStart` in `TestSupport.swift`), which calls the app's function.

#include "FlareTestStart.h"

__attribute__((constructor)) static void start_before_any_test(void) {
    flare_test_start();
}
