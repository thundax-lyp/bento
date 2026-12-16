package testfixture

import (
	"os"
	"testing"
)

func TestName(t *testing.T) {
	t.Setenv("BENTO_TEST_RUN_ID", "run7")
	if got := Name(t, "ben0509"); got != "bento-test-run7-ben0509" {
		t.Fatal(got)
	}
	if err := os.Unsetenv("BENTO_TEST_RUN_ID"); err != nil {
		t.Fatal(err)
	}
	if got := Name(t, "ben0509"); got != "bento-test-ben0509" {
		t.Fatal(got)
	}
}
