package repository_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestCIExposesRequiredGates(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../.github/workflows/ci.yaml")
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(data)
	for _, job := range []string{"quality", "unit", "race", "policy", "integration", "security", "build", "image"} {
		if !regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(job) + `:$`).MatchString(workflow) {
			t.Errorf("CI job %q is missing", job)
		}
	}
	for _, target := range []string{"fmt-check", "generate-check", "lint", "test", "test-harness", "test-evaluation", "test-race", "test-policy", "compose-check", "test-integration", "test-e2e", "dependency-check", "vulnerability-check", "license-check", "build", "container-smoke"} {
		if !strings.Contains(workflow, "make "+target) {
			t.Errorf("CI does not invoke make target %q", target)
		}
	}
}

func TestCIPinsActionsAndLimitsAuthority(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../.github/workflows/ci.yaml")
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(data)
	if !strings.Contains(workflow, "permissions:\n  contents: read") {
		t.Error("CI must declare read-only repository permissions")
	}
	if !strings.Contains(workflow, "persist-credentials: false") {
		t.Error("CI checkout must not persist GitHub credentials")
	}
	actionPin := regexp.MustCompile(`(?m)^\s+uses:\s+[^\s@]+@([0-9a-f]{40})(?:\s+#.*)?$`)
	usesLine := regexp.MustCompile(`(?m)^\s+uses:\s+.+$`)
	if got, want := len(actionPin.FindAllStringSubmatch(workflow, -1)), len(usesLine.FindAllString(workflow, -1)); got != want {
		t.Errorf("every action must use an immutable 40-character commit SHA: pinned %d of %d", got, want)
	}
	releaseData, err := os.ReadFile("../.github/workflows/release.yaml")
	if err != nil {
		t.Fatal(err)
	}
	releaseWorkflow := string(releaseData)
	if got, want := len(actionPin.FindAllStringSubmatch(releaseWorkflow, -1)), len(usesLine.FindAllString(releaseWorkflow, -1)); got != want {
		t.Errorf("every release action must use an immutable 40-character commit SHA: pinned %d of %d", got, want)
	}
	if !strings.Contains(releaseWorkflow, "quay.io/bdobrica/thinkpixelag") {
		t.Error("release workflow must publish to quay.io/bdobrica/thinkpixelag")
	}
	if !strings.Contains(releaseWorkflow, "persist-credentials: false") {
		t.Error("release workflow checkout must not persist GitHub credentials")
	}
}

func TestCIRequiresImageSmokeTest(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../.github/workflows/ci.yaml")
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(data)
	if !strings.Contains(workflow, "make container-smoke") {
		t.Error("CI image job must build and smoke-test the image")
	}
}
