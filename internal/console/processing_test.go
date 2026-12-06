package console

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCanonicalProcessorOutputConvertsSectionsAndTables(t *testing.T) {
	text, err := canonicalText([]byte(`{
		"schema":"knowverse.canonical-document.v1",
		"sections":[{"text":"Meeting approved the repair."}]
	}`))
	if err != nil || text != "Meeting approved the repair." {
		t.Fatalf("canonical section conversion failed: text=%q err=%v", text, err)
	}

	text, err = canonicalText([]byte(`{
		"schema":"knowverse.canonical-document.v1",
		"tables":[{"headers":["vendor","amount"],"rows":[["Acme",100]]}]
	}`))
	if err != nil || text != "vendor | amount\nAcme | 100" {
		t.Fatalf("canonical table conversion failed: text=%q err=%v", text, err)
	}
}

func TestCanonicalProcessorOutputRequiresIndexableText(t *testing.T) {
	if _, err := canonicalText([]byte(`{"schema":"knowverse.canonical-document.v1"}`)); err == nil {
		t.Fatal("empty canonical output was accepted")
	}
	if _, err := canonicalText([]byte("not json")); err == nil {
		t.Fatal("invalid processor output was accepted")
	}
}

func TestProcessingWorkerInvokesCanonicalCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the local CLI test helper uses a POSIX executable script")
	}
	dir := t.TempDir()
	command := filepath.Join(dir, "processor")
	script := "#!/bin/sh\nprintf '%s' '{\"schema\":\"knowverse.canonical-document.v1\",\"sections\":[{\"text\":\"worker output\"}]}'\n"
	if err := os.WriteFile(command, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KNOWVERSE_PROCESSING_COMMAND", command)
	text, available, err := processWithWorker(
		context.Background(), "notes.txt", []byte("source"), "source-a", "artifact-a",
	)
	if err != nil || !available || text != "worker output" {
		t.Fatalf("worker invocation failed: text=%q available=%v err=%v", text, available, err)
	}
}
