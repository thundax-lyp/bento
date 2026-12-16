package testfixture

import (
	"os"
	"regexp"
	"testing"
)

var runID = regexp.MustCompile("^[a-z0-9]{1,16}$")

// Name mirrors scripts/acceptance/fixtures/name.mjs. The test owns the
// scenario suffix so an override cannot select a different kind of resource.
func Name(t testing.TB, scenario string) string {
	t.Helper()
	id, set := os.LookupEnv("BENTO_TEST_RUN_ID")
	if !set {
		return "bento-test-" + scenario
	}
	if !runID.MatchString(id) {
		t.Fatal("BENTO_TEST_RUN_ID must contain 1-16 lowercase ASCII letters or digits")
	}
	return "bento-test-" + id + "-" + scenario
}
